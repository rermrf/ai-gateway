package tracing

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel/trace"

	"ai-gateway/config"
)

func TestTraceBoundary(t *testing.T) {
	p, err := New(config.TracingConfig{}, nil)
	require.NoError(t, err)
	require.Nil(t, p)
	ctx, span := Server(WithProvider(t.Context(), p), "/v1/models", nil, time.Now())
	require.Empty(t, ID(ctx))
	span.End()
	require.NoError(t, p.Shutdown(ctx))

	invalid := 1.1
	for _, cfg := range []config.TracingConfig{
		{Endpoint: "http://example.org", SampleRatio: &invalid},
		{Endpoint: "http://user:private@example.org"},
		{Endpoint: "http://example.org?token=private"},
		{Endpoint: "file:///local"},
	} {
		_, err = New(cfg, nil)
		require.Error(t, err)
		require.NotContains(t, err.Error(), "private")
	}

	ratio := 0.0
	p, err = New(config.TracingConfig{Endpoint: "http://127.0.0.1:1", SampleRatio: &ratio}, nil)
	require.NoError(t, err)
	defer func() { require.NoError(t, p.Shutdown(context.Background())) }()
	h := http.Header{"Traceparent": {"00-01234567890123456789012345678901-0123456789012345-01"}}
	ctx, span = Server(WithProvider(t.Context(), p), "/v1/models", h, time.Now())
	defer span.End()
	require.NotEqual(t, "01234567890123456789012345678901", ID(ctx))
	require.False(t, span.IsRecording())
	require.Empty(t, Parent(ctx))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://example.org", nil)
	require.NoError(t, err)
	require.Empty(t, Inject(req).Header.Get("Traceparent"))
	require.False(t, trace.SpanContextFromContext(extract(t.Context(), strings.Repeat("x", 55))).IsValid())
}

func TestSlowCollectorDoesNotBlockRequests(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	var seen sync.Once
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen.Do(func() { close(started) })
		<-release
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer server.Close()
	var stop sync.Once
	unblock := func() { stop.Do(func() { close(release) }) }
	defer unblock()
	ratio := 1.0
	failures := make(chan int, 32)
	p, err := New(config.TracingConfig{Endpoint: server.URL, SampleRatio: &ratio}, func(count int, failed bool) {
		if failed {
			failures <- count
		}
	})
	require.NoError(t, err)
	ctx := WithProvider(t.Context(), p)
	emit := func(n int) {
		for range n {
			_, s := Start(ctx, "gateway.test")
			s.End()
		}
	}
	emit(256)
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("missing OTLP request")
	}
	// 超过 2048 的队列上限时，业务线程仍可立即结束。
	done := make(chan struct{})
	go func() { emit(3000); close(done) }()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("OTLP exporter blocked the caller")
	}
	unblock()
	shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	require.NoError(t, p.Shutdown(shutdown))
	require.NotEmpty(t, failures)
}
