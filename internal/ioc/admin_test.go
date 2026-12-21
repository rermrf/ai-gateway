package ioc

import (
	"crypto/rand"
	"os"
	"testing"

	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"

	"ai-gateway/internal/repository/dao"
)

// 使用测试 MySQL 的独立数据库，不读写业务库。DSN 需有创建测试库的权限。
func newBootstrapDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := os.Getenv("AI_GATEWAY_TEST_MYSQL_DSN")
	if dsn == "" {
		t.Skip("set AI_GATEWAY_TEST_MYSQL_DSN to run MySQL integration tests")
	}
	db, err := gorm.Open(mysql.Open(dsn), &gorm.Config{Logger: gormlogger.Default.LogMode(gormlogger.Silent)})
	require.NoError(t, err)
	pool, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { pool.Close() })
	name := "bootstrap_test_" + rand.Text()
	require.NoError(t, db.Exec("CREATE DATABASE "+name).Error)
	t.Cleanup(func() { require.NoError(t, db.Exec("DROP DATABASE "+name).Error) })
	cfg := *db.Dialector.(*mysql.Dialector).DSNConfig
	cfg.DBName = name
	testDB, err := gorm.Open(mysql.Open(cfg.FormatDSN()), &gorm.Config{Logger: db.Logger})
	require.NoError(t, err)
	testPool, err := testDB.DB()
	require.NoError(t, err)
	t.Cleanup(func() { testPool.Close() })
	require.NoError(t, testDB.AutoMigrate(&dao.User{}, &dao.BootstrapStep{}))
	return testDB
}

func TestBootstrapAdmin(t *testing.T) {
	db := newBootstrapDB(t)
	ctx := t.Context()
	type result struct {
		password string
		err      error
	}
	results := make(chan result, 2)
	for range 2 {
		go func() {
			password, err := bootstrapAdmin(ctx, db)
			results <- result{password, err}
		}()
	}
	first, second := <-results, <-results
	require.NoError(t, first.err)
	require.NoError(t, second.err)
	require.True(t, (first.password == "") != (second.password == ""))
	var user dao.User
	require.NoError(t, db.First(&user).Error)
	require.Equal(t, "admin", user.Username)
	require.Equal(t, dao.UserRoleAdmin, user.Role)
	require.Equal(t, dao.UserStatusActive, user.Status)
	require.NoError(t, bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(first.password+second.password)))

	// 即使管理员被主动删除，也不能在下次启动时重新创建。
	require.NoError(t, db.Delete(&user).Error)
	password, err := bootstrapAdmin(ctx, db)
	require.NoError(t, err)
	require.True(t, password == "")
	var count int64
	require.NoError(t, db.Model(&dao.User{}).Count(&count).Error)
	require.Zero(t, count)
}

func TestBootstrapAdminExistingUsers(t *testing.T) {
	db := newBootstrapDB(t)
	user := dao.User{Username: "admin", Email: "existing@example.org", PasswordHash: "unchanged"}
	require.NoError(t, db.Create(&user).Error)
	password, err := bootstrapAdmin(t.Context(), db)
	require.NoError(t, err)
	require.True(t, password == "")
	var existing dao.User
	require.NoError(t, db.First(&existing).Error)
	require.Equal(t, dao.UserRoleUser, existing.Role)
	require.Equal(t, dao.UserStatusPending, existing.Status)
	require.Equal(t, user.PasswordHash, existing.PasswordHash)
}
