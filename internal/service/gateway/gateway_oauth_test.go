package gateway

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"ai-gateway/config"
	"ai-gateway/internal/domain"
	"ai-gateway/internal/errs"
	"ai-gateway/internal/pkg/logger"
	"ai-gateway/internal/providers/headers"
	"ai-gateway/internal/repository"
	"ai-gateway/internal/service/provideroauth"
)

type stubGWProviderRepo struct {
	repository.ProviderRepository
	providers []domain.Provider
}

func (r *stubGWProviderRepo) Create(context.Context, *domain.Provider) error { return nil }
func (r *stubGWProviderRepo) Update(context.Context, *domain.Provider) error { return nil }
func (r *stubGWProviderRepo) Delete(context.Context, int64) error            { return nil }
func (r *stubGWProviderRepo) GetByID(context.Context, int64) (*domain.Provider, error) {
	return nil, nil
}
func (r *stubGWProviderRepo) GetByName(context.Context, string) (*domain.Provider, error) {
	return nil, nil
}
func (r *stubGWProviderRepo) List(context.Context) ([]domain.Provider, error) {
	return r.providers, nil
}
func (r *stubGWProviderRepo) GetDefaultByType(context.Context, string) (*domain.Provider, error) {
	return nil, nil
}

type stubGWRuleRepo struct {
	repository.RoutingRuleRepository
}

func (stubGWRuleRepo) List(context.Context) ([]domain.RoutingRule, error) { return nil, nil }

type stubGWLBRepo struct {
	repository.LoadBalanceRepository
	groups  []domain.LoadBalanceGroup
	members map[int64][]domain.LoadBalanceMember
}

func (r stubGWLBRepo) ListGroups(context.Context) ([]domain.LoadBalanceGroup, error) {
	return r.groups, nil
}
func (r stubGWLBRepo) GetMembers(_ context.Context, groupID int64) ([]domain.LoadBalanceMember, error) {
	return r.members[groupID], nil
}

type stubGWOAuthSvc struct {
	provideroauth.Service
	statuses  map[int64]*domain.ProviderOAuthStatus
	statusErr error
	token     string
	baseURL   string
}

func (s *stubGWOAuthSvc) GetStatusMap(_ context.Context, ids []int64) (map[int64]*domain.ProviderOAuthStatus, error) {
	if s.statusErr != nil {
		return nil, s.statusErr
	}
	out := make(map[int64]*domain.ProviderOAuthStatus, len(ids))
	for _, id := range ids {
		if st := s.statuses[id]; st != nil {
			out[id] = st
		} else {
			out[id] = &domain.ProviderOAuthStatus{Connected: false}
		}
	}
	return out, nil
}

func (s *stubGWOAuthSvc) GetAccessToken(_ context.Context, id int64) (*provideroauth.AccessToken, error) {
	st := s.statuses[id]
	token := &provideroauth.AccessToken{AccessToken: s.token, ExpiresAt: time.Now().Add(time.Hour)}
	if st != nil {
		token.AccountID = st.AccountID
		token.BindingID = st.BindingID
		token.OrganizationID = st.OrganizationID
	}
	return token, nil
}

func (s *stubGWOAuthSvc) ForceRefresh(ctx context.Context, id int64, _ string) (*provideroauth.AccessToken, error) {
	return s.GetAccessToken(ctx, id)
}

func (s *stubGWOAuthSvc) RegisterObserver(_ provideroauth.CredentialObserver) {}
func (s *stubGWOAuthSvc) DefaultCodexBaseURL() string                         { return s.baseURL }
func (s *stubGWOAuthSvc) ClientVersion() string                               { return "0.104.0" }
func (s *stubGWOAuthSvc) OpenAIConfig() config.OpenAIOAuthConfig {
	return config.DefaultConfig().Auth.OpenAIOAuth
}
func (s *stubGWOAuthSvc) DefaultAnthropicBaseURL() string { return s.baseURL }
func (s *stubGWOAuthSvc) AnthropicConfig() config.AnthropicOAuthConfig {
	return config.DefaultConfig().Auth.AnthropicOAuth
}

