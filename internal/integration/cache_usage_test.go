package integration_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"ai-gateway/internal/domain"
	"ai-gateway/internal/repository"
	"ai-gateway/internal/repository/dao"
	"ai-gateway/internal/repository/repositorytest"
)

func TestCacheUsageAggregates(t *testing.T) {
	db := repositorytest.NewMySQL(t)
	require.NoError(t, db.AutoMigrate(&dao.UsageLog{}))
	ctx := t.Context()
	repo := repository.NewUsageLogRepository(dao.NewGormUsageLogDAO(db))
	zero, read, write, fast, slow := 0, 80, 5, 120, 360
	at := time.Now().Truncate(time.Second)
	for _, row := range []domain.UsageLog{
		{Provider: "openai", InputTokens: 100, CachedTokens: &read, FirstTokenMs: &fast},
		{Provider: "anthropic", InputTokens: 15, CachedTokens: &read, CacheWriteTokens: &write},
		{Provider: "responses", InputTokens: 800, CachedTokens: &zero, FirstTokenMs: &slow},
		{Provider: "openai", InputTokens: 5000},
		{Provider: "openai", InputTokens: 1, CachedTokens: &read},
		{Provider: "anthropic", InputTokens: 0, CachedTokens: &zero},
		{UserID: 2, Provider: "anthropic", InputTokens: 0, CachedTokens: &read},
	} {
		if row.UserID == 0 {
			row.UserID = 1
		}
		row.Model, row.CreatedAt, row.StatusCode = "demo", at, 200
		require.NoError(t, repo.Create(ctx, &row))
	}
	want := domain.CacheStats{ContextTokens: 6001, CacheInputTokens: 1000, CacheReadTokens: 160, CacheWriteTokens: 5, CacheSamples: 3, CacheHits: 2}
	user, err := repo.GetStatsByUserID(ctx, 1)
	require.NoError(t, err)
	require.Equal(t, want, user.CacheStats)
	require.EqualValues(t, 5916, user.TotalInputs)
	require.Equal(t, 120.0, *user.CacheHitFirstMs)
	require.Equal(t, 360.0, *user.CacheMissFirstMs)
	daily, err := repo.GetDailyUsageByUserID(ctx, 1, 7)
	require.NoError(t, err)
	require.Len(t, daily, 1)
	require.Equal(t, want, daily[0].CacheStats)
	filters := map[string]any{"user_id": int64(1), "model": "demo", "from": at, "to": at.Add(time.Second)}
	rows, n, err := repo.List(ctx, 1, 2, filters)
	require.NoError(t, err)
	require.Len(t, rows, 2)
	stats, err := repo.GetFilteredStats(ctx, filters)
	require.NoError(t, err)
	require.EqualValues(t, 6, n)
	require.Equal(t, n, stats.TotalRequests)
	require.Equal(t, want, stats.CacheStats)
	for state, expected := range map[string]int64{"hit": 2, "miss": 1, "unknown": 3} {
		filters["cache"] = state
		stats, err := repo.GetFilteredStats(ctx, filters)
		require.NoError(t, err)
		require.Equal(t, expected, stats.TotalRequests)
		_, n, err := repo.List(ctx, 1, 1, filters)
		require.NoError(t, err)
		require.Equal(t, expected, n)
	}
	delete(filters, "cache")
	filters["to"] = at
	empty, err := repo.GetFilteredStats(ctx, filters)
	require.NoError(t, err)
	require.Zero(t, *empty)
	global, err := repo.GetGlobalStats(ctx)
	require.NoError(t, err)
	require.EqualValues(t, 1080, global.CacheInputTokens)
	require.EqualValues(t, 240, global.CacheReadTokens)
	models, err := dao.NewMonitoringDAO(db).Models(ctx, at, at.Add(time.Second))
	require.NoError(t, err)
	require.Len(t, models, 1)
	require.Equal(t, global.CacheStats, models[0].CacheStats)
}
