package handler

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"ai-gateway/internal/api/http/middleware"
	"ai-gateway/internal/domain"
	"ai-gateway/internal/pkg/logger"
	"ai-gateway/internal/pkg/metrics"
	"ai-gateway/internal/service/chat"
	"ai-gateway/internal/service/gateway"
)

func captureMetrics(m *metrics.Meter) []gin.HandlerFunc {
	l := logger.NewNopLogger()
	return []gin.HandlerFunc{
		func(c *gin.Context) {
			c.Request = c.Request.WithContext(metrics.WithMeter(c.Request.Context(), m))
		},
		middleware.RequestID(), middleware.Logger(l), middleware.Recovery(l),
	}
}

func scrapeMetrics(m *metrics.Meter) string {
	rec := httptest.NewRecorder()
	m.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	return rec.Body.String()
}

func TestGenerationMetrics(t *testing.T) {
	for _, tc := range []struct {
		name, event, result, reason string
	}{
		{"eof", "", "failed", "early_eof"},
		{"cancelled", "response.cancelled", "cancelled", "upstream_cancelled"},
		{"incomplete", "response.incomplete", "incomplete", "incomplete"},
		{"completed", "response.completed", "completed", "completed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := metrics.New([]string{"example"}, 3)
			up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("X-Request-Id", "upstream-private")
				if r.URL.Path == "/responses/input_tokens" {
					_, _ = fmt.Fprint(w, `{"object":"response.input_tokens","input_tokens":5}`)
					return
				}
				_, _ = fmt.Fprint(w, ": heartbeat\n\n")
				if tc.event != "" {
					_, _ = fmt.Fprintf(w, "data: {\"type\":%q,\"response\":{\"id\":\"resp_1\"}}\n\n", tc.event)
				}
			}))
			defer up.Close()
			engine, logs, _ := savedEngine(up.URL, captureMetrics(m)...)
			serveResponse(t, engine, "responses/input_tokens", `{"model":"example","input":"hi"}`, 200)
			require.NotEmpty(t, logs.next(t).ExecutionID)
			before := scrapeMetrics(m)
			require.NotContains(t, before, "aigw_upstream_attempts_total")
			require.NotContains(t, before, "aigw_generations_total")

			id := strings.Repeat("A", 128)
			req := httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(`{"model":"example","input":"hi","stream":true}`))
			req.Header.Set("Authorization", "Bearer client")
			req.Header.Set("X-Request-ID", id)
			w := httptest.NewRecorder()
			engine.ServeHTTP(w, req)
			require.Equal(t, 200, w.Code)
			log := logs.next(t)
			require.Equal(t, id, log.RequestID)
			require.NotEmpty(t, log.ExecutionID)
			require.Equal(t, w.Header().Get("X-Execution-ID"), log.ExecutionID)
			require.Equal(t, "upstream-private", log.UpstreamRequestID)

			body := scrapeMetrics(m)
			require.Contains(t, body, fmt.Sprintf(`aigw_generations_total{mode="online",model="example",protocol="responses",reason="%s",result="%s",transport="sse"} 1`, tc.reason, tc.result))
			require.Contains(t, body, fmt.Sprintf(`aigw_upstream_attempts_total{channel="3",kind="initial",provider="openai",reason="%s",status="200"} 1`, tc.reason))
			require.NotContains(t, body, "aigw_first_output_seconds_count")
			for _, private := range []string{id, log.ExecutionID, log.UpstreamRequestID} {
				require.NotContains(t, body, private)
			}
		})
	}
}

type failingFlush struct{ *httptest.ResponseRecorder }

func (w failingFlush) FlushError() error {
	if w.Body.Len() > 0 {
		return errors.New("final flush failed")
	}
	return nil
}

func TestFinalFlushOverridesStreamSuccess(t *testing.T) {
	m := metrics.New(nil)
	e := gin.New()
	e.Use(captureMetrics(m)...)
	e.POST("/v1/responses", func(c *gin.Context) {
		metrics.Current(c.Request.Context()).Begin(c.Request.Context(), "responses", "unlisted", true, false)
		ch := make(chan domain.StreamDelta, 1)
		ch <- domain.StreamDelta{Type: "done", NativeFrame: []byte("data: done\n\n")}
		close(ch)
		serveSSE(c, ch, func(w *sseWriter) func(domain.StreamDelta) { return w.native(domain.ProtocolResponses) })
	})
	e.ServeHTTP(failingFlush{httptest.NewRecorder()}, httptest.NewRequest(http.MethodPost, "/v1/responses", nil))
	body := scrapeMetrics(m)
	require.Contains(t, body, `reason="write_error",result="failed",transport="sse"} 1`)
	require.Equal(t, 1, strings.Count(body, "aigw_generations_total{"))
	require.Contains(t, body, `aigw_online_requests_total{result="completed"} 0`)
	require.Contains(t, body, `aigw_online_requests_total{result="failed"} 1`)
}

