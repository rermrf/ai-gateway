package gateway

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"

	"ai-gateway/internal/domain"
	"ai-gateway/internal/errs"
	"ai-gateway/internal/repository/cache/scheduling"
	"ai-gateway/internal/service/modelrate"
)

func groupedRequest(group *domain.ProviderGroup, model string) *domain.ChatRequest {
	req := schedulingRequest()
	req.Scheduling.Group = group
	req.Model = model
	return req
}

func TestEmptyScopedPoolDoesNotFallBackToGlobal(t *testing.T) {
	g, repo, _, _ := schedulerFixture(t, 2, "round-robin", "soft")
	repo.stubDynamicLBRepo.groups = append(repo.stubDynamicLBRepo.groups, domain.LoadBalanceGroup{
		ID: 2, Enabled: true, ProviderGroupID: 9, ModelPattern: "gpt-demo", Strategy: "weighted",
	})
	require.NoError(t, g.Reload(t.Context()))
	group := &domain.ProviderGroup{ID: 9, Enabled: true, ProviderIDs: []int64{1, 2}}
	_, err := g.routePlan(groupedRequest(group, "gpt-demo"))
	require.ErrorIs(t, err, errs.ErrProviderUnavailable)
	group.ID = 10
	plan, err := g.routePlan(groupedRequest(group, "gpt-demo"))
	require.NoError(t, err)
	require.Len(t, plan.nodes, 2)
}

func TestProviderGroupRoutes(t *testing.T) {
	g, repo, providers, _ := schedulerFixture(t, 3, "failover", "soft")
	ctx := t.Context()
	group := &domain.ProviderGroup{ID: 8, Enabled: true, ProviderIDs: []int64{2, 3}}
	providers.providers[1].Models = []string{"model-two"}
	providers.providers[2].Models = []string{"model-three"}
	g.routingRuleRepo = stubRoutingRuleRepo{rules: []domain.RoutingRule{
		{Enabled: true, RuleType: "exact", Pattern: "alias", ProviderName: "p1"},
		{Enabled: true, RuleType: "exact", Pattern: "alias", ProviderName: "p2", ProviderGroupID: 8, ActualModel: "model-two"},
		{Enabled: true, RuleType: "exact", Pattern: "outside", ProviderName: "p1"},
		{Enabled: true, RuleType: "prefix", Pattern: "pre-", ProviderName: "p1"},
		{Enabled: true, RuleType: "prefix", Pattern: "pre-", ProviderName: "p3"},
		{Enabled: true, RuleType: "prefix", Pattern: "gpt-pre-", ProviderName: "p2", ProviderGroupID: 8},
		{Enabled: false, RuleType: "exact", Pattern: "model-three", ProviderName: "p2", ProviderGroupID: 8},
	}}
	repo.stubDynamicLBRepo.groups = append(repo.stubDynamicLBRepo.groups, domain.LoadBalanceGroup{
		ID: 2, Enabled: true, ProviderGroupID: 8, ModelPattern: "gpt-special*", Strategy: "failover",
	})
	repo.members[2] = []domain.LoadBalanceMember{{ProviderName: "p3", Weight: 1}}
	require.NoError(t, g.Reload(ctx))
	for _, tc := range []struct {
		model string
		ids   []int64
	}{
		{"alias", []int64{2}}, {"gpt-special", []int64{3}}, {"gpt-pre-a", []int64{2}},
		{"gpt-demo", []int64{2, 3}}, {"pre-test", []int64{3}}, {"model-three", []int64{3}},
	} {
		p, err := g.routePlan(groupedRequest(group, tc.model))
		require.NoError(t, err)
		var got []int64
		for _, n := range p.nodes {
			got = append(got, n.channelID)
		}
		require.Equal(t, tc.ids, got, tc.model)
	}
	_, err := g.routePlan(groupedRequest(group, "outside"))
	require.ErrorIs(t, err, errs.ErrProviderNotFound)
	models, err := g.GroupModels(ctx, group)
	require.NoError(t, err)
	require.Equal(t, []string{"alias", "model-three", "model-two"}, models)
	// 组内前缀路由失去最后一个合法目标后，不得改走全局策略。
	group.ProviderIDs = []int64{3}
	_, err = g.routePlan(groupedRequest(group, "gpt-pre-a"))
	require.ErrorIs(t, err, errs.ErrProviderUnavailable)
	group.ProviderIDs = []int64{2, 3}
	group.AllowedModels = []string{"alias"}
	models, err = g.GroupModels(ctx, group)
	require.NoError(t, err)
	require.Equal(t, []string{"alias"}, models)
	_, err = g.Chat(ctx, groupedRequest(group, "gpt-demo"))
	require.ErrorIs(t, err, errs.ErrForbidden)
	previous := groupedRequest(group, "alias")
	previous.Previous = &domain.ResponseRef{ProviderGroupID: 7, ChannelID: 2}
	_, err = g.routePlan(previous)
	require.ErrorIs(t, err, errs.ErrForbidden)
	previous.Previous.ProviderGroupID = 8
	previous.Previous.ChannelID = 1
	_, err = g.routePlan(previous)
	require.ErrorIs(t, err, errs.ErrForbidden)
	group.Enabled = false
	_, err = g.routePlan(groupedRequest(group, "alias"))
	require.ErrorIs(t, err, errs.ErrForbidden)
}

