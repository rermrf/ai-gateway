package handler

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"ai-gateway/config"
	"ai-gateway/internal/domain"
	"ai-gateway/internal/pkg/logger"
	"ai-gateway/internal/pkg/metrics"
	"ai-gateway/internal/service/chat"
	"ai-gateway/internal/service/gateway"
)

func timeoutServer(t *testing.T, kind string, ms int, cfg config.HTTPConfig, upstream http.HandlerFunc, handlers ...gin.HandlerFunc) (*httptest.Server, responseLogs) {
	t.Helper()
	srv := httptest.NewServer(upstream)
	t.Cleanup(srv.Close)
	l := logger.NewNopLogger()
	p := domain.Provider{ID: 3, Name: "test", Type: kind, BaseURL: srv.URL, APIKey: "upstream", Models: []string{"upstream-model"}, TimeoutMs: ms, Enabled: true}
	gw := gateway.NewConfiguredGateway(responseProviders{provider: p}, responseRules{}, responseGroups{}, nil, l, &config.Config{HTTP: cfg})
	logs := responseLogs{logs: make(chan domain.UsageLog, 20)}
	svc := chat.NewService(gw, nil, logs, l)
	e := gin.New()
	e.Use(handlers...)
	e.Use(InferenceHTTP(cfg))
	NewOpenAIHandler(gw, svc, responseKeys{}, l).RegisterRoutes(e)
	NewAnthropicHandler(svc, responseKeys{}, l).RegisterRoutes(e)
	server := httptest.NewUnstartedServer(e)
	server.Config.WriteTimeout = cfg.WriteTimeout
	server.Start()
	t.Cleanup(server.Close)
	return server, logs
}

func timedRequest(t *testing.T, ctx context.Context, server *httptest.Server, path, body string) *http.Response {
	t.Helper()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, server.URL+"/v1/"+path, strings.NewReader(body))
	require.NoError(t, err)
	req.Header.Set("Authorization", "Bearer client")
	resp, err := server.Client().Do(req)
	require.NoError(t, err)
	t.Cleanup(func() { _ = resp.Body.Close() })
	return resp
}

func timeoutBody(t *testing.T, resp *http.Response) string {
	t.Helper()
	raw, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	return string(raw)
}

const timedStreamBody = `{"model":"example","input":"hi","messages":[{"role":"user","content":"hi"}],"stream":true}`

// 超时覆盖响应头和非流式响应正文；超时之前未写入 SSE 时仍可返回 504。
func TestProviderDeadline(t *testing.T) {
	for _, tc := range []struct {
		path, body string
		flush      bool
	}{
		{"responses", timedStreamBody, false},
		{"responses/compact", `{"model":"example","input":"hi"}`, true},
		{"responses/input_tokens", `{"model":"example","input":"hi"}`, false},
		{"chat/completions", `{"model":"example","messages":[]}`, false},
	} {
		t.Run(tc.path, func(t *testing.T) {
			closed := make(chan struct{})
			srv, logs := timeoutServer(t, "openai", 120, config.HTTPConfig{WriteTimeout: 50 * time.Millisecond}, func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.Copy(io.Discard, r.Body)
				if tc.flush {
					w.(http.Flusher).Flush()
				}
				select {
				case <-r.Context().Done():
					close(closed)
				case <-time.After(3 * time.Second):
				}
			})
			ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
			defer cancel()
			resp := timedRequest(t, ctx, srv, tc.path, tc.body)
			require.Equal(t, 504, resp.StatusCode)
			require.Contains(t, timeoutBody(t, resp), "provider timeout")
			require.Equal(t, 504, logs.next(t).StatusCode)
			select {
			case <-closed:
			case <-ctx.Done():
				t.Fatal("upstream not cancelled")
			}
		})
	}
}

func TestSSEFirstTokenTimeout(t *testing.T) {
	for _, tc := range []struct{ path, kind string }{
		{"responses", "openai"}, {"chat/completions", "openai"}, {"messages", "anthropic"},
	} {
		t.Run(tc.path, func(t *testing.T) {
			cfg := config.HTTPConfig{FirstTokenTimeout: 200 * time.Millisecond, StreamIdleTimeout: time.Second, SSEHeartbeat: 25 * time.Millisecond}
			m := metrics.New(nil)
			srv, logs := timeoutServer(t, tc.kind, 3000, cfg, func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.Copy(io.Discard, r.Body)
				w.Header().Set("Content-Type", "text/event-stream")
				for range 50 {
					if r.URL.Path == "/responses" {
						_, _ = fmt.Fprint(w, "data: {\"type\":\"response.in_progress\"}\n\n")
					} else {
						_, _ = fmt.Fprint(w, ": ping\n\n")
					}
					w.(http.Flusher).Flush()
					select {
					case <-r.Context().Done():
						return
					case <-time.After(55 * time.Millisecond):
					}
				}
			}, captureMetrics(m)...)
			ctx, cancel := context.WithTimeout(t.Context(), time.Second)
			defer cancel()
			resp := timedRequest(t, ctx, srv, tc.path, timedStreamBody)
			require.Equal(t, 200, resp.StatusCode)
			got := timeoutBody(t, resp)
			require.Contains(t, got, ": keep-alive")
			require.Contains(t, got, "timed out")
			require.NotContains(t, got, "[DONE]")
			log := logs.next(t)
			require.Equal(t, 504, log.StatusCode)
			require.Nil(t, log.FirstTokenMs)
			require.Zero(t, log.OutputTokens)
			body := scrapeMetrics(m)
			require.Contains(t, body, `reason="first_output_timeout",result="failed",transport="sse"} 1`)
			require.NotContains(t, body, "aigw_first_output_seconds_count")
		})
	}
}

