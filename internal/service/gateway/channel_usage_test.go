package gateway

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"ai-gateway/internal/domain"
	"ai-gateway/internal/pkg/redislease"
	"ai-gateway/internal/repository/cache/scheduling"
)

func TestChannelUsageIsNotSharedUsage(t *testing.T) {
	for _, shared := range []string{"account:demo", "group:17"} {
		g, _, _, _ := schedulerFixture(t, 2, "least-usage", "soft")
		ctx := t.Context()
		for _, n := range g.providers {
			n.buckets = append(n.buckets, redislease.Bucket{Key: shared, Limit: 4})
		}
		totals := map[string]domain.RecentUsage{
			scheduling.Channel(1): {Hour: domain.UsageTotals{Requests: 2, Cost: 1, CacheReadTokens: 800, CacheInputTokens: 1000}},
			scheduling.Channel(2): {Hour: domain.UsageTotals{Requests: 3, Cost: 2, CacheReadTokens: 100, CacheInputTokens: 1000}},
			shared:                {Hour: domain.UsageTotals{Requests: 5, Cost: 3, CacheReadTokens: 900, CacheInputTokens: 2000}},
		}
		id, err := g.store.ClaimRefresh(ctx)
		require.NoError(t, err)
		require.NoError(t, g.store.Publish(ctx, id, domain.UsageSnapshot{AsOf: time.Now(), Usage: totals}))
		rows, err := g.ChannelLoads(ctx)
		require.NoError(t, err)
		for _, id := range []int64{1, 2} {
			require.Equal(t, totals[scheduling.Channel(id)], *rows[id].Recent)
			require.Equal(t, totals[shared], *rows[id].SharedRecent)
		}
	}
}

func TestFailoverUsesFinalChannelCostAndSubscription(t *testing.T) {
	ctx := t.Context()
	g, _, providers, _ := schedulerFixture(t, 2, "failover", "soft")
	failing := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer failing.Close()
	first, second := 0.9, 0.4
	providers.providers[0].BaseURL = failing.URL
	providers.providers[0].CostMultiplier = &first
	providers.providers[1].CostMultiplier = &second
	g.rates = &snapshotRates{price: 6}
	require.NoError(t, g.Reload(ctx))
	g.providers["p1"].quotaKey = "initial"
	g.providers["p2"].quotaKey = "final"
	req := schedulingRequest()
	_, err := g.Chat(ctx, req)
	require.NoError(t, err)
	require.EqualValues(t, 2, req.ChannelID)
	require.Equal(t, 1, req.Scheduling.Failovers)
	require.False(t, req.Scheduling.LocalReject)
	require.Equal(t, "final", req.Scheduling.SubscriptionKey)
	require.Equal(t, "final", req.Scheduling.Pricing.SubscriptionKey)
	require.Equal(t, second, *req.Scheduling.Pricing.CostMultiplier)
}

func TestFullChannelIsLocalReject(t *testing.T) {
	g, _, _, _ := schedulerFixture(t, 1, "round-robin", "soft")
	occupy(t, g, 1)
	req := schedulingRequest()
	_, err := g.Chat(t.Context(), req)
	require.Error(t, err)
	require.True(t, req.Scheduling.LocalReject)
}
