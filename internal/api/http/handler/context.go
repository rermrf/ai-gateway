package handler

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"ai-gateway/internal/domain"
	"ai-gateway/internal/providers/headers"
	"ai-gateway/internal/service/chat"
)

func chatRequestMeta(c *gin.Context, clientProtocol string) chat.RequestMeta {
	group, _ := c.Get("api_key_group")
	access, _ := group.(*domain.ProviderGroup)
	limits, _ := c.Get("api_key_limits")
	concurrency, _ := limits.(domain.ConcurrencyLimits)
	session := schedulingSession(c.Request.Header)
	if session == "" && clientProtocol == domain.ProtocolAnthropic {
		session = schedulingHeader(c.Request.Header, "X-Claude-Code-Session-Id")
	}
	return chat.RequestMeta{
		Limits:         concurrency,
		Group:          access,
		ClientProtocol: clientProtocol,
		SessionID:      session,
		ThreadID:       schedulingHeader(c.Request.Header, "Thread-Id", "X-Thread-Id", "Thread_id"),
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

// 会话标识不加入出站请求头白名单。只接收单值且限制长度。
func schedulingSession(h http.Header) string {
	return schedulingHeader(h, "X-Gateway-Session-Id", "X-Session-Id", "Session-Id", "Session_id", "Conversation_id")
}
func schedulingHeader(h http.Header, keys ...string) string {
	for _, key := range keys {
		if headers.IsHopByHop(h, key) {
			continue
		}
		if values := h.Values(key); len(values) == 1 {
			if id := strings.TrimSpace(values[0]); len(id) > 0 && len(id) <= 256 {
				return id
			}
		}
	}
	return ""
}

func metaGroupID(c *gin.Context) int64 {
	if group := chatRequestMeta(c, "").Group; group != nil {
		return group.ID
	}
	return 0
}
