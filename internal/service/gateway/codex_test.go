package gateway

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"ai-gateway/config"
	"ai-gateway/internal/converter"
	"ai-gateway/internal/domain"
	"ai-gateway/internal/pkg/logger"
	"ai-gateway/internal/repository/cache/scheduling"
)

func nativeCodexRequest(t *testing.T, state string) *domain.ChatRequest {
	t.Helper()
	req, err := converter.DecodeResponsesRequest([]byte(`{"model":"gpt-demo","input":"hi","prompt_cache_key":"client-key","stream":true}`))
	require.NoError(t, err)
	req.Scheduling = domain.ScheduleMeta{UserID: 10, APIKeyID: 9, Protocol: domain.ProtocolResponses, SessionID: "client-session", ThreadID: "client-thread"}
	req.ChannelType = domain.ProtocolResponses
	req.Inbound.CodexTurnState = state
	return req
}

func TestCodexTurnIsolation(t *testing.T) {
	ctx := t.Context()
	r := miniredis.RunT(t)
	newGateway := func() *gatewayService {
		client := redis.NewClient(&redis.Options{Addr: r.Addr(), MaxRetries: -1})
		t.Cleanup(func() { _ = client.Close() })
		return &gatewayService{store: scheduling.New(client, config.DefaultScheduler())}
	}
	first, peer := newGateway(), newGateway()
	n := providerNode{providerType: "openai", quotaKey: "account", fingerprint: "account", bindingID: "binding"}
	req := nativeCodexRequest(t, "")
	first.prepareCodex(ctx, req, &n)
	raw := req.Codex
	require.NotEmpty(t, raw.CacheKey)
	require.NotEqual(t, raw.CacheKey, raw.SessionID)
	req.Codex.ResponseTurnState = "state-a"
	first.observeCodex(ctx, req)
	require.NotContains(t, r.Dump(), "client-")
	require.NotContains(t, r.Dump(), "state-a")
	check := func(g *gatewayService, node *providerNode, mutate func(*domain.ChatRequest), allowed bool) {
		t.Helper()
		next := nativeCodexRequest(t, "state-a")
		if mutate != nil {
			mutate(next)
		}
		g.prepareCodex(ctx, next, node)
		require.Equal(t, allowed, next.Codex.TurnState == "state-a")
		require.Empty(t, next.Codex.ResponseTurnState)
		if allowed {
			require.Equal(t, raw.CacheKey, next.Codex.CacheKey)
		}
	}
	check(peer, &n, nil, true)
	for _, mutate := range []func(*domain.ChatRequest){
		func(r *domain.ChatRequest) { r.Scheduling.UserID++ },
		func(r *domain.ChatRequest) { r.Scheduling.APIKeyID++ },
		func(r *domain.ChatRequest) { r.Scheduling.Group = &domain.ProviderGroup{ID: 2} },
		func(r *domain.ChatRequest) { r.Scheduling.ThreadID = "other" },
		func(r *domain.ChatRequest) { r.Scheduling.SessionID = "other" },
		func(r *domain.ChatRequest) { r.Model = "other" },
		func(r *domain.ChatRequest) { r.Responses["prompt_cache_key"] = json.RawMessage(`""`) },
		func(r *domain.ChatRequest) { r.Inbound.CodexTurnState = "state-b" },
	} {
		check(peer, &n, mutate, false)
	}
	changed := providerNode{providerType: n.providerType, quotaKey: n.quotaKey, fingerprint: n.fingerprint, bindingID: "rebound"}
	check(peer, &changed, nil, false)
	r.FastForward(31 * time.Minute)
	check(peer, &n, nil, false)
	r.Close()
	check(first, &n, nil, true)
	check(peer, &n, nil, false)
}

