package metrics

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"ai-gateway/internal/pkg/logger"
)

func TestExecutionAndAttemptMetrics(t *testing.T) {
	meter := New([]string{"model-a"}, 42)
	ctx := WithMeter(context.Background(), meter)
	ctx = Start(ctx, logger.NewNopLogger(), "client-id", "http", "", time.Now())
	execution := Current(ctx)
	execution.Begin(ctx, "openai", "model-a", true, false)
	execution.First()
	meter.HTTP("/v1/responses", http.MethodGet, http.StatusSwitchingProtocols, 5*time.Second, true)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("X-Request-Id", "upstream-id")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = io.WriteString(w, "limited")
	}))
	defer server.Close()

	ctx, attempt := NewAttempt(ctx, "openai", 42, false, false)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, server.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := Do(server.Client(), req)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()
	attempt.Finish("completed")
	execution.Outcome("completed", "completed")
	execution.Finish()
	execution.Finish()

	recorder := httptest.NewRecorder()
	meter.Handler().ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	body := recorder.Body.String()
	for _, want := range []string{
		`aigw_generations_total{mode="online",model="model-a",protocol="openai",reason="completed",result="completed",transport="sse"} 1`,
		`aigw_first_output_seconds_count{model="model-a",protocol="openai",transport="sse"} 1`,
		`aigw_upstream_attempts_total{channel="42",kind="initial",provider="openai",reason="http_error",status="429"} 1`,
		`aigw_upstream_duration_seconds_count{channel="42",provider="openai"} 1`,
		`aigw_websocket_connection_duration_seconds_count{route="/v1/responses"} 1`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("metrics output does not contain %q", want)
		}
	}
}

func TestStartWithoutMeterAndSafeID(t *testing.T) {
	ctx := Start(context.Background(), logger.NewNopLogger(), "request", "websocket", "connection", time.Now())
	execution := Current(ctx)
	execution.Begin(ctx, "responses", "unlisted-model", true, false)
	execution.Outcome("cancelled", "client_cancelled")
	execution.Finish()

	for _, id := range []string{"x", strings.Repeat("a", 128), "client-id:1"} {
		if !SafeID(id) {
			t.Errorf("SafeID(%q) = false, want true", id)
		}
	}
	for _, id := range []string{"", strings.Repeat("a", 129), "contains space", "line\nbreak", "非ascii"} {
		if SafeID(id) {
			t.Errorf("SafeID(%q) = true, want false", id)
		}
	}
}

func TestResendAndSameChannelRetry(t *testing.T) {
	m := New(nil)
	ctx := Start(WithMeter(t.Context(), m), logger.NewNopLogger(), "user-request", "http", "", time.Now())
	x := Current(ctx)
	ctx = x.Begin(ctx, "responses", "not-allowed", false, false)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/expired" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("Request-Id", "last-request")
	}))
	defer srv.Close()
	send := func(ctx context.Context, path string) {
		t.Helper()
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, srv.URL+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		resp, err := Do(srv.Client(), req)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
	}
	first, a := NewAttempt(ctx, "openai", 47, false, false)
	send(first, "/expired")
	send(first, "/refreshed")
	a.Finish("provider_error")
	retry, b := NewAttempt(ctx, "openai", 47, false, true)
	send(retry, "/success")
	b.Finish("completed")
	b.Finish("completed")
	x.Outcome("completed", "completed")
	x.Finish()
	if x.UpstreamID() != "last-request" {
		t.Fatal("missing final request ID")
	}
	rec := httptest.NewRecorder()
	m.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	body := rec.Body.String()
	for _, want := range []string{
		`channel="other",kind="initial",provider="openai",reason="http_error",status="401"} 1`,
		`channel="other",kind="retry",provider="openai",reason="provider_error",status="200"} 1`,
		`channel="other",kind="retry",provider="openai",reason="completed",status="200"} 1`,
		`aigw_upstream_duration_seconds_count{channel="other",provider="openai"} 3`,
		`aigw_generations_total{mode="online",model="other",protocol="responses",reason="completed",result="completed",transport="http"} 1`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %q", want)
		}
	}
}
