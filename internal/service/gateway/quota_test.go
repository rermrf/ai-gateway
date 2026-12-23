package gateway

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"

	"ai-gateway/config"
	"ai-gateway/internal/domain"
	"ai-gateway/internal/errs"
	"ai-gateway/internal/pkg/logger"
	"ai-gateway/internal/providers"
)

func TestQuotaIdentity(t *testing.T) {
	p := domain.Provider{ID: 1, Type: "anthropic", AuthType: domain.AuthTypeAnthropicOAuth}
	st := &domain.ProviderOAuthStatus{Connected: true, AccountID: "a", OrganizationID: "org", BindingID: "first"}
	original := subscriptionKey(p, st)
	p.ID = 2
	p.ConcurrencyGroupID = 3
	st.BindingID = "second"
	require.Equal(t, original, subscriptionKey(p, st))
	st.OrganizationID = "changed"
	require.NotEqual(t, original, subscriptionKey(p, st))
	st.AccountID = ""
	fallback := subscriptionKey(p, st)
	st.BindingID = "third"
	require.NotEqual(t, fallback, subscriptionKey(p, st))
	p.AuthType = domain.AuthTypeAPIKey
	require.Empty(t, subscriptionKey(p, st))
}

func TestClaudeQuotaRejectsStaleOrganization(t *testing.T) {
	ctx := t.Context()
	st := &domain.ProviderOAuthStatus{Connected: true, AccountID: "test-account", BindingID: "original", OrganizationID: "old"}
	oauth := &stubGWOAuthSvc{statuses: map[int64]*domain.ProviderOAuthStatus{1: st}}
	source := anthropicTokenSource{providerID: 1, accountID: st.AccountID, bindingID: st.BindingID, organizationID: st.OrganizationID, svc: oauth}
	_, err := source.Token(ctx)
	require.NoError(t, err)
	st.OrganizationID = "new"
	_, err = source.Token(ctx)
	require.ErrorIs(t, err, errs.ErrProviderUnavailable)
	_, err = source.Refresh(ctx, "")
	require.ErrorIs(t, err, errs.ErrProviderUnavailable)
}

func TestQuotaCollectedFromUpstreamAcrossInstances(t *testing.T) {
	ctx := t.Context()
	r := miniredis.RunT(t)
	var calls atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("x-codex-primary-used-percent", "100")
		w.Header().Set("x-codex-primary-window-minutes", "300")
		w.Header().Set("x-codex-primary-reset-after-seconds", "3600")
		w.WriteHeader(429)
	}))
	defer srv.Close()
	repo := &stubGWProviderRepo{providers: []domain.Provider{
		{ID: 1, Type: "openai", AuthType: domain.AuthTypeOpenAIOAuth, Name: "primary", BaseURL: srv.URL, Enabled: true},
		{ID: 2, Type: "openai", AuthType: domain.AuthTypeOpenAIOAuth, Name: "alias", BaseURL: srv.URL, Enabled: true},
	}}
	st := &domain.ProviderOAuthStatus{Connected: true, AccountID: "example-account"}
	oauth := &stubGWOAuthSvc{statuses: map[int64]*domain.ProviderOAuthStatus{1: st, 2: st}, token: "example-token"}
	newGateway := func() *gatewayService {
		client := redis.NewClient(&redis.Options{Addr: r.Addr(), MaxRetries: -1})
		t.Cleanup(func() { _ = client.Close() })
		return NewScheduledGateway(repo, stubGWRuleRepo{}, stubGWLBRepo{}, oauth, nil, logger.NewNopLogger(), config.DefaultConfig(), client).(*gatewayService)
	}
	first, peer := newGateway(), newGateway()
	_, err := first.Chat(ctx, schedulingRequest())
	require.Error(t, err)
	require.EqualValues(t, 1, calls.Load())
	report, err := peer.SubscriptionQuotas(ctx)
	require.NoError(t, err)
	require.Len(t, report.Accounts, 1)
	account := report.Accounts[0]
	require.Equal(t, []int64{1, 2}, account.Channels)
	require.Equal(t, "exhausted", account.State)
	require.NotNil(t, account.ResumeAt)
	require.Zero(t, account.QueryChannel)
	raw, err := json.Marshal(report)
	require.NoError(t, err)
	require.NotContains(t, string(raw), "example-")
	require.ErrorIs(t, peer.RefreshQuota(ctx, 2), errs.ErrInvalidParameter)
	_, err = peer.Chat(ctx, schedulingRequest())
	require.ErrorIs(t, err, errs.ErrRateLimited)
	require.EqualValues(t, 1, calls.Load())
	require.Empty(t, peer.ChannelHealthMap())
	// 新账号不能沿用旧账号的额度。
	oauth.statuses[2] = &domain.ProviderOAuthStatus{Connected: true, AccountID: "new"}
	require.NoError(t, peer.Reload(ctx))
	report, err = peer.SubscriptionQuotas(ctx)
	require.NoError(t, err)
	require.Len(t, report.Accounts, 2)
	require.Equal(t, "unknown", report.Accounts[1].State)
}

