// Package handler 为 AI 网关提供 HTTP 处理器。
package handler

import (
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"ai-gateway/internal/api/http/middleware"
	"ai-gateway/internal/converter"
	"ai-gateway/internal/domain"
	"ai-gateway/internal/errs"
	"ai-gateway/internal/pkg/logger"
	"ai-gateway/internal/service/apikey"
	"ai-gateway/internal/service/chat"
	gatewaysvc "ai-gateway/internal/service/gateway"
)

// OpenAIHandler 处理 OpenAI 兼容的 API 请求。
type OpenAIHandler struct {
	apiKeyAuth gin.HandlerFunc
	keys       apikey.Service
	gw         gatewaysvc.GatewayService
	chatSvc    chat.Service
	converter  *converter.OpenAIConverter
	logger     logger.Logger
}

// NewOpenAIHandler 创建一个新的 OpenAI 处理器。
func NewOpenAIHandler(
	gatewayService gatewaysvc.GatewayService,
	chatSvc chat.Service,
	apiKeySvc apikey.Service,
	l logger.Logger,
) *OpenAIHandler {
	return &OpenAIHandler{
		keys:       apiKeySvc,
		apiKeyAuth: middleware.APIKeyAuth(apiKeySvc, l),
		gw:         gatewayService,
		chatSvc:    chatSvc,
		converter:  converter.NewOpenAIConverter(),
		logger:     l.With(logger.String("handler", "openai")),
	}
}

// RegisterRoutes 注册 OpenAI 兼容接口路由。
func (h *OpenAIHandler) RegisterRoutes(server *gin.Engine) {
	g := server.Group("/v1", h.apiKeyAuth)
	g.POST("/chat/completions", h.ChatCompletions)
	g.POST("/responses", h.Responses)
	g.GET("/responses", h.responsesSocket)
	g.GET("/responses/:id", h.manageResponse(domain.RetrieveResponse))
	g.DELETE("/responses/:id", h.manageResponse(domain.DeleteResponse))
	g.POST("/responses/:id/cancel", h.manageResponse(domain.CancelResponse))
	g.GET("/models", h.ListModels)
}

// ChatCompletions 处理 POST /v1/chat/completions
func (h *OpenAIHandler) ChatCompletions(c *gin.Context) {
	body, err := io.ReadAll(c.Request.Body)
	if err != nil {
		h.logger.Error("failed to read request body", logger.Error(err))
		writeOpenAIError(c, errs.Wrap(errs.CodeInvalidRequest, "Failed to read request body", err))
		return
	}

	req, err := h.converter.DecodeRequest(body)
	if err != nil {
		h.logger.Error("failed to decode request", logger.Error(err))
		writeOpenAIError(c, errs.New(errs.CodeInvalidRequest, err.Error()))
		return
	}

	if !middleware.ModelAllowed(c, req.Model) {
		writeOpenAIError(c, errs.New(errs.CodeForbidden, "此密钥不允许调用该模型"))
		return
	}

	if req.Stream {
		h.handleStream(c, req)
	} else {
		h.handleNonStream(c, req)
	}
}

func (h *OpenAIHandler) handleNonStream(c *gin.Context, req *domain.ChatRequest) {
	meta := chatRequestMeta(c, h.converter.FormatName())

	resp, err := h.chatSvc.Chat(c.Request.Context(), req, meta)
	if err != nil {
		h.logger.Error("chat request failed", logger.Error(err))
		writeOpenAIError(c, err)
		return
	}

	respBody, err := h.converter.EncodeResponse(resp)
	if err != nil {
		h.logger.Error("failed to encode response", logger.Error(err))
		writeOpenAIError(c, errs.Wrap(errs.CodeInternalError, "Failed to encode response", err))
		return
	}

	c.Data(http.StatusOK, "application/json", respBody)
}

func (h *OpenAIHandler) handleStream(c *gin.Context, req *domain.ChatRequest) {
	meta := chatRequestMeta(c, h.converter.FormatName())

	deltaCh, _, err := h.chatSvc.ChatStream(c.Request.Context(), req, meta)
	if err != nil {
		h.logger.Error("stream request failed", logger.Error(err))
		writeOpenAIError(c, err)
		return
	}

	c.Header("Content-Type", "text/event-stream")
	c.Header("Cache-Control", "no-cache")
	c.Header("Connection", "keep-alive")
	c.Header("Transfer-Encoding", "chunked")

	streamID := fmt.Sprintf("chatcmpl-%d", time.Now().UnixNano())
	c.Stream(func(w io.Writer) bool {
		select {
		case delta, ok := <-deltaCh:
			if !ok {
				// 流已结束
				fmt.Fprintf(w, "data: [DONE]\n\n")
				return false
			}

			if delta.Type == "error" {
				_, _ = fmt.Fprint(w, `data: {"error":{"type":"api_error","message":"Upstream stream failed"}}`+"\n\n")
				return false
			}
			chunk, err := h.converter.EncodeStreamChunk(&delta, streamID, req.Model)
			if err != nil {
				h.logger.Warn("failed to encode delta", logger.Error(err))
				return true
			}

			fmt.Fprintf(w, "data: %s\n\n", chunk)

			// 立即刷新
			if f, ok := w.(http.Flusher); ok {
				f.Flush()
			}

			// Check if this was the final delta
			if delta.Type == "done" {
				fmt.Fprintf(w, "data: [DONE]\n\n")
				return false
			}

			return true

		case <-c.Request.Context().Done():
			return false
		}
	})
}

// ListModels 处理 GET /v1/models
func (h *OpenAIHandler) ListModels(c *gin.Context) {
	models, err := h.gw.ListModels(c.Request.Context())
	if err != nil {
		h.logger.Error("failed to list models", logger.Error(err))
		writeOpenAIError(c, err)
		return
	}

	data := make([]gin.H, 0, len(models))
	for _, model := range models {
		if !middleware.ModelAllowed(c, model) {
			continue
		}
		data = append(data, gin.H{
			"id":       model,
			"object":   "model",
			"created":  0,
			"owned_by": "ai-gateway",
		})
	}

	c.JSON(http.StatusOK, gin.H{
		"object": "list",
		"data":   data,
	})
}
