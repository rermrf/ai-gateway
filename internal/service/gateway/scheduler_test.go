package gateway

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"

	"ai-gateway/config"
	"ai-gateway/internal/domain"
	"ai-gateway/internal/errs"
	"ai-gateway/internal/pkg/logger"
	"ai-gateway/internal/pkg/redislease"
	"ai-gateway/internal/repository/cache/scheduling"
)

type scheduleRepo struct {
	stubDynamicLBRepo
	groups []domain.ConcurrencyGroup
}

func (r *scheduleRepo) ListConcurrencyGroups(context.Context) ([]domain.ConcurrencyGroup, error) {
	return r.groups, nil
}

func schedulerFixture(t *testing.T, count int, strategy, mode string) (*gatewayService, *scheduleRepo, *stubLookupProviderRepo, *miniredis.Miniredis) {
	t.Helper()
	r := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: r.Addr(), MaxRetries: -1})
	t.Cleanup(func() { _ = client.Close() })
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprint(w, `{"id":"chatcmpl-test","model":"gpt-demo","choices":[{"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}]}`)
	}))
	t.Cleanup(upstream.Close)
	providers := &stubLookupProviderRepo{}
	repo := &scheduleRepo{stubDynamicLBRepo: stubDynamicLBRepo{
		groups:  []domain.LoadBalanceGroup{{ID: 1, Enabled: true, ModelPattern: "gpt-*", Strategy: strategy, StickyEnabled: true, StickyMode: mode}},
		members: make(map[int64][]domain.LoadBalanceMember),
	}}
	for i := 1; i <= count; i++ {
		name := fmt.Sprintf("p%d", i)
		providers.providers = append(providers.providers, domain.Provider{ID: int64(i), Name: name, Enabled: true, Type: "openai", Models: []string{"gpt-demo", "gpt-new"}, APIKey: name, BaseURL: upstream.URL, MaxConcurrency: 1})
		repo.members[1] = append(repo.members[1], domain.LoadBalanceMember{ProviderName: name, Weight: 1})
	}
	g := NewScheduledGateway(providers, stubGWRuleRepo{}, repo, nil, nil, logger.NewNopLogger(), config.DefaultConfig(), client).(*gatewayService)
	return g, repo, providers, r
}

func schedulingRequest() *domain.ChatRequest {
	return &domain.ChatRequest{Model: "gpt-demo", Scheduling: domain.ScheduleMeta{UserID: 10, APIKeyID: 9, Protocol: "openai", SessionID: "private-conversation"},
		Messages: []domain.Message{{Role: domain.RoleUser, Content: []domain.ContentPart{{Type: domain.ContentTypeText, Text: "hi"}}}}}
}

func occupy(t *testing.T, g *gatewayService, id int64) *redislease.Lease {
	t.Helper()
	_, l, err := g.store.Acquire(t.Context(), []redislease.Bucket{{Key: scheduling.Channel(id), Limit: 0}}, redislease.Affinity{})
	require.NoError(t, err)
	t.Cleanup(func() { _ = l.Release() })
	return l
}

func TestStickySessionPolicies(t *testing.T) {
	for _, mode := range []string{"strict", "soft"} {
		t.Run(mode, func(t *testing.T) {
			g, _, providers, r := schedulerFixture(t, 2, "round-robin", mode)
			ctx := t.Context()
			send := func(req *domain.ChatRequest) error { _, err := g.Chat(ctx, req); return err }
			first := schedulingRequest()
			require.NoError(t, send(first))
			require.Equal(t, int64(1), first.ChannelID)
			require.False(t, first.Scheduling.StickyHit)
			next := schedulingRequest()
			require.NoError(t, send(next))
			require.Equal(t, first.ChannelID, next.ChannelID)
			require.True(t, next.Scheduling.StickyHit)
			for _, key := range r.Keys() {
				require.NotContains(t, key, "private-conversation")
			}
			other := schedulingRequest()
			other.Scheduling.APIKeyID++
			require.NoError(t, send(other))
			require.False(t, other.Scheduling.StickyHit)
			slot := occupy(t, g, 1)
			req := schedulingRequest()
			err := send(req)
			if mode == "strict" {
				require.ErrorIs(t, err, errs.ErrConcurrencyLimitExceeded)
			} else {
				require.NoError(t, err)
				require.Equal(t, int64(2), req.ChannelID)
			}
			require.Equal(t, 1, req.Scheduling.CapacitySkips)
			require.Empty(t, g.ChannelHealthMap())
			require.NoError(t, slot.Release())
			back := schedulingRequest()
			require.NoError(t, send(back))
			require.Equal(t, int64(1), back.ChannelID)
			require.True(t, back.Scheduling.StickyHit)
			providers.providers[0].APIKey = "rotated"
			require.NoError(t, g.Reload(ctx))
			changed := schedulingRequest()
			require.NoError(t, send(changed))
			require.False(t, changed.Scheduling.StickyHit)
		})
	}
}

