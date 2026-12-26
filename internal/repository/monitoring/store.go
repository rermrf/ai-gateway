// Package monitoring 只向受信任的监控服务发送固定模板查询。
package monitoring

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sync/errgroup"

	"ai-gateway/config"
	"ai-gateway/internal/domain"
	"ai-gateway/internal/repository/dao"
)

type Store struct {
	db                *dao.MonitoringDAO
	prom, loki, tempo string
	client            *http.Client
}

func New(cfg *config.Config, db *dao.MonitoringDAO) *Store {
	return &Store{
		db:    db,
		prom:  strings.TrimRight(cfg.Monitoring.PrometheusURL, "/"),
		loki:  strings.TrimRight(cfg.Monitoring.LokiURL, "/"),
		tempo: strings.TrimRight(cfg.Monitoring.TempoURL, "/"),
		// 内网监控查询不走推理请求使用的 HTTP_PROXY。
		client: &http.Client{
			Timeout:       4 * time.Second,
			Transport:     &http.Transport{IdleConnTimeout: 90 * time.Second},
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
}

// 对上层只暴露错误类别，不暴露内部地址、查询参数或响应正文。
var (
	ErrDisabled    = errors.New("monitoring source not configured")
	ErrTimeout     = errors.New("monitoring query timed out")
	ErrConnect     = errors.New("monitoring connection failed")
	errUnavailable = errors.New("monitoring source unavailable")
)

func (s *Store) get(ctx context.Context, base, path string, params url.Values, out any) error {
	body, err := s.read(ctx, base, path, params, "application/json")
	if err != nil {
		return err
	}
	if json.Unmarshal(body, out) != nil {
		return errUnavailable
	}
	return nil
}

var errMissing = errors.New("monitoring record not found")

func (s *Store) read(ctx context.Context, base, path string, params url.Values, accept string) ([]byte, error) {
	if base == "" {
		return nil, ErrDisabled
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+path, nil)
	if err != nil || req.URL.User != nil || req.URL.RawQuery != "" || req.URL.Fragment != "" {
		return nil, errUnavailable
	}
	req.URL.RawQuery = params.Encode()
	req.Header.Set("Accept", accept)
	resp, err := s.client.Do(req)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return nil, ErrTimeout
		}
		return nil, ErrConnect
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil, errMissing
	}
	if resp.StatusCode == http.StatusGatewayTimeout || resp.StatusCode == http.StatusRequestTimeout {
		return nil, ErrTimeout
	}
	if resp.StatusCode != http.StatusOK {
		return nil, errUnavailable
	}
	const limit = 2 << 20
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if errors.Is(err, context.DeadlineExceeded) {
		return nil, ErrTimeout
	}
	if err != nil || len(body) > limit {
		return nil, errUnavailable
	}
	return body, nil
}

type Window struct {
	End            time.Time
	Duration, Step time.Duration
}

func (w Window) Start() time.Time { return w.End.Add(-w.Duration) }

type Sample struct {
	Channel int64
	At      int64
	Event   string
	Value   float64
}

type series struct {
	Metric struct {
		Channel, Event, Result string
		TokenType              string `json:"token_type"`
	}
	Value  []json.RawMessage
	Values [][]json.RawMessage
}

func (s *Store) query(ctx context.Context, w Window, expr string, interval bool) ([]Sample, error) {
	return s.samples(ctx, w, expr, interval, true)
}

func (s *Store) samples(ctx context.Context, w Window, expr string, interval, byChannel bool) ([]Sample, error) {
	path := "/api/v1/query"
	unix := func(t time.Time) string { return strconv.FormatInt(t.Unix(), 10) }
	params := url.Values{"query": {expr}, "time": {unix(w.End)}, "timeout": {"3s"}}
	kind := "vector"
	if interval {
		kind = "matrix"
		path += "_range"
		params.Set("start", unix(w.Start().Add(w.Step)))
		params.Set("end", unix(w.End))
		params.Set("step", strconv.Itoa(int(w.Step.Seconds())))
	}
	var res struct {
		Status string
		Data   struct {
			ResultType string
			Result     []series
		}
	}
	if err := s.get(ctx, s.prom, path, params, &res); err != nil {
		return nil, err
	}
	if res.Status != "success" || res.Data.ResultType != kind {
		return nil, errUnavailable
	}
	var out []Sample
	for _, row := range res.Data.Result {
		var id int64
		event := row.Metric.Event
		if byChannel {
			if event == "" {
				event = row.Metric.TokenType
			}
			var err error
			id, err = strconv.ParseInt(row.Metric.Channel, 10, 64)
			if err != nil || id <= 0 {
				continue
			}
		} else if row.Metric.Result != "" {
			event = row.Metric.Result
		} else {
			event = row.Metric.TokenType
		}
		values := row.Values
		if !interval {
			values = [][]json.RawMessage{row.Value}
		}
		for _, pair := range values {
			var at float64
			var raw string
			if len(pair) != 2 || json.Unmarshal(pair[0], &at) != nil || json.Unmarshal(pair[1], &raw) != nil {
				return nil, errUnavailable
			}
			v, err := strconv.ParseFloat(raw, 64)
			if err == nil && !math.IsNaN(v) && !math.IsInf(v, 0) && v >= 0 {
				out = append(out, Sample{id, int64(at), event, v})
			}
		}
	}
	return out, nil
}

