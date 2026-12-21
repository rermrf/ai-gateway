package openai

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"

	"ai-gateway/internal/converter"
	"ai-gateway/internal/domain"
	"ai-gateway/internal/errs"
	"ai-gateway/internal/pkg/logger"
)

type stubTokenSource struct {
	token        string
	refreshed    string
	accountID    string
	refreshCount atomic.Int32
}

func (s *stubTokenSource) Token(context.Context) (*AuthCredential, error) {
	return &AuthCredential{AccessToken: s.token, AccountID: s.accountID}, nil
}

func (s *stubTokenSource) Refresh(_ context.Context, failed string) (*AuthCredential, error) {
	s.refreshCount.Add(1)
	if failed == s.token && s.refreshed != "" {
		s.token = s.refreshed
	}
	return &AuthCredential{AccessToken: s.token, AccountID: s.accountID}, nil
}

func TestSanitizeSubscriptionBody(t *testing.T) {
	raw := []byte(`{
		"model": "gpt-5.3-codex",
		"input": "hello codex",
		"temperature": 0.7,
		"top_p": 0.9,
		"max_output_tokens": 512,
		"metadata": {"k":"v"},
		"store": true,
		"stream": false
	}`)
	cleaned, err := sanitizeSubscriptionBody(raw)
	require.NoError(t, err)

	var fields map[string]any
	require.NoError(t, json.Unmarshal(cleaned, &fields))
	require.Equal(t, false, fields["store"])
	require.Equal(t, true, fields["stream"])
	require.Equal(t, defaultCodexInstructions, fields["instructions"])
	require.NotContains(t, fields, "temperature")
	require.NotContains(t, fields, "top_p")
	require.NotContains(t, fields, "max_output_tokens")
	require.NotContains(t, fields, "metadata")

	inputArr, ok := fields["input"].([]any)
	require.True(t, ok)
	require.Len(t, inputArr, 1)

	// 数组中的 system 消息应提升到 instructions
	withSystem := []byte(`{
		"model": "gpt-5.3-codex",
		"input": [
			{"type":"message","role":"system","content":"Be concise."},
			{"type":"message","role":"user","content":[{"type":"input_text","text":"hi"}]}
		]
	}`)
	cleaned, err = sanitizeSubscriptionBody(withSystem)
	require.NoError(t, err)
	fields = nil
	require.NoError(t, json.Unmarshal(cleaned, &fields))
	require.Equal(t, "Be concise.", fields["instructions"])
	require.Len(t, fields["input"].([]any), 1)
}

