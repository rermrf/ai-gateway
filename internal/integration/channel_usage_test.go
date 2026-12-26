package integration_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"ai-gateway/internal/domain"
	"ai-gateway/internal/pkg/logger"
	"ai-gateway/internal/repository"
	"ai-gateway/internal/repository/dao"
	"ai-gateway/internal/repository/repositorytest"
	"ai-gateway/internal/service/usage"
)

func TestChannelUsageReport(t *testing.T) {
	db := repositorytest.NewMySQL(t)
	require.NoError(t, db.AutoMigrate(&dao.UsageLog{}))
	repo := repository.NewUsageLogRepository(dao.NewGormUsageLogDAO(db))
	svc := usage.NewService(repo, nil, nil, nil, logger.NewNopLogger())
	ctx := t.Context()
	from := time.Now().Truncate(time.Hour).Add(-4 * time.Hour)
	to := from.Add(3 * time.Hour)
	read, write, short, long, first := 8000, 2000, 1500, 500, 1000
	usd, cost, base, tools := 1.25, 0.5, 1.0, 0.25
	key := int64(9)
	for _, row := range []domain.UsageLog{
		{ChannelID: 7, ChannelName: "old", Provider: "anthropic", UserID: 1, APIKeyID: &key, APIKeyName: "key", Model: "claude", InputTokens: 100, CachedTokens: &read, CacheWriteTokens: &write, CacheWrite5mTokens: &short, CacheWrite1hTokens: &long, OutputTokens: 8, CreatedAt: from, Cost: &usd, UpstreamCost: &cost, BaseCost: &base, ToolCost: &tools, FirstTokenMs: &first, StatusCode: 200, SubscriptionKey: "account", Failovers: 1},
		{ChannelID: 7, ChannelName: "new", Provider: "responses", UserID: 2, Model: "gpt", InputTokens: 10000, CachedTokens: &read, OutputTokens: 10, CreatedAt: from.Add(2 * time.Hour), StatusCode: 429, SubscriptionKey: "rebound"},
		{ChannelID: 8, ChannelName: "old", Provider: "responses", UserID: 3, Model: "gpt", InputTokens: 20000, Cost: &usd, CreatedAt: from.Add(time.Minute), StatusCode: 200, SubscriptionKey: "account"},
		{ChannelID: 7, ChannelName: "new", UserID: 3, CreatedAt: from.Add(time.Minute), StatusCode: 429, LocalReject: true},
		{ChannelID: 7, UserID: 3, CreatedAt: from.Add(time.Minute), StatusCode: 429, CapacitySkips: 1, ErrorMessage: "网关并发名额已满"},
		{UserID: 3, CreatedAt: from.Add(time.Minute), StatusCode: 429},
		{ChannelID: 8, UserID: 3, CreatedAt: to, StatusCode: 200, InputTokens: 100000},
	} {
		row.ProviderGroupID = 4
		row.ProviderGroupName = "demo"
		row.ClientIP = "127.0.0.1"
		require.NoError(t, repo.Create(ctx, &row))
	}
	get := func(dim string, id int64, account, sort string) *domain.UsageReport {
		t.Helper()
		report, err := svc.UsageReport(ctx, domain.UsageQuery{Dimension: dim, From: from, To: to, ChannelID: id, SubscriptionKey: account, Sort: sort})
		require.NoError(t, err)
		return report
	}
	rows := get("channel_id", 0, "", "requests").Rows
	require.Len(t, rows, 2)
	r := rows[0]
	require.Equal(t, "7", r.Value)
	require.Equal(t, "new", r.Name)
	require.EqualValues(t, 2, r.RequestCount)
	require.EqualValues(t, 1, r.SuccessCount)
	require.EqualValues(t, 1, r.ErrorCount)
	require.EqualValues(t, 1, r.LimitedCount)
	require.EqualValues(t, 1, r.FailoverCount)
	require.EqualValues(t, 20118, r.TotalTokens)
	require.EqualValues(t, 20100, r.InputTokens)
	require.EqualValues(t, 16000, r.CacheReadTokens)
	require.EqualValues(t, 2100, r.UncachedTokens)
	require.EqualValues(t, 1500, r.CacheWrite5mTokens)
	require.EqualValues(t, 500, r.CacheWrite1hTokens)
	require.Equal(t, 1000.0, *r.AvgFirstMs)
	require.Equal(t, 1.25, *r.StandardCost)
	require.Equal(t, 0.75, *r.Profit)
	require.Equal(t, cost, *r.UpstreamCost)
	require.EqualValues(t, 20000, rows[1].UnknownInputTokens)
	require.Nil(t, rows[1].Profit)
	require.Equal(t, "8", get("channel_id", 0, "", "uncached").Rows[1].Value)
	require.Equal(t, "7", get("channel_id", 0, "", "cache").Rows[0].Value)
	require.EqualValues(t, 20118, get("summary", 7, "", "").Rows[0].TotalTokens)
	require.EqualValues(t, 30108, get("summary", 7, "account", "").Rows[0].TotalTokens)
	require.Zero(t, get("summary", 999, "", "").Rows[0].RequestCount)
	require.EqualValues(t, 10108, get("user_id", 7, "", "tokens").Rows[0].TotalTokens)
	require.Equal(t, "key", get("api_key_id", 7, "", "cost").Rows[0].Name)
	require.Equal(t, "gpt", get("model", 7, "", "errors").Rows[0].Value)
	require.Equal(t, "demo", get("provider_group_id", 7, "", "").Rows[0].Name)
	trend := get("trend", 7, "", "")
	require.Equal(t, 3600, trend.StepSeconds)
	require.Len(t, trend.Rows, 3)
	require.EqualValues(t, 10108, trend.Rows[0].TotalTokens)
	require.Zero(t, trend.Rows[1].RequestCount)
	require.EqualValues(t, 10010, trend.Rows[2].TotalTokens)
	stats, err := repo.GetFilteredStats(ctx, map[string]any{"channel_id": int64(7)})
	require.NoError(t, err)
	require.EqualValues(t, 4, stats.TotalRequests)
	stats, err = repo.GetFilteredStats(ctx, map[string]any{"channel_id": int64(7), "attributed": true})
	require.NoError(t, err)
	require.Equal(t, r.RequestCount, stats.TotalRequests)
	stats, err = repo.GetFilteredStats(ctx, map[string]any{"subscription_key": "account", "attributed": true})
	require.NoError(t, err)
	require.EqualValues(t, 2, stats.TotalRequests)
	shared := get("summary", 7, "account", "").Rows[0]
	require.EqualValues(t, 1, shared.EstimatedRequests)
	require.EqualValues(t, 2, shared.PricedRequests)
	require.Nil(t, shared.Profit)
	require.Nil(t, shared.UpstreamCost)
	require.EqualValues(t, 3, get("provider_group_id", 0, "", "").Rows[0].RequestCount)
	for _, dim := range []string{"channel_id", "provider_group_id", "user_id", "api_key_id", "client_ip"} {
		list, err := svc.GetLeaderboard(ctx, dim, 10, 7, "")
		require.NoError(t, err)
		require.NotEmpty(t, list)
		if dim == "api_key_id" {
			require.EqualValues(t, 10108, list[0].TotalTokens)
		}
	}
}
