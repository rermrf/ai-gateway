package monitoring

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"ai-gateway/config"
	"ai-gateway/internal/domain"
	"ai-gateway/internal/pkg/logger"
	store "ai-gateway/internal/repository/monitoring"
	"ai-gateway/internal/service/gateway"
	"ai-gateway/internal/service/traffic"
)

type liveGateway struct {
	gateway.GatewayService
	traffic.Reporter
}

func (liveGateway) GlobalRPM(context.Context) domain.Traffic {
	n := int64(7)
	return domain.Traffic{RequestRate: domain.RequestRate{RPM: &n}, Available: true}
}
func (liveGateway) ChannelLoads(context.Context) (map[int64]gateway.ChannelLoad, error) {
	return map[int64]gateway.ChannelLoad{1: {InFlight: 2, SharedInFlight: 3}, 2: {InFlight: 1, SharedInFlight: 3}}, nil
}

func TestLiveAndSummary(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		expr := q.Get("query")
		assert.Contains(t, expr, `job="ai-gateway"`)
		switch {
		case strings.Contains(expr, "aigw_tokens_total"):
			assert.Contains(t, expr, `token_type=~"input|output"`)
			assert.Contains(t, expr, "[1m]")
			_, _ = io.WriteString(w, `{"status":"success","data":{"resultType":"vector","result":[{"metric":{"token_type":"input"},"value":[1200,"15"]},{"metric":{"token_type":"output"},"value":[1200,"0"]}]}}`)
		case r.URL.Path == "/api/v1/query_range":
			assert.Equal(t, "60", q.Get("step"))
			assert.Contains(t, expr, "rate(aigw_online_requests_total")
			assert.Contains(t, expr, "rate(aigw_channel_tokens_total")
			_, _ = fmt.Fprintf(w, `{"status":"success","data":{"resultType":"matrix","result":[{"metric":{"result":"completed"},"values":[[%[1]s,"1.5"]]},{"metric":{"token_type":"cache_read"},"values":[[%[1]s,"0"]]}]}}`, q.Get("end"))
		default:
			assert.Contains(t, expr, "increase(aigw_online_requests_total")
			assert.Contains(t, expr, "increase(aigw_channel_tokens_total")
			assert.Contains(t, expr, `mode="online"`)
			_, _ = io.WriteString(w, `{"status":"success","data":{"resultType":"vector","result":[{"metric":{"result":"completed"},"value":[1200,"9"]},{"metric":{"result":"failed"},"value":[1200,"1"]},{"metric":{"token_type":"cache_input"},"value":[1200,"400"]}]}}`)
		}
	}))
	defer server.Close()
	s := NewService(nil, liveGateway{}, store.New(&config.Config{Monitoring: config.MonitoringConfig{PrometheusURL: server.URL}}, nil), nil, logger.NewNopLogger())
	live := s.Live(t.Context())
	require.EqualValues(t, 7, *live.RPM)
	require.EqualValues(t, 3, *live.InFlight)
	require.EqualValues(t, 15, *live.Input)
	require.Zero(t, *live.Output)
	report, err := s.Summary(t.Context(), "15m")
	require.NoError(t, err)
	require.Len(t, report.Trend, 15)
	require.Empty(t, report.Trend[0].Stats)
	require.Equal(t, 1.5, report.Trend[14].Stats["completed"])
	require.Contains(t, report.Trend[14].Stats, "cache_read")
	require.Equal(t, map[string]float64{"completed": 9, "failed": 1, "cache_input": 400}, report.Totals)
}

