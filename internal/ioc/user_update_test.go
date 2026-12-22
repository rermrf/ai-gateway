package ioc

import (
	"testing"

	"github.com/stretchr/testify/require"

	"ai-gateway/internal/domain"
	"ai-gateway/internal/pkg/logger"
	"ai-gateway/internal/repository"
	"ai-gateway/internal/repository/dao"
	"ai-gateway/internal/service/user"
)

func TestUserUpdatesPreserveLinuxDoID(t *testing.T) {
	db := newBootstrapDB(t)
	ctx := t.Context()
	repo := repository.NewUserRepository(dao.NewGormUserDAO(db))
	svc := user.NewService(repo, nil, logger.NewNopLogger())
	first := &domain.User{Username: "first", Email: "first@example.org"}
	second := &domain.User{Username: "second", Email: "second@example.org"}
	require.NoError(t, repo.Create(ctx, first))
	require.NoError(t, repo.Create(ctx, second))
	// 模拟旧版保存用户后留下的 0，即使还未清理，编辑另一个用户也应成功。
	require.NoError(t, db.Exec("UPDATE users SET linux_do_id = 0 WHERE id = ?", first.ID).Error)
	_, err := svc.UpdateUser(ctx, second.ID, "", domain.UserStatusActive, nil)
	require.NoError(t, err)
	_, err = svc.UpdateProfile(ctx, second.ID, "updated@example.org")
	require.NoError(t, err)
	var count int64
	require.NoError(t, db.Model(&dao.User{}).Where("id = ? AND linux_do_id IS NULL", second.ID).Count(&count).Error)
	require.Equal(t, int64(1), count)

	require.NoError(t, svc.BindLinuxDo(ctx, second.ID, 123, "linked"))
	_, err = svc.UpdateUser(ctx, second.ID, domain.UserRoleAdmin, "", nil)
	require.NoError(t, err)
	linked, err := repo.GetByLinuxDoID(ctx, 123)
	require.NoError(t, err)
	require.NotNil(t, linked)
	require.Equal(t, second.ID, linked.ID)
	require.Equal(t, int64(123), linked.LinuxDoID)
	require.Equal(t, "linked", linked.LinuxDoUsername)
	require.Equal(t, "updated@example.org", linked.Email)
	require.Equal(t, domain.UserStatusActive, linked.Status)
	require.Equal(t, domain.UserRoleAdmin, linked.Role)
	require.Error(t, svc.BindLinuxDo(ctx, first.ID, 123, "linked"))
}
