package anthropic

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"

	"ai-gateway/internal/domain"
	"ai-gateway/internal/errs"
	"ai-gateway/internal/pkg/logger"
)

type stubAnthropicTokenSource struct {
	token        string
	refreshed    string
	refreshCount atomic.Int32
}

func (s *stubAnthropicTokenSource) Token(context.Context) (*AuthCredential, error) {
	return &AuthCredential{AccessToken: s.token}, nil
}

func (s *stubAnthropicTokenSource) Refresh(_ context.Context, failed string) (*AuthCredential, error) {
	s.refreshCount.Add(1)
	if failed == s.token && s.refreshed != "" {
		s.token = s.refreshed
	}
	return &AuthCredential{AccessToken: s.token}, nil
}

func TestEnsureClaudeCodeSystem(t *testing.T) {
	// 1. 缺失 system -> 自动注入单块数组
	out, err := ensureClaudeCodeSystem([]byte(`{"model":"claude-sonnet-4-5","messages":[]}`))
	require.NoError(t, err)
	var m struct {
		System []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"system"`
	}
	require.NoError(t, json.Unmarshal(out, &m))
	require.Len(t, m.System, 1)
	require.Equal(t, claudeCodeSystemIdentifier, m.System[0].Text)

	// 2. 字符串 system -> 转为 2 块数组
	out, err = ensureClaudeCodeSystem([]byte(`{"model":"claude-sonnet-4-5","system":"Be brief.","messages":[]}`))
	require.NoError(t, err)
	m.System = nil
	require.NoError(t, json.Unmarshal(out, &m))
	require.Len(t, m.System, 2)
	require.Equal(t, claudeCodeSystemIdentifier, m.System[0].Text)
	require.Equal(t, "Be brief.", m.System[1].Text)

	// 3. 已有 Claude Code 首块 -> 不重复注入
	existing := []byte(`{"model":"claude-sonnet-4-5","system":[{"type":"text","text":"You are Claude Code, Anthropic's official CLI for Claude."}],"messages":[]}`)
	out, err = ensureClaudeCodeSystem(existing)
	require.NoError(t, err)
	require.Equal(t, string(existing), string(out))
}

func TestMergeBetaHeaders(t *testing.T) {
	merged := mergeBetaHeaders(
		"oauth-2025-04-20, claude-code-20250219",
		"prompt-caching-2024-07-31, oauth-2025-04-20, interleaved-thinking-2025-05-14",
	)
	require.Equal(t, "oauth-2025-04-20,claude-code-20250219,prompt-caching-2024-07-31,interleaved-thinking-2025-05-14", merged)
}

func TestAnthropicSubscriptionChatNativeAnd401Retry(t *testing.T) {
	var attempts atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/v1/messages", r.URL.Path)
		require.Empty(t, r.Header.Get("x-api-key"), "OAuth mode must not send x-api-key")
		require.Equal(t, "cli", r.Header.Get("x-app"))
		require.Equal(t, defaultAnthropicUserAgent, r.Header.Get("User-Agent"))
		require.Equal(t, "js", r.Header.Get("X-Stainless-Lang"))
		require.Equal(t, "node", r.Header.Get("X-Stainless-Runtime"))
		require.Equal(t, "2023-06-01", r.Header.Get("anthropic-version"))
		require.Equal(t, "oauth-2025-04-20,claude-code-20250219,prompt-caching-2024-07-31", r.Header.Get("anthropic-beta"))

		if attempts.Add(1) == 1 {
			require.Equal(t, "Bearer sk-ant-oat01-expired", r.Header.Get("Authorization"))
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":{"type":"authentication_error"}}`))
			return
		}
		require.Equal(t, "Bearer sk-ant-oat01-fresh", r.Header.Get("Authorization"))

		body, err := io.ReadAll(r.Body)
		require.NoError(t, err)
		var payload struct {
			System []struct {
				Text string `json:"text"`
			} `json:"system"`
		}
		require.NoError(t, json.Unmarshal(body, &payload))
		require.Len(t, payload.System, 2)
		require.Equal(t, claudeCodeSystemIdentifier, payload.System[0].Text)
		require.Equal(t, "User sys", payload.System[1].Text)

		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"msg_1","type":"message","role":"assistant","model":"claude-sonnet-4-5","content":[{"type":"text","text":"hello from claude"}],"stop_reason":"end_turn","usage":{"input_tokens":10,"output_tokens":5}}`))
	}))
	defer upstream.Close()

	ts := &stubAnthropicTokenSource{token: "sk-ant-oat01-expired", refreshed: "sk-ant-oat01-fresh"}
	p := NewSubscriptionProvider(upstream.URL, ts, upstream.Client(), logger.NewNopLogger(), SubscriptionOptions{
		InjectClaudeCodeSystem: true,
	})

	req := &domain.ChatRequest{
		Model:       "claude-sonnet-4-5",
		ChannelType: domain.ProtocolAnthropic,
		Inbound: &domain.InboundRequest{
			Protocol:         domain.ProtocolAnthropic,
			Model:            "claude-sonnet-4-5",
			AnthropicVersion: "2023-06-01",
			Beta:             "prompt-caching-2024-07-31",
			Body:             []byte(`{"model":"claude-sonnet-4-5","max_tokens":128,"system":"User sys","messages":[{"role":"user","content":"hi"}]}`),
		},
	}
	resp, err := p.Chat(t.Context(), req)
	require.NoError(t, err)
	require.Equal(t, int32(2), attempts.Load())
	require.Equal(t, int32(1), ts.refreshCount.Load())
	require.Contains(t, string(resp.NativeBody), "hello from claude")
	require.Equal(t, 10, resp.Usage.PromptTokens)
	require.Equal(t, 5, resp.Usage.CompletionTokens)
}

func TestAnthropicSubscriptionListModelsAnd403Hint(t *testing.T) {
	statusCode := http.StatusOK
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/v1/models", r.URL.Path)
		require.Empty(t, r.Header.Get("x-api-key"))
		require.Equal(t, "Bearer sk-ant-oat01-ok", r.Header.Get("Authorization"))
		require.Equal(t, defaultAnthropicUserAgent, r.Header.Get("User-Agent"))
		require.Equal(t, "js", r.Header.Get("X-Stainless-Lang"))
		require.Contains(t, r.Header.Get("anthropic-beta"), "oauth-2025-04-20")
		if statusCode != http.StatusOK {
			w.WriteHeader(statusCode)
			return
		}
		_, _ = w.Write([]byte(`{"data":[{"id":"claude-sonnet-4-5"},{"id":"claude-opus-4-1"}],"has_more":false}`))
	}))
	defer upstream.Close()

	p := NewSubscriptionProvider(upstream.URL, &stubAnthropicTokenSource{token: "sk-ant-oat01-ok"}, upstream.Client(), logger.NewNopLogger(), SubscriptionOptions{})
	models, err := p.ListModels(t.Context())
	require.NoError(t, err)
	require.Equal(t, []string{"claude-opus-4-1", "claude-sonnet-4-5"}, models)

	statusCode = http.StatusForbidden
	_, err = p.ListModels(t.Context())
	require.Error(t, err)
	require.Equal(t, errs.CodeProviderError, errs.GetCode(err))
	require.Contains(t, err.Error(), "无权拉取模型列表")
}
