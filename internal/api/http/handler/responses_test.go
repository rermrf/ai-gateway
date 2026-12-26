package handler

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"ai-gateway/internal/domain"
	"ai-gateway/internal/pkg/logger"
	"ai-gateway/internal/repository"
	"ai-gateway/internal/service/chat"
	"ai-gateway/internal/service/gateway"
	"ai-gateway/internal/service/usage"
	"ai-gateway/internal/service/wallet"
)

// 仅替换存储与上游 HTTP，测试实际的鉴权、别名路由、转换和用量链路。
type responseProviders struct {
	repository.ProviderRepository
	provider domain.Provider
}

func (p responseProviders) List(context.Context) ([]domain.Provider, error) {
	return []domain.Provider{p.provider}, nil
}

type responseRules struct {
	repository.RoutingRuleRepository
}

func (responseRules) List(context.Context) ([]domain.RoutingRule, error) {
	return []domain.RoutingRule{{Enabled: true, RuleType: "exact", Pattern: "example", ActualModel: "upstream-model", ProviderName: "test"}}, nil
}

type responseGroups struct {
	repository.LoadBalanceRepository
}

func (responseGroups) ListGroups(context.Context) ([]domain.LoadBalanceGroup, error) { return nil, nil }

type responseKeys struct{ policyKeys }

func (responseKeys) ValidateAPIKey(context.Context, string) (*domain.APIKey, error) {
	return &domain.APIKey{ID: 11, UserID: 8, Enabled: true, AllowedModels: []string{"example"}}, nil
}

type responseLogs struct {
	usage.Service
	logs chan domain.UsageLog
}

func (l responseLogs) LogRequest(_ context.Context, log *domain.UsageLog) error {
	l.logs <- *log
	return nil
}

func (l responseLogs) next(t *testing.T) domain.UsageLog {
	t.Helper()
	select {
	case log := <-l.logs:
		return log
	case <-time.After(3 * time.Second):
		t.Fatal("missing usage")
	}
	return domain.UsageLog{}
}

type emptyWallet struct{ wallet.Service }

func (emptyWallet) HasBalance(context.Context, int64) (bool, error) { return false, nil }

func responsesEngine(kind, protocol, base string, walletSvc wallet.Service) (*gin.Engine, responseLogs) {
	l := logger.NewNopLogger()
	p := domain.Provider{ID: 3, Models: []string{"upstream-model"}, Type: kind, OpenAIProtocol: protocol, BaseURL: base, APIKey: "upstream", Name: "test", Enabled: true}
	gw := gateway.NewGatewayService(responseProviders{provider: p}, responseRules{}, responseGroups{}, l)
	logs := responseLogs{logs: make(chan domain.UsageLog, 20)}
	svc := chat.NewService(gw, walletSvc, logs, l)
	engine := gin.New()
	NewOpenAIHandler(gw, svc, responseKeys{}, l).RegisterRoutes(engine)
	NewAnthropicHandler(svc, responseKeys{}, l).RegisterRoutes(engine)
	return engine, logs
}

func serveResponse(t *testing.T, engine *gin.Engine, path, body string, code int) string {
	t.Helper()
	r := httptest.NewRequest(http.MethodPost, "/v1/"+path, strings.NewReader(body))
	r.Header.Set("Authorization", "Bearer client")
	w := httptest.NewRecorder()
	engine.ServeHTTP(w, r)
	require.Equal(t, code, w.Code, w.Body.String())
	return w.Body.String()
}

const exampleResponse = `{"id":"resp_1","object":"response","status":"completed","model":"upstream-model","output":[{"id":"msg_1","type":"message","role":"assistant","content":[{"type":"output_text","text":"hello"}]},{"type":"function_call","id":"fc_a","call_id":"a","name":"weather","arguments":"{}"}],"usage":{"input_tokens":23,"input_tokens_details":{"cached_tokens":4},"output_tokens":8,"output_tokens_details":{"reasoning_tokens":3},"total_tokens":31},"extra_field":true}`

