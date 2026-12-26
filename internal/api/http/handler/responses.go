package handler

import (
	"io"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"ai-gateway/internal/api/http/middleware"
	"ai-gateway/internal/converter"
	"ai-gateway/internal/domain"
	"ai-gateway/internal/errs"
	"ai-gateway/internal/pkg/logger"
	"ai-gateway/internal/pkg/metrics"
)

// Responses 处理 POST /v1/responses，与 Chat 共用授权、路由、余额检查和用量记录。
func (h *OpenAIHandler) Responses(c *gin.Context) {
	h.runResponse(c, domain.CreateResponse)
}

func (h *OpenAIHandler) responseOperation(op domain.ResponseOperation) gin.HandlerFunc {
	return func(c *gin.Context) { h.runResponse(c, op) }
}

func (h *OpenAIHandler) runResponse(c *gin.Context, op domain.ResponseOperation) {
	body, err := io.ReadAll(c.Request.Body)
	if err != nil {
		writeOpenAIError(c, errs.ErrInvalidRequest)
		return
	}
	req, err := converter.DecodeResponseOperation(body, op)
	if err != nil {
		writeOpenAIError(c, err)
		return
	}
	// 计数允许省略模型。有历史引用时由服务层按原模型再次检查权限。
	if req.Model == "" && req.PreviousResponseID == "" && !middleware.ModelAllowed(c, "") {
		writeOpenAIError(c, errs.New(errs.CodeInvalidRequest, "model is required for restricted API keys"))
		return
	}
	if req.Model != "" && !middleware.ModelAllowed(c, req.Model) {
		writeOpenAIError(c, errs.New(errs.CodeForbidden, "此密钥不允许调用该模型"))
		return
	}
	setProtocolHeaders(c, req)
	meta := chatRequestMeta(c, domain.ProtocolResponses)
	if req.Stream {
		resumeWrites := waitForUpstream(c)
		ch, _, err := h.chatSvc.ChatStream(c.Request.Context(), req, meta)
		resumeWrites()
		if err != nil {
			writeOpenAIError(c, err)
			return
		}
		setCodexResponseState(c, req)
		streamResponses(c, req, ch)
		return
	}
	resumeWrites := waitForUpstream(c)
	resp, err := h.chatSvc.Chat(c.Request.Context(), req, meta)
	resumeWrites()
	if err != nil {
		writeOpenAIError(c, err)
		return
	}
	data, err := converter.EncodeResponsesResponse(req, resp)
	if err != nil {
		metrics.Current(c.Request.Context()).Outcome("failed", "encode_error")
		h.logger.Error("failed to encode Responses response", logger.Error(err))
		writeOpenAIError(c, errs.New(errs.CodeInternalError, "Failed to encode response"))
		return
	}
	setCodexResponseState(c, req)
	writeInferenceJSON(c, data)
}

func setCodexResponseState(c *gin.Context, req *domain.ChatRequest) {
	if state := req.Codex.ResponseTurnState; state != "" {
		c.Header("X-Codex-Turn-State", state)
	}
}

func streamResponses(c *gin.Context, req *domain.ChatRequest, ch <-chan domain.StreamDelta) {
	serveSSE(c, ch, func(w *sseWriter) func(domain.StreamDelta) {
		if req.ChannelType != domain.ProtocolResponses {
			return converter.NewResponsesStream(req, w.event).WriteDelta
		}
		return w.native(domain.ProtocolResponses)
	})
}

func (h *OpenAIHandler) manageResponse(action domain.ResponseAction) gin.HandlerFunc {
	return func(c *gin.Context) {
		resumeWrites := waitForUpstream(c)
		body, err := h.chatSvc.ManageResponse(c.Request.Context(), c.Param("id"), action, chatRequestMeta(c, domain.ProtocolResponses))
		resumeWrites()
		if err != nil {
			writeOpenAIError(c, err)
			return
		}
		c.Data(http.StatusOK, "application/json", body)
	}
}

func (h *OpenAIHandler) listResponseInputs(c *gin.Context) {
	values := c.Request.URL.Query()
	q := domain.InputItemQuery{
		After:   values.Get("after"),
		Order:   values.Get("order"),
		Include: append(values["include"], values["include[]"]...),
	}
	if values.Has("limit") {
		n, err := strconv.Atoi(values.Get("limit"))
		if err != nil || n < 1 || n > 100 {
			writeOpenAIError(c, errs.New(errs.CodeInvalidRequest, "limit must be between 1 and 100"))
			return
		}
		q.Limit = n
	}
	if values.Has("order") && q.Order != "asc" && q.Order != "desc" {
		writeOpenAIError(c, errs.New(errs.CodeInvalidRequest, "order must be asc or desc"))
		return
	}
	resumeWrites := waitForUpstream(c)
	body, err := h.chatSvc.ListResponseInputs(c.Request.Context(), c.Param("id"), q, chatRequestMeta(c, domain.ProtocolResponses))
	resumeWrites()
	if err != nil {
		writeOpenAIError(c, err)
		return
	}
	c.Data(http.StatusOK, "application/json", body)
}
