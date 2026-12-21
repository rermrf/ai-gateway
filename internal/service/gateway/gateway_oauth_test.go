package gateway

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"ai-gateway/config"
	"ai-gateway/internal/domain"
	"ai-gateway/internal/pkg/logger"
	"ai-gateway/internal/repository"
	"ai-gateway/internal/service/provideroauth"
)

type stubGWProviderRepo struct {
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
}

func (stubGWLBRepo) ListGroups(context.Context) ([]domain.LoadBalanceGroup, error) { return nil, nil }
func (stubGWLBRepo) GetMembers(context.Context, int64) ([]domain.LoadBalanceMember, error) {
	return nil, nil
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
	accountID := ""
	if st != nil {
		accountID = st.AccountID
	}
	return &provideroauth.AccessToken{AccessToken: s.token, AccountID: accountID, ExpiresAt: time.Now().Add(time.Hour)}, nil
}

func (s *stubGWOAuthSvc) ForceRefresh(ctx context.Context, id int64, _ string) (*provideroauth.AccessToken, error) {
	return s.GetAccessToken(ctx, id)
}

func (s *stubGWOAuthSvc) RegisterObserver(_ provideroauth.CredentialObserver) {}
func (s *stubGWOAuthSvc) DefaultCodexBaseURL() string                         { return s.baseURL }
func (s *stubGWOAuthSvc) ClientVersion() string                               { return "1.0.0" }
func (s *stubGWOAuthSvc) DefaultAnthropicBaseURL() string                     { return s.baseURL }
func (s *stubGWOAuthSvc) AnthropicConfig() config.AnthropicOAuthConfig {
	return config.DefaultConfig().Auth.AnthropicOAuth
}

func TestGatewayReloadsOpenAIOAuthWithStableFingerprint(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/responses", r.URL.Path)
		require.Equal(t, "acct_stable", r.Header.Get("ChatGPT-Account-Id"))
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = fmt.Fprint(w,
			"event: response.completed\n"+
				"data: {\"type\":\"response.completed\",\"response\":{\"id\":\"resp_gw_1\",\"model\":\"gpt-5.3-codex\",\"status\":\"completed\",\"output\":[{\"type\":\"message\",\"content\":[{\"type\":\"output_text\",\"text\":\"ok\"}]}],\"usage\":{\"input_tokens\":5,\"output_tokens\":2,\"total_tokens\":7}}}\n\n",
		)
	}))
	defer upstream.Close()

	providerRepo := &stubGWProviderRepo{
		providers: []domain.Provider{
			{ID: 1, Name: "unbound-sub", Type: domain.ProtocolOpenAI, AuthType: domain.AuthTypeOpenAIOAuth, BaseURL: upstream.URL, Enabled: true},
			{ID: 2, Name: "bound-sub", Type: domain.ProtocolOpenAI, AuthType: domain.AuthTypeOpenAIOAuth, BaseURL: upstream.URL, IsDefault: true, Enabled: true},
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
}

func TestGatewayReloadsAnthropicOAuthAndRoutesClaude(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/v1/messages", r.URL.Path)
		require.Empty(t, r.Header.Get("x-api-key"))
		require.Equal(t, "Bearer sk-ant-oat01-v2", r.Header.Get("Authorization"))
		require.Contains(t, r.Header.Get("anthropic-beta"), "oauth-2025-04-20")
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprint(w, `{"id":"msg_gw_1","type":"message","role":"assistant","model":"claude-sonnet-4-5","content":[{"type":"text","text":"claude ok"}],"stop_reason":"end_turn","usage":{"input_tokens":6,"output_tokens":3}}`)
	}))
	defer upstream.Close()

	providerRepo := &stubGWProviderRepo{
		providers: []domain.Provider{
			{ID: 10, Name: "claude-unbound", Type: domain.ProtocolAnthropic, AuthType: domain.AuthTypeAnthropicOAuth, BaseURL: upstream.URL, Enabled: true},
			{ID: 11, Name: "claude-bound", Type: domain.ProtocolAnthropic, AuthType: domain.AuthTypeAnthropicOAuth, BaseURL: upstream.URL, IsDefault: true, Enabled: true},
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
}

func TestReloadPreservesRoutesOnOAuthLookupFailure(t *testing.T) {
	repo := &stubGWProviderRepo{providers: []domain.Provider{
		{ID: 1, Name: "subscription", Type: domain.ProtocolOpenAI, AuthType: domain.AuthTypeOpenAIOAuth, Enabled: true},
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
