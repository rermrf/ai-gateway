package monitoring

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"ai-gateway/config"
)

func TestQualityFixedQueryAndSamples(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		q := r.URL.Query()
		expr := q.Get("query")
		assert.Contains(t, expr, `job="ai-gateway"`)
		assert.Empty(t, r.Header.Get("Authorization"))
		if r.URL.Path == "/api/v1/query_range" {
			assert.Equal(t, "60", q.Get("step"))
			assert.Equal(t, "160", q.Get("start"))
			assert.Contains(t, expr, `channel="9"`)
			assert.Contains(t, expr, "quota_valid_until_seconds")
			assert.Contains(t, expr, `aigw_channel_tokens_total{job="ai-gateway",channel="9",token_type=~"cache_input|cache_read"}`)
			assert.Contains(t, expr, "[75s]")
			_, _ = io.WriteString(w, `{"status":"success","data":{"resultType":"matrix","result":[{"metric":{"channel":"9","event":"speed"},"values":[[160,"NaN"],[220,"+Inf"],[280,"14.5"]]},{"metric":{"channel":"9","token_type":"cache_read"},"values":[[280,"0"]]}]}}`)
			return
		}
		assert.Equal(t, "/api/v1/query", r.URL.Path)
		if strings.Contains(expr, "event!~") {
			_, _ = io.WriteString(w, `{"status":"success","data":{"resultType":"vector","result":[{"metric":{"channel":"9","event":"auth"},"value":[1000,"0"]}]}}`)
			return
		}
		assert.Contains(t, expr, "sum by(channel,event) (increase(")
		_, _ = io.WriteString(w, `{"status":"success","data":{"resultType":"vector","result":[{"metric":{"channel":"9","event":"attempt"},"value":[1000,"3.2"]},{"metric":{"channel":"other","event":"attempt"},"value":[1000,"100"]}]}}`)
	}))
	defer server.Close()
	s := New(&config.Config{Monitoring: config.MonitoringConfig{PrometheusURL: server.URL}}, nil)
	window := Window{End: time.Unix(1000, 0), Duration: 15 * time.Minute, Step: time.Minute}
	got, err := s.Quality(t.Context(), window, 9)
	require.NoError(t, err)
	require.Equal(t, []Sample{{9, 280, "speed", 14.5}, {9, 280, "cache_read", 0}}, got)
	window.Duration = 7 * 24 * time.Hour
	got, err = s.Quality(t.Context(), window, 0)
	require.NoError(t, err)
	require.Equal(t, []Sample{{9, 1000, "attempt", 3.2}, {9, 1000, "auth", 0}}, got)
	require.EqualValues(t, 3, calls.Load())
}

func TestLokiFiltersAndProjection(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/loki/api/v1/query_range", r.URL.Path)
		q := r.URL.Query()
		assert.Equal(t, "40", q.Get("limit"))
		assert.Contains(t, q.Get("query"), `previous_channel_id="9"`)
		lines := [][]string{
			{"15000000", `{"msg":"upstream attempt finished","channel_id":"9","kind":"initial","reason":"http_error","error":"private","execution_id":"private","trace_id":"private","upstream_status":429}`},
			{"16000000", `{"msg":"upstream attempt finished","channel_id":"10","previous_channel_id":"9","kind":"failover","reason":"completed","execution_id":"bbbbaaaa-1234-1234-1234-aaaaaaaaaaaa","upstream_status":200}`},
			{"18000000", `{"msg":"upstream attempt finished","channel_id":"10","kind":"initial","reason":"http_error"}`},
			{"17000000", `{"msg":"oauth refresh finished","channel_id":"9","result":"success","token":"private"}`},
			{"18000000", `{"msg":"oauth refresh finished","channel_id":"9","result":"private"}`},
			{"19000000", `{"msg":"upstream attempt finished","channel_id":"9","kind":"private","reason":"private"}`},
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"status": "success", "data": map[string]any{"result": []any{map[string]any{"values": lines}}}})
	}))
	defer server.Close()
	s := New(&config.Config{Monitoring: config.MonitoringConfig{LokiURL: server.URL}}, nil)
	window := Window{End: time.Now(), Duration: time.Hour}
	events, err := s.Events(t.Context(), window, 9, false)
	require.NoError(t, err)
	require.Len(t, events, 2)
	require.EqualValues(t, 10, events[0].ChannelID)
	require.EqualValues(t, 9, events[0].PreviousID)
	require.NotEmpty(t, events[0].ExecutionID)
	require.Equal(t, 429, events[1].Status)
	b, err := json.Marshal(events)
	require.NoError(t, err)
	require.NotContains(t, string(b), "private")
	refresh, err := s.Events(t.Context(), window, 9, true)
	require.NoError(t, err)
	require.Equal(t, []Event{{At: 17, Kind: "refresh", ChannelID: 9, Result: "success"}}, refresh)
}

func TestMonitoringRejectsRedirectAndMalformedResponse(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/query":
			http.Redirect(w, r, "/redirected", http.StatusFound)
		case "/loki/api/v1/query_range":
			_, _ = io.WriteString(w, `{"status":"success"`)
		default:
			t.Error("unexpected redirect")
		}
	}))
	defer server.Close()
	s := New(&config.Config{Monitoring: config.MonitoringConfig{PrometheusURL: server.URL, LokiURL: server.URL}}, nil)
	window := Window{End: time.Now(), Duration: time.Hour}
	_, err := s.Quality(t.Context(), window, 0)
	require.ErrorIs(t, err, errUnavailable)
	_, err = s.Events(t.Context(), window, 1, false)
	require.ErrorIs(t, err, errUnavailable)
}