// 查询仅接受服务层生成的时长和整数编号，前端不能传入查询表达式。
func (s *Store) Quality(ctx context.Context, w Window, id int64) ([]Sample, error) {
	filter := `job="ai-gateway"`
	size := w.Duration
	if id > 0 {
		filter += fmt.Sprintf(`,channel="%d"`, id)
		// 趋势使用一个额外的抓取间隔，覆盖落在相邻时间段边界两侧的采样点。
		size = w.Step + 15*time.Second
	}
	inc := func(name string) string {
		return fmt.Sprintf(`sum by(channel) (increase(aigw_channel_%s{%s}[%ds]))`, name, filter, int(size.Seconds()))
	}
	event := func(expr, name string) string {
		return fmt.Sprintf(`label_replace((%s), "event", "%s", "channel", ".+")`, expr, name)
	}
	// 每个实例独立处理计数器重置，再按渠道合并。均值按真实样本数加权。
	events := func(selector string) string {
		if id > 0 {
			return fmt.Sprintf(`sum by(channel,event) (rate(aigw_channel_events_total{%s}[%ds])) * %d`, filter, int(size.Seconds()), int(w.Step.Seconds()))
		}
		return fmt.Sprintf(`sum by(channel,event) (increase(aigw_channel_events_total{%s%s}[%ds]))`, filter, selector, int(size.Seconds()))
	}
	performance := event(inc("first_output_seconds_sum")+" / "+inc("first_output_seconds_count")+" * 1000", "firstMs") +
		" or " + event(inc("stream_tokens_total")+" / "+inc("stream_seconds_total"), "speed")
	// 与趋势窗口保持一致。仅读取有效输入与读取量，不对各渠道的百分比做平均。
	cache := fmt.Sprintf(`sum by(channel,token_type) (increase(aigw_channel_tokens_total{%s,token_type=~"cache_input|cache_read"}[%ds]))`, filter, int(size.Seconds()))
	if id == 0 && w.Duration > 24*time.Hour {
		// 64 个渠道、15 秒采样时，单次读取一周的全部序列会超过 Prometheus 默认的 5000 万样本上限。
		const outcomes = `initial|first_success|finished|delivered|failed|switched|recovered|attempt|success|retry|failover`
		queries := []string{events(`,event=~"`+outcomes+`"`) + " or " + cache, events(`,event!~"`+outcomes+`"`) + " or " + performance}
		group, child := errgroup.WithContext(ctx)
		parts := make([][]Sample, len(queries))
		for i, query := range queries {
			group.Go(func() error {
				var err error
				parts[i], err = s.query(child, w, query, false)
				return err
			})
		}
		if err := group.Wait(); err != nil {
			return nil, err
		}
		return append(parts[0], parts[1]...), nil
	}
	expr := events("") + " or " + performance + " or " + cache
	if id > 0 {
		for _, window := range []string{"5h", "7d"} {
			match := filter + `,window="` + window + `"`
			expr += " or " + event(fmt.Sprintf(`max by(channel) (aigw_channel_quota_used_percent{%s} and (aigw_channel_quota_valid_until_seconds{%s} > time()))`, match, match), "quota"+window)
		}
	}
	return s.query(ctx, w, expr, id > 0)
}

