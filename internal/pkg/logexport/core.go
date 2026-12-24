package logexport

import (
	"context"
	"encoding/json"
	"maps"
	"regexp"
	"strings"
	"time"

	"go.opentelemetry.io/otel/log"
	"go.uber.org/zap/zapcore"
)

// 只转发固定事件和有界的结构化字段。不能把原始 Zap 输出、错误、堆栈、
// 用户输入或任意对象序列化后交给集中日志服务。
type core struct {
	zapcore.LevelEnabler
	logger log.Logger
	fields map[string]any
}

func (p *Provider) Core(level zapcore.LevelEnabler) zapcore.Core {
	return &core{LevelEnabler: level, logger: p.logger, fields: make(map[string]any)}
}

func (c *core) With(fields []zapcore.Field) zapcore.Core {
	child := *c
	child.fields = maps.Clone(c.fields)
	addFields(child.fields, fields)
	return &child
}

func (c *core) Check(e zapcore.Entry, ce *zapcore.CheckedEntry) *zapcore.CheckedEntry {
	if !c.Enabled(e.Level) {
		return ce
	}
	switch e.Message {
	case "starting ai-gateway", "shutting down server...", "server exited", "http server failed",
		"metrics listener unavailable", "scheduler startup failed", "panic recovered",
		"request completed", "client error", "server error", "missing API key", "API key validation failed",
		"rate limiter failed", "request rate limited", "generation finished", "upstream attempt finished", "oauth refresh finished",
		"job panicked", "job timed out", "job cancelled", "job failed", "job completed",
		"cannot persist billing task", "billing task saved to local spool", "billing task persisted",
		"settlement finished", "billing settlement failed", "cannot schedule billing retry",
		"response poll panicked", "failed to record background usage", "background response settled":
		return ce.AddCore(e, c)
	}
	return ce
}

// 日志体保持为 JSON，便于 LogQL 的 json 解析和 Grafana 提取 trace_id。
// 仅 service.name 等资源属性参与 Loki 索引。
func (c *core) Write(e zapcore.Entry, fields []zapcore.Field) error {
	line := maps.Clone(c.fields)
	addFields(line, fields)
	line["level"], line["msg"] = e.Level.String(), e.Message
	body, err := json.Marshal(line)
	if err != nil {
		return err
	}
	var record log.Record
	record.SetTimestamp(e.Time)
	record.SetBody(log.StringValue(string(body)))
	record.SetSeverityText(e.Level.String())
	switch e.Level {
	case zapcore.DebugLevel:
		record.SetSeverity(log.SeverityDebug)
	case zapcore.InfoLevel:
		record.SetSeverity(log.SeverityInfo)
	case zapcore.WarnLevel:
		record.SetSeverity(log.SeverityWarn)
	default:
		record.SetSeverity(log.SeverityError)
	}
	c.logger.Emit(context.Background(), record)
	return nil
}

// 由进程统一调用 Provider.Shutdown 排空批次。
func (c *core) Sync() error { return nil }

var (
	identifier = regexp.MustCompile(`^[a-zA-Z0-9_.:-]{1,128}$`)
	traceID    = regexp.MustCompile(`^[a-f0-9]{32}$`)
)

func addFields(out map[string]any, fields []zapcore.Field) {
	for _, f := range fields {
		switch f.Key {
		case "request_id", "execution_id", "connection_id", "upstream_request_id", "billing_task_id", "response_id":
			// 客户端和上游也能提供 ID，排除常见密钥前缀及 JWT。
			if f.Type == zapcore.StringType && identifier.MatchString(f.String) &&
				!strings.HasPrefix(f.String, "sk-") && !strings.HasPrefix(f.String, "eyJ") {
				out[f.Key] = f.String
			}
		case "trace_id":
			if f.Type == zapcore.StringType && traceID.MatchString(f.String) {
				out[f.Key] = f.String
			}
		case "method":
			switch f.String {
			case "GET", "HEAD", "POST", "PUT", "PATCH", "DELETE", "OPTIONS", "CONNECT", "TRACE":
				out[f.Key] = f.String
			}
		case "path", "job", "protocol", "transport", "mode", "provider", "channel_id", "previous_channel_id", "kind", "result", "reason":
			if f.Type == zapcore.StringType && len(f.String) <= 128 {
				out[f.Key] = f.String
			}
		case "status", "attempt", "attempts", "attempt_no", "upstream_status":
			if f.Type == zapcore.Int64Type {
				out[f.Key] = f.Integer
			}
		case "latency", "duration":
			if f.Type == zapcore.DurationType {
				out[f.Key+"_ms"] = float64(f.Integer) / float64(time.Millisecond)
			}
		}
	}
}
