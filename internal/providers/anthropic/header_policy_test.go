package anthropic

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"ai-gateway/internal/domain"
	"ai-gateway/internal/pkg/logger"
	"ai-gateway/internal/providers/headers"
)

func TestSubscriptionHeaderPolicy(t *testing.T) {
	policy, err := headers.Compile(domain.HeaderPolicy{Mode: headers.Auto, Set: []domain.HeaderValue{{Name: "Anthropic-Beta", Value: "configured,required"}}}, domain.ProtocolAnthropic)
	require.NoError(t, err)
	p := NewSubscriptionProvider("", nil, nil, logger.NewNopLogger(), SubscriptionOptions{OAuthBeta: "required"}).WithHeaderPolicy(policy)
	raw := &domain.InboundRequest{Protocol: domain.ProtocolAnthropic}
	src := make(http.Header)
	src.Set("User-Agent", "claude-cli/test")
	src.Set("X-Stainless-Lang", "js")
	src.Set("Anthropic-Beta", "client")
	src.Set("X-Api-Key", "client")
	headers.Capture(src, raw)
	req := &domain.ChatRequest{ChannelType: domain.ProtocolAnthropic, Inbound: raw}
	r := httptest.NewRequest("POST", "/v1/messages", nil)
	p.setSubscriptionHeaders(r, &AuthCredential{AccessToken: "provider"}, req, true, false)
	require.Equal(t, "claude-cli/test", r.UserAgent())
	require.Equal(t, "js", r.Header.Get("X-Stainless-Lang"))
	require.Equal(t, "required,configured", r.Header.Get("Anthropic-Beta"))
	require.Equal(t, "Bearer provider", r.Header.Get("Authorization"))
	require.Empty(t, r.Header.Get("X-Api-Key"))
	require.Equal(t, "application/json", r.Header.Get("Accept"))
}

func TestSubscriptionGoSDKGetsCompleteClaudeProfile(t *testing.T) {
	for _, mode := range []string{headers.Auto, headers.AccountLock, headers.Claude} {
		t.Run("go-sdk-"+mode, func(t *testing.T) {
			policy, err := headers.CompileForAuth(domain.HeaderPolicy{Mode: mode}, domain.ProtocolAnthropic, domain.AuthTypeAnthropicOAuth)
			require.NoError(t, err)
			p := NewSubscriptionProvider("", nil, nil, logger.NewNopLogger(), SubscriptionOptions{}).WithHeaderPolicy(policy)

			raw := &domain.InboundRequest{Protocol: domain.ProtocolAnthropic}
			src := make(http.Header)
			src.Set("User-Agent", "Anthropic/Go 1.4.0")
			src.Set("X-Stainless-Lang", "go")
			src.Set("X-Stainless-Runtime", "go")
			src.Set("X-Stainless-Os", "Linux")
			src.Set("X-Stainless-Arch", "amd64")
			src.Set("Anthropic-Version", "2023-06-01")
			src.Set("Anthropic-Beta", "prompt-caching-2024-07-31")
			src.Set("X-Api-Key", "client-key")
			headers.Capture(src, raw)

			req := &domain.ChatRequest{ChannelType: domain.ProtocolAnthropic, Inbound: raw}
			r := httptest.NewRequest(http.MethodPost, "/v1/messages", nil)
			p.setSubscriptionHeaders(r, &AuthCredential{AccessToken: "oat_tok"}, req, true, true)

			require.Equal(t, defaultAnthropicUserAgent, r.Header.Get("User-Agent"))
			require.Equal(t, "cli", r.Header.Get("X-App"))
			require.Equal(t, "js", r.Header.Get("X-Stainless-Lang"))
			require.Equal(t, "node", r.Header.Get("X-Stainless-Runtime"))
			require.Equal(t, "MacOS", r.Header.Get("X-Stainless-Os"))
			require.Equal(t, "arm64", r.Header.Get("X-Stainless-Arch"))
			require.Equal(t, "2023-06-01", r.Header.Get("Anthropic-Version"))
			require.Equal(t, "oauth-2025-04-20,claude-code-20250219,prompt-caching-2024-07-31", r.Header.Get("Anthropic-Beta"))
			require.Equal(t, "Bearer oat_tok", r.Header.Get("Authorization"))
			require.Empty(t, r.Header.Get("X-Api-Key"))
			require.Equal(t, "text/event-stream", r.Header.Get("Accept"))
		})
	}

	// API Key 渠道无 Body GET 请求不发送多余 Content-Type
	apiProv := NewProvider("sk-ant-test", "", nil, logger.NewNopLogger())
	getReq, err := http.NewRequest(http.MethodGet, "https://api.anthropic.com/v1/models", nil)
	require.NoError(t, err)
	apiProv.setHeaders(getReq)
	require.Empty(t, getReq.Header.Get("Content-Type"))
	require.Equal(t, "sk-ant-test", getReq.Header.Get("x-api-key"))
}