func TestCapacitySkipsAreNotUpstreamAttempts(t *testing.T) {
	g, _, _, _ := schedulerFixture(t, 5, "failover", "soft")
	for i := int64(1); i <= 4; i++ {
		occupy(t, g, i)
	}
	req := schedulingRequest()
	_, err := g.Chat(t.Context(), req)
	require.NoError(t, err)
	require.Equal(t, int64(5), req.ChannelID)
	require.Equal(t, 4, req.Scheduling.CapacitySkips)
	require.Zero(t, req.Scheduling.Failovers)
	occupy(t, g, 5)
	_, err = g.Chat(t.Context(), schedulingRequest())
	require.ErrorIs(t, err, errs.ErrConcurrencyLimitExceeded)
	require.Empty(t, g.ChannelHealthMap())
}

func TestSharedLimitsAndLeastUtilization(t *testing.T) {
	g, repo, providers, _ := schedulerFixture(t, 2, "least-utilization", "soft")
	ctx := t.Context()
	providers.providers[0].MaxConcurrency = 2
	providers.providers[1].MaxConcurrency = 20
	require.NoError(t, g.Reload(ctx))
	occupy(t, g, 1)
	occupy(t, g, 2)
	occupy(t, g, 2)
	req := schedulingRequest()
	_, err := g.Chat(ctx, req)
	require.NoError(t, err)
	require.Equal(t, int64(2), req.ChannelID)
	repo.groups = []domain.ConcurrencyGroup{{ID: 10, MaxConcurrency: 1}}
	for i := range providers.providers {
		providers.providers[i].ConcurrencyGroupID = 10
	}
	require.NoError(t, g.Reload(ctx))
	_, slot, err := g.store.Acquire(ctx, []redislease.Bucket{{Key: "group:10", Limit: 1}}, redislease.Affinity{})
	require.NoError(t, err)
	defer func() { _ = slot.Release() }()
	_, err = g.Chat(ctx, schedulingRequest())
	require.ErrorIs(t, err, errs.ErrConcurrencyLimitExceeded)
	loads, err := g.ChannelLoads(ctx)
	require.NoError(t, err)
	require.Equal(t, 1, loads[1].SharedInFlight)
	require.Equal(t, 2, loads[2].InFlight)
}

func TestFixedRoutesNeverSpillAndRedisFailure(t *testing.T) {
	g, _, providers, _ := schedulerFixture(t, 2, "round-robin", "soft")
	providers.providers[0].Models = []string{"gpt-demo", "exact", "alias-model", "default"}
	g.routingRuleRepo = stubRoutingRuleRepo{rules: []domain.RoutingRule{{Enabled: true, RuleType: "exact", Pattern: "exact", ProviderName: "p1"}, {Enabled: true, RuleType: "prefix", Pattern: "alias", ProviderName: "p1"}}}
	require.NoError(t, g.Reload(t.Context()))
	slot := occupy(t, g, 1)
	for _, model := range []string{"exact", "alias-model", "default", "gpt-demo"} {
		req := schedulingRequest()
		req.Model = model
		if model == "gpt-demo" {
			req.Previous = &domain.ResponseRef{ChannelID: 1, ChannelFingerprint: g.providers["p1"].fingerprint, ActualModel: model}
		}
		_, err := g.Chat(t.Context(), req)
		require.ErrorIs(t, err, errs.ErrConcurrencyLimitExceeded)
	}
	require.NoError(t, slot.Release())
	g.store = scheduling.New(nil, config.DefaultScheduler())
	_, err := g.Chat(t.Context(), schedulingRequest())
	require.ErrorIs(t, err, errs.ErrSchedulerUnavailable)
	providers.providers[1].MaxConcurrency = 0
	require.NoError(t, g.Reload(t.Context()))
	req := schedulingRequest()
	_, err = g.Chat(t.Context(), req)
	require.NoError(t, err)
	require.Equal(t, int64(2), req.ChannelID)
}

