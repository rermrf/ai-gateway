// Package metrics collects process-local gateway telemetry. A registry belongs to one application.
package metrics

import (
	"context"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promauto"
	"github.com/prometheus/client_golang/prometheus/promhttp"

	"ai-gateway/internal/domain"
)

// Meter exposes bounded dimensions only. Request identifiers belong in logs.
type Meter struct {
	registry                    *prometheus.Registry
	models                      map[string]bool
	channelMu                   sync.RWMutex
	channels                    map[int64]bool
	channelEvents, online       *prometheus.CounterVec
	channelTokens, codexCache   *prometheus.CounterVec
	channelFirst                *prometheus.HistogramVec
	streamTokens, streamSeconds *prometheus.CounterVec
	quota, quotaUntil           *prometheus.GaugeVec

	httpRequests, generations, streams    *prometheus.CounterVec
	attempts, admissions, tokens, reports *prometheus.CounterVec
	httpDuration, websocketDuration       *prometheus.HistogramVec
	duration, first, upstream, schedule   *prometheus.HistogramVec

	jobs, items, persist, settle, responses *prometheus.CounterVec
	jobDuration                             *prometheus.HistogramVec
	lastSuccess, enabledAt, interval        *prometheus.GaugeVec
	tasks, age, pending, pendingAge         *prometheus.GaugeVec
	available, updated                      *prometheus.GaugeVec
	dependencies, exports, logExports       *prometheus.CounterVec
	dependencyDuration                      *prometheus.HistogramVec
}

