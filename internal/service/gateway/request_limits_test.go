package gateway

import (
	"testing"

	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"

	"ai-gateway/config"
	"ai-gateway/internal/domain"
	"ai-gateway/internal/errs"
	"ai-gateway/internal/pkg/logger"
	"ai-gateway/internal/pkg/redislease"
	"ai-gateway/internal/repository/cache/scheduling"
)

func TestTwoGatewaysShareUserAndKeyLimits(t *testing.T) {
	g, repo, providers, r := schedulerFixture(t, 5, "round-robin", "soft")
	client := redis.NewClient(&redis.Options{Addr: r.Addr(), MaxRetries: -1})
	defer client.Close()
	peer := NewScheduledGateway(providers, stubGWRuleRepo{}, repo, nil, nil, logger.NewNopLogger(), config.DefaultConfig(), client).(*gatewayService)
	ctx := t.Context()
	request := func(uid, kid, gid int64) *domain.ChatRequest {
		req := groupedRequest(&domain.ProviderGroup{ID: gid, Enabled: true, ProviderIDs: []int64{1, 2, 3, 4, 5}, MaxConcurrency: 4}, "gpt-demo")
		req.Scheduling.UserID, req.Scheduling.APIKeyID = uid, kid
		req.Scheduling.Limits = domain.ConcurrencyLimits{User: 2, APIKey: 1}
		return req
	}
	hold := func(gw *gatewayService, req *domain.ChatRequest) *redislease.Lease {
		t.Helper()
		p, err := gw.routePlan(req)
		require.NoError(t, err)
		slot, err := gw.admit(ctx, req, p, &dispatchState{tried: map[string]bool{}})
		require.NoError(t, err)
		t.Cleanup(func() { _ = slot.lease.Release() })
		return slot.lease
	}
	one := hold(g, request(10, 1, 1))
	defer one.Release()
	// 同一个 Key 即使换组、换模型和会话，也共用一个上限。
	moved := request(10, 1, 2)
	moved.Model = "gpt-new"
	moved.Scheduling.SessionID = "other"
	_, err := peer.Chat(ctx, moved)
	require.ErrorIs(t, err, errs.ErrKeyConcurrencyLimit)
	require.Zero(t, moved.Scheduling.CapacitySkips)
	require.Zero(t, moved.Scheduling.Failovers)
	require.Zero(t, moved.ChannelID)
	two := hold(peer, request(10, 2, 2))
	defer two.Release()
	third := request(10, 3, 3)
	_, err = g.Chat(ctx, third)
	require.ErrorIs(t, err, errs.ErrUserConcurrencyLimit)
	require.Zero(t, third.Scheduling.CapacitySkips)
	require.Empty(t, g.ChannelHealthMap())
	load, err := g.store.Counts(ctx, []string{scheduling.User(10), scheduling.APIKey(1), scheduling.APIKey(2), scheduling.APIKey(3), scheduling.ProviderGroup(3)})
	require.NoError(t, err)
	require.Equal(t, 2, load[scheduling.User(10)])
	require.Equal(t, 1, load[scheduling.APIKey(1)])
	require.Equal(t, 1, load[scheduling.APIKey(2)])
	require.Zero(t, load[scheduling.APIKey(3)])
	require.Zero(t, load[scheduling.ProviderGroup(3)])
	_, err = peer.Chat(ctx, request(11, 4, 3))
	require.NoError(t, err)
	require.NoError(t, one.Release())
	_, err = g.Chat(ctx, request(10, 3, 3))
	require.NoError(t, err)
	require.NoError(t, two.Release())
}

func TestRequestLimitsWhenRedisUnavailable(t *testing.T) {
	g, _, p, _ := schedulerFixture(t, 4, "failover", "soft")
	for i := range p.providers {
		p.providers[i].MaxConcurrency = 0
	}
	g.store = scheduling.New(nil, config.DefaultScheduler())
	require.NoError(t, g.Reload(t.Context()))
	for _, limit := range []domain.ConcurrencyLimits{{User: 1}, {APIKey: 2}} {
		req := schedulingRequest()
		req.Scheduling.Limits = limit
		_, err := g.Chat(t.Context(), req)
		require.ErrorIs(t, err, errs.ErrSchedulerUnavailable)
	}
	_, err := g.Chat(t.Context(), schedulingRequest())
	require.NoError(t, err)
	g.scheduler.Concurrency.Enabled = false
	req := schedulingRequest()
	req.Scheduling.Limits = domain.ConcurrencyLimits{User: 1, APIKey: 1}
	_, err = g.Chat(t.Context(), req)
	require.NoError(t, err)
}

func TestLowerUserLimitIncludesUnlimitedInflight(t *testing.T) {
	g, _, _, _ := schedulerFixture(t, 3, "round-robin", "soft")
	req := schedulingRequest()
	plan, err := g.routePlan(req)
	require.NoError(t, err)
	active, err := g.admit(t.Context(), req, plan, &dispatchState{tried: map[string]bool{}})
	require.NoError(t, err)
	defer active.lease.Release()
	next := schedulingRequest()
	next.Scheduling.Limits.User = 1
	_, err = g.Chat(t.Context(), next)
	require.ErrorIs(t, err, errs.ErrUserConcurrencyLimit)
	require.NoError(t, active.lease.Release())
	_, err = g.Chat(t.Context(), next)
	require.NoError(t, err)
}
