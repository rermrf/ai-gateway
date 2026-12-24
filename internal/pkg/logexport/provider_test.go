package logexport

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	collector "go.opentelemetry.io/proto/otlp/collector/logs/v1"
	"go.uber.org/zap"
	"google.golang.org/protobuf/proto"

	"ai-gateway/internal/pkg/logger"
)

func TestDisabledAndInvalidEndpoint(t *testing.T) {
	p, err := New("", nil)
	require.NoError(t, err)
	require.Nil(t, p)
	require.NoError(t, p.Shutdown(t.Context()))
	for _, raw := range []string{"http://user:private@localhost", "http://localhost?key=private", "file:///private"} {
		_, err := New(raw, nil)
		require.Error(t, err)
		require.NotContains(t, err.Error(), "private")
	}
}

func TestFilteredLogBatch(t *testing.T) {
	const id = "0123456789abcdef0123456789abcdef"
	var mu sync.Mutex
	var lines []map[string]any
	receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/otlp/v1/logs", r.URL.Path)
		raw, err := io.ReadAll(r.Body)
		assert.NoError(t, err)
		assert.NotContains(t, string(raw), "private")
		var batch collector.ExportLogsServiceRequest
		assert.NoError(t, proto.Unmarshal(raw, &batch))
		mu.Lock()
		defer mu.Unlock()
		for _, resource := range batch.ResourceLogs {
			for _, a := range resource.Resource.Attributes {
				assert.Equal(t, "service.name", a.Key)
				assert.Equal(t, "ai-gateway", a.Value.GetStringValue())
			}
			for _, scope := range resource.ScopeLogs {
				for _, record := range scope.LogRecords {
					var line map[string]any
					assert.NoError(t, json.Unmarshal([]byte(record.Body.GetStringValue()), &line))
					assert.Equal(t, line["level"], record.SeverityText)
					lines = append(lines, line)
				}
			}
		}
		w.Header().Set("Content-Type", "application/x-protobuf")
		w.WriteHeader(http.StatusOK)
	}))
	defer receiver.Close()

	count := 0
	p, err := New(receiver.URL, func(n int, failed bool) {
		assert.False(t, failed)
		count += n
	})
	require.NoError(t, err)
	l := logger.NewZapLogger(zap.New(p.Core(zap.InfoLevel))).With(logger.String("trace_id", id), logger.String("password", "private"))
	child := l.With(logger.String("execution_id", "exec-42"), logger.String("request_id", "client-42"))
	child.Info("private message")
	child.Debug("generation finished")
	child.Info("generation finished", logger.Duration("duration", 5*time.Millisecond),
		logger.String("prompt", "private"), logger.String("initial_admin_password", "private"),
		logger.String("stack", "private"), logger.String("method", "private"), logger.Any("provider", map[string]string{"token": "private"}))
	l.Warn("client error", logger.Int("status", 401), logger.String("path", "/v1/models"),
		logger.Error(errors.New("private")), logger.String("request_id", "sk-private"), logger.String("upstream_request_id", "eyJprivate"))
	require.NoError(t, p.Shutdown(t.Context()))
	mu.Lock()
	defer mu.Unlock()
	require.Equal(t, 2, count)
	require.Equal(t, []map[string]any{
		{"msg": "generation finished", "level": "info", "trace_id": id, "execution_id": "exec-42", "request_id": "client-42", "duration_ms": float64(5)},
		{"msg": "client error", "level": "warn", "trace_id": id, "path": "/v1/models", "status": float64(401)},
	}, lines)
}

func TestSlowLokiDoesNotBlock(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	var seen, stop sync.Once
	receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen.Do(func() { close(started) })
		<-release
		http.Error(w, "private receiver error", http.StatusServiceUnavailable)
	}))
	defer receiver.Close()
	unblock := func() { stop.Do(func() { close(release) }) }
	defer unblock()
	var failures int
	p, err := New(receiver.URL, func(n int, failed bool) {
		if failed {
			failures += n
		}
	})
	require.NoError(t, err)
	l := zap.New(p.Core(zap.InfoLevel))
	for range 256 {
		l.Info("request completed")
	}
	select {
	case <-started:
	case <-time.After(4 * time.Second):
		t.Fatal("missing OTLP logs batch")
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for range 3000 {
			l.Info("request completed")
		}
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("blocked while exporting")
	}
	unblock()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	// 若有仍在队列中的批次，Shutdown 会同步返回最后一次导出错误。
	if err := p.Shutdown(ctx); err != nil {
		require.EqualError(t, err, "OTLP log export failed")
	}
	require.Positive(t, failures)
}