func New(models []string, channels ...int64) *Meter {
	r := prometheus.NewRegistry()
	r.MustRegister(collectors.NewGoCollector(), collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}))
	f := promauto.With(r)
	counter := func(name, help string, labels ...string) *prometheus.CounterVec {
		return f.NewCounterVec(prometheus.CounterOpts{Namespace: "aigw", Name: name, Help: help}, labels)
	}
	gauge := func(name, help string, labels ...string) *prometheus.GaugeVec {
		return f.NewGaugeVec(prometheus.GaugeOpts{Namespace: "aigw", Name: name, Help: help}, labels)
	}
	histogram := func(name, help string, labels ...string) *prometheus.HistogramVec {
		return f.NewHistogramVec(prometheus.HistogramOpts{Namespace: "aigw", Name: name, Help: help,
			Buckets: []float64{.001, .005, .01, .025, .05, .1, .25, .5, 1, 2, 3, 5, 10, 15, 30, 60, 120, 300, 600, 1800}}, labels)
	}
	m := &Meter{registry: r, models: make(map[string]bool), channels: make(map[int64]bool),
		online:        counter("online_requests_total", "Online generations by terminal result, including rejected requests before an upstream call.", "result"),
		codexCache:    counter("codex_cache_requests_total", "Native subscription requests by scoped prefix comparison and validated turn routing, independent of reported cached tokens.", "channel", "prefix", "turn"),
		channelTokens: counter("channel_tokens_total", "Reported context and output tokens on the final channel. Cache reads are a subset of cache input.", "channel", "token_type"),
		channelEvents: counter("channel_events_total", "Online channel events. Generation outcomes belong to the first attempted channel.", "channel", "event"),
		channelFirst:  histogram("channel_first_output_seconds", "Time from the current upstream attempt to first meaningful stream output.", "channel"),
		streamTokens:  counter("channel_stream_tokens_total", "Timed stream output tokens after the first, excluding separately reported reasoning.", "channel"),
		streamSeconds: counter("channel_stream_seconds_total", "Seconds between the first and last matching outputs in timed streams.", "channel"),
		quota:         gauge("channel_quota_used_percent", "Last observed subscription usage.", "channel", "window"),
		quotaUntil:    gauge("channel_quota_valid_until_seconds", "Expiration time of the observed quota.", "channel", "window"),
		dependencies:  counter("dependency_operations_total", "Client operations including Redis pipeline batches and GORM callbacks.", "system", "operation", "result"),
		dependencyDuration: f.NewHistogramVec(prometheus.HistogramOpts{
			Name: "aigw_dependency_duration_seconds", Help: "Client operation duration, including connection waits.",
			Buckets: []float64{.0001, .00025, .0005, .001, .0025, .005, .01, .025, .05, .1, .25, .5, 1, 2.5, 5, 10, 30},
		}, []string{"system", "operation"}),
		logExports:        counter("log_export_records_total", "Log records submitted to the OTLP exporter by batch outcome.", "result"),
		exports:           counter("trace_export_spans_total", "Spans submitted to the OTLP exporter by batch outcome.", "result"),
		httpRequests:      counter("http_requests_total", "Finished HTTP requests by route template.", "route", "method", "status_class"),
		httpDuration:      histogram("http_request_duration_seconds", "HTTP handler time excluding upgraded sockets.", "route", "method"),
		websocketDuration: histogram("websocket_connection_duration_seconds", "WebSocket connection duration.", "route"),
		generations:       counter("generations_total", "Finished online generations or background submissions.", "protocol", "transport", "model", "mode", "result", "reason"),
		duration:          histogram("generation_duration_seconds", "Time through gateway delivery or termination.", "protocol", "transport", "model", "mode"),
		first:             histogram("first_output_seconds", "Time to first effective output observed by Chat.", "protocol", "transport", "model"),
		streams:           counter("stream_terminations_total", "Stream terminal outcome including downstream delivery errors.", "protocol", "transport", "reason"),
		attempts:          counter("upstream_attempts_total", "Inference HTTP calls including resends.", "provider", "channel", "kind", "status", "reason"),
		upstream:          histogram("upstream_duration_seconds", "Duration of upstream inference calls through parsing or stream termination.", "provider", "channel"),
		admissions:        counter("admission_total", "Admission decisions and capacity scans.", "scope", "decision"),
		schedule:          histogram("schedule_duration_seconds", "Time spent on routing, pricing and capacity admission, excluding provider calls."),
		tokens:            counter("tokens_total", "Reported token counts, cache categories can overlap input.", "model", "token_type"),
		reports:           counter("usage_reports_total", "Source of terminal usage information.", "model", "source"),
		jobs:              counter("job_runs_total", "Job runs by terminal outcome.", "task", "result"),
		items:             counter("job_items_total", "Individual work items by outcome.", "task", "result"),
		jobDuration:       histogram("job_duration_seconds", "Wall time of job runs.", "task"),
		interval:          gauge("job_interval_seconds", "Configured interval of enabled jobs.", "task"),
		enabledAt:         gauge("job_enabled_timestamp_seconds", "When this job was enabled on the current instance.", "task"),
		lastSuccess:       gauge("job_last_success_timestamp_seconds", "Last successful job run, zero until first success.", "task"),
		persist:           counter("billing_persist_total", "Result of ordinary billing enqueue.", "result"),
		settle:            counter("billing_settlement_total", "Result of settlement transaction, including no-op.", "path", "result"),
		responses:         counter("responses_finished_total", "Terminal background Responses committed once.", "result"),
		tasks:             gauge("billing_tasks", "Billing tasks by state. Database is shared, spool is local.", "state"),
		age:               gauge("billing_oldest_age_seconds", "Oldest task age, measured from due time for due tasks.", "state"),
		pending:           gauge("responses_pending", "Background responses awaiting settlement.", "state"),
		pendingAge:        gauge("responses_oldest_age_seconds", "Oldest pending age or overdue time.", "state"),
		available:         gauge("snapshot_available", "Whether the last periodic backlog query succeeded.", "source"),
		updated:           gauge("snapshot_timestamp_seconds", "Time of last successful backlog sample.", "source"),
	}
	for _, model := range models {
		if len(m.models) < 64 && model != "" && len(model) <= 128 {
			m.models[model] = true
		}
	}
	m.initChannelTokens("other")
	for _, channel := range channels {
		if channel <= 0 {
			continue
		}
		if len(m.channels) >= 64 {
			break
		}
		m.addChannel(channel)
	}
	// 预置全局终态和词元基线，低流量下的首次失败或首次用量也能进入增量。
	for _, result := range []string{"completed", "failed", "cancelled", "incomplete", "rejected", "accepted"} {
		m.online.WithLabelValues(result)
	}
	for _, kind := range []string{"input", "output"} {
		m.tokens.WithLabelValues("other", kind)
		for model := range m.models {
			m.tokens.WithLabelValues(model, kind)
		}
	}
	m.persist.WithLabelValues("failed")
	m.exports.WithLabelValues("failed")
	m.logExports.WithLabelValues("failed")
	return m
}

func (m *Meter) TraceExported(n int, failed bool) {
	if m == nil {
		return
	}
	countExport(m.exports, n, failed)
}

func (m *Meter) LogsExported(n int, failed bool) {
	if m != nil {
		countExport(m.logExports, n, failed)
	}
}

func countExport(counter *prometheus.CounterVec, n int, failed bool) {
	result := "success"
	if failed {
		result = "failed"
	}
	counter.WithLabelValues(result).Add(float64(n))
}

func (m *Meter) Handler() http.Handler {
	return promhttp.HandlerFor(m.registry, promhttp.HandlerOpts{MaxRequestsInFlight: 4, Timeout: 5 * time.Second})
}

type meterKey struct{}

func WithMeter(ctx context.Context, m *Meter) context.Context {
	if m == nil {
		return ctx
	}
	return context.WithValue(ctx, meterKey{}, m)
}

func From(ctx context.Context) *Meter { m, _ := ctx.Value(meterKey{}).(*Meter); return m }

