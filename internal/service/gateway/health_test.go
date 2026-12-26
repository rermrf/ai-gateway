package gateway

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"ai-gateway/config"
	"ai-gateway/internal/converter"
	"ai-gateway/internal/domain"
	"ai-gateway/internal/errs"
	"ai-gateway/internal/pkg/logger"
	"ai-gateway/internal/pkg/metrics"
	"ai-gateway/internal/repository"
	"ai-gateway/internal/repository/repositorytest"
	"ai-gateway/internal/service/provideroauth"
)

type stubDynamicLBRepo struct {
	repository.LoadBalanceRepository
	groups  []domain.LoadBalanceGroup
	members map[int64][]domain.LoadBalanceMember
}

func (r stubDynamicLBRepo) ListGroups(context.Context) ([]domain.LoadBalanceGroup, error) {
	return r.groups, nil
}

func (r stubDynamicLBRepo) GetMembers(_ context.Context, groupID int64) ([]domain.LoadBalanceMember, error) {
	return r.members[groupID], nil
}

func newStubMemOAuthRepo() *repositorytest.OAuthRepository {
	return repositorytest.NewOAuthRepository()
}

type stubLookupProviderRepo struct {
	repository.ProviderRepository
	providers []domain.Provider
}

func (r *stubLookupProviderRepo) Create(context.Context, *domain.Provider) error { return nil }
func (r *stubLookupProviderRepo) Update(context.Context, *domain.Provider) error { return nil }
func (r *stubLookupProviderRepo) Delete(context.Context, int64) error            { return nil }
func (r *stubLookupProviderRepo) List(context.Context) ([]domain.Provider, error) {
	return r.providers, nil
}
func (r *stubLookupProviderRepo) GetByID(_ context.Context, id int64) (*domain.Provider, error) {
	for i := range r.providers {
		if r.providers[i].ID == id {
			cp := r.providers[i]
			return &cp, nil
		}
	}
	return nil, nil
}
func (r *stubLookupProviderRepo) GetByName(_ context.Context, name string) (*domain.Provider, error) {
	for i := range r.providers {
		if r.providers[i].Name == name {
			cp := r.providers[i]
			return &cp, nil
		}
	}
	return nil, nil
}
func (r *stubLookupProviderRepo) GetDefaultByType(context.Context, string) (*domain.Provider, error) {
	return nil, nil
}