func TestStreamOwnsSlotUntilCancelled(t *testing.T) {
	g, _, providers, _ := schedulerFixture(t, 1, "round-robin", "strict")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"test\"}}]}\n\n")
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer srv.Close()
	providers.providers[0].BaseURL = srv.URL
	require.NoError(t, g.Reload(t.Context()))
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	req := schedulingRequest()
	req.Stream = true
	req.Scheduling.Limits = domain.ConcurrencyLimits{User: 1, APIKey: 1}
	ch, _, err := g.ChatStream(ctx, req)
	require.NoError(t, err)
	select {
	case d := <-ch:
		require.NotEqual(t, "error", d.Type)
	case <-time.After(2 * time.Second):
		t.Fatal("stream stalled")
	}
	next := schedulingRequest()
	next.Scheduling.Limits.User = 1
	_, err = g.Chat(t.Context(), next)
	require.ErrorIs(t, err, errs.ErrUserConcurrencyLimit)
	next.Scheduling.Limits = domain.ConcurrencyLimits{APIKey: 1}
	_, err = g.Chat(t.Context(), next)
	require.ErrorIs(t, err, errs.ErrKeyConcurrencyLimit)
	_, err = g.Chat(t.Context(), schedulingRequest())
	require.ErrorIs(t, err, errs.ErrConcurrencyLimitExceeded)
	cancel()
	for range ch {
	}
	loads, err := g.ChannelLoads(t.Context())
	require.NoError(t, err)
	require.Zero(t, loads[1].InFlight)
	require.Equal(t, 1, loads[1].Sessions)
	counts, err := g.store.Counts(t.Context(), []string{scheduling.User(10), scheduling.APIKey(9)})
	require.NoError(t, err)
	require.Zero(t, counts[scheduling.User(10)])
	require.Zero(t, counts[scheduling.APIKey(9)])
}

func TestOAuthAccountScope(t *testing.T) {
	g, _, _, _ := schedulerFixture(t, 1, "round-robin", "soft")
	ps := []domain.Provider{
		{ID: 1, Enabled: true, Type: "openai", AuthType: domain.AuthTypeOpenAIOAuth, MaxConcurrency: 3},
		{ID: 2, Enabled: true, Type: "openai", AuthType: domain.AuthTypeOpenAIOAuth, MaxConcurrency: 1},
		{ID: 3, Enabled: true, Type: "anthropic", AuthType: domain.AuthTypeAnthropicOAuth, MaxConcurrency: 4},
	}
	status := map[int64]*domain.ProviderOAuthStatus{}
	for _, p := range ps {
		status[p.ID] = &domain.ProviderOAuthStatus{Connected: true, AccountID: "shared-account"}
	}
	b, err := g.capacities(t.Context(), ps, status)
	require.NoError(t, err)
	require.Equal(t, b[1][1], b[2][1])
	require.NotEqual(t, b[1][1].Key, b[3][1].Key)
	require.Equal(t, 1, b[1][1].Limit)
}

func TestCrossInstanceSchedulingAndHotReload(t *testing.T) {
	first, repo, providers, r := schedulerFixture(t, 2, "round-robin", "soft")
	client := redis.NewClient(&redis.Options{Addr: r.Addr(), MaxRetries: -1})
	defer func() { _ = client.Close() }()
	second := NewScheduledGateway(providers, stubGWRuleRepo{}, repo, nil, nil, logger.NewNopLogger(), config.DefaultConfig(), client).(*gatewayService)
	ctx := t.Context()
	req := schedulingRequest()
	_, err := first.Chat(ctx, req)
	require.NoError(t, err)
	next := schedulingRequest()
	_, err = second.Chat(ctx, next)
	require.NoError(t, err)
	require.True(t, next.Scheduling.StickyHit)
	require.Equal(t, req.ChannelID, next.ChannelID)
	repo.stubDynamicLBRepo.groups[0].StickyMode = "strict"
	require.NoError(t, first.Reload(ctx))
	occupy(t, first, req.ChannelID)
	_, err = second.Chat(ctx, schedulingRequest())
	require.ErrorIs(t, err, errs.ErrConcurrencyLimitExceeded)
}