func TestResponsesNative(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/v1/responses", r.URL.Path)
		assert.Equal(t, "Bearer upstream", r.Header.Get("Authorization"))
		data, err := io.ReadAll(r.Body)
		assert.NoError(t, err)
		assert.JSONEq(t, `{"model":"upstream-model","input":[{"role":"user","content":[{"type":"input_image","image_url":"https://example.com/image"}]}],"store":false,"reasoning":{"effort":"high"},"include":["reasoning.encrypted_content"],"tools":[{"type":"web_search"}],"extra":9007199254740993}`, string(data))
		_, _ = fmt.Fprint(w, exampleResponse)
	}))
	defer srv.Close()
	engine, logs := responsesEngine("openai", "", srv.URL+"/v1/", nil)
	got := serveResponse(t, engine, "responses", `{"model":"example","input":[{"role":"user","content":[{"type":"input_image","image_url":"https://example.com/image"}]}],"reasoning":{"effort":"high"},"include":["reasoning.encrypted_content"],"tools":[{"type":"web_search"}],"extra":9007199254740993}`, 200)
	require.JSONEq(t, exampleResponse, got)
	log := logs.next(t)
	require.Equal(t, "responses", log.ClientProtocol)
	require.Equal(t, "responses", log.Provider)
	require.Equal(t, "upstream-model", log.Model)
	require.Equal(t, "high", log.ReasoningEffort)
	require.Equal(t, 23, log.InputTokens)
	require.Equal(t, 8, log.OutputTokens)
	require.Equal(t, 3, *log.ReasoningTokens)
	require.Nil(t, log.DecodeTokensPerSecond)
	require.Equal(t, 4, *log.CachedTokens)
	require.Equal(t, int64(3), log.ChannelID)
}

func TestResponsesErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "sensitive error", http.StatusTooManyRequests)
	}))
	defer srv.Close()
	engine, logs := responsesEngine("openai", "auto", srv.URL, nil)
	const valid = `{"model":"example","input":"hi"}`
	for _, body := range []string{`{}`, `{"model":"example","input":{}}`, `{"model":"example","input":"x","previous_response_id":"../invalid"}`, `{"model":"example","input":[{"type":"item_reference","id":"other"}]}`, `{"model":"example","input":"x","background":true,"store":false}`} {
		serveResponse(t, engine, "responses", body, 400)
	}
	rec := httptest.NewRecorder()
	engine.ServeHTTP(rec, httptest.NewRequest("POST", "/v1/responses", strings.NewReader(valid)))
	require.Equal(t, 401, rec.Code)
	require.NotContains(t, serveResponse(t, engine, "responses", valid, 429), "sensitive")
	require.Equal(t, 429, logs.next(t).StatusCode)
	engine, logs = responsesEngine("openai", "auto", srv.URL, emptyWallet{})
	serveResponse(t, engine, "responses", valid, 402)
	require.Equal(t, 402, logs.next(t).StatusCode)
	engine, _ = responsesEngine("openai", "chat_completions", srv.URL, nil)
	serveResponse(t, engine, "responses", `{"model":"example","input":"hi","tools":[{"type":"web_search"}]}`, 400)
}

func TestResponsesStreamTerminal(t *testing.T) {
	for _, terminal := range []string{"response.completed", "response.incomplete", "response.failed", "error", "truncated"} {
		t.Run(terminal, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "text/event-stream")
				_, _ = fmt.Fprint(w, ": ping\r\n\r\nevent: response.created\r\ndata: {\"type\":\"response.created\",\r\ndata: \"response\":{\"id\":\"resp_1\"}}\r\n\r\n")
				_, _ = fmt.Fprint(w, "data: {\"type\":\"response.output_text.delta\",\"delta\":\"ok\"}\n\n")
				if terminal != "truncated" {
					_, _ = fmt.Fprintf(w, "data: {\"type\":%q,\"response\":%s}\n\n", terminal, exampleResponse)
				}
			}))
			defer srv.Close()
			engine, logs := responsesEngine("openai", "auto", srv.URL, nil)
			got := serveResponse(t, engine, "responses", `{"model":"example","input":"hi","stream":true}`, 200)
			require.Contains(t, got, "response.created")
			require.Contains(t, got, "response.output_text.delta")
			require.NotContains(t, got, "[DONE]")
			log := logs.next(t)
			require.NotNil(t, log.FirstTokenMs)
			if terminal == "response.completed" || terminal == "response.incomplete" {
				require.Contains(t, got, terminal)
				require.Contains(t, got, "extra_field")
				require.Equal(t, 200, log.StatusCode)
				require.Equal(t, 8, log.OutputTokens)
				require.Equal(t, 3, *log.ReasoningTokens)
			} else {
				require.NotContains(t, got, "response.completed")
				require.Contains(t, got, "error")
				require.Equal(t, 502, log.StatusCode)
				if terminal == "truncated" {
					require.Zero(t, log.OutputTokens)
				}
			}
		})
	}
}