func TestGatewayReloadsOpenAIOAuthWithStableFingerprint(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/responses", r.URL.Path)
		require.Equal(t, "acct_stable", r.Header.Get("ChatGPT-Account-Id"))
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("X-Codex-Secondary-Window-Minutes", "10080")
		w.Header().Set("X-Codex-Secondary-Used-Percent", "25.5")
		_, _ = fmt.Fprint(w,
			"event: response.completed\n"+
				"data: {\"type\":\"response.completed\",\"response\":{\"id\":\"resp_gw_1\",\"model\":\"gpt-5.3-codex\",\"status\":\"completed\",\"output\":[{\"type\":\"message\",\"content\":[{\"type\":\"output_text\",\"text\":\"ok\"}]}],\"usage\":{\"input_tokens\":5,\"output_tokens\":2,\"total_tokens\":7}}}\n\n",
		)
	}))
	defer upstream.Close()

	providerRepo := &stubGWProviderRepo{
		providers: []domain.Provider{
			{ID: 1, Name: "unbound-sub", Type: domain.ProtocolOpenAI, AuthType: domain.AuthTypeOpenAIOAuth, BaseURL: upstream.URL, Enabled: true},
			{ID: 2, Models: []string{"gpt-5.3-codex"}, Name: "bound-sub", Type: domain.ProtocolOpenAI, AuthType: domain.AuthTypeOpenAIOAuth, BaseURL: upstream.URL, IsDefault: true, Enabled: true},
			{ID: 3, Name: "disabled-key", Type: domain.ProtocolOpenAI, AuthType: domain.AuthTypeAPIKey, APIKey: "sk-disabled", BaseURL: upstream.URL, IsDefault: true, Enabled: false},
		},
	}
	oauthSvc := &stubGWOAuthSvc{
		token:   "token_v1",
		baseURL: upstream.URL,
		statuses: map[int64]*domain.ProviderOAuthStatus{
			1: {Connected: false},
			2: {Connected: true, AccountID: "acct_stable", Status: domain.OAuthStatusActive},
		},
	}

	gw := NewConfiguredGateway(providerRepo, stubGWRuleRepo{}, stubGWLBRepo{}, oauthSvc, logger.NewNopLogger(), config.DefaultConfig())
	svcImpl := gw.(*gatewayService)

	svcImpl.mu.RLock()
	require.NotContains(t, svcImpl.providers, "unbound-sub")
	require.NotContains(t, svcImpl.providers, "disabled-key")
	node := svcImpl.providers["bound-sub"]
	require.NotNil(t, node)
	require.Equal(t, domain.ProtocolResponses, node.protocol)
	fp1 := node.fingerprint
	svcImpl.mu.RUnlock()

	// 模拟 Token 轮换后 Reload，指纹必须保持不变
	oauthSvc.token = "token_v2_rotated"
	require.NoError(t, gw.Reload(t.Context()))
	svcImpl.mu.RLock()
	fp2 := svcImpl.providers["bound-sub"].fingerprint
	svcImpl.mu.RUnlock()
	require.Equal(t, fp1, fp2)

	// 发送普通 Chat 请求，网关应自动走 Responses 订阅渠道并聚合返回
	resp, err := gw.Chat(t.Context(), &domain.ChatRequest{
		Model: "gpt-5.3-codex",
		Messages: []domain.Message{{
			Role:    domain.RoleUser,
			Content: []domain.ContentPart{{Type: domain.ContentTypeText, Text: "ping"}},
		}},
	})
	require.NoError(t, err)
	require.Equal(t, domain.ProtocolResponses, resp.Provider)
	require.Equal(t, "ok", resp.Content[0].Text)
	report, err := svcImpl.SubscriptionQuotas(t.Context())
	require.NoError(t, err)
	require.Len(t, report.Accounts, 1)
	require.Equal(t, 25.5, report.Accounts[0].SevenDay.UsedPercent)
}

