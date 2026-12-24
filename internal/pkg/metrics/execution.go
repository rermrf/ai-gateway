package metrics

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/google/uuid"
	"go.opentelemetry.io/otel/attribute"
	semconv "go.opentelemetry.io/otel/semconv/v1.39.0"
	"go.opentelemetry.io/otel/trace"

	"ai-gateway/internal/pkg/logger"
	"ai-gateway/internal/pkg/tracing"
)

type executionKey struct{}

// Execution lives until the handler finishes writing. The Chat producer and the
// downstream writer can finish in either order during cancellation.
type Execution struct {
	meter *Meter
	span  trace.Span
	log   logger.Logger
	id    string
	start time.Time

	mu                                sync.Mutex
	transport, protocol, model, mode  string
	result, reason, upstreamID        string
	calls                             int
	firstChannel, lastChannel, lastID string
	switched                          bool
	attemptStart, firstAt             time.Time
	finished, firstSeen               bool
}

func Start(ctx context.Context, l logger.Logger, requestID, transport, connection string, start time.Time) context.Context {
	id := uuid.NewString()
	l = l.With(logger.String("execution_id", id), logger.String("request_id", requestID))
	l = tracing.Logger(ctx, l)
	if connection != "" {
		l = l.With(logger.String("connection_id", connection))
	}
	return context.WithValue(ctx, executionKey{}, &Execution{meter: From(ctx), log: l, id: id, transport: transport, start: start})
}

func Current(ctx context.Context) *Execution {
	x, _ := ctx.Value(executionKey{}).(*Execution)
	return x
}

func (x *Execution) ID() string {
	if x == nil {
		return ""
	}
	return x.id
}