func TestSubscriptionChatAggregationAnd401Retry(t *testing.T) {
	var attempts atomic.Int32
	expectedInstructions := "System rule"
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/responses", r.URL.Path)
		require.Equal(t, "acct_ws_1", r.Header.Get("ChatGPT-Account-Id"))
		require.Equal(t, codexOriginator, r.Header.Get("originator"))
		require.Contains(t, r.Header.Get("User-Agent"), "codex_cli_rs/0.101.0")
		require.Equal(t, "text/event-stream", r.Header.Get("Accept"))

		attempt := attempts.Add(1)
		if attempt == 1 {
			require.Equal(t, "Bearer expired_tok", r.Header.Get("Authorization"))
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":"expired"}`))
			return
		}
		require.Equal(t, "Bearer valid_tok", r.Header.Get("Authorization"))

		body, err := io.ReadAll(r.Body)
		require.NoError(t, err)
		var payload map[string]any
		require.NoError(t, json.Unmarshal(body, &payload))
		require.Equal(t, true, payload["stream"])
		require.Equal(t, false, payload["store"])
		require.Equal(t, expectedInstructions, payload["instructions"])
		require.NotContains(t, payload, "temperature")

		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = fmt.Fprint(w,
			"event: response.reasoning_summary_text.delta\n"+
				"data: {\"type\":\"response.reasoning_summary_text.delta\",\"delta\":\"plan\"}\n\n"+
				"event: response.output_text.delta\n"+
				"data: {\"type\":\"response.output_text.delta\",\"delta\":\"Hello!\"}\n\n"+
				"event: response.completed\n"+
				"data: {\"type\":\"response.completed\",\"response\":{\"id\":\"resp_sub_1\",\"model\":\"gpt-5.3-codex\",\"status\":\"completed\",\"output\":[{\"type\":\"message\",\"content\":[{\"type\":\"output_text\",\"text\":\"Hello!\"}]}],\"usage\":{\"input_tokens\":12,\"output_tokens\":4,\"total_tokens\":16}}}\n\n",
		)
	}))
	defer upstream.Close()

	ts := &stubTokenSource{token: "expired_tok", refreshed: "valid_tok", accountID: "acct_ws_1"}
	p := NewSubscriptionProvider(upstream.URL, ts, upstream.Client(), logger.NewNopLogger(), "0.101.0")

	temp := 0.8
	req := &domain.ChatRequest{
		Model:       "gpt-5.3-codex",
		ChannelType: domain.ProtocolResponses,
		System:      "System rule",
		Temperature: &temp,
		Messages: []domain.Message{{
			Role:    domain.RoleUser,
			Content: []domain.ContentPart{{Type: domain.ContentTypeText, Text: "Hi"}},
		}},
	}
	resp, err := p.Chat(t.Context(), req)
	require.NoError(t, err)
	require.Equal(t, int32(2), attempts.Load())
	require.Equal(t, int32(1), ts.refreshCount.Load())
	require.Equal(t, "resp_sub_1", resp.ID)
	require.Equal(t, domain.FinishReasonStop, resp.FinishReason)
	require.Equal(t, 12, resp.Usage.PromptTokens)
	require.Equal(t, 4, resp.Usage.CompletionTokens)
	require.Len(t, resp.Content, 2)
	require.Equal(t, domain.ContentTypeThinking, resp.Content[0].Type)
	require.Equal(t, "plan", resp.Content[0].Thinking)
	require.Equal(t, domain.ContentTypeText, resp.Content[1].Type)
	require.Equal(t, "Hello!", resp.Content[1].Text)

	// 原生 Responses 非流式请求返回 NativeBody，未传 instructions 时自动补默认值
	expectedInstructions = defaultCodexInstructions
	nativeReq, err := converter.DecodeResponsesRequest([]byte(`{"model":"gpt-5.3-codex","input":"Hi","stream":false}`))
	require.NoError(t, err)
	nativeReq.ChannelType = domain.ProtocolResponses
	nativeResp, err := p.Chat(t.Context(), nativeReq)
	require.NoError(t, err)
	require.Contains(t, string(nativeResp.NativeBody), `"resp_sub_1"`)
	require.Equal(t, 16, nativeResp.Usage.TotalTokens)
}

func TestSubscriptionRejectsStoredOperations(t *testing.T) {
	p := NewSubscriptionProvider("https://example.invalid", &stubTokenSource{token: "tok"}, nil, logger.NewNopLogger(), "")

	_, err := p.Chat(t.Context(), &domain.ChatRequest{
		Model:         "gpt-5.3-codex",
		StoreResponse: true,
	})
	require.Error(t, err)
	require.Equal(t, errs.CodeInvalidRequest, errs.GetCode(err))

	_, err = p.ResponseAction(t.Context(), "resp_1", domain.RetrieveResponse)
	require.Error(t, err)
	require.Equal(t, errs.CodeInvalidRequest, errs.GetCode(err))

	_, err = p.ListResponseInputs(t.Context(), "resp_1", domain.InputItemQuery{})
	require.Error(t, err)
	require.Equal(t, errs.CodeInvalidRequest, errs.GetCode(err))
}

func TestSubscriptionListModels(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/models", r.URL.Path)
		require.Equal(t, "0.101.0", r.URL.Query().Get("client_version"))
		require.Equal(t, "Bearer tok_1", r.Header.Get("Authorization"))
		require.Equal(t, "acct_1", r.Header.Get("ChatGPT-Account-Id"))
		require.Equal(t, codexOriginator, r.Header.Get("originator"))
		require.Contains(t, r.Header.Get("User-Agent"), "codex_cli_rs/0.101.0")
		_, _ = w.Write([]byte(`{
			"models": [
				{"slug":"gpt-5.2","visibility":"list","priority":20},
				{"slug":"gpt-5.3-codex","visibility":"list","priority":10},
				{"slug":"internal-hidden","visibility":"hide","priority":1}
			]
		}`))
	}))
	defer upstream.Close()

	p := NewSubscriptionProvider(upstream.URL, &stubTokenSource{token: "tok_1", accountID: "acct_1"}, upstream.Client(), logger.NewNopLogger(), "0.101.0")
	models, err := p.ListModels(t.Context())
	require.NoError(t, err)
	require.Equal(t, []string{"gpt-5.3-codex", "gpt-5.2"}, models)
}
