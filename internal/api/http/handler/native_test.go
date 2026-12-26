package handler

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 原生与跨协议共用真实路由、计费和超时处理。刻意使用统一消息无法完整表示的字段。
func TestNativeJSONPreservesExtensions(t *testing.T) {
	for _, tc := range []struct{ kind, path, input, output string }{
		{"openai", "chat/completions",
			`{"model":"example","messages":[{"role":"developer","content":"rules"},{"role":"user","content":[{"type":"input_audio","input_audio":{"data":"YQ==","format":"wav"}}]}],"n":2,"logprobs":true,"max_completion_tokens":80,"reasoning_effort":"high","stop":"end","extra":9007199254740993}`,
			`{ "id":"chatcmpl_up","choices":[{"index":0,"message":{"role":"assistant","content":"a","audio":{"id":"audio_1"}}},{"index":1,"message":{"refusal":"no"},"logprobs":{"content":[]}}],"system_fingerprint":"abc","usage":{"prompt_tokens":42,"completion_tokens":7,"completion_tokens_details":{"reasoning_tokens":0},"prompt_tokens_details":{"cached_tokens":12}},"extra":9007199254740993 }`},
		{"anthropic", "messages",
			`{"model":"example","max_tokens":64,"system":[{"type":"text","text":"rules","cache_control":{"type":"ephemeral"}}],"messages":[{"role":"user","content":[{"type":"document","source":{"type":"text","data":"abc"}}]}],"thinking":{"type":"adaptive"},"output_config":{"effort":"high"},"extra":9007199254740993}`,
			`{ "model":"upstream-model","type":"message","id":"msg_1","content":[{"type":"thinking","signature":"signed","thinking":"summary"},{"type":"text","text":"ok","citations":[{"type":"web_search_result_location"}]}],"usage":{"input_tokens":42,"output_tokens":7,"cache_read_input_tokens":12,"cache_creation_input_tokens":6},"extra":9007199254740993 }`},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				wantPath := "/chat/completions"
				if tc.kind == "anthropic" {
					wantPath = "/v1/messages"
					assert.Equal(t, "upstream", r.Header.Get("x-api-key"))
					assert.Empty(t, r.Header.Get("Authorization"))
					assert.Equal(t, "2023-06-01", r.Header.Get("anthropic-version"))
					assert.Equal(t, "feature-a,feature-b", r.Header.Get("anthropic-beta"))
					assert.Empty(t, r.Header.Get("openai-beta"))
				} else {
					assert.Equal(t, "Bearer upstream", r.Header.Get("Authorization"))
					assert.Equal(t, "feature-c", r.Header.Get("openai-beta"))
					assert.Empty(t, r.Header.Get("x-api-key"))
					assert.Empty(t, r.Header.Get("anthropic-beta"))
				}
				assert.Equal(t, wantPath, r.URL.Path)
				assert.Empty(t, r.Header.Get("Cookie"))
				b, err := io.ReadAll(r.Body)
				assert.NoError(t, err)
				assert.JSONEq(t, strings.Replace(tc.input, "example", "upstream-model", 1), string(b))
				assert.Contains(t, string(b), "9007199254740993")
				_, _ = io.WriteString(w, tc.output)
			}))
			defer srv.Close()
			engine, logs := responsesEngine(tc.kind, "auto", srv.URL, nil)
			r := httptest.NewRequest(http.MethodPost, "/v1/"+tc.path, strings.NewReader(tc.input))
			r.Header.Set("Authorization", "Bearer client")
			r.Header.Set("x-api-key", "client")
			r.Header.Set("Cookie", "test=value")
			r.Header.Set("anthropic-version", "2023-06-01")
			r.Header.Add("anthropic-beta", "feature-a")
			r.Header.Add("anthropic-beta", "feature-b")
			r.Header.Set("openai-beta", "feature-c")
			w := httptest.NewRecorder()
			engine.ServeHTTP(w, r)
			require.Equal(t, 200, w.Code)
			require.Equal(t, tc.output, w.Body.String())
			log := logs.next(t)
			require.Equal(t, tc.kind, log.ClientProtocol)
			require.Equal(t, tc.kind, log.Provider)
			require.Equal(t, "high", log.ReasoningEffort)
			require.Equal(t, 42, log.InputTokens)
			require.Equal(t, 7, log.OutputTokens)
			require.True(t, *log.OutputTokensReported)
			require.Nil(t, log.DecodeTokensPerSecond)
			require.Equal(t, 12, *log.CachedTokens)
			if tc.kind == "anthropic" {
				require.Nil(t, log.ReasoningTokens)
				require.Equal(t, "adaptive", log.ThinkingMode)
				require.Equal(t, 6, *log.CacheWriteTokens)
			} else {
				require.NotNil(t, log.ReasoningTokens)
				require.Zero(t, *log.ReasoningTokens)
			}
		})
	}
}