func TestProviderGroupIsolationAndCapacity(t *testing.T) {
	g, _, _, _ := schedulerFixture(t, 3, "failover", "soft")
	ctx := t.Context()
	a := &domain.ProviderGroup{ID: 1, Enabled: true, MaxConcurrency: 1, ProviderIDs: []int64{2, 3}}
	b := &domain.ProviderGroup{ID: 2, Enabled: true, ProviderIDs: []int64{2}}
	send := func(group *domain.ProviderGroup, expected error) *domain.ChatRequest {
		t.Helper()
		req := groupedRequest(group, "gpt-demo")
		_, err := g.Chat(ctx, req)
		require.ErrorIs(t, err, expected)
		return req
	}
	require.EqualValues(t, 2, send(a, nil).ChannelID)
	require.True(t, send(a, nil).Scheduling.StickyHit)
	require.False(t, send(b, nil).Scheduling.StickyHit)
	req := groupedRequest(a, "gpt-demo")
	plan, err := g.routePlan(req)
	require.NoError(t, err)
	slot, err := g.admit(ctx, req, plan, &dispatchState{tried: map[string]bool{}})
	require.NoError(t, err)
	defer slot.lease.Release()
	loads, err := g.GroupLoads(ctx, []domain.ProviderGroup{*a, *b})
	require.NoError(t, err)
	require.Equal(t, 1, loads[1].InFlight)
	require.Equal(t, 0, loads[2].InFlight)
	require.Equal(t, 1, send(a, errs.ErrConcurrencyLimitExceeded).Scheduling.CapacitySkips)
	// 分组 B 没有占用自身名额，仍受跨组共享的渠道上限约束。
	send(b, errs.ErrConcurrencyLimitExceeded)
	require.NoError(t, slot.lease.Release())
	a.ProviderIDs = []int64{3}
	moved := send(a, nil)
	require.EqualValues(t, 3, moved.ChannelID)
	require.False(t, moved.Scheduling.StickyHit)
	occupy(t, g, 3)
	send(a, errs.ErrConcurrencyLimitExceeded)
	require.EqualValues(t, 2, send(b, nil).ChannelID)
	a.ProviderIDs = nil
	send(a, errs.ErrProviderUnavailable)
	counts, err := g.store.Counts(ctx, []string{scheduling.ProviderGroup(1), scheduling.ProviderGroup(2)})
	require.NoError(t, err)
	require.Zero(t, counts[scheduling.ProviderGroup(1)])
	require.Zero(t, counts[scheduling.ProviderGroup(2)])
}

func TestProviderGroupFailoverAndRoundRobin(t *testing.T) {
	g, repo, providers, _ := schedulerFixture(t, 5, "round-robin", "soft")
	group := &domain.ProviderGroup{ID: 5, Enabled: true, ProviderIDs: []int64{1, 4}}
	plan, err := g.routePlan(groupedRequest(group, "gpt-demo"))
	require.NoError(t, err)
	for i := range 10 {
		node, err := selectNode(plan, plan.nodes, nil, "")
		require.NoError(t, err)
		require.Equal(t, group.ProviderIDs[i%2], node.channelID)
	}
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer bad.Close()
	providers.providers[0].BaseURL = bad.URL
	repo.stubDynamicLBRepo.groups[0].Strategy = "failover"
	require.NoError(t, g.Reload(t.Context()))
	req := groupedRequest(group, "gpt-demo")
	_, err = g.Chat(t.Context(), req)
	require.NoError(t, err)
	require.EqualValues(t, 4, req.ChannelID)
	require.Equal(t, 1, req.Scheduling.Failovers)
}