func TestAuthRejectionCountsOnlyAuthentication(t *testing.T) {
	m := metrics.New(nil)
	engine := gin.New()
	engine.Use(captureMetrics(m)...)
	engine.GET("/v1/models", middleware.APIKeyAuth(responseKeys{}, logger.NewNopLogger()), func(c *gin.Context) {
		c.AbortWithStatus(http.StatusForbidden)
	})
	for token, status := range map[string]int{"": http.StatusUnauthorized, "client": http.StatusForbidden} {
		req := httptest.NewRequest(http.MethodGet, "/v1/models", nil)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		engine.ServeHTTP(w, req)
		require.Equal(t, status, w.Code)
	}
	body := scrapeMetrics(m)
	require.Contains(t, body, `aigw_admission_total{decision="rejected",scope="auth"} 1`)
	require.Contains(t, body, `aigw_http_requests_total{method="GET",route="/v1/models",status_class="4xx"} 2`)
	require.NotContains(t, body, "aigw_generations_total")
}

type observationPool struct{ responseGroups }

func (observationPool) ListGroups(context.Context) ([]domain.LoadBalanceGroup, error) {
	return []domain.LoadBalanceGroup{{ID: 1, ModelPattern: "example", Strategy: "failover", Enabled: true}}, nil
}

func (observationPool) GetMembers(context.Context, int64) ([]domain.LoadBalanceMember, error) {
	return []domain.LoadBalanceMember{{ProviderName: "primary", Priority: 1}, {ProviderName: "backup", Priority: 2}}, nil
}

func TestRetryThenFailoverMetrics(t *testing.T) {
	var calls atomic.Int32
	primary := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer primary.Close()
	backup := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Request-Id", "backup-id")
		_, _ = fmt.Fprint(w, `{"id":"msg_1","type":"message","role":"assistant","model":"example","content":[{"type":"text","text":"ok"}],"stop_reason":"end_turn","usage":{"input_tokens":3,"output_tokens":2}}`)
	}))
	defer backup.Close()

	providers := newMemProviderRepo()
	for _, p := range []domain.Provider{
		{Name: "primary", Models: []string{"example"}, Type: domain.ProtocolAnthropic, APIKey: "test", BaseURL: primary.URL, Enabled: true},
		{Name: "backup", Models: []string{"example"}, Type: domain.ProtocolAnthropic, APIKey: "test", BaseURL: backup.URL, Enabled: true},
	} {
		require.NoError(t, providers.Create(t.Context(), &p))
	}
	l := logger.NewNopLogger()
	gw := gateway.NewGatewayService(providers, scheduleRules{}, observationPool{}, l)
	logs := responseLogs{logs: make(chan domain.UsageLog, 4)}
	engine := gin.New()
	m := metrics.New([]string{"example"}, 1, 2)
	engine.Use(captureMetrics(m)...)
	NewOpenAIHandler(gw, chat.NewService(gw, nil, logs, l), responseKeys{}, l).RegisterRoutes(engine)

	serveResponse(t, engine, "chat/completions", `{"model":"example","messages":[{"role":"user","content":"hi"}]}`, http.StatusOK)
	log := logs.next(t)
	require.Equal(t, 1, log.Failovers)
	require.Equal(t, "backup-id", log.UpstreamRequestID)
	require.Equal(t, "backup", log.ChannelName)
	require.Empty(t, logs.logs)
	body := scrapeMetrics(m)
	require.Equal(t, 3, strings.Count(body, "aigw_upstream_attempts_total{"))
	require.Contains(t, body, `aigw_upstream_attempts_total{channel="1",kind="initial",provider="anthropic",reason="http_error",status="502"} 1`)
	require.Contains(t, body, `aigw_upstream_attempts_total{channel="1",kind="retry",provider="anthropic",reason="http_error",status="429"} 1`)
	require.Contains(t, body, `aigw_upstream_attempts_total{channel="2",kind="failover",provider="anthropic",reason="completed",status="200"} 1`)
	require.Equal(t, 1, strings.Count(body, "aigw_generations_total{"))
	require.Contains(t, body, `reason="completed",result="completed",transport="http"} 1`)
	require.Contains(t, body, `aigw_tokens_total{model="example",token_type="output"} 2`)
}