func makeGWTestJWT(t *testing.T, exp time.Time, acct string) string {
	t.Helper()
	h := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"RS256","typ":"JWT"}`))
	pBytes, err := json.Marshal(map[string]any{
		"exp": exp.Unix(),
		"https://api.openai.com/auth": map[string]any{
			"chatgpt_account_id": acct,
		},
	})
	require.NoError(t, err)
	return h + "." + base64.RawURLEncoding.EncodeToString(pBytes) + ".sig"
}

func TestGatewayLoadBalancer429CooldownAndTransparentFailover(t *testing.T) {
	var aCalls, bCalls atomic.Int32
	var aRateLimited atomic.Bool
	aRateLimited.Store(true)

	serverA := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		aCalls.Add(1)
		if aRateLimited.Load() {
			w.Header().Set("Retry-After", "120")
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"error":"rate_limit_exceeded"}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprint(w, `{"id":"msg_a","type":"message","role":"assistant","model":"claude-sonnet-4-5","content":[{"type":"text","text":"from-a"}],"stop_reason":"end_turn","usage":{"input_tokens":3,"output_tokens":2}}`)
	}))
	defer serverA.Close()

	serverB := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		bCalls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprint(w, `{"id":"msg_b","type":"message","role":"assistant","model":"claude-sonnet-4-5","content":[{"type":"text","text":"from-b"}],"stop_reason":"end_turn","usage":{"input_tokens":3,"output_tokens":2}}`)
	}))
	defer serverB.Close()

	providerRepo := &stubLookupProviderRepo{
		providers: []domain.Provider{
			{ID: 1, Name: "claude-a", Models: []string{"claude-sonnet-4-5"}, Type: domain.ProtocolAnthropic, AuthType: domain.AuthTypeAPIKey, APIKey: "sk-a", BaseURL: serverA.URL, Enabled: true},
			{ID: 2, Name: "claude-b", Models: []string{"claude-sonnet-4-5"}, Type: domain.ProtocolAnthropic, AuthType: domain.AuthTypeAPIKey, APIKey: "sk-b", BaseURL: serverB.URL, Enabled: true},
		},
	}
	lbRepo := stubDynamicLBRepo{
		groups: []domain.LoadBalanceGroup{
			{ID: 10, Name: "claude-pool", ModelPattern: "claude-sonnet-4-5", Strategy: "round-robin", Enabled: true},
		},
		members: map[int64][]domain.LoadBalanceMember{
			10: {
				{GroupID: 10, ProviderName: "claude-a", Weight: 1, Priority: 1},
				{GroupID: 10, ProviderName: "claude-b", Weight: 1, Priority: 2},
			},
		},
	}

	gw := NewConfiguredGateway(providerRepo, stubGWRuleRepo{}, lbRepo, nil, logger.NewNopLogger(), config.DefaultConfig())
	svcImpl := gw.(*gatewayService)
	now := time.Date(2026, 12, 21, 14, 0, 0, 0, time.UTC)
	svcImpl.health.nowFn = func() time.Time { return now }

	makeReq := func() *domain.ChatRequest {
		return &domain.ChatRequest{
			Model: "claude-sonnet-4-5",
			Messages: []domain.Message{{
				Role:    domain.RoleUser,
				Content: []domain.ContentPart{{Type: domain.ContentTypeText, Text: "hello"}},
			}},
		}
	}

	// 第 1 次请求先命中 claude-a 收到 429 -> 自动冷却 120s 并无缝故障转移到 claude-b 返回成功
	req1 := makeReq()
	resp1, err := gw.Chat(t.Context(), req1)
	require.NoError(t, err)
	require.Equal(t, "from-b", resp1.Content[0].Text)
	require.Equal(t, "claude-b", req1.ChannelName)
	require.Equal(t, int64(2), req1.ChannelID)
	require.Equal(t, int32(1), aCalls.Load())
	require.Equal(t, int32(1), bCalls.Load())

	// 校验实时健康快照记录了 claude-a 的 120s 冷却
	hmap := svcImpl.ChannelHealthMap()
	require.Contains(t, hmap, int64(1))
	require.NotNil(t, hmap[1].CooldownUntil)
	require.Equal(t, now.Add(120*time.Second), *hmap[1].CooldownUntil)

	// 冷却期间连续发起 3 次请求：全部直接路由到 claude-b，claude-a 不再收到流量
	for range 3 {
		req := makeReq()
		resp, callErr := gw.Chat(t.Context(), req)
		require.NoError(t, callErr)
		require.Equal(t, "from-b", resp.Content[0].Text)
	}
	require.Equal(t, int32(1), aCalls.Load())
	require.Equal(t, int32(4), bCalls.Load())

	// 121 秒后冷却自动到期，claude-a 恢复健康并重新承接流量
	aRateLimited.Store(false)
	now = now.Add(121 * time.Second)
	require.Empty(t, svcImpl.ChannelHealthMap())

	hitA := false
	for range 4 {
		resp, callErr := gw.Chat(t.Context(), makeReq())
		require.NoError(t, callErr)
		if resp.Content[0].Text == "from-a" {
			hitA = true
		}
	}
	require.True(t, hitA, "冷却结束后 claude-a 应重新参与负载均衡")
}

func TestGatewayAllNodesCoolingReturnsRateLimitedWithoutUpstreamCall(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Retry-After", "60")
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer server.Close()

	providerRepo := &stubLookupProviderRepo{
		providers: []domain.Provider{
			{ID: 1, Name: "p1", Models: []string{"claude-sonnet-4-5"}, Type: domain.ProtocolAnthropic, AuthType: domain.AuthTypeAPIKey, APIKey: "sk-1", BaseURL: server.URL, Enabled: true},
			{ID: 2, Name: "p2", Models: []string{"claude-sonnet-4-5"}, Type: domain.ProtocolAnthropic, AuthType: domain.AuthTypeAPIKey, APIKey: "sk-2", BaseURL: server.URL, Enabled: true},
		},
	}
	lbRepo := stubDynamicLBRepo{
		groups: []domain.LoadBalanceGroup{{ID: 1, Name: "g", ModelPattern: "claude-sonnet-4-5", Strategy: "round-robin", Enabled: true}},
		members: map[int64][]domain.LoadBalanceMember{
			1: {{GroupID: 1, ProviderName: "p1", Weight: 1}, {GroupID: 1, ProviderName: "p2", Weight: 1}},
		},
	}
	gw := NewConfiguredGateway(providerRepo, stubGWRuleRepo{}, lbRepo, nil, logger.NewNopLogger(), config.DefaultConfig())

	req := &domain.ChatRequest{
		Model:    "claude-sonnet-4-5",
		Messages: []domain.Message{{Role: domain.RoleUser, Content: []domain.ContentPart{{Type: domain.ContentTypeText, Text: "hi"}}}},
	}
	_, err := gw.Chat(t.Context(), req)
	require.Error(t, err)
	require.True(t, errors.Is(err, errs.ErrRateLimited))
	require.Equal(t, int32(2), calls.Load(), "首次请求应尝试完两个节点")

	// 两个节点都进入冷却后，下一次请求直接拦截返回 429，不向任何上游发请求
	_, err = gw.Chat(t.Context(), req)
	require.Error(t, err)
	require.True(t, errors.Is(err, errs.ErrRateLimited))
	require.Equal(t, int32(2), calls.Load())
}

func TestGatewayOAuthPermanentFailureIsolatesAndRecoveryRestores(t *testing.T) {
	var aInferenceCalls, bInferenceCalls atomic.Int32
	var authReturnInvalidGrant atomic.Bool
	authReturnInvalidGrant.Store(true)

	freshJWT := makeGWTestJWT(t, time.Now().Add(48*time.Hour), "acct_a")
	authServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if authReturnInvalidGrant.Load() {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":"invalid_grant"}`))
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"access_token":  freshJWT,
			"refresh_token": "rt_a_recovered",
			"expires_in":    48 * 3600,
		})
	}))
	defer authServer.Close()

	codexSSE := func(text string) string {
		return "event: response.completed\n" +
			`data: {"type":"response.completed","response":{"id":"resp_1","model":"gpt-5.3-codex","status":"completed","output":[{"type":"message","content":[{"type":"output_text","text":"` + text + `"}]}],"usage":{"input_tokens":2,"output_tokens":1,"total_tokens":3}}}` + "\n\n"
	}

	upstreamA := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		aInferenceCalls.Add(1)
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = fmt.Fprint(w, codexSSE("from-oauth-a"))
	}))
	defer upstreamA.Close()

	upstreamB := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		bInferenceCalls.Add(1)
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = fmt.Fprint(w, codexSSE("from-oauth-b"))
	}))
	defer upstreamB.Close()

	providerRepo := &stubLookupProviderRepo{
		providers: []domain.Provider{
			{ID: 10, Name: "codex-a", Models: []string{"gpt-5.3-codex"}, Type: domain.ProtocolOpenAI, AuthType: domain.AuthTypeOpenAIOAuth, BaseURL: upstreamA.URL, Enabled: true},
			{ID: 20, Name: "codex-b", Models: []string{"gpt-5.3-codex"}, Type: domain.ProtocolOpenAI, AuthType: domain.AuthTypeOpenAIOAuth, BaseURL: upstreamB.URL, Enabled: true},
		},
	}
	lbRepo := stubDynamicLBRepo{
		groups: []domain.LoadBalanceGroup{{ID: 1, Name: "codex-pool", ModelPattern: "gpt-5.3-codex", Strategy: "round-robin", Enabled: true}},
		members: map[int64][]domain.LoadBalanceMember{
			1: {{GroupID: 1, ProviderName: "codex-a", Weight: 1}, {GroupID: 1, ProviderName: "codex-b", Weight: 1}},
		},
	}

	cfg := config.DefaultConfig()
	cfg.Auth.EncryptionKey = "gw-oauth-linkage-key"
	cfg.Auth.OpenAIOAuth.Issuer = authServer.URL
	cfg.Auth.OpenAIOAuth.RefreshBefore = 10 * time.Minute

	oauthRepo := newStubMemOAuthRepo()
	oauthSvc, err := provideroauth.NewService(providerRepo, oauthRepo, nil, cfg, logger.NewNopLogger())
	require.NoError(t, err)

	// 导入两条有效凭据（acct_a 与 acct_b）
	tokenA := makeGWTestJWT(t, time.Now().Add(time.Hour), "acct_a")
	tokenB := makeGWTestJWT(t, time.Now().Add(48*time.Hour), "acct_b")
	_, err = oauthSvc.ImportOpenAIAuthJSON(t.Context(), 10, `{"access_token":"`+tokenA+`","refresh_token":"rt_a"}`)
	require.NoError(t, err)
	_, err = oauthSvc.ImportOpenAIAuthJSON(t.Context(), 20, `{"access_token":"`+tokenB+`","refresh_token":"rt_b"}`)
	require.NoError(t, err)

	gw := NewConfiguredGateway(providerRepo, stubGWRuleRepo{}, lbRepo, oauthSvc, logger.NewNopLogger(), cfg)
	svcImpl := gw.(*gatewayService)

	// 模拟后台刷新 codex-a 遇到永久 invalid_grant：必须立刻通过观察者回调在网关中隔离 codex-a
	credA, _ := oauthRepo.GetByProviderID(t.Context(), 10)
	credA.ExpiresAt = time.Now().Add(5 * time.Minute)
	require.NoError(t, oauthRepo.Upsert(t.Context(), credA))
	require.Error(t, oauthSvc.RefreshExpiring(t.Context()))

	hmap := svcImpl.ChannelHealthMap()
	require.Contains(t, hmap, int64(10))
	require.True(t, hmap[10].Isolated)

	// 连续请求 4 次：全部命中 codex-b，codex-a 零命中（不再触发 502）
	for range 4 {
		resp, callErr := gw.Chat(t.Context(), &domain.ChatRequest{
			Model:    "gpt-5.3-codex",
			Messages: []domain.Message{{Role: domain.RoleUser, Content: []domain.ContentPart{{Type: domain.ContentTypeText, Text: "ping"}}}},
		})
		require.NoError(t, callErr)
		require.Equal(t, "from-oauth-b", resp.Content[0].Text)
	}
	require.Equal(t, int32(0), aInferenceCalls.Load())
	require.Equal(t, int32(4), bInferenceCalls.Load())

	// 重新授权/刷新成功 -> 自动解除隔离并恢复调度
	authReturnInvalidGrant.Store(false)
	_, err = oauthSvc.ForceRefresh(t.Context(), 10, "")
	require.NoError(t, err)
	require.NotContains(t, svcImpl.ChannelHealthMap(), int64(10))

	for range 4 {
		_, callErr := gw.Chat(t.Context(), &domain.ChatRequest{
			Model:    "gpt-5.3-codex",
			Messages: []domain.Message{{Role: domain.RoleUser, Content: []domain.ContentPart{{Type: domain.ContentTypeText, Text: "ping"}}}},
		})
		require.NoError(t, callErr)
	}
	require.Greater(t, aInferenceCalls.Load(), int32(0), "OAuth 恢复后 codex-a 应自动重新承接流量")
}