func TestQuotaAdmissionAndSticky(t *testing.T) {
	ctx := t.Context()
	g, _, _, _ := schedulerFixture(t, 2, "failover", "strict")
	g.providers["p1"].quotaKey = "first"
	g.providers["p2"].quotaKey = "second"
	save := func(account string, percent float64) {
		w := domain.NewQuotaWindow(percent, time.Time{}, time.Now(), 5*time.Hour, domain.QuotaHeaders)
		require.NoError(t, g.store.SaveQuota(ctx, account, domain.SubscriptionQuota{FiveHour: w}))
	}
	send := func(session string, channel int64, hit bool) {
		t.Helper()
		request := schedulingRequest()
		request.Scheduling.SessionID = session
		_, err := g.Chat(ctx, request)
		require.NoError(t, err)
		require.Equal(t, channel, request.ChannelID)
		require.Equal(t, hit, request.Scheduling.StickyHit)
	}
	send("old", 1, false)
	save("first", 92)
	send("old", 1, true)
	send("new", 2, false)
	lease := occupy(t, g, 2)
	send("fallback", 1, false)
	require.NoError(t, lease.Release())
	save("first", 100)
	send("old", 2, false)
	send("old", 2, true)
	save("second", 100)
	_, err := g.Chat(ctx, schedulingRequest())
	require.ErrorIs(t, err, errs.ErrSubscriptionQuotaExhausted)
	require.Equal(t, 429, errs.ErrSubscriptionQuotaExhausted.HTTPStatus())
	require.Equal(t, "rate_limit_error", errs.ErrSubscriptionQuotaExhausted.APIErrorType())
	loads, err := g.ChannelLoads(ctx)
	require.NoError(t, err)
	require.Zero(t, loads[1].InFlight+loads[2].InFlight)
	require.Equal(t, domain.QuotaExhausted, loads[1].QuotaState)
	groups, err := g.GroupLoads(ctx, []domain.ProviderGroup{{ID: 1, Enabled: true, ProviderIDs: []int64{1, 2}}})
	require.NoError(t, err)
	require.Zero(t, groups[1].Available)
	cfg := g.settings()
	cfg.QuotaMonitorOnly = true
	g.preferences = &cfg
	send("old", 2, true)
	cfg.QuotaMonitorOnly = false
	for _, id := range []int64{1, 2} {
		g.health.markRateLimitCooldown(id, time.Minute, "limit")
	}
	req := schedulingRequest()
	req.Scheduling.SessionID = "old"
	_, err = g.Chat(ctx, req)
	require.ErrorIs(t, err, errs.ErrSubscriptionQuotaExhausted)
}

type testQuotaSource struct {
	providers.Provider
	calls atomic.Int64
}

func (*testQuotaSource) SupportsQuotaQuery() bool { return true }
func (s *testQuotaSource) FetchQuota(context.Context) (domain.SubscriptionQuota, error) {
	s.calls.Add(1)
	return domain.SubscriptionQuota{SevenDay: domain.NewQuotaWindow(50, time.Time{}, time.Now(), 7*24*time.Hour, domain.QuotaUsage)}, nil
}

