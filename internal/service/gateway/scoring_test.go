package gateway

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"ai-gateway/internal/domain"
	"ai-gateway/internal/pkg/redislease"
	"ai-gateway/internal/repository/cache/scheduling"
)

func TestLeastUsageRedistributionAfterLifetime(t *testing.T) {
	g, _, _, r := schedulerFixture(t, 100, "least-usage", "soft")
	ctx := t.Context()
	now := time.Now().Truncate(time.Second)
	r.SetTime(now)
	g.scheduler.Sticky.TTL = 3 * time.Hour
	request := func(id int64) *domain.ChatRequest {
		req := schedulingRequest()
		req.Scheduling.UserID = id
		req.Scheduling.APIKeyID = id
		req.Scheduling.SessionID = fmt.Sprintf("session-%d", id)
		return req
	}
	first := map[int64]int64{}
	usage := map[string]domain.RecentUsage{}
	for i := int64(1); i <= 10; i++ {
		req := request(i)
		_, err := g.Chat(ctx, req)
		require.NoError(t, err)
		first[i] = req.ChannelID
		usage[scheduling.Channel(req.ChannelID)] = domain.RecentUsage{FiveHours: domain.UsageTotals{Output: 2000}}
	}
	require.Len(t, usage, 10)
	publish := func() {
		id, err := g.store.ClaimRefresh(ctx)
		require.NoError(t, err)
		require.NotEmpty(t, id)
		require.NoError(t, g.store.Publish(ctx, id, domain.UsageSnapshot{AsOf: time.Now(), Usage: usage}))
	}
	publish()
	for i := int64(1); i <= 10; i++ {
		req := request(i)
		_, err := g.Chat(ctx, req)
		require.NoError(t, err)
		require.True(t, req.Scheduling.StickyHit)
		require.Equal(t, first[i], req.ChannelID)
	}
	// 模拟另一实例从头开始轮询，前十个渠道已经有大量累计用量。
	require.NoError(t, g.Reload(ctx))
	r.SetTime(now.Add(2 * time.Hour))
	r.FastForward(2 * time.Hour)
	publish()
	second := map[int64]bool{}
	for i := int64(1); i <= 10; i++ {
		req := request(i)
		_, err := g.Chat(ctx, req)
		require.NoError(t, err)
		require.False(t, req.Scheduling.StickyHit)
		require.NotContains(t, usage, scheduling.Channel(req.ChannelID))
		second[req.ChannelID] = true
	}
	require.Len(t, second, 10)
}

func TestLeastUsageRespectsCapacityWeightAndSharedHistory(t *testing.T) {
	g, _, _, _ := schedulerFixture(t, 2, "least-usage", "soft")
	p := g.tables[0].pools["gpt-*"]
	p.weights["p2"] = 2
	nodes := p.balancer.Nodes()
	nodes[0].buckets = append(nodes[0].buckets, redislease.Bucket{Key: "group:1", Limit: 5})
	totals := domain.UsageTotals{Input: 100, Cached: 100, Output: 10}
	require.Equal(t, float64(150), totals.Weighted(g.settings()))
	snap := domain.UsageSnapshot{Usage: map[string]domain.RecentUsage{
		"group:1":   {Hour: totals, FiveHours: totals},
		"channel:2": {Hour: totals, FiveHours: totals},
	}}
	score := recentScores(p, nodes, map[string]int{}, &snap, g.settings())
	require.InDelta(t, 0.8, score["p1"], 0.0001)
	require.InDelta(t, 0.4, score["p2"], 0.0001)
	// 缺失快照时回退到实时并发使用率。
	occupy(t, g, 2)
	next := g.scores(t.Context(), p, nodes)
	require.Less(t, next["p1"], next["p2"])
}

func TestStickyScopeOverrides(t *testing.T) {
	g, _, _, _ := schedulerFixture(t, 2, "round-robin", "soft")
	req := schedulingRequest()
	plan, err := g.routePlan(req)
	require.NoError(t, err)
	req.Scheduling.ThreadID = "main"
	parent, _ := g.affinity(req, plan)
	req.Scheduling.ThreadID = "worker"
	child, _ := g.affinity(req, plan)
	require.Equal(t, parent.Key, child.Key)
	require.Equal(t, 2*time.Hour, child.MaxLifetime)
	plan.pool.group.StickyScope = "thread"
	zero := 0
	plan.pool.group.StickyMaxLifetime = &zero
	worker, _ := g.affinity(req, plan)
	require.Zero(t, worker.MaxLifetime)
	req.Scheduling.ThreadID = "main"
	main, _ := g.affinity(req, plan)
	require.NotEqual(t, main.Key, worker.Key)
	plan.pool.group.StickyScope = "api_key"
	key, _ := g.affinity(req, plan)
	req.Scheduling.SessionID = "new"
	other, _ := g.affinity(req, plan)
	require.Equal(t, key.Key, other.Key)
	g.scheduler.Sticky.Enabled = false
	disabled, _ := g.affinity(req, plan)
	require.Empty(t, disabled.Key)
}
