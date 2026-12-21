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

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"ai-gateway/internal/domain"
	"ai-gateway/internal/pkg/logger"
	"ai-gateway/internal/providers"
	"ai-gateway/internal/providers/anthropic"
	"ai-gateway/internal/providers/openai"
	"ai-gateway/internal/service/chat"
	"ai-gateway/internal/service/gateway"
)

// 固定路由到本地模拟上游，保留真实的协议转换和 ChatService 流式结束逻辑。
type toolGateway struct {
	gateway.GatewayService
	provider providers.Provider
}

func (g toolGateway) ChatStream(ctx context.Context, req *domain.ChatRequest) (<-chan domain.StreamDelta, string, error) {
	ch, err := g.provider.ChatStream(ctx, req)
	return ch, g.provider.Name(), err
}

func (g toolGateway) Chat(ctx context.Context, req *domain.ChatRequest) (*domain.ChatResponse, error) {
	return g.provider.Chat(ctx, req)
}

func toolServer(t *testing.T, provider providers.Provider) string {
	t.Helper()
	l := logger.NewNopLogger()
	gw := toolGateway{provider: provider}
	svc := chat.NewService(gw, nil, nil, l)
	engine := gin.New()
	engine.POST("/v1/chat/completions", NewOpenAIHandler(gw, svc, nil, l).ChatCompletions)
	engine.POST("/v1/messages", NewAnthropicHandler(svc, nil, l).Messages)
	server := httptest.NewServer(engine)
	t.Cleanup(server.Close)
	return server.URL
}

func postChat(t *testing.T, endpoint, body string) string {
	t.Helper()
	resp, err := http.Post(endpoint, "application/json", strings.NewReader(body))
	require.NoError(t, err)
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	return string(data)
}

const toolSSE = `data: {"choices":[{"delta":{"content":"查询","tool_calls":[{"index":0,"id":"a","type":"function","function":{"name":"weather","arguments":""}},{"index":1,"id":"b","type":"function","function":{"name":"clock","arguments":"{"}}]}}]}

data: {"choices":[{"delta":{"tool_calls":[{"index":1,"function":{"arguments":"}"}},{"index":0,"function":{"arguments":"{\"city\":"}}]}}]}

data: {"choices":[{"delta":{"tool_calls":[{"index":0,"function":{"arguments":"\"上海\"}"}}]},"finish_reason":"tool_calls"}]}

data: {"choices":[],"usage":{"prompt_tokens":10,"completion_tokens":5,"total_tokens":15}}

data: [DONE]

`

func TestToolStreaming(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, toolSSE)
	}))
	defer upstream.Close()
	base := toolServer(t, openai.NewProvider("test", upstream.URL, upstream.Client(), logger.NewNopLogger()))
	const request = `{"model":"test","stream":true,"messages":[{"role":"user","content":"test"}]}`
	t.Run("OpenAI", func(t *testing.T) {
		body := postChat(t, base+"/v1/chat/completions", request)
		checkOpenAITools(t, body)
		require.Contains(t, body, `"content":"查询"`)
		require.Contains(t, body, `"total_tokens":15`)
	})
	t.Run("Anthropic", func(t *testing.T) {
		body := postChat(t, base+"/v1/messages", request)
		var types, ids, args []string
		var indices []int
		for line := range strings.SplitSeq(body, "\n") {
			raw, ok := strings.CutPrefix(line, "data:")
			if !ok {
				continue
			}
			var e struct {
				Type  string `json:"type"`
				Index *int   `json:"index"`
				Block struct {
					ID string `json:"id"`
				} `json:"content_block"`
				Delta struct {
					Args string `json:"partial_json"`
				} `json:"delta"`
			}
			require.NoError(t, json.Unmarshal([]byte(raw), &e))
			types = append(types, e.Type)
			if e.Index != nil {
				indices = append(indices, *e.Index)
			}
			if e.Block.ID != "" {
				ids = append(ids, e.Block.ID)
			}
			if e.Delta.Args != "" {
				args = append(args, e.Delta.Args)
			}
		}
		require.Equal(t, []string{"message_start", "content_block_start", "content_block_delta", "content_block_stop", "content_block_start", "content_block_delta", "content_block_stop", "content_block_start", "content_block_delta", "content_block_stop", "message_delta", "message_stop"}, types)
		require.Equal(t, []int{0, 0, 0, 1, 1, 1, 2, 2, 2}, indices)
		require.Equal(t, []string{"a", "b"}, ids)
		require.Equal(t, []string{`{"city":"上海"}`, `{}`}, args)
		require.Contains(t, body, `"stop_reason":"tool_use"`)
	})
}

