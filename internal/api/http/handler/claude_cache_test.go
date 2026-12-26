package handler

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"ai-gateway/config"
	"ai-gateway/internal/domain"
	"ai-gateway/internal/pkg/logger"
	"ai-gateway/internal/service/chat"
	"ai-gateway/internal/service/gateway"
)

type claudeTestOAuth struct{ codexTestOAuth }

func (claudeTestOAuth) AnthropicConfig() config.AnthropicOAuthConfig {
	return config.DefaultConfig().Auth.AnthropicOAuth
}

func claudeEngine(t *testing.T, url string) (*gin.Engine, responseLogs) {
	t.Helper()
	r := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: r.Addr(), MaxRetries: -1})
	t.Cleanup(func() { _ = client.Close() })
	l := logger.NewNopLogger()
	p := domain.Provider{ID: 3, Name: "test", Models: []string{"example"}, Type: domain.ProtocolAnthropic, AuthType: domain.AuthTypeAnthropicOAuth, Enabled: true, BaseURL: url}
	g := gateway.NewManagedGateway(responseProviders{provider: p}, scheduleRules{}, schedulePool{}, claudeTestOAuth{}, nil, l, config.DefaultConfig(), client, nil, nil)
	logs := responseLogs{logs: make(chan domain.UsageLog, 16)}
	svc := chat.NewService(g, nil, logs, l)
	engine := gin.New()
	NewAnthropicHandler(svc, responseKeys{}, l).RegisterRoutes(engine)
	NewOpenAIHandler(g, svc, responseKeys{}, l).RegisterRoutes(engine)
	return engine, logs
}

const claudeCacheUsage = `{"input_tokens":100,"cache_read_input_tokens":8000,"cache_creation":{"ephemeral_5m_input_tokens":1500,"ephemeral_1h_input_tokens":500},"output_tokens":8}`

func claudeSSE(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "text/event-stream")
	_, _ = fmt.Fprintf(w, "data: {\"type\":\"message_start\",\"message\":{\"id\":\"msg_demo\",\"usage\":%s}}\n\n", claudeCacheUsage)
	_, _ = fmt.Fprint(w, `data: {"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"cache_read_input_tokens":0,"cache_creation_input_tokens":0,"output_tokens":8}}

data: {"type":"message_stop"}

`)
}

func TestClaudeOAuthNativeCache(t *testing.T) {
	seen := make(chan string, 8)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Empty(t, r.Header.Get("X-Claude-Code-Session-Id"))
		raw, err := io.ReadAll(r.Body)
		assert.NoError(t, err)
		seen <- string(raw)
		claudeSSE(w)
	}))
	defer server.Close()
	engine, logs := claudeEngine(t, server.URL)
	send := func(session, system, question string) domain.UsageLog {
		t.Helper()
		body := fmt.Sprintf(`{"model":"example","system":[{"type":"text","text":%q,"cache_control":{"type":"ephemeral","ttl":"1h"}}],"metadata":{"user_id":"{\"session_id\":\"body-session\"}"},"max_tokens":16,"stream":true,"messages":[{"role":"user","content":%q}],"cache_control":{"type":"ephemeral"}}`, system, question)
		req := httptest.NewRequest("POST", "/v1/messages", strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer client")
		req.Header.Set("User-Agent", "claude-cli/test")
		if session != "" {
			req.Header.Set("X-Claude-Code-Session-Id", session)
		}
		w := httptest.NewRecorder()
		engine.ServeHTTP(w, req)
		require.Equal(t, 200, w.Code, w.Body.String())
		require.NotEmpty(t, seen)
		require.Equal(t, body, <-seen)
		log := logs.next(t)
		require.Equal(t, 100, log.InputTokens)
		require.Equal(t, 8000, *log.CachedTokens)
		require.Equal(t, 2000, *log.CacheWriteTokens)
		require.Equal(t, 1500, *log.CacheWrite5mTokens)
		require.Equal(t, 500, *log.CacheWrite1hTokens)
		require.EqualValues(t, 10100, log.CacheStats().ContextTokens)
		return log
	}
	require.Equal(t, "first", send("one", "rules", "first").ClaudePrefixStatus)
	second := send("one", "rules", "next")
	require.True(t, second.StickyHit)
	require.Equal(t, "same", second.ClaudePrefixStatus)
	require.Equal(t, "changed", send("one", "other rules", "next").ClaudePrefixStatus)
	require.False(t, send("two", "rules", "first").StickyHit)
	require.False(t, send("", "rules", "first").StickyHit)
	require.True(t, send("", "rules", "second").StickyHit)
}