func TestGatewayReloadsAnthropicOAuthAndRoutesClaude(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/v1/messages", r.URL.Path)
		require.Empty(t, r.Header.Get("x-api-key"))
		require.Equal(t, "Bearer sk-ant-oat01-v2", r.Header.Get("Authorization"))
		require.Contains(t, r.Header.Get("anthropic-beta"), "oauth-2025-04-20")
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Anthropic-Ratelimit-Unified-5h-Utilization", "0.91")
		_, _ = fmt.Fprint(w, `{"id":"msg_gw_1","type":"message","role":"assistant","model":"claude-sonnet-4-5","content":[{"type":"text","text":"claude ok"}],"stop_reason":"end_turn","usage":{"input_tokens":6,"output_tokens":3}}`)
	}))
	defer upstream.Close()

	providerRepo := &stubGWProviderRepo{
		providers: []domain.Provider{
			{ID: 10, Name: "claude-unbound", Type: domain.ProtocolAnthropic, AuthType: domain.AuthTypeAnthropicOAuth, BaseURL: upstream.URL, Enabled: true},
			{ID: 11, Models: []string{"claude-sonnet-4-5"}, Name: "claude-bound", Type: domain.ProtocolAnthropic, AuthType: domain.AuthTypeAnthropicOAuth, BaseURL: upstream.URL, IsDefault: true, Enabled: true},
		},
	}
	oauthSvc := &stubGWOAuthSvc{
		token:   "sk-ant-oat01-v1",
		baseURL: upstream.URL,
		statuses: map[int64]*domain.ProviderOAuthStatus{
			10: {Connected: false},
			11: {Connected: true, AccountID: "org_claude_1", Status: domain.OAuthStatusActive},
		},
	}

	gw := NewConfiguredGateway(providerRepo, stubGWRuleRepo{}, stubGWLBRepo{}, oauthSvc, logger.NewNopLogger(), config.DefaultConfig())
	svcImpl := gw.(*gatewayService)

	svcImpl.mu.RLock()
	require.NotContains(t, svcImpl.providers, "claude-unbound")
	node := svcImpl.providers["claude-bound"]
	require.NotNil(t, node)
	fp1 := node.fingerprint
	svcImpl.mu.RUnlock()

	oauthSvc.token = "sk-ant-oat01-v2"
	require.NoError(t, gw.Reload(t.Context()))
	svcImpl.mu.RLock()
	fp2 := svcImpl.providers["claude-bound"].fingerprint
	svcImpl.mu.RUnlock()
	require.Equal(t, fp1, fp2)

	resp, err := gw.Chat(t.Context(), &domain.ChatRequest{
		Model: "claude-sonnet-4-5",
		Messages: []domain.Message{{
			Role:    domain.RoleUser,
			Content: []domain.ContentPart{{Type: domain.ContentTypeText, Text: "hi"}},
		}},
	})
	require.NoError(t, err)
	require.Equal(t, domain.ProtocolAnthropic, resp.Provider)
	require.Equal(t, "claude ok", resp.Content[0].Text)
	report, err := svcImpl.SubscriptionQuotas(t.Context())
	require.NoError(t, err)
	require.Len(t, report.Accounts, 1)
	require.Equal(t, domain.QuotaWarning, report.Accounts[0].State)
	require.Equal(t, 91.0, report.Accounts[0].FiveHour.UsedPercent)
}

func TestReloadPreservesRoutesOnOAuthLookupFailure(t *testing.T) {
	repo := &stubGWProviderRepo{providers: []domain.Provider{
		{ID: 1, Models: []string{"gpt-4"}, Name: "subscription", Type: domain.ProtocolOpenAI, AuthType: domain.AuthTypeOpenAIOAuth, Enabled: true},
	}}
	oauth := &stubGWOAuthSvc{statuses: map[int64]*domain.ProviderOAuthStatus{
		1: {Connected: true, Status: domain.OAuthStatusActive},
	}}
	gw := NewConfiguredGateway(repo, stubGWRuleRepo{}, stubGWLBRepo{}, oauth, logger.NewNopLogger(), config.DefaultConfig())
	before, _, err := gw.GetProvider("gpt-4")
	require.NoError(t, err)
	oauth.statusErr = context.DeadlineExceeded
	require.ErrorIs(t, gw.Reload(t.Context()), oauth.statusErr)
	after, _, err := gw.GetProvider("gpt-4")
	require.NoError(t, err)
	require.Same(t, before, after)

	// 查询恢复且确认已解绑时，才应移除订阅渠道。
	oauth.statusErr = nil
	delete(oauth.statuses, 1)
	require.NoError(t, gw.Reload(t.Context()))
	_, _, err = gw.GetProvider("gpt-4")
	require.Error(t, err)
}

