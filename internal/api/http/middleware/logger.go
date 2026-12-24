// Package middleware 提供 AI 网关的 HTTP 中间件。
package middleware

import (
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"

	"ai-gateway/internal/pkg/logger"
	"ai-gateway/internal/pkg/metrics"
	"ai-gateway/internal/pkg/tracing"
)

// Logger 返回基于 Zap 的日志中间件。
func Logger(l logger.Logger) gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		c.Set("request_started_at", start)
		path := c.FullPath()
		if path == "" {
			path = "unmatched"
		}
		ctx := c.Request.Context()
		var span trace.Span
		if strings.HasPrefix(path, "/v1/") || strings.HasPrefix(path, "/api/") {
			ctx, span = tracing.Server(ctx, path, c.Request.Header, start)
			defer span.End()
			c.Request = c.Request.WithContext(ctx)
			if id := tracing.ID(ctx); id != "" {
				c.Header("X-Trace-ID", id)
			}
		}
		websocketUpgrade := c.Request.Method == "GET" && path == "/v1/responses"
		if strings.HasPrefix(path, "/v1/") && !websocketUpgrade {
			ctx = metrics.Start(ctx, l, c.GetString("request_id"), "http", "", start)
			c.Request = c.Request.WithContext(ctx)
			c.Header("X-Execution-ID", metrics.Current(ctx).ID())
		}

		c.Next()

		latency := time.Since(start)
		statusCode := c.Writer.Status()

		fields := []logger.Field{
			logger.Int("status", statusCode),
			logger.String("method", c.Request.Method),
			logger.String("path", path),
			logger.Duration("latency", latency),
		}

		if requestID := c.GetString("request_id"); requestID != "" {
			fields = append(fields, logger.String("request_id", requestID))
		}

		if strings.HasPrefix(path, "/v1/") || strings.HasPrefix(path, "/api/") || path == "unmatched" {
			upgraded := c.GetBool("websocket_upgraded")
			if upgraded {
				statusCode = 101
				fields[0] = logger.Int("status", statusCode)
				fields = append(fields, logger.String("connection_id", c.GetString("connection_id")))
			}
			metrics.From(ctx).HTTP(path, c.Request.Method, statusCode, latency, upgraded)
		}
		if x := metrics.Current(ctx); x != nil {
			if len(c.Errors) > 0 {
				x.Outcome("failed", "write_error")
			}
			x.Finish()
			fields = append(fields, logger.String("execution_id", x.ID()))
		}

		if span != nil && span.IsRecording() {
			span.SetAttributes(attribute.Int("http.response.status_code", statusCode), attribute.String("http.request.method", c.Request.Method))
			if statusCode >= 500 {
				span.SetStatus(codes.Error, "server_error")
			}
		}
		if id := tracing.ID(ctx); id != "" {
			fields = append(fields, logger.String("trace_id", id))
		}
		if statusCode >= 500 {
			l.Error("server error", fields...)
		} else if statusCode >= 400 {
			l.Warn("client error", fields...)
		} else {
			l.Info("request completed", fields...)
		}
	}
}
