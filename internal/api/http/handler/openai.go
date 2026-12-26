// Package handler 为 AI 网关提供 HTTP 处理器。
package handler

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"ai-gateway/internal/api/http/middleware"
	"ai-gateway/internal/converter"
	"ai-gateway/internal/domain"
	"ai-gateway/internal/errs"
	"ai-gateway/internal/pkg/lifecycle"
	"ai-gateway/internal/pkg/logger"
	"ai-gateway/internal/pkg/metrics"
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
	drain      *lifecycle.Drain
}

// SetDrain 绑定服务器的停机状态，用于拒绝和关闭 WebSocket 长连接。
func (h *OpenAIHandler) SetDrain(drain *lifecycle.Drain) { h.drain = drain }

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
	g.POST("/responses/compact", h.responseOperation(domain.CompactResponse))
	g.POST("/responses/input_tokens", h.responseOperation(domain.CountResponseTokens))
	g.GET("/responses/:id/input_items", h.listResponseInputs)
	g.GET("/responses", h.responsesSocket)
	g.GET("/responses/:id", h.manageResponse(domain.RetrieveResponse))
	g.DELETE("/responses/:id", h.manageResponse(domain.DeleteResponse))
	g.POST("/responses/:id/cancel", h.manageResponse(domain.CancelResponse))
	g.GET("/models", h.ListModels)
	server.GET("/backend-api/codex/models", h.apiKeyAuth, h.ListModels)
}

// ChatCompletions 处理 POST /v1/chat/completions
func (h *OpenAIHandler) ChatCompletions(c *gin.Context) {
	body, err := io.ReadAll(c.Request.Body)
	if err != nil {
		h.logger.Error("failed to read request body", logger.Error(err))
		writeOpenAIError(c, errs.Wrap(errs.CodeInvalidRequest, "Failed to read request body", err))
		return
	}

	req, err := converter.DecodeMessageRequest(body, h.converter.FormatName())
	if err != nil {
		h.logger.Error("failed to decode request", logger.Error(err))
		writeOpenAIError(c, err)
		return
	}

	if !middleware.ModelAllowed(c, req.Model) {
		writeOpenAIError(c, errs.New(errs.CodeForbidden, "此密钥不允许调用该模型"))
		return
	}

	setProtocolHeaders(c, req)
	if req.Stream {
		h.handleStream(c, req)
	} else {
		h.handleNonStream(c, req)
	}
}

func (h *OpenAIHandler) handleNonStream(c *gin.Context, req *domain.ChatRequest) {
	meta := chatRequestMeta(c, h.converter.FormatName())

	resumeWrites := waitForUpstream(c)
	resp, err := h.chatSvc.Chat(c.Request.Context(), req, meta)
	resumeWrites()
	if err != nil {
		h.logger.Error("chat request failed", logger.Error(err))
		writeOpenAIError(c, err)
		return
	}

	if resp.NativeBody != nil {
		writeInferenceJSON(c, resp.NativeBody)
		return
	}
	respBody, err := h.converter.EncodeResponse(resp)
	if err != nil {
		metrics.Current(c.Request.Context()).Outcome("failed", "encode_error")
		h.logger.Error("failed to encode response", logger.Error(err))
		writeOpenAIError(c, errs.Wrap(errs.CodeInternalError, "Failed to encode response", err))
		return
	}

	writeInferenceJSON(c, respBody)
}

func (h *OpenAIHandler) handleStream(c *gin.Context, req *domain.ChatRequest) {
	meta := chatRequestMeta(c, h.converter.FormatName())

	resumeWrites := waitForUpstream(c)
	deltaCh, _, err := h.chatSvc.ChatStream(c.Request.Context(), req, meta)
	resumeWrites()
	if err != nil {
		h.logger.Error("stream request failed", logger.Error(err))
		writeOpenAIError(c, err)
		return
	}

	streamID := fmt.Sprintf("chatcmpl-%d", time.Now().UnixNano())
	serveSSE(c, deltaCh, func(w *sseWriter) func(domain.StreamDelta) {
		if req.IsNative() {
			return w.native(req.ChannelType)
		}
		return func(delta domain.StreamDelta) {
			if delta.Type == "error" {
				w.event("", gin.H{"error": gin.H{"type": "api_error", "message": streamError(delta)}})
				return
			}
			chunk, err := h.converter.EncodeStreamChunk(&delta, streamID, req.Model)
			if err != nil {
				w.err = err
				return
			}
			w.event("", json.RawMessage(chunk))
			if delta.Type == "done" && w.err == nil {
				_, w.err = c.Writer.WriteString("data: [DONE]\n\n")
			}
		}
	})
}

// ListModels 处理 GET /v1/models
func (h *OpenAIHandler) ListModels(c *gin.Context) {
	codex := c.FullPath() == "/backend-api/codex/models" || c.Request.URL.Query().Has("client_version") || c.Query("format") == "codex"
	var models []string
	var err error
	if group := chatRequestMeta(c, "").Group; group != nil {
		catalog, ok := h.gw.(gatewaysvc.GroupGateway)
		if !ok {
			writeOpenAIError(c, errs.ErrSchedulerUnavailable)
			return
		}
		if codex {
			groups, err := catalog.GroupCatalog(c.Request.Context(), group)
			if err != nil {
				writeOpenAIError(c, err)
				return
			}
			writeCodexModels(c, groups[group.ID])
			return
		}
		models, err = catalog.GroupModels(c.Request.Context(), group)
	} else {
		models, err = h.gw.ListModels(c.Request.Context())
	}
	if err != nil {
		h.logger.Error("failed to list models", logger.Error(err))
		writeOpenAIError(c, err)
		return
	}

	if codex {
		entries := make([]gatewaysvc.CatalogModel, 0, len(models))
		for _, model := range models {
			entries = append(entries, gatewaysvc.CatalogModel{Name: model})
		}
		writeCodexModels(c, entries)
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
