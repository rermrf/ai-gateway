package integration_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/require"
	"golang.org/x/sync/errgroup"

	"ai-gateway/internal/api/http/handler"
	"ai-gateway/internal/domain"
	"ai-gateway/internal/errs"
	"ai-gateway/internal/pkg/logger"
	"ai-gateway/internal/repository/dao"
)

func TestGroupAccessUpgradePreservesRevocations(t *testing.T) {
	db, groups, keys := groupDatabase(t)
	ctx := t.Context()
	require.NoError(t, db.Exec("ALTER TABLE provider_groups DROP COLUMN access_mode").Error)
	require.NoError(t, db.Exec("ALTER TABLE users DROP COLUMN restrict_public_groups").Error)
	require.NoError(t, db.Create(&dao.BootstrapStep{Name: "provider_groups_v1"}).Error)
	require.NoError(t, db.Exec("INSERT INTO provider_groups(id,name,enabled,is_default) VALUES (7,'standard',TRUE,TRUE),(8,'private',TRUE,FALSE),(9,'paused',FALSE,FALSE)").Error)
	require.NoError(t, db.Exec("INSERT INTO users(id, username,email,password_hash,status) VALUES (1,'regular','a@example.invalid','','active'), (2,'limited','b@example.invalid','','active'), (3,'revoked','c@example.invalid','','active')").Error)
	require.NoError(t, db.Exec("INSERT INTO user_provider_groups(group_id,user_id) VALUES (7,1),(8,2),(9,2)").Error)
	legacy := &dao.APIKey{UserID: 3, ProviderGroupID: 7, Key: "legacy", KeyHash: "old"}
	require.NoError(t, db.Create(legacy).Error)
	require.NoError(t, db.AutoMigrate(&dao.User{}, &dao.ProviderGroup{}))
	var wg errgroup.Group
	for range 3 {
		wg.Go(func() error { return dao.BootstrapProviderGroups(ctx, db) })
	}
	require.NoError(t, wg.Wait())
	list, err := groups.List(ctx)
	require.NoError(t, err)
	require.Len(t, list, 3)
	require.Equal(t, domain.GroupPublic, list[0].AccessMode)
	require.Equal(t, domain.GroupExclusive, list[1].AccessMode)
	require.EqualValues(t, 1, list[1].UserCount)
	require.Empty(t, list[1].UserIDs)
	check := func(uid int64, restrict bool, grants, available []int64) {
		t.Helper()
		v, err := groups.Access(ctx, uid)
		require.NoError(t, err)
		require.Equal(t, restrict, v.RestrictPublicGroups)
		require.Equal(t, grants, v.ProviderGroupIDs)
		require.Equal(t, available, v.AvailableGroupIDs)
	}
	check(1, false, []int64{}, []int64{7})
	check(2, true, []int64{8, 9}, []int64{8})
	check(3, true, []int64{}, []int64{})
	_, err = keys.ValidateAPIKey(ctx, legacy.Key)
	require.ErrorIs(t, err, errs.ErrForbidden)
	require.NoError(t, groups.SetAccess(ctx, 1, true, []int64{}))
	require.NoError(t, groups.SetAccess(ctx, 2, false, []int64{8, 9}))
	require.NoError(t, dao.BootstrapProviderGroups(ctx, db))
	check(1, true, []int64{}, []int64{})
	check(2, false, []int64{8, 9}, []int64{7, 8})
	check(3, true, []int64{}, []int64{})
}

