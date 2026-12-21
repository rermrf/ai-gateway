// Package handler 为 AI 网关提供 HTTP 处理器。
package handler

import (
	"io"
	"net/http"

	"github.com/gin-gonic/gin"

	"ai-gateway/internal/api/http/middleware"
	"ai-gateway/internal/converter"
	"ai-gateway/internal/domain"
	"ai-gateway/internal/errs"
	"ai-gateway/internal/pkg/logger"
	"ai-gateway/internal/service/apikey"
	"ai-gateway/internal/service/chat"
)

// AnthropicHandler 处理 Anthropic 兼容的 API 请求。
type AnthropicHandler struct {
	apiKeyAuth gin.HandlerFunc
	chatSvc    chat.Service
	converter  *converter.AnthropicConverter
	logger     logger.Logger
}

// NewAnthropicHandler 创建一个新的 Anthropic 处理器。
func NewAnthropicHandler(
	chatSvc chat.Service,
	apiKeySvc apikey.Service,
	l logger.Logger,
) *AnthropicHandler {
	return &AnthropicHandler{
		apiKeyAuth: middleware.APIKeyAuth(apiKeySvc, l),
		chatSvc:    chatSvc,
		converter:  converter.NewAnthropicConverter(),
		logger:     l.With(logger.String("handler", "anthropic")),
	}
}

// RegisterRoutes 注册 Anthropic 兼容接口路由。
func (h *AnthropicHandler) RegisterRoutes(server *gin.Engine) {
	g := server.Group("/v1", h.apiKeyAuth)
	g.POST("/messages", h.Messages)
}

// Messages 处理 POST /v1/messages
func (h *AnthropicHandler) Messages(c *gin.Context) {
	body, err := io.ReadAll(c.Request.Body)
	if err != nil {
		h.logger.Error("failed to read request body", logger.Error(err))
		writeAnthropicError(c, errs.Wrap(errs.CodeInvalidRequest, "无法读取请求体", err))
		return
	}

	req, err := h.converter.DecodeRequest(body)
	if err != nil {
		h.logger.Error("failed to decode request", logger.Error(err))
		writeAnthropicError(c, errs.New(errs.CodeInvalidRequest, err.Error()))
		return
	}

	if !middleware.ModelAllowed(c, req.Model) {
		writeAnthropicError(c, errs.New(errs.CodeForbidden, "此密钥不允许调用该模型"))
		return
	}

	if req.Stream {
		h.handleStream(c, req)
	} else {
		h.handleNonStream(c, req)
	}
}

func (h *AnthropicHandler) handleNonStream(c *gin.Context, req *domain.ChatRequest) {
	meta := chatRequestMeta(c, h.converter.FormatName())

	resp, err := h.chatSvc.Chat(c.Request.Context(), req, meta)
	if err != nil {
		h.logger.Error("chat request failed", logger.Error(err))
		writeAnthropicError(c, err)
		return
	}

	// Encode Response
	respBody, err := h.converter.EncodeResponse(resp)
	if err != nil {
		h.logger.Error("failed to encode response", logger.Error(err))
		writeAnthropicError(c, errs.Wrap(errs.CodeInternalError, "无法编码响应", err))
		return
	}

	c.Data(http.StatusOK, "application/json", respBody)
}

func (h *AnthropicHandler) handleStream(c *gin.Context, req *domain.ChatRequest) {
	meta := chatRequestMeta(c, h.converter.FormatName())

	deltaCh, _, err := h.chatSvc.ChatStream(c.Request.Context(), req, meta)
	if err != nil {
		h.logger.Error("stream request failed", logger.Error(err))
		writeAnthropicError(c, err)
		return
	}

	c.Header("Content-Type", "text/event-stream")
	c.Header("Cache-Control", "no-cache")
	c.Header("Connection", "keep-alive")
	c.Header("Transfer-Encoding", "chunked")

	stream := h.converter.NewStream(req.Model, c.SSEvent)
	c.Writer.Flush()
	c.Stream(func(_ io.Writer) bool {
		select {
		case delta, ok := <-deltaCh:
			if !ok {
				return false
			}
			if delta.Type == "error" {
				c.SSEvent("error", gin.H{"type": "error", "error": gin.H{"type": "api_error", "message": "Upstream stream failed"}})
				return false
			}
			stream.WriteDelta(delta)
			return delta.Type != "done"
		case <-c.Request.Context().Done():
			return false
		}
	})
}
