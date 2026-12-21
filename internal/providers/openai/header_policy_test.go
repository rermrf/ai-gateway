package openai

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
	policy, err := headers.Compile(domain.HeaderPolicy{Mode: headers.Auto, Set: []domain.HeaderValue{{Name: "X-App-Name", Value: "gateway"}}}, domain.ProtocolOpenAI)
	require.NoError(t, err)
	p := NewSubscriptionProvider("", nil, nil, logger.NewNopLogger(), "").WithHeaderPolicy(policy)
	raw := &domain.InboundRequest{Protocol: domain.ProtocolResponses}
	src := make(http.Header)
	src.Set("User-Agent", "codex-tui/test")
	src.Set("Originator", "codex-tui")
	src.Set("Authorization", "Bearer client")
	src.Set("ChatGPT-Account-Id", "client")
	headers.Capture(src, raw)
	req := &domain.ChatRequest{ChannelType: domain.ProtocolResponses, Inbound: raw}
	r := httptest.NewRequest("POST", "/responses", nil)
	p.setSubscriptionHeaders(r, &AuthCredential{AccountID: "account", AccessToken: "provider"}, req, true, true)
	require.Equal(t, "codex-tui/test", r.UserAgent())
	require.Equal(t, "codex-tui", r.Header.Get("originator"))
	require.Equal(t, "gateway", r.Header.Get("X-App-Name"))
	require.Equal(t, "Bearer provider", r.Header.Get("Authorization"))
	require.Equal(t, "account", r.Header.Get("ChatGPT-Account-Id"))
	require.Equal(t, "text/event-stream", r.Header.Get("Accept"))
}

func TestSubscriptionGoSDKFallbackAndAccountLock(t *testing.T) {
	opts := SubscriptionOptions{
		ClientVersion: "0.104.0",
		Originator:    "codex_cli_rs",
		UserAgent:     "codex_cli_rs/0.104.0 (Mac OS 15.3.0; arm64) xterm-256color",
	}

	// 1. Go SDK 发往 OpenAI OAuth 渠道（即使模式是 auto / codex / account_lock），必须发完整 Codex 默认画像
	for _, mode := range []string{headers.Auto, headers.Codex, headers.AccountLock} {
		t.Run("go-sdk-"+mode, func(t *testing.T) {
			policy, err := headers.CompileForAuth(domain.HeaderPolicy{Mode: mode}, domain.ProtocolOpenAI, domain.AuthTypeOpenAIOAuth)
			require.NoError(t, err)
			p := NewSubscriptionProviderWithOptions("", nil, nil, logger.NewNopLogger(), opts).WithHeaderPolicy(policy)

			raw := &domain.InboundRequest{Protocol: domain.ProtocolResponses}
			src := make(http.Header)
			src.Set("User-Agent", "OpenAI/Go 1.5.0")
			src.Set("Originator", "my-go-app")
			src.Set("X-Stainless-Lang", "go")
			src.Set("OpenAI-Beta", "responses=v1")
			headers.Capture(src, raw)

			req := &domain.ChatRequest{ChannelType: domain.ProtocolResponses, Inbound: raw}
			r := httptest.NewRequest(http.MethodPost, "/responses", nil)
			p.setSubscriptionHeaders(r, &AuthCredential{AccountID: "acct_1", AccessToken: "tok_1"}, req, true, true)

			require.Equal(t, opts.UserAgent, r.Header.Get("User-Agent"))
			require.Equal(t, "codex_cli_rs", r.Header.Get("Originator"))
			require.Equal(t, "responses=v1", r.Header.Get("OpenAI-Beta"))
			require.Empty(t, r.Header.Get("X-Stainless-Lang"))
			require.Equal(t, "Bearer tok_1", r.Header.Get("Authorization"))
			require.Equal(t, "acct_1", r.Header.Get("ChatGPT-Account-Id"))
		})
	}

	// 2. 真实 Codex CLI 遇到 account_lock 模式：身份头锁死，但保留功能头与协议头
	lockPolicy, err := headers.CompileForAuth(domain.HeaderPolicy{Mode: headers.AccountLock}, domain.ProtocolOpenAI, domain.AuthTypeOpenAIOAuth)
	require.NoError(t, err)
	p := NewSubscriptionProviderWithOptions("", nil, nil, logger.NewNopLogger(), opts).WithHeaderPolicy(lockPolicy)

	raw := &domain.InboundRequest{Protocol: domain.ProtocolResponses}
	src := make(http.Header)
	src.Set("User-Agent", "codex-tui/0.99.0 (Windows; x86_64)")
	src.Set("Originator", "codex_vscode")
	src.Set("X-Codex-Beta-Features", "fast_mode")
	src.Set("OpenAI-Beta", "responses=v1")
	headers.Capture(src, raw)

	req := &domain.ChatRequest{ChannelType: domain.ProtocolResponses, Inbound: raw}
	r := httptest.NewRequest(http.MethodPost, "/responses", nil)
	p.setSubscriptionHeaders(r, &AuthCredential{AccountID: "acct_1", AccessToken: "tok_1"}, req, true, true)

	require.Equal(t, opts.UserAgent, r.Header.Get("User-Agent"))
	require.Equal(t, "codex_cli_rs", r.Header.Get("Originator"))
	require.Equal(t, "fast_mode", r.Header.Get("X-Codex-Beta-Features"))
	require.Equal(t, "responses=v1", r.Header.Get("OpenAI-Beta"))

	// 3. API Key 渠道无 Body GET 请求不发送多余 Content-Type
	apiProv := NewProvider("sk-test", "", nil, logger.NewNopLogger())
	getReq, err := http.NewRequest(http.MethodGet, "https://api.openai.com/v1/models", nil)
	require.NoError(t, err)
	apiProv.setHeaders(getReq)
	require.Empty(t, getReq.Header.Get("Content-Type"))
	require.Equal(t, "Bearer sk-test", getReq.Header.Get("Authorization"))
}