func TestGatewayChatStreamPreStartFailoverOn429(t *testing.T) {
	serverA := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", "90")
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer serverA.Close()

	serverB := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = fmt.Fprint(w,
			"event: content_block_delta\n"+
				"data: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\"stream-ok\"}}\n\n"+
				"event: message_stop\n"+
				"data: {\"type\":\"message_stop\"}\n\n",
		)
	}))
	defer serverB.Close()

	providerRepo := &stubLookupProviderRepo{
		providers: []domain.Provider{
			{ID: 1, Name: "s-a", Models: []string{"claude-sonnet-4-5"}, Type: domain.ProtocolAnthropic, AuthType: domain.AuthTypeAPIKey, APIKey: "sk-a", BaseURL: serverA.URL, Enabled: true},
			{ID: 2, Name: "s-b", Models: []string{"claude-sonnet-4-5"}, Type: domain.ProtocolAnthropic, AuthType: domain.AuthTypeAPIKey, APIKey: "sk-b", BaseURL: serverB.URL, Enabled: true},
		},
	}
	lbRepo := stubDynamicLBRepo{
		groups: []domain.LoadBalanceGroup{{ID: 1, Name: "sg", ModelPattern: "claude-sonnet-4-5", Strategy: "failover", Enabled: true}},
		members: map[int64][]domain.LoadBalanceMember{
			1: {{GroupID: 1, ProviderName: "s-a", Priority: 1}, {GroupID: 1, ProviderName: "s-b", Priority: 2}},
		},
	}
	gw := NewConfiguredGateway(providerRepo, stubGWRuleRepo{}, lbRepo, nil, logger.NewNopLogger(), config.DefaultConfig())

	req := &domain.ChatRequest{
		Model:    "claude-sonnet-4-5",
		Stream:   true,
		Messages: []domain.Message{{Role: domain.RoleUser, Content: []domain.ContentPart{{Type: domain.ContentTypeText, Text: "hi"}}}},
	}
	m := metrics.New(nil, 1, 2)
	ctx := metrics.Start(metrics.WithMeter(t.Context(), m), logger.NewNopLogger(), "request", "http", "", time.Now())
	x := metrics.Current(ctx)
	ctx = x.Begin(ctx, domain.ProtocolAnthropic, req.Model, true, false)
	ch, providerType, err := gw.ChatStream(ctx, req)
	require.NoError(t, err)
	require.Equal(t, domain.ProtocolAnthropic, providerType)
	require.Equal(t, "s-b", req.ChannelName)

	var text string
	for delta := range ch {
		if delta.Content != nil {
			text += delta.Content.Text
		}
	}
	require.Equal(t, "stream-ok", text)
	x.Outcome("completed", "completed")
	x.Finish()
	rec := httptest.NewRecorder()
	m.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	body := rec.Body.String()
	require.Contains(t, body, `aigw_upstream_attempts_total{channel="1",kind="initial",provider="anthropic",reason="http_error",status="429"} 1`)
	require.Contains(t, body, `aigw_upstream_attempts_total{channel="2",kind="failover",provider="anthropic",reason="completed",status="200"} 1`)
	require.NotContains(t, body, `kind="retry"`)
	for _, event := range []string{"initial", "limited", "finished", "delivered", "recovered", "switched"} {
		require.Contains(t, body, `aigw_channel_events_total{channel="1",event="`+event+`"} 1`)
	}
	require.Contains(t, body, `aigw_channel_events_total{channel="1",event="first_success"} 0`)
	require.Contains(t, body, `aigw_channel_events_total{channel="2",event="failover"} 1`)
	require.Contains(t, body, `aigw_channel_events_total{channel="2",event="success"} 1`)
	require.Contains(t, body, `aigw_channel_events_total{channel="2",event="delivered"} 0`)
}