func TestGroupInheritModels(t *testing.T) {
	g, repo, providers, _ := schedulerFixture(t, 4, "failover", "soft")
	ctx := t.Context()
	var probes, failed, outside atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/dynamic/models":
			probes.Add(1)
			_, _ = fmt.Fprint(w, `{"data":[{"id":"gpt-demo"}]}`)
		case "/failed/models":
			failed.Add(1)
			w.WriteHeader(http.StatusServiceUnavailable)
		default:
			outside.Add(1)
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	defer upstream.Close()
	for i := range 3 {
		providers.providers[i].Models = nil
	}
	providers.providers[0].BaseURL = upstream.URL + "/outside"
	providers.providers[1].BaseURL = upstream.URL + "/failed"
	providers.providers[2].BaseURL = upstream.URL + "/dynamic"
	providers.providers[3].Models = []string{"gpt-other"}
	repo.stubDynamicLBRepo.groups[0].ProviderGroupID = 6
	repo.stubDynamicLBRepo.groups[0].InheritProviders = true
	repo.members[1] = nil
	require.NoError(t, g.Reload(ctx))
	group := &domain.ProviderGroup{ID: 6, Enabled: true, ProviderIDs: []int64{2, 3, 4}}
	for _, tc := range []struct {
		model   string
		channel int64
	}{
		{"gpt-demo", 3}, {"gpt-other", 4}, {"gpt-demo", 3}, {"gpt-unknown", 0},
	} {
		req := groupedRequest(group, tc.model)
		plan, err := g.resolveRoute(ctx, req)
		if tc.channel == 0 {
			require.ErrorIs(t, err, errs.ErrModelNotFound)
		} else {
			require.NoError(t, err)
			require.Len(t, plan.nodes, 1)
			require.Equal(t, tc.channel, plan.nodes[0].channelID)
		}
	}
	require.EqualValues(t, 1, probes.Load())
	require.EqualValues(t, 1, failed.Load())
	require.Zero(t, outside.Load())
}

func TestChannelModelCheckBeforePricingAndAdmission(t *testing.T) {
	ctx := t.Context()
	g, _, providers, _ := schedulerFixture(t, 1, "failover", "soft")
	group := &domain.ProviderGroup{ID: 8, Enabled: true, ProviderIDs: []int64{1}, PriceMultiplier: 1}
	g.routingRuleRepo = stubRoutingRuleRepo{rules: []domain.RoutingRule{
		{Enabled: true, RuleType: "exact", Pattern: "alias", ActualModel: "gpt-demo", ProviderName: "p1"},
		{Enabled: true, RuleType: "prefix", Pattern: "prefix-", ProviderName: "p1"},
		{Enabled: true, RuleType: "wildcard", Pattern: "wild-*", ProviderName: "p1"},
	}}
	require.NoError(t, g.Reload(ctx))
	first := groupedRequest(group, "alias")
	_, err := g.Chat(ctx, first)
	require.NoError(t, err)
	require.Equal(t, "gpt-demo", first.Model)
	ref := &domain.ResponseRef{
		ChannelID: first.ChannelID, ChannelFingerprint: first.ChannelFingerprint,
		ProviderGroupID: group.ID, ActualModel: first.Model,
	}

	// 即使渠道仍列出别名，也必须校验重载后的实际模型。满载不能掩盖模型错误。
	providers.providers[0].Models = []string{"alias", "gpt-other"}
	require.NoError(t, g.Reload(ctx))
	occupy(t, g, 1)
	rates := &snapshotRates{err: errors.New("unexpected price lookup")}
	g.rates = rates
	for _, model := range []string{"alias", "prefix-demo", "wild-demo", "gpt-demo", "gpt-OTHER", "unknown"} {
		req := groupedRequest(group, model)
		_, err := g.Chat(ctx, req)
		require.ErrorIs(t, err, errs.ErrModelNotFound, model)
		require.Zero(t, req.Scheduling.CapacitySkips)
		require.Nil(t, req.Scheduling.Pricing)
	}
	next := groupedRequest(group, "alias")
	next.Previous = ref
	_, _, err = g.ChatStream(ctx, next)
	require.ErrorIs(t, err, errs.ErrModelNotFound)
	require.Empty(t, rates.model)
	_, _, err = g.GetProvider("alias")
	require.ErrorIs(t, err, errs.ErrModelNotFound)
}

