package metrics_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"ai-gateway/internal/pkg/metrics"
	"ai-gateway/internal/repository/repositorytest"
)

func scrape(t *testing.T, m *metrics.Meter) string {
	t.Helper()
	rec := httptest.NewRecorder()
	m.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	require.Equal(t, http.StatusOK, rec.Code)
	return rec.Body.String()
}

func TestRedisHookBoundedResults(t *testing.T) {
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr(), MaxRetries: -1})
	defer func() { _ = client.Close() }()
	m := metrics.New(nil)
	hook := metrics.RedisHook{Meter: m}
	client.AddHook(hook)
	ctx := t.Context()
	require.NoError(t, client.Set(ctx, "private-key", "private-value", 0).Err())
	require.ErrorIs(t, client.Get(ctx, "absent").Err(), redis.Nil)
	require.Error(t, client.Do(ctx, "private-unlisted-command").Err())
	require.NoError(t, redis.NewScript("return 1").Run(ctx, client, nil).Err())
	pipe := client.Pipeline()
	pipe.Get(ctx, "absent")
	pipe.Incr(ctx, "private-key")
	_, err := pipe.Exec(ctx)
	require.ErrorIs(t, err, redis.Nil)
	for _, err := range []error{context.Canceled, context.DeadlineExceeded, errors.New("private-error")} {
		observed := hook.ProcessHook(func(context.Context, redis.Cmder) error { return err })(ctx, redis.NewCmd(ctx, "GET", "private-key"))
		require.ErrorIs(t, observed, err)
	}
	body := scrape(t, m)
	for _, pair := range [][2]string{{"evalsha", "miss"}, {"eval", "success"}, {"set", "success"}, {"get", "miss"}, {"other", "error"}, {"pipeline", "error"}, {"get", "cancelled"}, {"get", "timeout"}, {"get", "error"}} {
		require.Contains(t, body, `aigw_dependency_operations_total{operation="`+pair[0]+`",result="`+pair[1]+`",system="redis"} 1`)
	}
	require.Contains(t, body, `aigw_dependency_duration_seconds_count{operation="dial",system="redis"}`)
	require.NotContains(t, body, "private-")
	require.NotContains(t, body, `operation="incr"`)
	require.NotContains(t, scrape(t, metrics.New(nil)), "aigw_dependency_operations_total")
}

func TestGORMPluginResultsAndPool(t *testing.T) {
	db := repositorytest.NewMySQL(t)
	m := metrics.New(nil)
	require.NoError(t, db.Use(metrics.GORMPlugin{Meter: m}))
	ctx := t.Context()
	type sensitiveEntry struct {
		ID    int
		Label string
	}
	conn := db.WithContext(ctx)
	require.NoError(t, conn.Exec("CREATE TABLE sensitive_entries (id INT PRIMARY KEY, label VARCHAR(64))").Error)
	require.NoError(t, conn.Create(&sensitiveEntry{ID: 1, Label: "private-payload"}).Error)
	require.NoError(t, conn.Model(&sensitiveEntry{}).Where("id=?", 1).Update("label", "private-change").Error)
	require.ErrorIs(t, conn.First(&sensitiveEntry{}, 2).Error, gorm.ErrRecordNotFound)
	require.NoError(t, conn.First(&sensitiveEntry{}, 1).Error)
	require.NoError(t, conn.Delete(&sensitiveEntry{}, 1).Error)
	require.Error(t, conn.Exec("UPDATE private_table SET label='private-value'").Error)
	require.NoError(t, conn.Session(&gorm.Session{DryRun: true}).Find(&[]sensitiveEntry{}).Error)
	body := scrape(t, m)
	for _, pair := range [][2]string{{"create", "success"}, {"update", "success"}, {"query", "miss"}, {"query", "success"}, {"delete", "success"}, {"raw", "error"}, {"raw", "success"}} {
		require.Contains(t, body, `aigw_dependency_operations_total{operation="`+pair[0]+`",result="`+pair[1]+`",system="mysql"} 1`)
	}
	require.Contains(t, body, `aigw_dependency_duration_seconds_count{operation="query",system="mysql"} 2`)
	require.Contains(t, body, `go_sql_in_use_connections{db_name="mysql"}`)
	require.NotContains(t, body, "private")
	require.NotContains(t, body, "sensitive_entries")
}
