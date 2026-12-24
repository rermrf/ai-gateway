// Package middleware 为 AI Gateway 提供 HTTP 中间件。
package middleware

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/gin-gonic/gin"

	"ai-gateway/internal/domain"
	"ai-gateway/internal/errs"
	"ai-gateway/internal/pkg/logger"
	"ai-gateway/internal/pkg/metrics"
	"ai-gateway/internal/pkg/tracing"
	"ai-gateway/internal/service/apikey"
)

// APIKeyAuth 创建基于数据库的 API Key 认证中间件。
// 此中间件从数据库验证 API keys，并记录使用统计。
func APIKeyAuth(apiKeyService apikey.Service, l logger.Logger) gin.HandlerFunc {
	return func(c *gin.Context) {
		meter := metrics.From(c.Request.Context())
		key := RequestAPIKey(c)
		// 检查是否提供了 API key
		if key == "" {
			meter.Admission("auth", "rejected")
			tracing.Logger(c.Request.Context(), l).Warn("missing API key",
				logger.String("path", c.FullPath()),
				logger.String("request_id", c.GetString("request_id")),
			)
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{
				"error": gin.H{
					"message": "Missing API key. Please provide via Authorization header (Bearer) or x-api-key header.",
					"type":    "authentication_error",
				},
			})
			return
		}

		// 验证 API key
		ctx, span := tracing.Start(c.Request.Context(), "gateway.auth")
		apiKey, err := apiKeyService.ValidateAPIKey(ctx, key)
		tracing.Finish(span, err)
		if err != nil {
			meter.Admission("auth", "rejected")
			tracing.Logger(c.Request.Context(), l).Warn("API key validation failed",
				logger.Error(err),
				logger.String("path", c.FullPath()),
				logger.String("request_id", c.GetString("request_id")),
			)

			if errors.Is(err, errs.ErrForbidden) {
				c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": gin.H{"message": "账号未激活或密钥所属分组不可用", "type": "permission_error"}})
				return
			}
			var message string
			switch {
			case errors.Is(err, errs.ErrAPIKeyInvalid):
				message = "Invalid API key."
			case errors.Is(err, errs.ErrAPIKeyDisabled):
				message = "API key is disabled."
			case errors.Is(err, errs.ErrAPIKeyExpired):
				message = "API key has expired."
			default:
				message = "Authentication failed."
			}

			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{
				"error": gin.H{
					"message": message,
					"type":    "authentication_error",
				},
			})
			return
		}

		if !apiKey.AllowsIP(c.ClientIP()) {
			meter.Admission("auth", "rejected")
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": gin.H{
				"message": "此密钥不允许当前 IP 访问", "type": "permission_error",
			}})
			return
		}
		// 只保留调用所需的信息，不在上下文中传递密钥明文。
		c.Set("api_key_limits", apiKey.ConcurrencyLimits())
		c.Set("api_key_group", apiKey.Group)
		c.Set("api_key_models", apiKey.AllowedModels)
		c.Set("api_key_id", apiKey.ID)
		c.Set("user_id", apiKey.UserID)
		c.Set("api_key_name", apiKey.Name)
		c.Set("api_key_masked", apiKey.MaskKey())

		// 异步记录使用情况（不阻塞请求）
		go func() {
			// 使用新的 context，因为原始请求可能已完成
			if err := apiKeyService.RecordUsage(context.Background(), apiKey.ID); err != nil {
				l.Error("failed to record API key usage",
					logger.Error(err),
					logger.Int64("key_id", apiKey.ID),
				)
			}
		}()

		c.Next()
	}
}

// ModelAllowed 对客户端请求的模型 ID 精确匹配，先于路由别名转换和上游请求。
func ModelAllowed(c *gin.Context, model string) bool {
	value, _ := c.Get("api_key_group")
	if group, _ := value.(*domain.ProviderGroup); group != nil && !group.AllowsModel(model) {
		return false
	}
	allowed := c.GetStringSlice("api_key_models")
	return len(allowed) == 0 || slices.Contains(allowed, model)
}

// RequestAPIKey 供 HTTP 认证和同一 WebSocket 上的后续请求复用。
func RequestAPIKey(c *gin.Context) string {
	if key, ok := strings.CutPrefix(c.GetHeader("Authorization"), "Bearer "); ok && key != "" {
		return key
	}
	return c.GetHeader("x-api-key")
}