func TestSSEIdleTimeout(t *testing.T) {
	m := metrics.New(nil)
	cfg := config.HTTPConfig{FirstTokenTimeout: 3 * time.Second, StreamIdleTimeout: 150 * time.Millisecond, SSEHeartbeat: 25 * time.Millisecond}
	srv, logs := timeoutServer(t, "openai", 3000, cfg, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		_, _ = fmt.Fprint(w, "data: {\"type\":\"response.output_text.delta\",\"delta\":\"ok\"}\n\n")
		w.(http.Flusher).Flush()
		select {
		case <-r.Context().Done():
		case <-time.After(3 * time.Second):
		}
	}, captureMetrics(m)...)
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	got := timeoutBody(t, timedRequest(t, ctx, srv, "responses", timedStreamBody))
	require.Contains(t, got, "response.output_text.delta")
	require.Contains(t, got, `"code":"timeout"`)
	require.NotContains(t, got, "response.completed")
	log := logs.next(t)
	require.NotNil(t, log.FirstTokenMs)
	require.Equal(t, 504, log.StatusCode)
	body := scrapeMetrics(m)
	require.Contains(t, body, `reason="idle_timeout",result="failed",transport="sse"} 1`)
	require.Contains(t, body, `aigw_first_output_seconds_count{model="other",protocol="responses",transport="sse"} 1`)
}

func TestActiveStreamOutlivesProviderAndWriteTimeout(t *testing.T) {
	cfg := config.HTTPConfig{WriteTimeout: 60 * time.Millisecond, SSEHeartbeat: 20 * time.Millisecond}
	srv, logs := timeoutServer(t, "openai", 250, cfg, func(w http.ResponseWriter, r *http.Request) {
		for range 6 {
			_, _ = fmt.Fprint(w, "data: {\"type\":\"response.output_text.delta\",\"delta\":\"x\"}\n\n")
			w.(http.Flusher).Flush()
			time.Sleep(75 * time.Millisecond)
		}
		_, _ = fmt.Fprintf(w, "data: {\"type\":\"response.completed\",\"response\":%s}\n\n", exampleResponse)
	})
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	got := timeoutBody(t, timedRequest(t, ctx, srv, "responses", timedStreamBody))
	require.Equal(t, 6, strings.Count(got, "event: response.output_text.delta"))
	require.Contains(t, got, ": keep-alive")
	require.Contains(t, got, "response.completed")
	log := logs.next(t)
	require.Equal(t, 200, log.StatusCode)
	require.Equal(t, 8, log.OutputTokens)
}

func TestDisconnectCancelsProvider(t *testing.T) {
	closed := make(chan struct{})
	srv, logs := timeoutServer(t, "anthropic", 60000, config.HTTPConfig{}, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		w.(http.Flusher).Flush()
		select {
		case <-r.Context().Done():
			close(closed)
		case <-time.After(4 * time.Second):
		}
	})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	resp := timedRequest(t, ctx, srv, "messages", timedStreamBody)
	cancel()
	_ = resp.Body.Close()
	select {
	case <-closed:
	case <-time.After(2 * time.Second):
		t.Fatal("upstream not cancelled after disconnect")
	}
	require.Equal(t, 499, logs.next(t).StatusCode)
}

func TestResponsesLeaseLoss(t *testing.T) {
	for _, protocol := range []string{domain.ProtocolResponses, domain.ProtocolOpenAI} {
		t.Run(protocol, func(t *testing.T) {
			rec := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(rec)
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)
			ch := make(chan domain.StreamDelta, 1)
			ch <- domain.StreamDelta{Type: "error", LeaseLost: true}
			close(ch)
			streamResponses(c, &domain.ChatRequest{Model: "test", ChannelType: protocol}, ch)
			require.Contains(t, rec.Body.String(), "scheduler_unavailable")
			require.NotContains(t, rec.Body.String(), "response.completed")
		})
	}
}