func TestChannelModelCheckFiltersFailover(t *testing.T) {
	g, _, providers, _ := schedulerFixture(t, 3, "failover", "soft")
	var first, unsupported atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/primary/chat/completions" {
			first.Add(1)
		} else {
			unsupported.Add(1)
		}
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer upstream.Close()
	providers.providers[0].BaseURL = upstream.URL + "/primary"
	providers.providers[1].BaseURL = upstream.URL + "/unsupported"
	providers.providers[1].Models = []string{"gpt-other"}
	require.NoError(t, g.Reload(t.Context()))
	req := groupedRequest(&domain.ProviderGroup{ID: 8, Enabled: true, ProviderIDs: []int64{1, 2, 3}}, "gpt-demo")
	_, err := g.Chat(t.Context(), req)
	require.NoError(t, err)
	require.EqualValues(t, 3, req.ChannelID)
	require.Equal(t, 1, req.Scheduling.Failovers)
	require.EqualValues(t, 1, first.Load())
	require.Zero(t, unsupported.Load())
}

func TestDefaultRouteDiscoversOnlyGroupModels(t *testing.T) {
	g, repo, providers, _ := schedulerFixture(t, 4, "round-robin", "soft")
	repo.stubDynamicLBRepo.groups = nil
	var probes, failed, calls, other atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "GET /dynamic/models":
			probes.Add(1)
			_, _ = fmt.Fprint(w, `{"data":[{"id":"gpt-dynamic"}]}`)
		case "GET /failed/models":
			failed.Add(1)
			w.WriteHeader(http.StatusServiceUnavailable)
		case "POST /dynamic/chat/completions":
			calls.Add(1)
			_, _ = fmt.Fprint(w, `{"model":"gpt-dynamic","choices":[{"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}]}`)
		default:
			other.Add(1)
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	defer upstream.Close()
	for i, path := range []string{"/fixed", "/failed", "/dynamic", "/outside"} {
		providers.providers[i].BaseURL = upstream.URL + path
		if i > 0 {
			providers.providers[i].Models = nil
		}
	}
	ctx := t.Context()
	require.NoError(t, g.Reload(ctx))
	group := &domain.ProviderGroup{ID: 8, Enabled: true, ProviderIDs: []int64{1, 2, 3}}
	for range 2 {
		req := groupedRequest(group, "gpt-dynamic")
		_, err := g.Chat(ctx, req)
		require.NoError(t, err)
		require.EqualValues(t, 3, req.ChannelID)
		_, err = g.Chat(ctx, groupedRequest(group, "gpt-not-listed"))
		require.ErrorIs(t, err, errs.ErrModelNotFound)
	}
	require.EqualValues(t, 1, probes.Load())
	require.EqualValues(t, 1, failed.Load())
	require.EqualValues(t, 2, calls.Load())
	require.Zero(t, other.Load())
}

type snapshotRates struct {
	modelrate.Service
	model string
	price float64
	err   error
}

func (s *snapshotRates) Resolve(_ context.Context, model string) (domain.ModelRate, error) {
	s.model = model
	return domain.ModelRate{PromptPrice: s.price}, s.err
}

func TestRequestPriceUsesRoutedModel(t *testing.T) {
	g, _, providers, _ := schedulerFixture(t, 1, "failover", "soft")
	providers.providers[0].Models = []string{"actual"}
	g.routingRuleRepo = stubRoutingRuleRepo{rules: []domain.RoutingRule{
		{Enabled: true, RuleType: "exact", Pattern: "public", ActualModel: "actual", ProviderName: "p1"},
	}}
	require.NoError(t, g.Reload(t.Context()))
	rates := &snapshotRates{price: 3}
	g.rates = rates
	group := &domain.ProviderGroup{ID: 1, Enabled: true, ProviderIDs: []int64{1}, PriceMultiplier: 0.5}
	req := groupedRequest(group, "public")
	_, err := g.Chat(t.Context(), req)
	require.NoError(t, err)
	require.Equal(t, "actual", rates.model)
	rates.price, group.PriceMultiplier = 12, 1.5
	require.Equal(t, 0.5, req.Scheduling.Pricing.Multiplier)
	require.Equal(t, 3.0, req.Scheduling.Pricing.PromptPrice)
	rates.err = errors.New("price lookup failed")
	_, err = g.Chat(t.Context(), groupedRequest(group, "public"))
	require.Error(t, err)
	require.Equal(t, errs.CodeInternalError, errs.GetCode(err))
}