func TestResponsesToChatStream(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/chat/completions", r.URL.Path)
		b, _ := io.ReadAll(r.Body)
		assert.JSONEq(t, `{"model":"upstream-model","messages":[{"role":"system","content":"rules"},{"role":"user","content":"hi"}],"stream":true,"stream_options":{"include_usage":true},"tools":[{"type":"function","function":{"name":"weather","strict":true,"parameters":{"type":"object"}}}],"tool_choice":{"type":"function","function":{"name":"weather"}},"parallel_tool_calls":false,"max_tokens":42,"reasoning_effort":"medium"}`, string(b))
		_, _ = fmt.Fprint(w, toolSSE)
	}))
	defer srv.Close()
	engine, logs := responsesEngine("openai", "chat_completions", srv.URL, nil)
	got := serveResponse(t, engine, "responses", `{"model":"example","instructions":"rules","input":"hi","stream":true,"max_output_tokens":42,"reasoning":{"effort":"medium"},"tools":[{"type":"function","name":"weather","strict":true,"parameters":{"type":"object"}}],"tool_choice":{"type":"function","name":"weather"},"parallel_tool_calls":false}`, 200)
	var types []string
	var last map[string]any
	for line := range strings.SplitSeq(got, "\n") {
		if raw, ok := strings.CutPrefix(line, "data:"); ok {
			var e map[string]any
			require.NoError(t, json.Unmarshal([]byte(raw), &e))
			require.Equal(t, float64(len(types)), e["sequence_number"])
			types = append(types, e["type"].(string))
			last = e
		}
	}
	require.Equal(t, "response.created", types[0])
	require.Equal(t, "response.completed", types[len(types)-1])
	require.Contains(t, types, "response.output_text.delta")
	require.Contains(t, types, "response.function_call_arguments.delta")
	output := last["response"].(map[string]any)["output"].([]any)
	require.Len(t, output, 3)
	require.Equal(t, "a", output[1].(map[string]any)["call_id"])
	require.JSONEq(t, `{"city":"上海"}`, output[1].(map[string]any)["arguments"].(string))
	require.Equal(t, "{}", output[2].(map[string]any)["arguments"])
	require.Equal(t, 5, logs.next(t).OutputTokens)
}

func TestResponsesToAnthropic(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/v1/messages", r.URL.Path)
		b, _ := io.ReadAll(r.Body)
		assert.Contains(t, string(b), `"system":"rules"`)
		assert.Contains(t, string(b), `"tool_use_id":"call_1"`)
		assert.Contains(t, string(b), `"input":{}`)
		assert.Contains(t, string(b), `"media_type":"image/png"`)
		_, _ = fmt.Fprint(w, `{"id":"a","model":"upstream-model","stop_reason":"max_tokens","content":[{"type":"text","text":"ok"}],"usage":{"input_tokens":11,"output_tokens":2}}`)
	}))
	defer srv.Close()
	engine, logs := responsesEngine("anthropic", "", srv.URL, nil)
	got := serveResponse(t, engine, "responses", `{"model":"example","input":[{"role":"developer","content":"rules"},{"role":"user","content":[{"type":"input_image","image_url":"data:image/png;base64,AAA="}]},{"type":"function_call","call_id":"call_1","name":"weather","arguments":"{}"},{"type":"function_call_output","call_id":"call_1","output":"sunny"}]}`, 200)
	require.Contains(t, got, `"status":"incomplete"`)
	require.Contains(t, got, `"text":"ok"`)
	require.Contains(t, got, `"total_tokens":13`)
	require.Equal(t, "anthropic", logs.next(t).Provider)
}

