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

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
	"go.uber.org/zap/zaptest/observer"

	"ai-gateway/config"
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
	cleaned, err := sanitizeSubscriptionBody(raw, nil)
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

	// 数组中的系统消息原位改成 developer
	withSystem := []byte(`{
		"model": "gpt-5.3-codex",
		"input": [
			{"type":"message","role":"system","content":"Be concise."},
			{"type":"message","role":"user","content":[{"type":"input_text","text":"hi"}]}
		]
	}`)
	cleaned, err = sanitizeSubscriptionBody(withSystem, nil)
	require.NoError(t, err)
	fields = nil
	require.NoError(t, json.Unmarshal(cleaned, &fields))
	require.Equal(t, "", fields["instructions"])
	require.Len(t, fields["input"].([]any), 2)
	require.Equal(t, map[string]any{"type": "message", "role": "developer", "content": "Be concise."}, fields["input"].([]any)[0])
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
				"data: {\"type\":\"response.completed\",\"response\":{\"id\":\"resp_sub_1\",\"model\":\"gpt-5.3-codex\",\"status\":\"completed\",\"output\":[{\"type\":\"message\",\"content\":[{\"type\":\"output_text\",\"text\":\"Hello!\"}]}],\"usage\":{\"input_tokens\":12,\"output_tokens\":4,\"output_tokens_details\":{\"reasoning_tokens\":2},\"total_tokens\":16}}}\n\n",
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
	require.Equal(t, 2, *resp.Usage.ReasoningTokens)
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
	require.Equal(t, 2, *nativeResp.Usage.ReasoningTokens)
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

func TestEmptyCodexDirectoryDiagnostics(t *testing.T) {
	for _, tc := range []struct {
		name, response string
		count, hidden  int
	}{
		{"empty", `{"models":[]}`, 0, 0},
		{"hidden", `{"models":[{"slug":"private-hidden","visibility":"hide","base_instructions":"private-content"}]}`, 1, 1},
		{"invalid", `{"data":[{"id":"private invalid"}]}`, 1, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				assert.Equal(t, config.DefaultCodexClientVersion, r.URL.Query().Get("client_version"))
				assert.Contains(t, r.UserAgent(), codexOriginator+"/"+config.DefaultCodexClientVersion)
				_, _ = io.WriteString(w, tc.response)
			}))
			defer upstream.Close()
			core, logs := observer.New(zap.WarnLevel)
			p := NewSubscriptionProvider(upstream.URL, &stubTokenSource{token: "private-token", accountID: "private-account"},
				upstream.Client(), logger.NewZapLogger(zap.New(core)), "")
			models, err := p.SubscriptionModels(t.Context())
			require.NoError(t, err)
			require.Empty(t, models)
			require.Equal(t, 1, logs.Len())
			entry := logs.All()[0]
			require.Equal(t, "empty codex model directory", entry.Message)
			fields := entry.ContextMap()
			require.Equal(t, config.DefaultCodexClientVersion, fields["client_version"])
			require.EqualValues(t, tc.count, fields["upstream_count"])
			require.EqualValues(t, tc.hidden, fields["hidden_count"])
			require.EqualValues(t, 0, fields["valid_count"])
			require.NotContains(t, fmt.Sprint(fields), "private")
		})
	}
}

func TestSubscriptionDeveloperPrefix(t *testing.T) {
	clean := func(model, extra, instructions string) (map[string]json.RawMessage, [32]byte) {
		t.Helper()
		body := fmt.Sprintf(`{"model":%q,"instructions":%q,"client_metadata":{"session_id":"original","thread_id":"original","x-codex-turn-state":"bypass","extension":"preserve"},"input":[{"type":"configuration_update"},{"role":"system","content":[{"type":"input_text","text":"fixed"}],"extension":42},{"role":"developer","content":"rules"},{"role":"user","content":"question"}%s]}`, model, instructions, extra)
		route := domain.CodexRouting{SessionID: "scope", ThreadID: "thread", CacheKey: "key"}
		data, err := sanitizeSubscriptionBody([]byte(body), &route)
		require.NoError(t, err)
		var fields map[string]json.RawMessage
		require.NoError(t, json.Unmarshal(data, &fields))
		require.JSONEq(t, `{"session_id":"scope","thread_id":"thread","extension":"preserve"}`, string(fields["client_metadata"]))
		return fields, route.Prefix
	}
	for _, m := range []string{"gpt-6.2-sol", "gpt-6.3-astra"} {
		_, initial := clean(m, "", "")
		fields, continued := clean(m, `,{"type":"function_call_output","call_id":"id","output":"result"},{"role":"developer","content":"later"}`, "  extra  ")
		require.Equal(t, initial, continued)
		require.JSONEq(t, `"  extra  "`, string(fields["instructions"]))
		require.JSONEq(t, `[{"type":"configuration_update"},{"role":"developer","content":[{"type":"input_text","text":"fixed"}],"extension":42},{"role":"developer","content":"rules"},{"role":"user","content":"question"},{"type":"function_call_output","call_id":"id","output":"result"},{"role":"developer","content":"later"}]`, string(fields["input"]))
	}
	raw, err := sanitizeSubscriptionBody([]byte(`{"model":"gpt-6.3-astra","input":[{"type":"additional_tools","role":"developer","tools":[]},{"role":"user","content":"hi"}]}`), nil)
	require.NoError(t, err)
	var fields struct {
		Input        []struct{ Type, Role, Content string }
		Instructions string
	}
	require.NoError(t, json.Unmarshal(raw, &fields))
	require.Len(t, fields.Input, 3)
	require.Equal(t, "additional_tools", fields.Input[0].Type)
	require.Equal(t, "developer", fields.Input[1].Role)
	require.Equal(t, defaultCodexInstructions, fields.Input[1].Content)
	require.Empty(t, fields.Instructions)
}
