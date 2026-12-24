package monitoring

import (
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	collector "go.opentelemetry.io/proto/otlp/collector/trace/v1"
	common "go.opentelemetry.io/proto/otlp/common/v1"
	resource "go.opentelemetry.io/proto/otlp/resource/v1"
	otlp "go.opentelemetry.io/proto/otlp/trace/v1"
	"google.golang.org/protobuf/proto"

	"ai-gateway/config"
	"ai-gateway/internal/errs"
)

const (
	testTrace     = "000123456789abcdef0123456789abcd"
	testExecution = "aaaa0000-1111-2222-3333-444444444444"
)

func TestTraceSearchFixedTemplate(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/api/search", r.URL.Path)
		query := r.URL.Query()
		assert.Equal(t, "50", query.Get("limit"))
		assert.Contains(t, query.Get("q"), `resource.service.name="ai-gateway"`)
		assert.Contains(t, query.Get("q"), `span.aigw.execution_id="`+testExecution+`"`)
		assert.Contains(t, query.Get("q"), "span.aigw.attempts>1")
		_, _ = io.WriteString(w, `{"traces":[{"traceID":"`+strings.TrimLeft(testTrace, "0")+`","spanSets":[{"spans":[
		{"name":"gateway.generation","startTimeUnixNano":"12000000","durationNanos":"4500000","attributes":[
		{"key":"aigw.attempts","value":{"intValue":"2"}},
		{"key":"aigw.execution_id","value":{"stringValue":"`+testExecution+`"}},
		{"key":"gen_ai.request.model","value":{"stringValue":"other"}},
		{"key":"aigw.reason","value":{"stringValue":"private"}}]}]}]}]}`)
	}))
	defer server.Close()
	s := New(&config.Config{Monitoring: config.MonitoringConfig{TempoURL: server.URL}}, nil)
	w := Window{End: time.Now(), Duration: time.Hour}
	rows, err := s.Generations(t.Context(), w, testExecution, "retry")
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.Equal(t, testTrace, rows[0].TraceID)
	require.EqualValues(t, 12, rows[0].At)
	require.EqualValues(t, 2, rows[0].Attempts)
	require.Equal(t, 4.5, rows[0].Duration)
	require.Equal(t, "unknown", rows[0].Reason)
	require.Empty(t, rows[0].Model)
	_, err = s.Generations(t.Context(), w, "invalid", "")
	require.ErrorIs(t, err, errs.ErrInvalidParameter)
}

func TestTimelineProjection(t *testing.T) {
	id, err := hex.DecodeString(testTrace)
	require.NoError(t, err)
	field := func(k, v string) *common.KeyValue {
		return &common.KeyValue{Key: k, Value: &common.AnyValue{Value: &common.AnyValue_StringValue{StringValue: v}}}
	}
	span := func(name, sid, parent string, begin, end uint64) *otlp.Span {
		return &otlp.Span{TraceId: id, SpanId: []byte(sid), ParentSpanId: []byte(parent), Name: name, StartTimeUnixNano: begin * 1e6, EndTimeUnixNano: end * 1e6}
	}
	root := span("/v1/responses", "00000001", "", 100, 150)
	gen := span("gateway.generation", "00000002", "00000001", 110, 150)
	gen.Attributes = []*common.KeyValue{field("aigw.execution_id", testExecution), field("aigw.result", "completed"), field("private", "private")}
	gen.Events = []*otlp.Span_Event{{Name: "first_output", TimeUnixNano: 135e6}}
	up := span("gateway.upstream", "00000003", "00000002", 120, 140)
	up.Attributes = []*common.KeyValue{field("aigw.channel", "9"), field("aigw.kind", "initial"), field("aigw.result", "completed")}
	up.Events = []*otlp.Span_Event{{Name: "response_headers", TimeUnixNano: 125e6}}
	batch := &collector.ExportTraceServiceRequest{ResourceSpans: []*otlp.ResourceSpans{{
		Resource: &resource.Resource{Attributes: []*common.KeyValue{field("service.name", "ai-gateway")}},
		ScopeSpans: []*otlp.ScopeSpans{{Scope: &common.InstrumentationScope{Name: "ai-gateway"}, Spans: []*otlp.Span{
			up, gen, root, span("gateway.auth", "00000004", "00000001", 101, 104),
			span("billing.settle", "00000005", "00000002", 145, 180),
			span("gateway.upstream", "00000006", "00000008", 108, 139),
			span("private", "00000007", "00000002", 110, 130),
		}}},
	}}}
	raw, err := proto.Marshal(batch)
	require.NoError(t, err)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "application/protobuf", r.Header.Get("Accept"))
		if r.URL.Path != "/api/traces/"+testTrace {
			w.WriteHeader(404)
			return
		}
		_, _ = w.Write(raw)
	}))
	defer server.Close()
	s := New(&config.Config{Monitoring: config.MonitoringConfig{TempoURL: server.URL}}, nil)
	got, err := s.Timeline(t.Context(), testTrace, testExecution)
	require.NoError(t, err)
	require.NotNil(t, got)
	require.EqualValues(t, 50, got.Duration)
	require.EqualValues(t, 35, *got.First)
	require.Len(t, got.Stages, 4)
	require.Equal(t, "gateway.auth", got.Stages[0].Name)
	require.Equal(t, "gateway.upstream", got.Stages[2].Name)
	require.EqualValues(t, 20, got.Stages[2].Offset)
	require.EqualValues(t, 5, *got.Stages[2].Headers)
	require.EqualValues(t, 9, got.Stages[2].Channel)
	require.Equal(t, "billing.settle", got.Stages[3].Name)
	b, err := json.Marshal(got)
	require.NoError(t, err)
	require.NotContains(t, string(b), "private")
	require.Nil(t, projectTrace(batch, testTrace, "different"))
	absent, err := s.Timeline(t.Context(), strings.Repeat("c", 32), "")
	require.NoError(t, err)
	require.Nil(t, absent)
	_, err = s.Timeline(t.Context(), "invalid", "")
	require.ErrorIs(t, err, errs.ErrInvalidParameter)
}