type Event struct {
	At          int64   `json:"at"`
	Kind        string  `json:"kind"`
	ExecutionID string  `json:"executionId,omitempty"`
	TraceID     string  `json:"traceId,omitempty"`
	ChannelID   int64   `json:"channelId"`
	PreviousID  int64   `json:"previousId,omitempty"`
	Status      int     `json:"status,omitempty"`
	Attempt     int     `json:"attempt,omitempty"`
	Duration    float64 `json:"durationMs,omitempty"`
	Result      string  `json:"result"`
}

var validID = regexp.MustCompile(`^([0-9a-f]{32}|[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12})$`)

func attemptResult(reason string) string {
	switch reason {
	case "completed", "incomplete", "accepted", "cancelled", "upstream_cancelled", "rejected", "http_error",
		"headers_timeout", "first_output_timeout", "idle_timeout", "timeout", "transport_error", "provider_error",
		"upstream_error", "early_eof", "lease_lost", "downstream_blocked":
		return reason
	}
	return "unknown"
}

// Events 只返回脱敏字段。将刷新记录与推理记录分开查询，防止高流量挤掉低频事件。
func (s *Store) Events(ctx context.Context, w Window, id int64, refresh bool) ([]Event, error) {
	msg := "upstream attempt finished"
	if refresh {
		msg = "oauth refresh finished"
	}
	// 先匹配 JSON 中两个渠道字段共同的后缀，避免对其他渠道逐行解析。
	match := fmt.Sprintf(`channel_id":"%d"`, id)
	query := fmt.Sprintf(`{service_name="ai-gateway"} |= %q |= %q | json | __error__="" | channel_id="%d" or previous_channel_id="%d"`, msg, match, id, id)
	params := url.Values{"query": {query}, "limit": {"40"}, "direction": {"backward"},
		"start": {strconv.FormatInt(w.Start().UnixNano(), 10)}, "end": {strconv.FormatInt(w.End.UnixNano(), 10)}}
	var res struct {
		Status string
		Data   struct {
			Result []struct{ Values [][]json.RawMessage }
		}
	}
	if err := s.get(ctx, s.loki, "/loki/api/v1/query_range", params, &res); err != nil {
		return nil, err
	}
	if res.Status != "success" {
		return nil, errUnavailable
	}
	out := []Event{}
	for _, stream := range res.Data.Result {
		for _, v := range stream.Values {
			var ns, line string
			if len(v) < 2 || json.Unmarshal(v[0], &ns) != nil || json.Unmarshal(v[1], &line) != nil {
				continue
			}
			at, err := strconv.ParseInt(ns, 10, 64)
			if err != nil {
				continue
			}
			var row struct {
				Msg, Kind, Reason, Result string
				Channel                   string  `json:"channel_id"`
				Previous                  string  `json:"previous_channel_id"`
				Execution                 string  `json:"execution_id"`
				Trace                     string  `json:"trace_id"`
				Status                    int     `json:"upstream_status"`
				Attempt                   int     `json:"attempt_no"`
				Duration                  float64 `json:"duration_ms"`
			}
			if json.Unmarshal([]byte(line), &row) != nil || row.Msg != msg {
				continue
			}
			ch, _ := strconv.ParseInt(row.Channel, 10, 64)
			prev, _ := strconv.ParseInt(row.Previous, 10, 64)
			if ch <= 0 || (ch != id && prev != id) {
				continue
			}
			event := Event{At: at / int64(time.Millisecond), ChannelID: ch, PreviousID: prev, Status: row.Status, Attempt: row.Attempt, Duration: row.Duration, Result: attemptResult(row.Reason), Kind: row.Kind}
			if refresh {
				if ch != id || (row.Result != "success" && row.Result != "failed") {
					continue
				}
				event = Event{At: event.At, ChannelID: ch, Kind: "refresh", Result: row.Result, Duration: row.Duration}
			} else if row.Kind != "initial" && row.Kind != "retry" && row.Kind != "failover" {
				continue
			}
			if !refresh && validID.MatchString(row.Execution) {
				event.ExecutionID = row.Execution
			}
			if validID.MatchString(row.Trace) {
				event.TraceID = row.Trace
			}
			out = append(out, event)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].At > out[j].At })
	return out, nil
}

func (s *Store) Models(ctx context.Context, w Window) ([]domain.ModelPerformance, error) {
	return s.db.Models(ctx, w.Start(), w.End)
}

func (s *Store) Requests(ctx context.Context, w Window, id int64) ([]domain.ChannelRequest, error) {
	return s.db.Requests(ctx, id, w.Start(), w.End)
}
