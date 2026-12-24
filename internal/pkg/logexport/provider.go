// Package logexport 批量导出允许集中存储的网关日志，独立于本地日志格式。
package logexport

import (
	"context"
	"errors"
	"time"

	"go.opentelemetry.io/otel/exporters/otlp/otlplog/otlploghttp"
	"go.opentelemetry.io/otel/log"
	sdklog "go.opentelemetry.io/otel/sdk/log"

	"ai-gateway/internal/pkg/otlp"
)

type Provider struct {
	sdk    *sdklog.LoggerProvider
	logger log.Logger
}

func New(endpoint string, report func(int, bool)) (*Provider, error) {
	if endpoint == "" {
		return nil, nil
	}
	endpoint, err := otlp.Endpoint(endpoint, "/otlp/v1/logs")
	if err != nil {
		return nil, err
	}
	exporter, err := otlploghttp.New(context.Background(),
		otlploghttp.WithEndpointURL(endpoint),
		otlploghttp.WithTimeout(3*time.Second),
		otlploghttp.WithRetry(otlploghttp.RetryConfig{Enabled: false}),
	)
	if err != nil {
		return nil, errors.New("cannot initialize OTLP logs exporter")
	}
	processor := sdklog.NewBatchProcessor(reportingExporter{exporter, report},
		sdklog.WithMaxQueueSize(2048), sdklog.WithExportMaxBatchSize(256),
		sdklog.WithExportInterval(time.Second), sdklog.WithExportTimeout(3*time.Second))
	sdk := sdklog.NewLoggerProvider(sdklog.WithResource(otlp.Resource()), sdklog.WithProcessor(processor))
	return &Provider{sdk: sdk, logger: sdk.Logger("ai-gateway")}, nil
}

func (p *Provider) Shutdown(ctx context.Context) error {
	if p == nil {
		return nil
	}
	return p.sdk.Shutdown(ctx)
}

type reportingExporter struct {
	sdklog.Exporter
	report func(int, bool)
}

func (e reportingExporter) Export(ctx context.Context, records []sdklog.Record) error {
	err := e.Exporter.Export(ctx, records)
	if e.report != nil {
		e.report(len(records), err != nil)
	}
	if err != nil {
		// SDK 错误处理器不能打印接收端地址、错误正文或认证信息。
		return errors.New("OTLP log export failed")
	}
	return nil
}
