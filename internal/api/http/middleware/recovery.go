// Package middleware 提供 AI 网关的 HTTP 中间件。
package middleware

import (
	"net/http"
	"runtime/debug"

	"github.com/gin-gonic/gin"

	"ai-gateway/internal/pkg/logger"
	"ai-gateway/internal/pkg/metrics"
	"ai-gateway/internal/pkg/tracing"
)

// Recovery 返回 panic 恢复中间件。
func Recovery(l logger.Logger) gin.HandlerFunc {
	return func(c *gin.Context) {
		defer func() {
			if err := recover(); err != nil {
				metrics.Current(c.Request.Context()).Outcome("failed", "panic")
				tracing.Logger(c.Request.Context(), l).Error("panic recovered",
					logger.String("request_id", c.GetString("request_id")),
					logger.String("stack", string(debug.Stack())),
					logger.String("path", c.FullPath()),
					logger.String("method", c.Request.Method),
				)

				if c.Writer.Written() {
					c.Abort()
					return
				}
				c.AbortWithStatusJSON(http.StatusInternalServerError, gin.H{
					"error": gin.H{
						"message": "Internal server error",
						"type":    "server_error",
					},
				})
			}
		}()
		c.Next()
	}
}