func (m *Meter) model(name string) string {
	if m != nil && m.models[name] {
		return name
	}
	return "other"
}

func (m *Meter) channel(id int64) string {
	if m == nil {
		return "other"
	}
	m.channelMu.RLock()
	defer m.channelMu.RUnlock()
	if m.channels[id] {
		return strconv.FormatInt(id, 10)
	}
	return "other"
}

func (m *Meter) HTTP(route, method string, status int, elapsed time.Duration, upgraded bool) {
	if m == nil {
		return
	}
	switch method {
	case "GET", "POST", "PUT", "PATCH", "DELETE", "HEAD", "OPTIONS":
	default:
		method = "OTHER"
	}
	m.httpRequests.WithLabelValues(route, method, strconv.Itoa(status/100)+"xx").Inc()
	if upgraded {
		m.websocketDuration.WithLabelValues(route).Observe(elapsed.Seconds())
	} else {
		m.httpDuration.WithLabelValues(route, method).Observe(elapsed.Seconds())
	}
}

func (m *Meter) Admission(scope, decision string) {
	if m != nil {
		m.admissions.WithLabelValues(scope, decision).Inc()
	}
}

func (m *Meter) Scheduled(elapsed time.Duration) {
	if m != nil {
		m.schedule.WithLabelValues().Observe(elapsed.Seconds())
	}
}

func (m *Meter) EnableJob(name string, d time.Duration) {
	if m != nil {
		m.interval.WithLabelValues(name).Set(d.Seconds())
		m.enabledAt.WithLabelValues(name).SetToCurrentTime()
		m.lastSuccess.WithLabelValues(name).Set(0)
	}
}

func (m *Meter) Job(name, result string, d time.Duration) {
	if m == nil {
		return
	}
	m.jobs.WithLabelValues(name, result).Inc()
	m.jobDuration.WithLabelValues(name).Observe(d.Seconds())
	if result == "success" {
		m.lastSuccess.WithLabelValues(name).SetToCurrentTime()
	}
}

func (m *Meter) Item(name, result string) {
	if m != nil {
		m.items.WithLabelValues(name, result).Inc()
	}
}

func (m *Meter) Persist(result string) {
	if m != nil {
		m.persist.WithLabelValues(result).Inc()
	}
}

func (m *Meter) Settled(path, result string) {
	if m != nil {
		m.settle.WithLabelValues(path, result).Inc()
	}
}

func (m *Meter) Response(result string) {
	if m != nil {
		m.responses.WithLabelValues(result).Inc()
	}
}

var tokenTypes = [...]string{"context", "output", "cache_input", "cache_read", "cache_write"}

func (m *Meter) initChannelTokens(channel string) {
	for _, kind := range tokenTypes {
		m.channelTokens.WithLabelValues(channel, kind)
	}
}

func (m *Meter) Usage(log *domain.UsageLog, source string) {
	if m == nil {
		return
	}
	model := m.model(log.Model)
	m.reports.WithLabelValues(model, source).Inc()
	if source != "reported" {
		return
	}
	// 保留原有按模型的上游原始用量，单独记录标准化后的渠道输入。
	value := func(n *int) int {
		if n == nil {
			return 0
		}
		return *n
	}
	raw := [...]int{log.InputTokens, log.OutputTokens, value(log.CachedTokens), value(log.CacheWriteTokens)}
	for i, kind := range []string{"input", "output", "cache_read", "cache_write"} {
		if raw[i] > 0 {
			m.tokens.WithLabelValues(model, kind).Add(float64(raw[i]))
		}
	}
	channel := m.channel(log.ChannelID)
	s := log.CacheStats()
	values := [...]int64{s.ContextTokens, int64(log.OutputTokens), s.CacheInputTokens, s.CacheReadTokens, s.CacheWriteTokens}
	for i, kind := range tokenTypes {
		if values[i] > 0 {
			m.channelTokens.WithLabelValues(channel, kind).Add(float64(values[i]))
		}
	}
}

// Snapshot is refreshed off the request and scrape paths. Failed samples disappear instead of turning into zero.
func (m *Meter) Snapshot(source string, ok bool) {
	if !ok {
		m.available.WithLabelValues(source).Set(0)
		return
	}
	m.available.WithLabelValues(source).Set(1)
	m.updated.WithLabelValues(source).SetToCurrentTime()
}

func (m *Meter) Backlog(responses bool, state string, count int64, age time.Duration, ok bool) {
	counts, ages := m.tasks, m.age
	if responses {
		counts, ages = m.pending, m.pendingAge
	}
	if !ok {
		counts.DeleteLabelValues(state)
		ages.DeleteLabelValues(state)
		return
	}
	counts.WithLabelValues(state).Set(float64(count))
	ages.WithLabelValues(state).Set(max(0, age.Seconds()))
}