func checkOpenAITools(t *testing.T, body string) {
	t.Helper()
	var id, finish string
	ids, names, args := [2]string{}, [2]string{}, [2]string{}
	require.True(t, strings.HasSuffix(body, "data: [DONE]\n\n"))
	require.Equal(t, 1, strings.Count(body, "data: [DONE]"))
	for line := range strings.SplitSeq(body, "\n") {
		raw, ok := strings.CutPrefix(line, "data: ")
		if !ok || raw == "[DONE]" {
			continue
		}
		require.Empty(t, finish, "received data after finish_reason")
		var chunk struct {
			ID      string `json:"id"`
			Choices []struct {
				Finish string `json:"finish_reason"`
				Delta  struct {
					Calls []struct {
						Index    *int                             `json:"index"`
						ID       string                           `json:"id"`
						Function struct{ Name, Arguments string } `json:"function"`
					} `json:"tool_calls"`
				} `json:"delta"`
			} `json:"choices"`
		}
		require.NoError(t, json.Unmarshal([]byte(raw), &chunk))
		if id == "" {
			id = chunk.ID
		}
		require.NotEmpty(t, id)
		require.Equal(t, id, chunk.ID)
		require.Len(t, chunk.Choices, 1)
		for _, call := range chunk.Choices[0].Delta.Calls {
			require.NotNil(t, call.Index)
			i := *call.Index
			require.Contains(t, []int{0, 1}, i)
			ids[i] += call.ID
			names[i] += call.Function.Name
			args[i] += call.Function.Arguments
		}
		finish = chunk.Choices[0].Finish
	}
	require.Equal(t, "tool_calls", finish)
	require.Equal(t, [2]string{"a", "b"}, ids)
	require.Equal(t, [2]string{"weather", "clock"}, names)
	require.Equal(t, [2]string{`{"city":"上海"}`, `{}`}, args)
}

func TestAnthropicToolsToOpenAI(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `data: {"type":"content_block_start","index":0,"content_block":{"type":"tool_use","id":"a","name":"weather","input":{}}}

data: {"type":"content_block_delta","index":0,"delta":{"type":"input_json_delta","partial_json":"{\"city\":"}}

data: {"type":"content_block_delta","index":0,"delta":{"type":"input_json_delta","partial_json":"\"上海\"}"}}

data: {"type":"content_block_stop","index":0}

data: {"type":"content_block_start","index":1,"content_block":{"type":"tool_use","id":"b","name":"clock","input":{}}}

data: {"type":"content_block_stop","index":1}

data: {"type":"message_delta","delta":{"stop_reason":"tool_use"}}

`)
	}))
	defer upstream.Close()
	base := toolServer(t, anthropic.NewProvider("test", upstream.URL, upstream.Client(), logger.NewNopLogger()))
	checkOpenAITools(t, postChat(t, base+"/v1/chat/completions", `{"model":"test","stream":true}`))
}

func TestToolResults(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Messages []struct {
				Role    string `json:"role"`
				ID      string `json:"tool_call_id"`
				Content string `json:"content"`
			} `json:"messages"`
			Parallel *bool `json:"parallel_tool_calls"`
		}
		assert.NoError(t, json.NewDecoder(r.Body).Decode(&req))
		if assert.Len(t, req.Messages, 2) {
			for i, m := range req.Messages {
				assert.Equal(t, "tool", m.Role)
				assert.Equal(t, []string{"a", "b"}[i], m.ID)
				assert.Equal(t, []string{"sunny\n25°C", "12:00"}[i], m.Content)
			}
		}
		if r.Header.Get("Authorization") == "Bearer openai-test" {
			assert.Equal(t, new(bool), req.Parallel)
		}
		fmt.Fprint(w, `{"choices":[{"finish_reason":"tool_calls","message":{"role":"assistant","tool_calls":[{"type":"function","id":"next","function":{"name":"clock","arguments":"{}"}}]}}]}`)
	}))
	defer upstream.Close()
	for _, tc := range []struct{ path, body, key string }{
		{"/v1/chat/completions", `{"parallel_tool_calls":false,"messages":[{"role":"tool","tool_call_id":"a","content":[{"type":"text","text":"sunny"},{"type":"text","text":"25°C"}]},{"role":"tool","tool_call_id":"b","content":"12:00"}]}`, "openai-test"},
		{"/v1/messages", `{"messages":[{"role":"user","content":[{"type":"tool_result","tool_use_id":"a","content":"sunny\n25°C"},{"type":"tool_result","tool_use_id":"b","content":"12:00"}]}]}`, "anthropic-test"},
	} {
		base := toolServer(t, openai.NewProvider(tc.key, upstream.URL, upstream.Client(), logger.NewNopLogger()))
		body := postChat(t, base+tc.path, tc.body)
		require.Contains(t, body, `"id":"next"`)
		require.Contains(t, body, `"name":"clock"`)
	}
}

func TestOpenAIStreamCompletion(t *testing.T) {
	for _, tc := range []struct {
		name, chunk, content, finish string
	}{
		{
			name:    "plain text and finish together",
			chunk:   `{"choices":[{"delta":{"content":"hello"},"finish_reason":"stop"}]}`,
			content: `"content":"hello"`, finish: "stop",
		},
		{
			name:    "tool completed by DONE marker",
			chunk:   `{"choices":[{"delta":{"tool_calls":[{"index":0,"id":"call","function":{"name":"clock","arguments":"{}"}}]}}]}`,
			content: `"arguments":"{}"`, finish: "tool_calls",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				fmt.Fprintf(w, "data:%s\n\ndata: [DONE]\n\n", tc.chunk)
			}))
			defer upstream.Close()
			base := toolServer(t, openai.NewProvider("test", upstream.URL, upstream.Client(), logger.NewNopLogger()))
			body := postChat(t, base+"/v1/chat/completions", `{"model":"test","stream":true}`)
			chunks := strings.Split(strings.TrimSpace(body), "\n\n")
			require.Len(t, chunks, 3)
			require.Contains(t, chunks[0], tc.content)
			require.Contains(t, chunks[1], `"finish_reason":"`+tc.finish+`"`)
			require.Equal(t, "data: [DONE]", chunks[2])
		})
	}
}
