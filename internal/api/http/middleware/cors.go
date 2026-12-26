// Package middleware 提供 AI 网关的 HTTP 中间件。
package middleware

import (
	"github.com/gin-gonic/gin"
)

// Cors 返回跨域资源共享 (CORS) 中间件。
func Cors() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("Access-Control-Allow-Origin", "*")
		c.Header("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
		c.Header("Access-Control-Allow-Headers", "Origin, Content-Type, Authorization, X-Request-ID, x-api-key, anthropic-version, anthropic-beta, openai-beta, x-client-request-id, x-gateway-session-id, x-session-id, session-id, session_id, thread-id, thread_id, x-thread-id, conversation_id, x-codex-turn-state, x-claude-code-session-id, traceparent")
		c.Header("Access-Control-Expose-Headers", "Content-Length, X-Request-ID, X-Execution-ID, X-Trace-ID, X-Codex-Turn-State, Retry-After")
		c.Header("Access-Control-Max-Age", "86400")

		if c.Request.Method == "OPTIONS" {
			c.AbortWithStatus(204)
			return
		}

		c.Next()
	}
}