func TestGroupAccessPolicy(t *testing.T) {
	db, groups, keys := groupDatabase(t)
	ctx := t.Context()
	require.NoError(t, dao.BootstrapProviderGroups(ctx, db))
	users := dao.NewGormUserDAO(db)
	u := &dao.User{Status: dao.UserStatusActive, Username: "alice", Email: "alice@example.invalid"}
	require.NoError(t, users.Create(ctx, u))
	key, raw, err := keys.Create(ctx, u.ID, domain.APIKeySettings{Name: "first"})
	require.NoError(t, err)
	pool := &domain.ProviderGroup{Name: "public", AccessMode: domain.GroupPublic, Enabled: true}
	private := &domain.ProviderGroup{Name: "exclusive", AccessMode: domain.GroupExclusive, Enabled: true}
	require.NoError(t, groups.Save(ctx, pool))
	require.NoError(t, groups.Save(ctx, private))
	var n int64
	require.NoError(t, db.Model(&dao.UserProviderGroup{}).Count(&n).Error)
	require.Zero(t, n)
	available, err := groups.Available(ctx, u.ID)
	require.NoError(t, err)
	require.Len(t, available, 2)
	require.ErrorIs(t, groups.Save(ctx, &domain.ProviderGroup{Name: "x", Enabled: true, IsDefault: true, AccessMode: domain.GroupExclusive}), errs.ErrInvalidParameter)
	require.ErrorIs(t, groups.Save(ctx, &domain.ProviderGroup{Name: "x", Enabled: true, AccessMode: "invalid"}), errs.ErrInvalidParameter)
	require.ErrorIs(t, groups.SetKeyGroup(ctx, key.ID, private.ID), errs.ErrForbidden)
	require.NoError(t, groups.SetAccess(ctx, u.ID, true, []int64{pool.ID}))
	_, err = keys.ValidateAPIKey(ctx, raw)
	require.ErrorIs(t, err, errs.ErrForbidden)
	_, _, err = keys.Create(ctx, u.ID, domain.APIKeySettings{Name: "no default"})
	require.ErrorIs(t, err, errs.ErrForbidden)
	require.NoError(t, keys.Update(ctx, u.ID, key.ID, domain.APIKeySettings{Name: "moved", ProviderGroupID: &pool.ID}))
	_, err = keys.ValidateAPIKey(ctx, raw)
	require.NoError(t, err)
	require.NoError(t, groups.ChangeGrants(ctx, private.ID, []int64{u.ID}, nil))
	require.NoError(t, groups.SetKeyGroup(ctx, key.ID, private.ID))
	_, err = keys.ValidateAPIKey(ctx, raw)
	require.NoError(t, err)
	require.NoError(t, groups.ChangeGrants(ctx, private.ID, nil, []int64{u.ID}))
	_, err = keys.ValidateAPIKey(ctx, raw)
	require.ErrorIs(t, err, errs.ErrForbidden)
	require.NoError(t, groups.SetAccess(ctx, u.ID, false, []int64{pool.ID}))
	view, err := groups.Access(ctx, u.ID)
	require.NoError(t, err)
	require.Empty(t, view.ProviderGroupIDs)
	private.AccessMode = domain.GroupPublic
	require.NoError(t, groups.Save(ctx, private))
	_, err = keys.ValidateAPIKey(ctx, raw)
	require.NoError(t, err)
	private.AccessMode = domain.GroupExclusive
	require.NoError(t, groups.Save(ctx, private))
	_, err = keys.ValidateAPIKey(ctx, raw)
	require.ErrorIs(t, err, errs.ErrForbidden)
	require.NoError(t, groups.SetKeyGroup(ctx, key.ID, pool.ID))
	require.NoError(t, users.Delete(ctx, u.ID))
	_, err = keys.ValidateAPIKey(ctx, raw)
	require.ErrorIs(t, err, errs.ErrForbidden)
}

func TestGroupAccessSocketRevokedBetweenTurns(t *testing.T) {
	db, groups, keys := groupDatabase(t)
	ctx := t.Context()
	require.NoError(t, dao.BootstrapProviderGroups(ctx, db))
	u := &dao.User{Username: "client", Email: "client@example.invalid", Status: dao.UserStatusActive}
	require.NoError(t, dao.NewGormUserDAO(db).Create(ctx, u))
	_, raw, err := keys.Create(ctx, u.ID, domain.APIKeySettings{Name: "socket"})
	require.NoError(t, err)
	engine := gin.New()
	handler.NewOpenAIHandler(nil, nil, keys, logger.NewNopLogger()).RegisterRoutes(engine)
	server := httptest.NewServer(engine)
	defer server.Close()
	for _, mode := range []string{"user-disabled", "public-restricted"} {
		t.Run(mode, func(t *testing.T) {
			require.NoError(t, db.Model(u).Update("status", dao.UserStatusActive).Error)
			conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http")+"/v1/responses", http.Header{"Authorization": []string{"Bearer " + raw}})
			require.NoError(t, err)
			defer conn.Close()
			require.NoError(t, conn.SetReadDeadline(time.Now().Add(5*time.Second)))
			turn := func() map[string]any {
				t.Helper()
				require.NoError(t, conn.WriteJSON(gin.H{"type": "response.create", "generate": false, "model": "example", "input": "hi"}))
				for {
					var event map[string]any
					require.NoError(t, conn.ReadJSON(&event))
					if event["type"] == "response.completed" || event["type"] == "error" {
						return event
					}
				}
			}
			require.Equal(t, "response.completed", turn()["type"])
			if mode == "user-disabled" {
				require.NoError(t, db.Model(u).Update("status", dao.UserStatusDisabled).Error)
			} else {
				require.NoError(t, groups.SetAccess(ctx, u.ID, true, []int64{}))
			}
			require.Equal(t, float64(403), turn()["status"])
		})
	}
}