func TestNativeStreams(t *testing.T) {
	for _, tc := range []struct{ kind, path, body, stream string }{
		{"openai", "chat/completions", `{"model":"example","messages":[],"stream":true,"stream_options":{"include_usage":false,"include_obfuscation":true},"n":2}`,
			`id: 21
data: {"id":"up","choices":[{"index":0,"delta":{"content":"<hello>"},"finish_reason":"stop"},{"index":1,"delta":{"tool_calls":[{"id":"a","index":0,"type":"custom"}]}}]}

data: {"id":"up","choices":[{"index":1,"delta":{},"finish_reason":"tool_calls"}],"vendor":true}

data: {"id":"up","choices":[],"usage":{"prompt_tokens":33,"completion_tokens":5,"prompt_tokens_details":{"cached_tokens":4}}}

data: [DONE]

`},
		{"anthropic", "messages", `{"model":"example","stream":true,"messages":[],"max_tokens":128}`,
			`event: message_start
data: {"type":"message_start","message":{"id":"msg_1","usage":{"input_tokens":33,"output_tokens":1,"cache_read_input_tokens":4,"cache_creation_input_tokens":6}}}

event: ping
data: {"type":"ping"}

event: content_block_delta
data: {"type":"content_block_delta","index":2,"delta":{"type":"signature_delta","signature":"opaque"}}

event: message_delta
data: {"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":5}}

event: message_stop
data: {"type":"message_stop","vendor":true}

`},
		{"openai", "responses", `{"model":"example","input":"hi","stream":true}`,
			`event: response.output_text.delta
id: 5
retry: 1000
data: {"type":"response.output_text.delta",
data: "delta":"<raw>&","vendor":9007199254740993}

event: response.completed
data: {"type":"response.completed","response":{"id":"resp_1","usage":{"input_tokens":33,"output_tokens":5,"input_tokens_details":{"cached_tokens":4}}}}

`},
	} {
		t.Run(tc.path, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var fields map[string]json.RawMessage
				assert.NoError(t, json.NewDecoder(r.Body).Decode(&fields))
				assert.Equal(t, `"upstream-model"`, string(fields["model"]))
				if tc.path == "chat/completions" {
					assert.JSONEq(t, `{"include_usage":true,"include_obfuscation":true}`, string(fields["stream_options"]))
					assert.Equal(t, "2", string(fields["n"]))
				}
				w.Header().Set("Content-Type", "text/event-stream")
				_, _ = io.WriteString(w, tc.stream)
			}))
			defer srv.Close()
			engine, logs := responsesEngine(tc.kind, "auto", srv.URL, nil)
			require.Equal(t, tc.stream, serveResponse(t, engine, tc.path, tc.body, 200))
			log := logs.next(t)
			require.Equal(t, log.ClientProtocol, log.Provider)
			require.NotNil(t, log.FirstTokenMs)
			require.Equal(t, 33, log.InputTokens)
			require.Equal(t, 5, log.OutputTokens)
			require.True(t, *log.OutputTokensReported)
			require.Equal(t, 4, *log.CachedTokens)
			if tc.kind == "anthropic" {
				require.Equal(t, 6, *log.CacheWriteTokens)
			}
			require.Empty(t, logs.logs)
		})
	}
}

func TestNativeFailures(t *testing.T) {
	for _, tc := range []struct{ kind, path string }{{"openai", "chat/completions"}, {"anthropic", "messages"}, {"openai", "responses"}} {
		t.Run(tc.path, func(t *testing.T) {
			var calls atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if calls.Add(1) == 1 {
					http.Error(w, "private", http.StatusTooManyRequests)
					return
				}
				w.Header().Set("Content-Type", "text/event-stream")
				_, _ = fmt.Fprint(w, "event: error\ndata: {\"type\":\"error\",\"error\":{\"message\":\"private\"}}\n\n")
			}))
			defer srv.Close()
			engine, logs := responsesEngine(tc.kind, "auto", srv.URL, nil)
			got := serveResponse(t, engine, tc.path, `{"model":"example","messages":[],"input":"hi"}`, 429)
			require.NotContains(t, got, "private")
			require.Equal(t, 429, logs.next(t).StatusCode)
			// 429 会让当前渠道进入冷却。使用独立网关验证后续 SSE 错误脱敏。
			engine, logs = responsesEngine(tc.kind, "auto", srv.URL, nil)
			got = serveResponse(t, engine, tc.path, timedStreamBody, 200)
			require.Contains(t, got, "error")
			require.NotContains(t, got, "private")
			require.NotContains(t, got, "[DONE]")
			require.Equal(t, 502, logs.next(t).StatusCode)
			require.Equal(t, int32(2), calls.Load())
		})
	}
}

func TestNativeRoutingGuards(t *testing.T) {
	for _, tc := range []struct{ kind, path string }{{"openai", "chat/completions"}, {"anthropic", "messages"}, {"openai", "responses"}} {
		t.Run(tc.path, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				t.Error("request should be rejected before reaching the provider")
			}))
			defer srv.Close()
			engine, _ := responsesEngine(tc.kind, "auto", srv.URL, emptyWallet{})
			serveResponse(t, engine, tc.path, `{"model":"forbidden","input":"hi","messages":[]}`, 403)
			serveResponse(t, engine, tc.path, `{"model":"example","input":"hi","messages":[]}`, 402)
			serveResponse(t, engine, tc.path, `{"model":"example","model":"other","input":"hi","messages":[]}`, 400)
			serveResponse(t, engine, tc.path, timedStreamBody, 402)
		})
	}
}

func TestNativeTruncatedStreams(t *testing.T) {
	for _, tc := range []struct{ kind, path, data string }{
		{"openai", "chat/completions", `{"choices":[{"delta":{"content":"hello"}}]}`},
		{"anthropic", "messages", `{"type":"message_start","message":{"usage":{"input_tokens":4}}}`},
		{"openai", "responses", `{"type":"response.created","response":{"id":"resp_1"}}`},
	} {
		t.Run(tc.path, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = fmt.Fprintf(w, "data: %s\n\n", tc.data)
			}))
			defer srv.Close()
			engine, logs := responsesEngine(tc.kind, "auto", srv.URL, nil)
			got := serveResponse(t, engine, tc.path, timedStreamBody, 200)
			require.Contains(t, got, "error")
			require.NotContains(t, got, "[DONE]")
			require.Equal(t, 502, logs.next(t).StatusCode)
		})
	}
}