func TestGateway400DoesNotPenalizeChannelHealth(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":"invalid_param"}`))
	}))
	defer server.Close()

	providerRepo := &stubLookupProviderRepo{
		providers: []domain.Provider{
			{ID: 5, Name: "p400", Models: []string{"claude-sonnet-4-5"}, Type: domain.ProtocolAnthropic, AuthType: domain.AuthTypeAPIKey, APIKey: "sk-1", BaseURL: server.URL, IsDefault: true, Enabled: true},
		},
	}
	gw := NewConfiguredGateway(providerRepo, stubGWRuleRepo{}, stubGWLBRepo{}, nil, logger.NewNopLogger(), config.DefaultConfig())
	svcImpl := gw.(*gatewayService)

	_, err := gw.Chat(t.Context(), &domain.ChatRequest{
		Model:    "claude-sonnet-4-5",
		Messages: []domain.Message{{Role: domain.RoleUser, Content: []domain.ContentPart{{Type: domain.ContentTypeText, Text: "bad"}}}},
	})
	require.Error(t, err)
	require.Empty(t, svcImpl.ChannelHealthMap(), "客户端 400 参数错误不应触发渠道冷却或隔离")
}

func TestNativeRequestDoesNotFailOverAfterAmbiguousResult(t *testing.T) {
	for _, protocol := range []string{domain.ProtocolAnthropic, domain.ProtocolOpenAI} {
		for _, stream := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/stream=%t", protocol, stream), func(t *testing.T) {
				var calls atomic.Int32
				upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					calls.Add(1)
					if stream {
						w.WriteHeader(http.StatusGatewayTimeout)
						return
					}
					// 上游已经返回 200，但响应体在传输过程中被截断。
					_, _ = fmt.Fprint(w, "{")
				}))
				defer upstream.Close()
				repo := &stubLookupProviderRepo{providers: []domain.Provider{
					{ID: 1, Name: "a", Models: []string{"model"}, Type: protocol, APIKey: "test", BaseURL: upstream.URL, Enabled: true},
					{ID: 2, Name: "b", Models: []string{"model"}, Type: protocol, APIKey: "test", BaseURL: upstream.URL, Enabled: true},
				}}
				lb := stubDynamicLBRepo{
					groups:  []domain.LoadBalanceGroup{{ID: 1, ModelPattern: "model", Strategy: "round-robin", Enabled: true}},
					members: map[int64][]domain.LoadBalanceMember{1: {{ProviderName: "a"}, {ProviderName: "b"}}},
				}
				gw := NewGatewayService(repo, stubGWRuleRepo{}, lb, logger.NewNopLogger())
				body := fmt.Sprintf(`{"model":"model","messages":[{"role":"user","content":"hi"}],"max_tokens":5,"stream":%t}`, stream)
				req, err := converter.DecodeMessageRequest([]byte(body), protocol)
				require.NoError(t, err)
				if stream {
					_, _, err = gw.ChatStream(t.Context(), req)
				} else {
					_, err = gw.Chat(t.Context(), req)
				}
				require.Error(t, err)
				require.Equal(t, int32(1), calls.Load())
				require.Equal(t, "a", req.ChannelName)
			})
		}
	}
}