func (x *Execution) UpstreamID() string {
	if x == nil {
		return ""
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	return x.upstreamID
}

func (x *Execution) Begin(ctx context.Context, protocol, model string, stream, background bool) context.Context {
	if x == nil {
		return ctx
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	x.protocol = protocol
	x.model = x.meter.model(model)
	if stream && x.transport == "http" {
		x.transport = "sse"
	}
	x.mode = "online"
	if background {
		x.mode = "background"
	}
	ctx, x.span = tracing.Start(ctx, "gateway.generation", trace.WithAttributes(
		attribute.String("aigw.execution_id", x.id), attribute.String("aigw.protocol", x.protocol),
		attribute.String("aigw.transport", x.transport), attribute.String("aigw.mode", x.mode),
		semconv.GenAIRequestModel(x.model)))
	return ctx
}

func (x *Execution) First() {
	if x == nil {
		return
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.firstSeen || x.finished || x.mode == "" {
		return
	}
	x.firstSeen = true
	x.firstAt = time.Now()
	if x.meter != nil && x.mode == "online" && x.lastChannel != "other" && !x.attemptStart.IsZero() {
		x.meter.channelFirst.WithLabelValues(x.lastChannel).Observe(x.firstAt.Sub(x.attemptStart).Seconds())
	}
	x.span.AddEvent("first_output")
	if x.meter != nil {
		x.meter.first.WithLabelValues(x.protocol, x.transport, x.model).Observe(time.Since(x.start).Seconds())
	}
}

func (x *Execution) Outcome(result, reason string) {
	if x == nil {
		return
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	if !x.finished {
		x.result, x.reason = result, reason
	}
}

func (x *Execution) Finish() {
	if x == nil {
		return
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.finished || x.mode == "" {
		return
	}
	x.finished = true
	if x.mode == "background" && (x.result == "completed" || x.result == "incomplete") {
		// 提交与后台执行分别计数。后台终态只在幂等结算提交后计入。
		x.result, x.reason = "accepted", "accepted"
	}
	if x.result == "" {
		x.result, x.reason = "failed", "missing_terminal"
	}
	elapsed := time.Since(x.start)
	if m := x.meter; m != nil {
		if x.mode == "online" {
			m.online.WithLabelValues(x.result).Inc()
		}
		x.recordDelivery(m)
		m.generations.WithLabelValues(x.protocol, x.transport, x.model, x.mode, x.result, x.reason).Inc()
		m.duration.WithLabelValues(x.protocol, x.transport, x.model, x.mode).Observe(elapsed.Seconds())
		if x.transport != "http" {
			m.streams.WithLabelValues(x.protocol, x.transport, x.reason).Inc()
		}
	}
	x.span.SetAttributes(attribute.Int("aigw.attempts", x.calls), attribute.String("aigw.reason", x.reason))
	tracing.End(x.span, x.result, x.result == "failed")
	x.log.Info("generation finished",
		logger.String("protocol", x.protocol), logger.String("transport", x.transport),
		logger.String("mode", x.mode), logger.String("result", x.result), logger.String("reason", x.reason),
		logger.Int("attempts", x.calls), logger.Duration("duration", elapsed))
}

// SafeID accepts bounded, printable identifiers for headers and structured logs.
func SafeID(id string) bool {
	if len(id) == 0 || len(id) > 128 {
		return false
	}
	for _, c := range id {
		if c < 33 || c > 126 {
			return false
		}
	}
	return true
}

type attemptKey struct{}
type Attempt struct {
	online                               bool
	span                                 trace.Span
	x                                    *Execution
	provider, channel, logChannel, kind  string
	start                                time.Time
	status                               int
	number                               int
	upstreamID, transportError, previous string
}

// Attempt groups one provider call and any OAuth resends. Only inference
// requests explicitly sent through Do are counted. Finish runs in the consumer
// of the last response, after Do has returned.
func NewAttempt(ctx context.Context, provider string, channel int64, failover, retry bool) (context.Context, *Attempt) {
	x := Current(ctx)
	if x == nil {
		return ctx, nil
	}
	// HTTP 请求也可能只是输入计数或管理操作。只有 Chat 调用 Begin 后才采集推理尝试。
	x.mu.Lock()
	active := x.mode != "" && !x.finished
	online := x.mode == "online"
	x.mu.Unlock()
	if !active {
		return ctx, nil
	}
	kind := "initial"
	if retry {
		kind = "retry"
	} else if failover {
		kind = "failover"
	}
	a := &Attempt{x: x, online: online, provider: provider, channel: x.meter.channel(channel), logChannel: strconv.FormatInt(channel, 10), kind: kind}
	return context.WithValue(ctx, attemptKey{}, a), a
}

func Do(client *http.Client, req *http.Request) (*http.Response, error) {
	a, _ := req.Context().Value(attemptKey{}).(*Attempt)
	if a == nil {
		return client.Do(req)
	}
	if a.number > 0 {
		a.Finish("rejected")
		a.kind = "retry"
	}
	a.x.mu.Lock()
	a.start = time.Now()
	a.previous = a.x.lastID
	a.x.calls++
	a.number = a.x.calls
	a.x.upstreamID = ""
	if a.number == 1 {
		a.x.firstChannel = a.channel
	} else if a.previous != a.logChannel {
		a.x.switched = true
	}
	a.x.lastChannel, a.x.lastID, a.x.attemptStart = a.channel, a.logChannel, a.start
	a.x.mu.Unlock()
	a.status = 0
	a.upstreamID, a.transportError = "", ""
	ctx, span := tracing.Start(req.Context(), "gateway.upstream", trace.WithSpanKind(trace.SpanKindClient),
		trace.WithAttributes(semconv.GenAIProviderNameKey.String(a.provider), attribute.String("aigw.channel", a.channel),
			attribute.Int("aigw.attempt", a.number), attribute.String("aigw.kind", a.kind)))
	a.span = span
	resp, err := client.Do(tracing.Inject(req.WithContext(ctx)))
	if resp != nil {
		a.status = resp.StatusCode
		span.SetAttributes(semconv.HTTPResponseStatusCode(resp.StatusCode))
		span.AddEvent("response_headers")
		for _, key := range []string{"X-Request-Id", "Request-Id", "X-Amzn-Requestid"} {
			if id := resp.Header.Get(key); SafeID(id) {
				a.upstreamID = id
				break
			}
		}
		a.x.mu.Lock()
		a.x.upstreamID = a.upstreamID
		a.x.mu.Unlock()
	}
	if err != nil {
		reason := "transport_error"
		if errors.Is(err, context.Canceled) {
			reason = "cancelled"
		} else if errors.Is(err, context.DeadlineExceeded) {
			reason = "timeout"
		}
		// 调用方能区分等待响应头超时和外部取消，统一在 Provider 返回时收尾。
		a.transportError = reason
	}
	return resp, err
}

func (a *Attempt) Finish(reason string) {
	if a == nil || a.start.IsZero() {
		return
	}
	elapsed := time.Since(a.start)
	status := strconv.Itoa(a.status)
	if a.transportError != "" && reason != "headers_timeout" {
		reason = a.transportError
	} else if a.status >= 400 {
		reason = "http_error"
	}
	if m := a.x.meter; m != nil {
		a.recordQuality(m, reason)
		m.attempts.WithLabelValues(a.provider, a.channel, a.kind, status, reason).Inc()
		m.upstream.WithLabelValues(a.provider, a.channel).Observe(elapsed.Seconds())
	}
	switch reason {
	case "completed", "incomplete", "accepted", "cancelled", "upstream_cancelled":
		tracing.End(a.span, reason, false)
	default:
		tracing.End(a.span, reason, true)
	}
	log := a.x.log
	if a.previous != "" && a.previous != a.logChannel {
		log = log.With(logger.String("previous_channel_id", a.previous))
	}
	log.Info("upstream attempt finished",
		logger.String("provider", a.provider), logger.String("channel_id", a.logChannel),
		logger.Int("attempt_no", a.number), logger.String("kind", a.kind),
		logger.Int("upstream_status", a.status), logger.String("upstream_request_id", a.upstreamID),
		logger.String("reason", reason), logger.Duration("duration", elapsed))
	a.start = time.Time{}
}
