package handler

import (
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	collector "go.opentelemetry.io/proto/otlp/collector/trace/v1"
	otlp "go.opentelemetry.io/proto/otlp/trace/v1"
	"google.golang.org/protobuf/proto"

	"ai-gateway/config"
	"ai-gateway/internal/pkg/metrics"
	"ai-gateway/internal/pkg/tracing"
)

func TestOTLPGenerationAndBackgroundLinks(t *testing.T) {
	const traceID = "1234567890abcdef1234567890abcdef"
	const parent = "00-" + traceID + "-1234567890abcdef-01"
	var mu sync.Mutex
	var spans []*otlp.Span
	receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/v1/traces", r.URL.Path)
		raw, err := io.ReadAll(r.Body)
		assert.NoError(t, err)
		assert.NotContains(t, string(raw), "private-")
		var batch collector.ExportTraceServiceRequest
		assert.NoError(t, proto.Unmarshal(raw, &batch))
		mu.Lock()
		defer mu.Unlock()
		for _, resource := range batch.ResourceSpans {
			for _, scope := range resource.ScopeSpans {
				spans = append(spans, scope.Spans...)
			}
		}
		w.Header().Set("Content-Type", "application/x-protobuf")
		w.WriteHeader(http.StatusOK)
	}))
	defer receiver.Close()

	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			header := r.Header.Get("traceparent")
			assert.True(t, strings.HasPrefix(header, "00-"+traceID+"-"))
			assert.NotEqual(t, parent, header)
		}
		assert.Empty(t, r.Header.Get("baggage"))
		assert.Empty(t, r.Header.Get("tracestate"))
		if r.URL.Path == "/responses/job" {
			_, _ = fmt.Fprint(w, `{"id":"job","status":"completed","output":[],"usage":{"input_tokens":2,"output_tokens":3}}`)
			return
		}
		_, _ = fmt.Fprint(w, `{"id":"job","status":"queued","usage":null}`)
	}))
	defer up.Close()
	ratio := 1.0
	m := metrics.New(nil)
	provider, err := tracing.New(config.TracingConfig{
		Endpoint: receiver.URL, SampleRatio: &ratio, TrustIncoming: true, PropagateUpstream: true,
	}, m.TraceExported)
	require.NoError(t, err)
	defer func() { _ = provider.Shutdown(t.Context()) }()
	handlers := []gin.HandlerFunc{func(c *gin.Context) {
		c.Request = c.Request.WithContext(tracing.WithProvider(c.Request.Context(), provider))
	}}
	engine, logs, refs := savedEngine(up.URL, append(handlers, captureMetrics(m)...)...)
	req := httptest.NewRequest(http.MethodPost, "/v1/responses?code=private-query", strings.NewReader(`{"model":"example","background":true,"input":"private-prompt"}`))
	req.Header.Set("Authorization", "Bearer private-credential")
	req.Header.Set("X-Request-ID", "private-id")
	req.Header.Set("Traceparent", parent)
	req.Header.Set("Tracestate", "vendor=private-vendor")
	req.Header.Set("Baggage", "value=private-baggage")
	w := httptest.NewRecorder()
	engine.ServeHTTP(w, req)
	require.Equal(t, 200, w.Code)
	require.Equal(t, traceID, w.Header().Get("X-Trace-ID"))
	ref, err := refs.Get(t.Context(), "job", 8, 11)
	require.NoError(t, err)
	require.NotNil(t, ref)
	require.Len(t, ref.TraceParent, 55)
	require.Equal(t, 200, management(engine, "GET", "job", "client").Code)
	require.Equal(t, w.Header().Get("X-Execution-ID"), logs.next(t).ExecutionID)
	require.NoError(t, provider.Shutdown(t.Context()))
	mu.Lock()
	defer mu.Unlock()
	byName := map[string]*otlp.Span{}
	for _, span := range spans {
		byName[span.Name] = span
	}
	for _, name := range []string{"/v1/responses", "gateway.auth", "gateway.generation", "gateway.route", "gateway.admission", "gateway.convert", "gateway.upstream", "gateway.write", "responses.settle"} {
		require.Contains(t, byName, name)
	}
	generation := byName["gateway.generation"]
	var writeResult string
	for _, a := range byName["gateway.write"].Attributes {
		if a.Key == "aigw.result" {
			writeResult = a.Value.GetStringValue()
		}
	}
	require.Equal(t, "written", writeResult)
	require.Equal(t, traceID, hex.EncodeToString(generation.TraceId))
	require.Equal(t, byName["/v1/responses"].SpanId, generation.ParentSpanId)
	require.Equal(t, generation.SpanId, byName["gateway.upstream"].ParentSpanId)
	require.NotEmpty(t, byName["gateway.upstream"].Events)
	require.Equal(t, "response_headers", byName["gateway.upstream"].Events[0].Name)
	settlement := byName["responses.settle"]
	counts := map[string]int64{}
	for _, a := range settlement.Attributes {
		counts[a.Key] = a.Value.GetIntValue()
	}
	require.EqualValues(t, 2, counts["gen_ai.usage.input_tokens"])
	require.EqualValues(t, 3, counts["gen_ai.usage.output_tokens"])
	require.NotEqual(t, generation.TraceId, settlement.TraceId)
	require.Len(t, settlement.Links, 1)
	require.Equal(t, generation.TraceId, settlement.Links[0].TraceId)
	require.Equal(t, generation.SpanId, settlement.Links[0].SpanId)
	require.Contains(t, scrapeMetrics(m), `aigw_trace_export_spans_total{result="success"}`)
}