func TestResponseOperationsRefreshDisabledChannel(t *testing.T) {
	for _, inputs := range []bool{false, true} {
		first, repo, providers, r := schedulerFixture(t, 1, "round-robin", "soft")
		client := redis.NewClient(&redis.Options{Addr: r.Addr(), MaxRetries: -1})
		t.Cleanup(func() { _ = client.Close() })
		second := NewScheduledGateway(providers, stubGWRuleRepo{}, repo, nil, nil, logger.NewNopLogger(), config.DefaultConfig(), client).(*gatewayService)
		ctx := t.Context()
		ref := domain.ResponseRef{ChannelID: 1, ChannelFingerprint: second.providers["p1"].fingerprint, ResponseID: "resp_test"}
		_, err := second.responseNode(ref)
		require.NoError(t, err)
		providers.providers[0].Enabled = false
		require.NoError(t, first.Reload(ctx))
		if inputs {
			_, err = second.ListResponseInputs(ctx, ref, domain.InputItemQuery{})
		} else {
			_, err = second.ResponseAction(ctx, ref, domain.RetrieveResponse)
		}
		require.ErrorIs(t, err, errs.ErrProviderUnavailable)
	}
}

func TestMissedPublicationRecoversWithoutLocalInference(t *testing.T) {
	g, _, providers, r := schedulerFixture(t, 1, "round-robin", "soft")
	ctx := t.Context()
	old, err := g.store.Version(ctx, false)
	require.NoError(t, err)
	r.SetError("ERR unavailable")
	providers.providers[0].Enabled = false
	require.NoError(t, g.Reload(ctx))
	r.SetError("")
	require.Eventually(t, func() bool {
		v, err := g.store.Version(ctx, false)
		return err == nil && v != old
	}, 3*time.Second, 25*time.Millisecond)
}

func TestStickyFailoverMovesBindingAfterRejection(t *testing.T) {
	g, _, providers, _ := schedulerFixture(t, 2, "round-robin", "soft")
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusTooManyRequests) }))
	defer bad.Close()
	providers.providers[0].BaseURL = bad.URL
	ctx := t.Context()
	require.NoError(t, g.Reload(ctx))
	req := schedulingRequest()
	_, err := g.Chat(ctx, req)
	require.NoError(t, err)
	require.Equal(t, 1, req.Scheduling.Failovers)
	require.Equal(t, int64(2), req.ChannelID)
	next := schedulingRequest()
	_, err = g.Chat(ctx, next)
	require.NoError(t, err)
	require.True(t, next.Scheduling.StickyHit)
	require.Equal(t, int64(2), next.ChannelID)
	loads, err := g.ChannelLoads(ctx)
	require.NoError(t, err)
	require.Zero(t, loads[1].InFlight)
	require.Zero(t, loads[1].Sessions)
	require.Equal(t, 1, loads[2].Sessions)
}

func TestDispatchRecordsOneRPMForEachInferenceRound(t *testing.T) {
	g, _, _, _ := schedulerFixture(t, 1, "round-robin", "soft")
	ctx := t.Context()
	req := schedulingRequest()
	_, err := g.Chat(ctx, req)
	require.NoError(t, err)
	report := g.UserRPM(ctx, req.Scheduling.UserID)
	require.True(t, report.Available)
	require.EqualValues(t, 1, *report.RPM)
	global := g.GlobalRPM(ctx)
	require.EqualValues(t, 1, *global.RPM)

	// 输入 Token 计数属于 Responses 管理操作，不消耗推理 RPM。
	req.ResponseOperation = domain.CountResponseTokens
	_, err = g.Chat(ctx, req)
	require.Error(t, err)
	report = g.UserRPM(ctx, req.Scheduling.UserID)
	require.EqualValues(t, 1, *report.RPM)
}