func TestClaudeOAuthConvertedUsage(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		assert.NoError(t, err)
		assert.Contains(t, string(body), `"cache_control":{"type":"ephemeral","ttl":"5m"}`)
		if strings.Contains(string(body), `"stream":true`) {
			claudeSSE(w)
			return
		}
		_, _ = fmt.Fprintf(w, `{"id":"msg_demo","type":"message","role":"assistant","model":"example","content":[{"type":"text","text":"ok"}],"stop_reason":"end_turn","usage":%s}`, claudeCacheUsage)
	}))
	defer server.Close()
	engine, logs := claudeEngine(t, server.URL)
	for _, tc := range []struct{ path, input, field string }{
		{"chat/completions", `"messages":[{"role":"user","content":"hi"}]`, "prompt_tokens"},
		{"responses", `"input":"hi"`, "input_tokens"},
	} {
		for _, stream := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/%t", tc.path, stream), func(t *testing.T) {
				data := serveResponse(t, engine, tc.path, fmt.Sprintf(`{"model":"example","stream":%t,%s}`, stream, tc.input), 200)
				require.Contains(t, data, `"`+tc.field+`":10100`)
				require.Contains(t, data, `"total_tokens":10108`)
				require.Contains(t, data, `"cached_tokens":8000`)
				entry := logs.next(t)
				require.Equal(t, 100, entry.InputTokens)
				require.EqualValues(t, 10100, entry.CacheStats().ContextTokens)
			})
		}
	}
}

func TestClaudeQuotaRetryAndSharedPause(t *testing.T) {
	for _, window := range []string{"5h-", "7d-", ""} {
		t.Run("unified-"+window, func(t *testing.T) {
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				w.Header().Set("anthropic-ratelimit-unified-"+window+"status", "rejected")
				w.Header().Set("anthropic-ratelimit-unified-"+window+"reset", fmt.Sprint(time.Now().Add(time.Hour).Unix()))
				w.Header().Set("Retry-After", "5")
				w.WriteHeader(429)
				_, _ = fmt.Fprint(w, `{"error":{"message":"private"}}`)
			}))
			defer server.Close()
			engine, logs := claudeEngine(t, server.URL)
			for range 2 {
				r := httptest.NewRequest("POST", "/v1/messages", strings.NewReader(`{"model":"example","messages":[{"role":"user","content":"hi"}]}`))
				r.Header.Set("Authorization", "Bearer client")
				w := httptest.NewRecorder()
				engine.ServeHTTP(w, r)
				require.Equal(t, 429, w.Code)
				require.Contains(t, []string{"3600", "3599", "3598"}, w.Header().Get("Retry-After"))
				require.NotContains(t, w.Body.String(), "private")
				log := logs.next(t)
				require.Contains(t, log.ErrorMessage, "额度已耗尽")
				require.False(t, log.Billable())
			}
			require.EqualValues(t, 1, calls.Load())
		})
	}
}

func TestClaudeInvalidCacheDoesNotContactUpstream(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(500)
	}))
	defer server.Close()
	engine, logs := claudeEngine(t, server.URL)
	for _, fields := range []string{
		`"system":[{"type":"text","text":"rules","cache_control":{"type":"ephemeral"}}],"cache_control":{"type":"ephemeral","ttl":"1h"}`,
		`"system":[{"cache_control":{"type":"ephemeral"}},{"cache_control":{"type":"ephemeral"}},{"cache_control":{"type":"ephemeral"}},{"cache_control":{"type":"ephemeral"}}],"cache_control":{"type":"ephemeral"}`,
	} {
		body := `{"model":"example","messages":[{"role":"user","content":"private"}],"max_tokens":48,` + fields + `}`
		reply := serveResponse(t, engine, "messages", body, 400)
		require.NotContains(t, reply, "private")
		entry := logs.next(t)
		require.False(t, entry.Billable())
	}
	require.Zero(t, calls.Load())
}