func TestAlertCenterProjectionAndRecovery(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/rules":
			assert.Equal(t, "ai-gateway", r.URL.Query().Get("rule_group[]"))
			_, _ = io.WriteString(w, `{"status":"success","data":{"groups":[{"name":"private","rules":[{"type":"alerting","name":"AIGatewayTest"}]},
			{"name":"ai-gateway","rules":[{"name":"AIGatewayChannelSwitchRateHigh","type":"alerting","duration":300,"health":"ok","state":"firing","query":"private",
			"annotations":{"summary":"渠道切换频繁","description":"private"},"labels":{"severity":"warning"},
			"alerts":[{"state":"firing","activeAt":"1970-01-01T00:02:00Z","labels":{"job":"ai-gateway","channel":"1","secret":"private"}},
			{"state":"pending","activeAt":"1970-01-01T00:03:00Z","labels":{"job":"ai-gateway","channel":"2"}},
			{"state":"firing","labels":{"job":"private","channel":"3"}}]}]}]}}`)
		case "/api/v1/query_range":
			assert.Contains(t, r.URL.Query().Get("query"), `alertstate="firing"`)
			_, _ = io.WriteString(w, `{"status":"success","data":{"resultType":"matrix","result":[
			{"metric":{"alertname":"AIGatewayChannelSwitchRateHigh","channel":"1","severity":"warning"},"values":[[30,"1"],[45,"1"],[180,"1"],[195,"1"]]},
			{"metric":{"alertname":"AIGatewayChannelSwitchRateHigh","channel":"2","severity":"warning"},"values":[[75,"1"]]},
			{"metric":{"alertname":"AIGatewayDeleted","channel":"1"},"values":[[75,"1"]]}]}}`)
		default:
			t.Error("unexpected route")
		}
	}))
	defer server.Close()
	s := NewService(nil, nil, store.New(&config.Config{Monitoring: config.MonitoringConfig{PrometheusURL: server.URL}}, nil), nil, logger.NewNopLogger())
	a, err := s.Alerts(t.Context(), "1h")
	require.NoError(t, err)
	require.Len(t, a.Rules, 1)
	require.Len(t, a.Active, 2)
	require.Len(t, a.Resolved, 2)
	require.Equal(t, "2", a.Resolved[0].Target.Channel)
	require.EqualValues(t, 45, a.Resolved[1].Until.Unix())
	require.Equal(t, "pending", a.Active[1].State)
	b, err := json.Marshal(a)
	require.NoError(t, err)
	require.NotContains(t, string(b), "private")
}

func TestAlertHistoryDoesNotInventRecovery(t *testing.T) {
	w := store.Window{End: time.Unix(600, 0), Duration: 600 * time.Second, Step: 15 * time.Second}
	lines := []store.FiringSeries{{Name: "alert", Times: []time.Time{time.Unix(15, 0), time.Unix(30, 0), time.Unix(90, 0)}}}
	require.Empty(t, resolvedAlerts(w, lines, []store.Rule{{Name: "alert", Health: "err"}}, nil))
	events := resolvedAlerts(w, lines, []store.Rule{{Name: "alert", Health: "ok"}}, nil)
	require.Len(t, events, 2)
	require.True(t, events[1].Clipped)
	require.False(t, events[0].Clipped)
}

func TestSummaryDistinguishesDisabledAndEmptyFromFailures(t *testing.T) {
	testServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/query":
			_, _ = io.WriteString(w, `{"status":"success","data":{"resultType":"vector","result":[]}}`)
		case "/api/v1/query_range":
			_, _ = io.WriteString(w, `{"status":"success","data":{"resultType":"matrix","result":[]}}`)
		case "/slow/api/v1/query", "/slow/api/v1/query_range":
			http.Error(w, "private upstream details", http.StatusGatewayTimeout)
		case "/partial/api/v1/query":
			_, _ = io.WriteString(w, `{"status":"success","data":{"resultType":"vector","result":[]}}`)
		default:
			http.Error(w, "private upstream details", http.StatusServiceUnavailable)
		}
	}))
	defer testServer.Close()
	for _, tc := range []struct {
		path, issue   string
		totals, trend bool
	}{
		{"", "disabled", false, false}, {testServer.URL, "", true, true},
		{testServer.URL + "/slow", "timeout", false, false}, {testServer.URL + "/partial", "unavailable", true, false},
	} {
		s := NewService(nil, nil, store.New(&config.Config{Monitoring: config.MonitoringConfig{PrometheusURL: tc.path}}, nil), nil, logger.NewNopLogger())
		got, err := s.Summary(t.Context(), "15m")
		require.NoError(t, err)
		require.Equal(t, tc.issue, got.MetricsIssue)
		require.Equal(t, tc.totals, got.Totals != nil)
		require.Equal(t, tc.trend, got.Trend != nil)
	}
}