func TestGatewayOfficialOnlyGateBlocksSDKAndFallsBackInLB(t *testing.T) {
	var oauthHits, apiKeyHits atomic.Int32
	oauthUpstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		oauthHits.Add(1)
		require.Equal(t, "/v1/messages", r.URL.Path)
		require.Equal(t, "claude-cli/2.1.10 (external, cli)", r.Header.Get("User-Agent"))
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprint(w, `{"id":"msg_oauth","type":"message","role":"assistant","model":"claude-sonnet-4-5","content":[{"type":"text","text":"from oauth"}],"stop_reason":"end_turn","usage":{"input_tokens":5,"output_tokens":2}}`)
	}))
	defer oauthUpstream.Close()

	apiKeyUpstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		apiKeyHits.Add(1)
		require.Equal(t, "/v1/messages", r.URL.Path)
		require.Equal(t, "sk-api-fallback", r.Header.Get("x-api-key"))
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprint(w, `{"id":"msg_api","type":"message","role":"assistant","model":"claude-sonnet-4-5","content":[{"type":"text","text":"from apikey"}],"stop_reason":"end_turn","usage":{"input_tokens":5,"output_tokens":2}}`)
	}))
	defer apiKeyUpstream.Close()

	oauthSvc := &stubGWOAuthSvc{
		token:   "sk-ant-oat01-only",
		baseURL: oauthUpstream.URL,
		statuses: map[int64]*domain.ProviderOAuthStatus{
			1: {Connected: true, AccountID: "org_1", Status: domain.OAuthStatusActive},
		},
	}

	// 1. 单节点 official_only OAuth 渠道：拒绝 Go SDK，不向上游发请求；放行官方 Claude Code
	singleRepo := &stubGWProviderRepo{providers: []domain.Provider{{
		ID: 1, Models: []string{"claude-sonnet-4-5"}, Name: "claude-oauth-only", Type: domain.ProtocolAnthropic,
		AuthType: domain.AuthTypeAnthropicOAuth, BaseURL: oauthUpstream.URL,
		HeaderPolicy: domain.HeaderPolicy{Mode: headers.OfficialOnly},
		IsDefault:    true, Enabled: true,
	}}}
	gwSingle := NewConfiguredGateway(singleRepo, stubGWRuleRepo{}, stubGWLBRepo{}, oauthSvc, logger.NewNopLogger(), config.DefaultConfig())

	sdkReq := &domain.ChatRequest{
		Model: "claude-sonnet-4-5",
		Inbound: &domain.InboundRequest{
			Protocol: domain.ProtocolAnthropic,
			Model:    "claude-sonnet-4-5",
			Body:     []byte(`{"model":"claude-sonnet-4-5","max_tokens":16,"messages":[{"role":"user","content":"hi"}]}`),
			Headers:  map[string]string{"User-Agent": "Anthropic/Go 1.0"},
		},
	}
	_, err := gwSingle.Chat(t.Context(), sdkReq)
	require.Error(t, err)
	require.Equal(t, errs.CodeForbidden, errs.GetCode(err))
	require.Zero(t, oauthHits.Load())

	cliReq := &domain.ChatRequest{
		Model: "claude-sonnet-4-5",
		Inbound: &domain.InboundRequest{
			Protocol: domain.ProtocolAnthropic,
			Model:    "claude-sonnet-4-5",
			Body:     []byte(`{"model":"claude-sonnet-4-5","max_tokens":16,"messages":[{"role":"user","content":"hi"}]}`),
			Headers:  map[string]string{"User-Agent": "claude-cli/2.1.10 (external, cli)"},
		},
	}
	resp, err := gwSingle.Chat(t.Context(), cliReq)
	require.NoError(t, err)
	require.Equal(t, int32(1), oauthHits.Load())
	require.Equal(t, "msg_oauth", resp.ID)

	// 2. 混合负载均衡组（failover: official_only OAuth + API Key 备选）：Go SDK 自动跳过 OAuth 落到 API Key 渠道
	lbProviders := &stubGWProviderRepo{providers: []domain.Provider{
		{
			ID: 1, Models: []string{"claude-sonnet-4-5"}, Name: "claude-oauth-only", Type: domain.ProtocolAnthropic,
			AuthType: domain.AuthTypeAnthropicOAuth, BaseURL: oauthUpstream.URL,
			HeaderPolicy: domain.HeaderPolicy{Mode: headers.OfficialOnly}, Enabled: true,
		},
		{
			ID: 2, Models: []string{"claude-sonnet-4-5"}, Name: "claude-apikey-backup", Type: domain.ProtocolAnthropic,
			AuthType: domain.AuthTypeAPIKey, APIKey: "sk-api-fallback", BaseURL: apiKeyUpstream.URL,
			Enabled: true,
		},
	}}
	lbRepo := stubGWLBRepo{
		groups: []domain.LoadBalanceGroup{{ID: 100, Name: "claude-pool", ModelPattern: "claude-sonnet-4-5", Strategy: "failover", Enabled: true}},
		members: map[int64][]domain.LoadBalanceMember{
			100: {
				{GroupID: 100, ProviderName: "claude-oauth-only", Priority: 1, Weight: 1},
				{GroupID: 100, ProviderName: "claude-apikey-backup", Priority: 2, Weight: 1},
			},
		},
	}
	gwLB := NewConfiguredGateway(lbProviders, stubGWRuleRepo{}, lbRepo, oauthSvc, logger.NewNopLogger(), config.DefaultConfig())

	sdkReq2 := &domain.ChatRequest{
		Model: "claude-sonnet-4-5",
		Inbound: &domain.InboundRequest{
			Protocol: domain.ProtocolAnthropic,
			Model:    "claude-sonnet-4-5",
			Body:     []byte(`{"model":"claude-sonnet-4-5","max_tokens":16,"messages":[{"role":"user","content":"hi"}]}`),
			Headers:  map[string]string{"User-Agent": "Anthropic/Go 1.0"},
		},
	}
	resp2, err := gwLB.Chat(t.Context(), sdkReq2)
	require.NoError(t, err)
	require.Equal(t, "msg_api", resp2.ID)
	require.Equal(t, int32(1), oauthHits.Load(), "Go SDK must skip official_only OAuth channel")
	require.Equal(t, int32(1), apiKeyHits.Load())
}