func TestLateSuccessPreservesActiveChannelRestrictions(t *testing.T) {
	health := newChannelHealthTracker()
	health.markIsolated(1, "disconnected", true)
	health.markRateLimitCooldown(2, time.Minute, "429")
	health.markSuccess(1)
	health.markSuccess(2)
	require.True(t, health.snapshot()[1].Isolated)
	require.NotNil(t, health.snapshot()[2].CooldownUntil)
}

func TestMonitoredGatewayDiscoveryOnReload(t *testing.T) {
	for _, explicit := range []bool{true, false} {
		cfg := config.DefaultConfig()
		cfg.Monitoring.DiscoverChannels = true
		if explicit {
			cfg.MetricsChannels = []int64{42}
		}
		repo := &stubLookupProviderRepo{providers: []domain.Provider{
			{ID: 5, Name: "live", Type: domain.ProtocolOpenAI, APIKey: "example", Enabled: true},
			{ID: 6, Name: "disabled", Type: domain.ProtocolOpenAI, APIKey: "example"},
		}}
		m := metrics.New(nil, cfg.MetricsChannels...)
		gw := NewMonitoredGateway(repo, stubGWRuleRepo{}, stubGWLBRepo{}, nil, nil, logger.NewNopLogger(), cfg, nil, nil, nil, m)
		require.Equal(t, explicit, m.TracksChannel(42))
		require.Equal(t, !explicit, m.TracksChannel(5))
		require.False(t, m.TracksChannel(6))
		repo.providers[1].Enabled = true
		require.NoError(t, gw.Reload(t.Context()))
		require.Equal(t, !explicit, m.TracksChannel(6))
	}
}
