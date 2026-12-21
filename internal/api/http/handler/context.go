package handler

import (
	"github.com/gin-gonic/gin"

	"ai-gateway/internal/domain"
	"ai-gateway/internal/providers/headers"
	"ai-gateway/internal/service/chat"
)

func chatRequestMeta(c *gin.Context, clientProtocol string) chat.RequestMeta {
	return chat.RequestMeta{
		ClientProtocol: clientProtocol,
		AllowedModels:  c.GetStringSlice("api_key_models"),
		UserID:         ctxGetInt64(c, "user_id"), APIKeyID: ctxGetInt64Ptr(c, "api_key_id"),
		APIKeyName: c.GetString("api_key_name"), APIKeyMasked: c.GetString("api_key_masked"),
		RequestID: c.GetString("request_id"), ClientIP: c.ClientIP(), UserAgent: c.Request.UserAgent(),
		StartedAt: c.GetTime("request_started_at"),
	}
}

func ctxGetInt64(c *gin.Context, key string) int64 {
	val, exists := c.Get(key)
	if !exists {
		return 0
	}
	if id, ok := val.(int64); ok {
		return id
	}
	return 0
}

func ctxGetInt64Ptr(c *gin.Context, key string) *int64 {
	val, exists := c.Get(key)
	if !exists {
		return nil
	}
	if id, ok := val.(int64); ok {
		return &id
	}
	return nil
}

func setProtocolHeaders(c *gin.Context, req *domain.ChatRequest) {
	headers.Capture(c.Request.Header, req.Inbound)
}