func TestResponsesUpstream(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/responses", r.URL.Path)
		b, _ := io.ReadAll(r.Body)
		assert.Contains(t, string(b), `"max_output_tokens":128`)
		assert.Contains(t, string(b), `"instructions":"rules"`)
		assert.Contains(t, string(b), `"input_text"`)
		assert.Contains(t, string(b), `"store":false`)
		_, _ = fmt.Fprint(w, exampleResponse)
	}))
	defer srv.Close()
	engine, logs := responsesEngine("openai", "responses", srv.URL, nil)
	for path, body := range map[string]string{
		"chat/completions": `{"model":"example","messages":[{"role":"system","content":"rules"},{"role":"user","content":"hi"}],"max_completion_tokens":128}`,
		"messages":         `{"model":"example","system":"rules","messages":[{"role":"user","content":"hi"}],"max_tokens":128}`,
	} {
		got := serveResponse(t, engine, path, body, 200)
		require.Contains(t, got, "weather")
		require.Contains(t, got, "hello")
		if path == "messages" {
			require.Contains(t, got, `"input":{}`)
		}
		require.NotContains(t, got, "extra_field")
		require.Equal(t, "responses", logs.next(t).Provider)
	}
}

func TestResponsesUpstreamStreamingTools(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/responses", r.URL.Path)
		w.Header().Set("Content-Type", "text/event-stream")
		for _, ev := range []string{
			`{"type":"response.created","response":{"id":"resp_1"}}`,
			`{"type":"response.output_text.delta","output_index":0,"delta":"查询"}`,
			`{"type":"response.output_item.added","output_index":1,"item":{"type":"function_call","id":"fc_a","call_id":"a","name":"weather","arguments":""}}`,
			`{"type":"response.output_item.added","output_index":2,"item":{"type":"function_call","id":"fc_b","call_id":"b","name":"clock","arguments":""}}`,
			`{"type":"response.function_call_arguments.done","output_index":2,"arguments":"{}"}`,
			`{"type":"response.function_call_arguments.delta","output_index":1,"delta":"{\"city\":"}`,
			`{"type":"response.function_call_arguments.delta","output_index":1,"delta":"\"上海\"}"}`,
			`{"type":"response.function_call_arguments.done","output_index":1,"arguments":"{\"city\":\"上海\"}"}`,
			`{"type":"response.output_item.done","output_index":2,"item":{"type":"function_call","id":"fc_b","call_id":"b","name":"clock","arguments":"{}"}}`,
			`{"type":"response.completed","response":{"status":"completed","usage":{"input_tokens":10,"output_tokens":5,"total_tokens":15}}}`,
		} {
			_, _ = fmt.Fprintf(w, "data: %s\n\n", ev)
		}
	}))
	defer srv.Close()
	engine, logs := responsesEngine("openai", "responses", srv.URL, nil)
	server := httptest.NewServer(engine)
	defer server.Close()
	for _, path := range []string{"chat/completions", "messages"} {
		req, err := http.NewRequest(http.MethodPost, server.URL+"/v1/"+path, strings.NewReader(`{"model":"example","messages":[{"role":"user","content":"hi"}],"stream":true}`))
		require.NoError(t, err)
		req.Header.Set("Authorization", "Bearer client")
		resp, err := server.Client().Do(req)
		require.NoError(t, err)
		body, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		require.NoError(t, resp.Body.Close())
		got := string(body)

		if path == "chat/completions" {
			checkOpenAITools(t, got)
		} else {
			require.Contains(t, got, `"stop_reason":"tool_use"`)
			require.Contains(t, got, `"id":"a"`)
			require.Contains(t, got, `"id":"b"`)
			require.Contains(t, got, `"partial_json":"{}"`)
		}
		require.Equal(t, 5, logs.next(t).OutputTokens)
	}
}
