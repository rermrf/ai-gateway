// Package tracing owns an application-local OpenTelemetry provider. It never
// installs a global tracer or copies baggage, headers or error bodies into spans.
package tracing

import (
	"context"
	"errors"
	"math"
	"net/http"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	"go.opentelemetry.io/otel/propagation"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	semconv "go.opentelemetry.io/otel/semconv/v1.39.0"
	"go.opentelemetry.io/otel/trace"
	"go.opentelemetry.io/otel/trace/noop"

	"ai-gateway/config"
	"ai-gateway/internal/pkg/logger"
	"ai-gateway/internal/pkg/otlp"
)

type Provider struct {
	sdk                              *sdktrace.TracerProvider
	tracer                           trace.Tracer
	trustIncoming, propagateUpstream bool
}

type providerKey struct{}

func WithProvider(ctx context.Context, p *Provider) context.Context {
	if p == nil {
		return ctx
	}
	return context.WithValue(ctx, providerKey{}, p)
}

func from(ctx context.Context) *Provider {
	p, _ := ctx.Value(providerKey{}).(*Provider)
	return p
}

// 避免 OTLP 接收端的错误正文、URL 或认证信息经 SDK 默认错误处理器进入日志。
type reportingExporter struct {
	sdktrace.SpanExporter
	report func(int, bool)
}

func (e reportingExporter) ExportSpans(ctx context.Context, spans []sdktrace.ReadOnlySpan) error {
	err := e.SpanExporter.ExportSpans(ctx, spans)
	if e.report != nil {
		e.report(len(spans), err != nil)
	}
	if err != nil {
		return errors.New("OTLP trace export failed")
	}
	return nil
}

func New(cfg config.TracingConfig, report func(int, bool)) (*Provider, error) {
	if cfg.Endpoint == "" {
		return nil, nil
	}
	endpoint, err := otlp.Endpoint(cfg.Endpoint, "/v1/traces")
	if err != nil {
		return nil, err
	}
	ratio := 0.1
	if cfg.SampleRatio != nil {
		ratio = *cfg.SampleRatio
	}
	if math.IsNaN(ratio) || ratio < 0 || ratio > 1 {
		return nil, errors.New("tracing.sampleRatio must be between 0 and 1")
	}
	exporter, err := otlptracehttp.New(context.Background(),
		otlptracehttp.WithEndpointURL(endpoint),
		otlptracehttp.WithTimeout(3*time.Second),
		otlptracehttp.WithRetry(otlptracehttp.RetryConfig{Enabled: false}),
	)
	if err != nil {
		return nil, errors.New("cannot initialize OTLP traces exporter")
	}
	tp := sdktrace.NewTracerProvider(
		sdktrace.WithResource(otlp.Resource()),
		sdktrace.WithSampler(sdktrace.ParentBased(sdktrace.TraceIDRatioBased(ratio))),
		sdktrace.WithBatcher(reportingExporter{exporter, report},
			sdktrace.WithMaxQueueSize(2048), sdktrace.WithMaxExportBatchSize(256),
			sdktrace.WithBatchTimeout(time.Second), sdktrace.WithExportTimeout(3*time.Second)),
	)
	return &Provider{sdk: tp, tracer: tp.Tracer("ai-gateway"), trustIncoming: cfg.TrustIncoming, propagateUpstream: cfg.PropagateUpstream}, nil
}

func (p *Provider) Shutdown(ctx context.Context) error {
	if p == nil {
		return nil
	}
	return p.sdk.Shutdown(ctx)
}

func Start(ctx context.Context, name string, options ...trace.SpanStartOption) (context.Context, trace.Span) {
	if p := from(ctx); p != nil {
		return p.tracer.Start(ctx, name, options...)
	}
	return ctx, noop.Span{}
}

// Server 只接受来自可信入口的 W3C traceparent。路由必须是注册时的模板。
func Server(ctx context.Context, route string, h http.Header, started time.Time) (context.Context, trace.Span) {
	p := from(ctx)
	if p == nil {
		return ctx, noop.Span{}
	}
	if p.trustIncoming {
		ctx = extract(ctx, h.Get("Traceparent"))
	}
	return p.tracer.Start(ctx, route, trace.WithTimestamp(started), trace.WithSpanKind(trace.SpanKindServer),
		trace.WithAttributes(attribute.String("http.route", route)))
}

// Tokens 只记录上游明确报告的用量。流的最终用量在交付终态前写入。
func Tokens(ctx context.Context, input, output int) {
	span := trace.SpanFromContext(ctx)
	if span.IsRecording() && input >= 0 && output >= 0 {
		span.SetAttributes(semconv.GenAIUsageInputTokens(input), semconv.GenAIUsageOutputTokens(output))
	}
}

func ID(ctx context.Context) string {
	sc := trace.SpanContextFromContext(ctx)
	if !sc.IsValid() {
		return ""
	}
	return sc.TraceID().String()
}

// Logger 只给当前操作的日志附加追踪 ID，不改变共享的 Logger。
func Logger(ctx context.Context, l logger.Logger) logger.Logger {
	if id := ID(ctx); id != "" {
		return l.With(logger.String("trace_id", id))
	}
	return l
}

func Inject(req *http.Request) *http.Request {
	ctx := req.Context()
	if p := from(ctx); p != nil && p.propagateUpstream {
		req = req.Clone(ctx)
		propagation.TraceContext{}.Inject(ctx, propagation.HeaderCarrier(req.Header))
	}
	return req
}

func extract(ctx context.Context, value string) context.Context {
	if len(value) != 55 {
		return ctx
	}
	return propagation.TraceContext{}.Extract(ctx, propagation.MapCarrier{"traceparent": value})
}

// Parent 只持久化已采样上下文中的固定长度关联信息，不保存 tracestate。
func Parent(ctx context.Context) string {
	if !trace.SpanContextFromContext(ctx).IsSampled() {
		return ""
	}
	carrier := propagation.MapCarrier{}
	propagation.TraceContext{}.Inject(ctx, carrier)
	return carrier.Get("traceparent")
}

func Link(ctx context.Context, parent string) {
	span := trace.SpanFromContext(ctx)
	if !span.IsRecording() || parent == "" {
		return
	}
	sc := trace.SpanContextFromContext(extract(context.Background(), parent))
	if sc.IsValid() && sc.TraceID() != span.SpanContext().TraceID() {
		span.AddLink(trace.Link{SpanContext: sc})
	}
}

// End 仅使用调用处定义的固定操作名及结果，避免记录可能包含私密信息的原始错误。
func End(span trace.Span, result string, failed bool) {
	if span.IsRecording() {
		span.SetAttributes(attribute.String("aigw.result", result))
		if failed {
			span.SetStatus(codes.Error, result)
		}
	}
	span.End()
}

func Finish(span trace.Span, err error) {
	if err != nil {
		End(span, "failed", true)
		return
	}
	End(span, "success", false)
}
