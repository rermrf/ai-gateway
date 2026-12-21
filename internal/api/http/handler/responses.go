package handler

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"

	"github.com/gin-gonic/gin"

	"ai-gateway/internal/api/http/middleware"
	"ai-gateway/internal/converter"
	"ai-gateway/internal/domain"
	"ai-gateway/internal/errs"
	"ai-gateway/internal/pkg/logger"
)

// Responses 处理 POST /v1/responses，与 Chat 共用授权、路由、余额检查和用量记录。
func (h *OpenAIHandler) Responses(c *gin.Context) {
	body, err := io.ReadAll(c.Request.Body)
	if err != nil {
		writeOpenAIError(c, errs.ErrInvalidRequest)
		return
	}
	req, err := converter.DecodeResponsesRequest(body)
	if err != nil {
		writeOpenAIError(c, err)
		return
	}
	if !middleware.ModelAllowed(c, req.Model) {
		writeOpenAIError(c, errs.New(errs.CodeForbidden, "此密钥不允许调用该模型"))
		return
	}
	meta := chatRequestMeta(c, domain.ProtocolResponses)
	if req.Stream {
		ch, _, err := h.chatSvc.ChatStream(c.Request.Context(), req, meta)
		if err != nil {
			writeOpenAIError(c, err)
			return
		}
		streamResponses(c, req, ch)
		return
	}
	resp, err := h.chatSvc.Chat(c.Request.Context(), req, meta)
	if err != nil {
		writeOpenAIError(c, err)
		return
	}
	data, err := converter.EncodeResponsesResponse(req, resp)
	if err != nil {
		h.logger.Error("failed to encode Responses response", logger.Error(err))
		writeOpenAIError(c, errs.New(errs.CodeInternalError, "Failed to encode response"))
		return
	}
	c.Data(http.StatusOK, "application/json", data)
}

func streamResponses(c *gin.Context, req *domain.ChatRequest, ch <-chan domain.StreamDelta) {
	c.Header("Content-Type", "text/event-stream")
	c.Header("Cache-Control", "no-cache")
	c.Header("X-Accel-Buffering", "no")
	var stream *converter.ResponsesStream
	if req.ChannelType != domain.ProtocolResponses {
		stream = converter.NewResponsesStream(req, c.SSEvent)
	}
	c.Writer.Flush()
	for {
		select {
		case <-c.Request.Context().Done():
			return
		case d, ok := <-ch:
			if !ok {
				d = domain.StreamDelta{Type: "error"}
			}
			if stream != nil {
				stream.WriteDelta(d)
			} else if d.EventData != nil {
				// 将多行 data 合并为一个 JSON 行，避免破坏 SSE 边界。
				var data bytes.Buffer
				if json.Compact(&data, d.EventData) != nil {
					return
				}
				if _, err := fmt.Fprintf(c.Writer, "event: %s\ndata: %s\n\n", d.EventType, data.Bytes()); err != nil {
					return
				}
			} else if d.Type == "error" {
				c.SSEvent("error", gin.H{"type": "error", "code": "server_error", "message": "Upstream stream failed", "param": nil})
			}
			c.Writer.Flush()
			if d.Type == "done" || d.Type == "error" {
				return
			}
		}
	}
}

func (h *OpenAIHandler) manageResponse(action domain.ResponseAction) gin.HandlerFunc {
	return func(c *gin.Context) {
		body, err := h.chatSvc.ManageResponse(c.Request.Context(), c.Param("id"), action, chatRequestMeta(c, domain.ProtocolResponses))
		if err != nil {
			writeOpenAIError(c, err)
			return
		}
		c.Data(http.StatusOK, "application/json", body)
	}
}
