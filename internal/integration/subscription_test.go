package integration_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"golang.org/x/sync/errgroup"

	"ai-gateway/config"
	"ai-gateway/internal/api/http/handler"
	"ai-gateway/internal/domain"
	"ai-gateway/internal/pkg/logger"
	"ai-gateway/internal/repository"
	"ai-gateway/internal/repository/dao"
	"ai-gateway/internal/service/auth"
	"ai-gateway/internal/service/gateway"
	"ai-gateway/internal/service/provider"
	"ai-gateway/internal/service/provideroauth"
)

type onboardingGateway struct {
	gateway.GatewayService
	reloads atomic.Int32
	fail    bool
}

func (g *onboardingGateway) Reload(context.Context) error {
	g.reloads.Add(1)
	if g.fail {
		return fmt.Errorf("unavailable")
	}
	return nil
}

func TestSubscriptionOnboarding(t *testing.T) {
	db, _, _ := groupDatabase(t)
	ctx := t.Context()
	require.NoError(t, db.AutoMigrate(&dao.ProviderOAuthCredential{}))
	require.NoError(t, dao.BootstrapProviderGroups(ctx, db))
	var group dao.ProviderGroup
	require.NoError(t, db.First(&group).Error)
	var exchanges atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		exchanges.Add(1)
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/claude/token" {
			_, _ = fmt.Fprint(w, `{"access_token":"private-claude","expires_in":86400,"account":{"uuid":"account","email_address":"alice@example.org"},"organization":{"uuid":"org-1"}}`)
			return
		}
		_, _ = fmt.Fprint(w, `{"access_token":"private-openai","expires_in":86400}`)
	}))
	defer server.Close()
	cfg := config.DefaultConfig()
	cfg.Auth.OpenAIOAuth.Issuer = server.URL
	cfg.Auth.AnthropicOAuth.TokenURL = server.URL + "/claude/token"
	l := logger.NewNopLogger()
	providers := repository.NewProviderRepository(dao.NewGormProviderDAO(db), nil)
	credentials := repository.NewProviderOAuthRepository(dao.NewGormProviderOAuthDAO(db))
	oauth, err := provideroauth.NewService(providers, credentials, nil, cfg, l)
	require.NoError(t, err)
	svc := provider.NewService(providers, oauth, l)
	gw := &onboardingGateway{}
	authSvc := auth.NewAuthService("local-test", time.Hour)
	engine := gin.New()
	handler.NewAdminHandler(svc, oauth, nil, nil, nil, nil, nil, gw, nil, nil, authSvc, l).RegisterRoutes(engine)
	const path = "/api/admin/oauth-providers"
	post := func(admin int64, route string, body gin.H, want int) map[string]any {
		t.Helper()
		token, e := authSvc.GenerateToken(admin, "test", "admin")
		require.NoError(t, e)
		data, e := json.Marshal(body)
		require.NoError(t, e)
		req := httptest.NewRequest(http.MethodPost, route, bytes.NewReader(data))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		engine.ServeHTTP(rec, req)
		require.Equal(t, want, rec.Code, rec.Body.String())
		require.NotContains(t, rec.Body.String(), "private-")
		if want != http.StatusCreated {
			require.NotContains(t, rec.Body.String(), "alice@")
		}
		var res struct {
			Data map[string]any `json:"data"`
		}
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &res))
		return res.Data
	}
	start := func(kind string) string {
		return post(1, path+"/start", gin.H{"type": kind}, 200)["state"].(string)
	}
	noOrphans := func(want int64) {
		t.Helper()
		for _, table := range []any{&dao.Provider{}, &dao.ProviderOAuthCredential{}, &dao.ProviderGroupMember{}} {
			var count int64
			require.NoError(t, db.Model(table).Count(&count).Error)
			require.Equal(t, want, count)
		}
	}
	_ = start("openai")
	post(1, path, gin.H{"type": "anthropic", "authInput": "bogus"}, 400)
	post(1, path, gin.H{"type": "openai", "authInput": `{"access_token":"private-test"}`, "providerGroupIds": []int64{9999}}, 400)
	post(2, path, gin.H{"type": "anthropic", "callbackURL": "example#" + start("anthropic")}, 400)
	post(1, path, gin.H{"type": "anthropic", "callbackURL": "example#" + start("openai")}, 400)
	require.Zero(t, exchanges.Load())
	noOrphans(0)
	// 任一绑定写入失败都回滚渠道和分组。
	require.NoError(t, db.Exec("CREATE TRIGGER fail_subscription BEFORE INSERT ON provider_oauth_credentials FOR EACH ROW SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT='test'").Error)
	importBody := gin.H{"type": "openai", "authInput": `{"access_token":"private-test","account_id":"acct","plan_type":"Team","email":"alice@example.org"}`, "providerGroupIds": []int64{group.ID}, "maxConcurrency": 2}
	post(1, path, importBody, 500)
	require.NoError(t, db.Exec("DROP TRIGGER fail_subscription").Error)
	noOrphans(0)
	for _, vendor := range []string{"openai", "anthropic"} {
		state := start(vendor)
		callback := "http://localhost/cb?code=example&state=" + state
		if vendor == "anthropic" {
			callback = "example#" + state
		}
		payload := gin.H{"type": vendor, "callbackURL": callback, "providerGroupIds": []int64{group.ID}, "costMultiplier": 0.0000001}
		post(1, path, payload, 400) // 配置错误不应消耗一次性授权。
		payload["costMultiplier"] = 0.75
		res := post(1, path, payload, 201)
		require.Equal(t, true, res["reloaded"])
		created, e := svc.GetByID(ctx, int64(res["id"].(float64)))
		require.NoError(t, e)
		require.True(t, created.Enabled)
		require.Equal(t, 0.75, *created.CostMultiplier)
		require.True(t, created.OAuth.Connected)
		require.True(t, created.IsOAuth())
		require.False(t, created.IsDefault)
		require.Empty(t, created.APIKey)
		if vendor == "openai" {
			require.Equal(t, domain.ProtocolResponses, created.OpenAIProtocol)
			require.Regexp(t, "^codex-[0-9a-f]{8}$", created.Name)
		} else {
			require.Regexp(t, `^claude-[0-9a-f]{8}-alice@example\.org$`, created.Name)
		}
		post(1, path, payload, 400)
	}
	require.EqualValues(t, 2, exchanges.Load())
	noOrphans(2)
	first := post(1, path, importBody, 201)
	require.Regexp(t, `^codex-[0-9a-f]{8}-alice@example\.org-team$`, first["name"])
	again := post(1, path, importBody, 201)
	require.Equal(t, first["name"].(string)+"-2", again["name"])
	originalID := int64(first["id"].(float64))
	before, e := credentials.GetByProviderID(ctx, originalID)
	require.NoError(t, e)
	require.NotEmpty(t, before.BindingID)
	require.NotEqual(t, "private-test", before.AccessTokenEnc)
	_, e = oauth.ImportOpenAIAuthJSON(ctx, originalID, `{"access_token":"private-other","email":"bob@example.org"}`)
	require.NoError(t, e)
	original, e := svc.GetByID(ctx, originalID)
	require.NoError(t, e)
	require.Equal(t, first["name"], original.Name)
	require.Equal(t, 2, original.MaxConcurrency)
	gw.fail = true
	setup := post(1, path, gin.H{"type": "anthropic", "authInput": "sk-ant-oat-test-only", "providerGroupIds": []int64{group.ID}, "enabled": false}, 201)
	require.Equal(t, false, setup["reloaded"])
	require.Regexp(t, `^claude-[0-9a-f]{8}$`, setup["name"])
	disabled, e := svc.GetByID(ctx, int64(setup["id"].(float64)))
	require.NoError(t, e)
	require.False(t, disabled.Enabled)
	require.EqualValues(t, 5, gw.reloads.Load())
	noOrphans(5)
	var jobs errgroup.Group
	for range 3 {
		jobs.Go(func() error {
			_, e := svc.CreateSubscription(ctx, 1, provider.SubscriptionOptions{Vendor: "anthropic", ProviderGroupIDs: []int64{group.ID}, Input: provideroauth.SubscriptionInput{AuthInput: `{"access_token":"private-claude","email":"alice@example.org","organization_uuid":"org-1"}`}})
			return e
		})
	}
	require.NoError(t, jobs.Wait())
	noOrphans(8)
}
