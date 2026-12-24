// Package middleware 提供 AI 网关的 HTTP 中间件。
package middleware

import (
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"ai-gateway/internal/pkg/metrics"
)

// RequestID 为每个请求添加唯一的请求 ID。
func RequestID() gin.HandlerFunc {
	return func(c *gin.Context) {
		requestID := strings.TrimSpace(c.GetHeader("X-Request-ID"))
		if requestID == "" {
			// Codex 等客户端通常使用这个头标识一次客户端请求，重试时可复用同一个值。
			requestID = strings.TrimSpace(c.GetHeader("X-Client-Request-Id"))
		}
		if !metrics.SafeID(requestID) {
			requestID = uuid.New().String()
		}

		c.Set("request_id", requestID)
		c.Header("X-Request-ID", requestID)

		c.Next()
	}
}
