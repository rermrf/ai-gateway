package repositorytest

import (
	"crypto/rand"
	"os"
	"testing"

	"github.com/stretchr/testify/require"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"

	"ai-gateway/internal/repository/dao"
)

// NewMySQL 使用测试 MySQL 的独立数据库，不读写业务库。DSN 需有创建测试库的权限。
func NewMySQL(t *testing.T) *gorm.DB {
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
	name := "gateway_test_" + rand.Text()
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
