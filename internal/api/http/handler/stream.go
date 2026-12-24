package handler

import (
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"ai-gateway/config"
	"ai-gateway/internal/domain"
	"ai-gateway/internal/pkg/metrics"
	"ai-gateway/internal/pkg/tracing"
)

// InferenceHTTP 将服务器配置传给三种协议的处理器，不影响管理后台等普通 HTTP 路由。
func InferenceHTTP(cfg config.HTTPConfig) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Set("inference_http", cfg)
		c.Next()
	}
}

func inferenceHTTP(c *gin.Context) config.HTTPConfig {
	v, _ := c.Get("inference_http")
	cfg, _ := v.(config.HTTPConfig)
	if cfg.WriteTimeout <= 0 {
		cfg.WriteTimeout = 120 * time.Second
	}
	if cfg.SSEHeartbeat <= 0 {
		cfg.SSEHeartbeat = 15 * time.Second
	}
	return cfg
}

// net/http 的 WriteTimeout 从读取请求头后开始计算。上游有独立超时，
// 等待推理时暂停下游写期限，返回数据时再限制每次写入时间。
func waitForUpstream(c *gin.Context) func() {
	ctl := http.NewResponseController(c.Writer)
	_ = ctl.SetWriteDeadline(time.Time{})
	return func() { _ = ctl.SetWriteDeadline(time.Now().Add(inferenceHTTP(c).WriteTimeout)) }
}

type sseWriter struct {
	c   *gin.Context
	err error
}

func (w *sseWriter) event(name string, payload any) {
	if w.err != nil {
		return
	}
	data, err := json.Marshal(payload)
	if err != nil {
		w.err = err
		return
	}
	if name != "" {
		if _, w.err = fmt.Fprintf(w.c.Writer, "event: %s\n", name); w.err != nil {
			return
		}
	}
	_, w.err = fmt.Fprintf(w.c.Writer, "data: %s\n\n", data)
}

func streamError(d domain.StreamDelta) string {
	if d.LeaseLost {
		return "Gateway scheduler unavailable"
	}
	if d.TimedOut {
		return "Upstream response timed out"
	}
	return "Upstream stream failed"
}

// 一次请求只由一个协程写 SSE，避免心跳与 JSON 分片交错。注释帧不进入计费和首 token 统计。
func serveSSE(c *gin.Context, ch <-chan domain.StreamDelta, init func(*sseWriter) func(domain.StreamDelta)) {
	x := metrics.Current(c.Request.Context())
	_, span := tracing.Start(c.Request.Context(), "gateway.sse.delivery")
	c.Header("Content-Type", "text/event-stream")
	c.Header("Cache-Control", "no-cache")
	c.Header("X-Accel-Buffering", "no")
	cfg := inferenceHTTP(c)
	ctl := http.NewResponseController(c.Writer)
	// Gin 的 Flush 不返回错误。写出响应头后，优先使用底层 FlushError 检测断开。
	c.Writer.WriteHeaderNow()
	if wrapped, ok := c.Writer.(interface{ Unwrap() http.ResponseWriter }); ok {
		ctl = http.NewResponseController(wrapped.Unwrap())
	}
	writer := &sseWriter{c: c}
	flushedTerminal := false
	defer func() {
		if writer.err != nil {
			tracing.End(span, "write_error", true)
			x.Outcome("failed", "write_error")
		} else if c.Request.Context().Err() != nil {
			tracing.End(span, "cancelled", false)
		} else if flushedTerminal {
			// 写出错误帧也可能成功，生成结果由 gateway.generation 单独记录。
			tracing.End(span, "written", false)
		} else {
			span.End()
		}
	}()
	write := init(writer)
	timer := time.NewTimer(cfg.SSEHeartbeat)
	defer timer.Stop()
	lastSize := -1
	for writer.err == nil {
		// 工具参数可能被转换器暂存，没有下行数据时仍须按时发送心跳。
		if size := c.Writer.Size(); size != lastSize {
			if writer.err = ctl.Flush(); writer.err != nil {
				return
			}
			timer.Reset(cfg.SSEHeartbeat)
			lastSize = size
		}
		_ = ctl.SetWriteDeadline(time.Time{})
		select {
		case <-c.Request.Context().Done():
			x.Outcome("cancelled", "client_cancelled")
			return
		case <-timer.C:
			_ = ctl.SetWriteDeadline(time.Now().Add(cfg.WriteTimeout))
			_, writer.err = c.Writer.WriteString(": keep-alive\n\n")
		case d, ok := <-ch:
			_ = ctl.SetWriteDeadline(time.Now().Add(cfg.WriteTimeout))
			if !ok {
				d = domain.StreamDelta{Type: "error", FailureReason: "early_eof"}
			}
			write(d)
			if d.Type == "done" || d.Type == "error" {
				streamOutcome(x, d)
				if writer.err == nil {
					writer.err = ctl.Flush()
					flushedTerminal = writer.err == nil
				}
				return
			}
		}
	}
}

// native 直接转发已校验的原生 SSE 帧，超时和上游失败使用各入口规定的错误格式。
func (w *sseWriter) native(protocol string) func(domain.StreamDelta) {
	return func(d domain.StreamDelta) {
		if d.NativeFrame != nil {
			_, w.err = w.c.Writer.Write(d.NativeFrame)
			return
		}
		if d.EventData != nil {
			w.event(d.EventType, d.EventData)
			return
		}
		if d.Type != "error" {
			return
		}
		switch protocol {
		case domain.ProtocolOpenAI:
			w.event("", gin.H{"error": gin.H{"type": "api_error", "message": streamError(d)}})
		case domain.ProtocolAnthropic:
			w.event("error", gin.H{"type": "error", "error": gin.H{"type": "api_error", "message": streamError(d)}})
		case domain.ProtocolResponses:
			code := "server_error"
			if d.LeaseLost {
				code = "scheduler_unavailable"
			} else if d.TimedOut {
				code = "timeout"
			}
			w.event("error", gin.H{"type": "error", "code": code, "message": streamError(d), "param": nil})
		}
	}
}