func TestAutomaticQuotaRefresh(t *testing.T) {
	g, _, _, r := schedulerFixture(t, 2, "failover", "soft")
	ctx := t.Context()
	source := &testQuotaSource{}
	for i := 1; i <= 2; i++ {
		n := g.providers[fmt.Sprint("p", i)]
		n.Provider = source
		n.quotaKey = "same-account"
	}
	require.NoError(t, g.RefreshQuotas(ctx))
	require.Zero(t, source.calls.Load())
	cfg := g.settings()
	cfg.QuotaAutoRefresh = true
	g.preferences = &cfg
	require.NoError(t, g.RefreshQuotas(ctx))
	require.EqualValues(t, 1, source.calls.Load())
	require.ErrorIs(t, g.RefreshQuota(ctx, 2), errs.ErrRateLimited)
	r.FastForward(61 * time.Second)
	require.NoError(t, g.RefreshQuota(ctx, 2))
	require.EqualValues(t, 2, source.calls.Load())
	report, err := g.SubscriptionQuotas(ctx)
	require.NoError(t, err)
	require.Equal(t, 50.0, report.Accounts[0].SevenDay.UsedPercent)
	require.EqualValues(t, 1, report.Accounts[0].QueryChannel)
}

func TestQuotaRecoversAfterReset(t *testing.T) {
	ctx := t.Context()
	g, _, _, _ := schedulerFixture(t, 1, "failover", "strict")
	g.providers["p1"].quotaKey = "one"
	now := time.Now()
	end := now.Add(250 * time.Millisecond)
	quota := domain.SubscriptionQuota{
		FiveHour: domain.NewQuotaWindow(100, end, now, 5*time.Hour, domain.QuotaHeaders),
		SevenDay: domain.NewQuotaWindow(30, time.Time{}, now, 7*24*time.Hour, domain.QuotaHeaders),
	}
	require.NoError(t, g.store.SaveQuota(ctx, "one", quota))
	_, err := g.Chat(ctx, schedulingRequest())
	require.ErrorIs(t, err, errs.ErrSubscriptionQuotaExhausted)
	require.Eventually(t, func() bool {
		report, err := g.SubscriptionQuotas(ctx)
		return err == nil && len(report.Accounts) == 1 && report.Accounts[0].State == domain.QuotaNormal && report.Accounts[0].FiveHour == nil
	}, 2*time.Second, 20*time.Millisecond)
	_, err = g.Chat(ctx, schedulingRequest())
	require.NoError(t, err)
}

func TestDelayedQuotaResponseCannotUndoExhaustion(t *testing.T) {
	ctx := t.Context()
	sent := make(chan struct{})
	resume := make(chan struct{})
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(sent)
		select {
		case <-r.Context().Done():
			return
		case <-resume:
		}
		w.Header().Set("x-codex-primary-window-minutes", "300")
		w.Header().Set("x-codex-primary-used-percent", "5")
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer upstream.Close()
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	repo := &stubGWProviderRepo{providers: []domain.Provider{
		{ID: 1, Type: "openai", AuthType: domain.AuthTypeOpenAIOAuth, Name: "one", BaseURL: upstream.URL, Enabled: true},
	}}
	oauth := &stubGWOAuthSvc{statuses: map[int64]*domain.ProviderOAuthStatus{1: {Connected: true, AccountID: "a"}}}
	g := NewConfiguredGateway(repo, stubGWRuleRepo{}, stubGWLBRepo{}, oauth, logger.NewNopLogger(), config.DefaultConfig()).(*gatewayService)
	done := make(chan error, 1)
	go func() { _, err := g.Chat(ctx, schedulingRequest()); done <- err }()
	select {
	case <-sent:
	case <-ctx.Done():
		t.Fatal("request did not start")
	}
	w := domain.NewQuotaWindow(100, time.Time{}, time.Now(), 5*time.Hour, domain.QuotaHeaders)
	require.NoError(t, g.store.SaveQuota(ctx, g.providers["one"].quotaKey, domain.SubscriptionQuota{FiveHour: w}))
	close(resume)
	require.Error(t, <-done)
	report, err := g.SubscriptionQuotas(ctx)
	require.NoError(t, err)
	require.Equal(t, domain.QuotaExhausted, report.Accounts[0].State)
}
