package integration_test

import (
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"ai-gateway/internal/repository/repositorytest"
)

// 只构建迁移 030 依赖的旧列，独立验证手工升级，不借用 AutoMigrate 修复。
func TestObservabilityManualUpgrade(t *testing.T) {
	db := repositorytest.NewMySQL(t)
	tables := []string{"usage_logs", "billing_tasks", "response_refs"}
	for _, name := range tables {
		require.NoError(t, db.Exec("CREATE TABLE "+name+" (id INT PRIMARY KEY, request_id VARCHAR(64))").Error)
		require.NoError(t, db.Exec("INSERT INTO "+name+" VALUES (1,'legacy')").Error)
	}
	raw, err := os.ReadFile("../../scripts/mysql/030_observability.sql")
	require.NoError(t, err)
	for _, stmt := range strings.Split(string(raw), ";") {
		if strings.TrimSpace(stmt) != "" {
			require.NoError(t, db.Exec(stmt).Error)
		}
	}
	links, err := os.ReadFile("../../scripts/mysql/031_trace_links.sql")
	require.NoError(t, err)
	require.NoError(t, db.Exec(string(links)).Error)
	require.True(t, db.Migrator().HasColumn("response_refs", "trace_parent"))
	id := strings.Repeat("X", 128)
	for _, name := range tables {
		require.NoError(t, db.Exec("INSERT INTO "+name+" (id,request_id,execution_id) VALUES (2,?,UUID()),(3,?,UUID())", id, id).Error)
		var values []string
		require.NoError(t, db.Table(name).Order("id").Pluck("request_id", &values).Error)
		require.Equal(t, []string{"legacy", id, id}, values)
		if name != "billing_tasks" {
			require.NoError(t, db.Exec("UPDATE "+name+" SET upstream_request_id=? WHERE id=2", id).Error)
		}
	}
	for _, column := range []string{"request_id", "execution_id", "upstream_request_id"} {
		require.True(t, db.Migrator().HasIndex("usage_logs", "idx_usage_logs_"+column))
	}
}