func TestCodexTurnFailover(t *testing.T) {
	var attempt atomic.Int32
	seen := make(chan string, 3)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen <- r.Header.Get("Session-Id")
		switch attempt.Add(1) {
		case 1:
			w.Header().Set("X-Codex-Turn-State", "state-a")
		case 2:
			assert.Equal(t, "state-a", r.Header.Get("X-Codex-Turn-State"))
			w.Header().Set("X-Codex-Turn-State", "rejected")
			w.WriteHeader(429)
			return
		case 3:
			assert.Empty(t, r.Header.Get("X-Codex-Turn-State"))
			w.Header().Set("X-Codex-Turn-State", "state-b")
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = fmt.Fprint(w, "data: {\"type\":\"response.completed\",\"response\":{\"id\":\"resp_test\",\"status\":\"completed\",\"output\":[]}}\n\n")
	}))
	defer server.Close()
	providers := &stubGWProviderRepo{}
	oauth := &stubGWOAuthSvc{statuses: map[int64]*domain.ProviderOAuthStatus{}, token: "fake"}
	lb := stubGWLBRepo{groups: []domain.LoadBalanceGroup{{ID: 1, Enabled: true, ModelPattern: "gpt-*", Strategy: "failover"}}, members: map[int64][]domain.LoadBalanceMember{}}
	for _, idx := range []int64{1, 2} {
		name := fmt.Sprint("channel", idx)
		providers.providers = append(providers.providers, domain.Provider{ID: idx, Name: name, Enabled: true, Models: []string{"gpt-demo"}, Type: "openai", AuthType: domain.AuthTypeOpenAIOAuth, BaseURL: server.URL})
		oauth.statuses[idx] = &domain.ProviderOAuthStatus{Connected: true, AccountID: name}
		lb.members[1] = append(lb.members[1], domain.LoadBalanceMember{ProviderName: name, Priority: int(idx), Weight: 1})
	}
	g := NewConfiguredGateway(providers, stubGWRuleRepo{}, lb, oauth, logger.NewNopLogger(), config.DefaultConfig())
	run := func(state string) *domain.ChatRequest {
		t.Helper()
		req := nativeCodexRequest(t, state)
		ch, _, err := g.ChatStream(t.Context(), req)
		require.NoError(t, err)
		for d := range ch {
			require.NotEqual(t, "error", d.Type)
		}
		return req
	}
	first := run("")
	require.Equal(t, "state-a", first.Codex.ResponseTurnState)
	next := run(first.Codex.ResponseTurnState)
	require.Equal(t, "state-b", next.Codex.ResponseTurnState)
	require.Equal(t, 1, next.Scheduling.Failovers)
	require.NotEqual(t, first.ChannelID, next.ChannelID)
	a, b, c := <-seen, <-seen, <-seen
	require.NotEmpty(t, a)
	require.NotContains(t, a, "client")
	require.Equal(t, a, b)
	require.NotEqual(t, a, c)
}

func TestCodexSessionSources(t *testing.T) {
	g := &gatewayService{}
	n := &providerNode{providerType: "openai", quotaKey: "account", fingerprint: "account"}
	for _, tc := range []struct {
		name, session, thread, body string
		wantSession, wantKey        bool
	}{
		{"missing", "", "", `{}`, false, false},
		{"thread only", "", "thread", `{}`, true, true},
		{"explicit key only", "", "", `{"prompt_cache_key":"private"}`, true, true},
		{"metadata", "", "", `{"client_metadata":{"session_id":"private"}}`, true, true},
		{"opt out", "session", "", `{"prompt_cache_key":""}`, true, false},
		{"not a session", "", "", `{"client_metadata":{"request_id":"private"}}`, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := nativeCodexRequest(t, "")
			r.Responses = nil
			require.NoError(t, json.Unmarshal([]byte(tc.body), &r.Responses))
			r.Scheduling.SessionID, r.Scheduling.ThreadID = tc.session, tc.thread
			g.prepareCodex(t.Context(), r, n)
			require.Equal(t, tc.wantSession, r.Codex.SessionID != "")
			require.Equal(t, tc.wantKey, r.Codex.CacheKey != "")
			if tc.wantKey {
				require.Equal(t, r.Codex.SessionID, r.Codex.CacheKey)
			}
			require.NotContains(t, r.Codex.SessionID, "private")
			g.prepareCodex(t.Context(), r, &providerNode{providerType: "openai"})
			require.Zero(t, r.Codex)
		})
	}
}