func TestSessionSourceAndIsolation(t *testing.T) {
	g, _, _, _ := schedulerFixture(t, 2, "round-robin", "soft")
	r := schedulingRequest()
	p, err := g.routePlan(r)
	require.NoError(t, err)
	session, _ := g.affinity(r, p)
	require.NotEmpty(t, session.Key)
	for _, change := range []func(*domain.ChatRequest){
		func(req *domain.ChatRequest) { req.Model = "gpt-other" },
		func(req *domain.ChatRequest) { req.Scheduling.UserID++ },
		func(req *domain.ChatRequest) { req.Scheduling.Protocol = "responses" },
		func(req *domain.ChatRequest) { req.Scheduling.SessionID = "different" },
	} {
		req := schedulingRequest()
		change(req)
		other, _ := g.affinity(req, p)
		require.NotEqual(t, session.Key, other.Key)
	}
	r.Scheduling.SessionID = ""
	a, _ := g.affinity(r, p)
	require.Empty(t, a.Key)
	g.scheduler.Sticky.APIKeyFallback = true
	a, _ = g.affinity(r, p)
	require.NotEmpty(t, a.Key)
	g.scheduler.Sticky.PromptCacheKey = true
	r.Responses = map[string]json.RawMessage{"prompt_cache_key": json.RawMessage(`"key"`)}
	cache, _ := g.affinity(r, p)
	require.NotEmpty(t, cache.Key)
	require.NotEqual(t, a.Key, cache.Key)
}

func TestStreamReleasesBeforeTerminalEvent(t *testing.T) {
	g, _, providers, _ := schedulerFixture(t, 1, "round-robin", "strict")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"ok\"}}]}\n\ndata: [DONE]\n\n")
	}))
	defer srv.Close()
	providers.providers[0].BaseURL = srv.URL
	require.NoError(t, g.Reload(t.Context()))
	for range 3 {
		req := schedulingRequest()
		req.Stream = true
		ch, _, err := g.ChatStream(t.Context(), req)
		require.NoError(t, err)
		completed := false
		for d := range ch {
			require.NotEqual(t, "error", d.Type)
			if d.Type == "done" {
				completed = true
				loads, err := g.ChannelLoads(t.Context())
				require.NoError(t, err)
				require.Zero(t, loads[1].InFlight)
				break
			}
		}
		require.True(t, completed)
	}
}

func TestCapacityRedisOutageAndRecovery(t *testing.T) {
	g, _, providers, r := schedulerFixture(t, 1, "round-robin", "soft")
	ctx := t.Context()
	r.SetError("ERR unavailable")
	_, err := g.Chat(ctx, schedulingRequest())
	require.ErrorIs(t, err, errs.ErrSchedulerUnavailable)
	require.Empty(t, g.ChannelHealthMap())
	providers.providers[0].MaxConcurrency = 0
	require.NoError(t, g.Reload(ctx))
	_, err = g.Chat(ctx, schedulingRequest())
	require.NoError(t, err)
	providers.providers[0].MaxConcurrency = 1
	r.SetError("")
	hold := occupy(t, g, 1)
	_, err = g.Chat(ctx, schedulingRequest())
	require.ErrorIs(t, err, errs.ErrConcurrencyLimitExceeded)
	require.NoError(t, hold.Release())
	_, err = g.Chat(ctx, schedulingRequest())
	require.NoError(t, err)
	require.False(t, g.resync.Load())
}

func TestLeaseLossTerminatesOpenStream(t *testing.T) {
	g, _, providers, r := schedulerFixture(t, 1, "round-robin", "soft")
	cfg := config.DefaultScheduler()
	cfg.Concurrency.RenewInterval = 50 * time.Millisecond
	client := redis.NewClient(&redis.Options{Addr: r.Addr(), MaxRetries: -1})
	defer func() { _ = client.Close() }()
	g.store = scheduling.New(client, cfg)
	closed := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.(http.Flusher).Flush()
		<-r.Context().Done()
		close(closed)
	}))
	defer srv.Close()
	providers.providers[0].BaseURL = srv.URL
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	require.NoError(t, g.Reload(ctx))
	req := schedulingRequest()
	req.Stream = true
	ch, _, err := g.ChatStream(ctx, req)
	require.NoError(t, err)
	r.FlushAll()
	d, ok := <-ch
	require.True(t, ok)
	require.Equal(t, "error", d.Type)
	require.True(t, d.LeaseLost)
	select {
	case <-closed:
	case <-ctx.Done():
		t.Fatal("upstream request was not cancelled")
	}
	require.Empty(t, g.ChannelHealthMap())
}
