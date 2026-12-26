package handler

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/gorilla/websocket"
	"go.opentelemetry.io/otel/trace"

	"ai-gateway/internal/api/http/middleware"
	"ai-gateway/internal/converter"
	"ai-gateway/internal/domain"
	"ai-gateway/internal/errs"
	"ai-gateway/internal/pkg/metrics"
	"ai-gateway/internal/pkg/tracing"
	"ai-gateway/internal/providers/headers"
)

const maxSocketBytes = 16 << 20

// 仅连接内缓存最近一次无状态请求的显式历史，断开即释放。
type socketHistory struct {
	id, model string
	groupID   int64
	items     []json.RawMessage
	route     *domain.ResponseRef
}

func (h *OpenAIHandler) responsesSocket(c *gin.Context) {
	if h.drain != nil && h.drain.IsDraining() {
		c.Header("Retry-After", "1")
		writeOpenAIError(c, errs.ErrSchedulerUnavailable)
		return
	}
	if !websocket.IsWebSocketUpgrade(c.Request) {
		writeOpenAIError(c, errs.New(errs.CodeInvalidRequest, "WebSocket upgrade required"))
		return
	}
	upgrader := websocket.Upgrader{HandshakeTimeout: 10 * time.Second}
	conn, err := upgrader.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		return
	}
	connectionID := uuid.NewString()
	c.Set("connection_id", connectionID)
	c.Set("websocket_upgraded", true)
	defer func() { _ = conn.Close() }()
	if h.drain != nil {
		unregister, accepted := h.drain.Register(func() {
			deadline := time.Now().Add(2 * time.Second)
			_ = conn.WriteControl(websocket.CloseMessage,
				websocket.FormatCloseMessage(websocket.CloseServiceRestart, "server restarting"), deadline)
			_ = conn.Close()
		})
		defer unregister()
		if !accepted {
			return
		}
	}
	conn.SetReadLimit(maxSocketBytes)
	ctx, cancel := context.WithTimeout(c.Request.Context(), time.Hour)
	defer cancel()
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	// 一个读协程处理断开与控制帧。写入和每轮上下文严格按请求顺序执行。
	incoming := make(chan []byte, 1)
	go func() {
		defer cancel()
		for {
			typ, data, err := conn.ReadMessage()
			if err != nil || typ != websocket.TextMessage {
				return
			}
			select {
			case incoming <- data:
			case <-ctx.Done():
				return
			}
		}
	}()
	var history socketHistory
	first := true
	for {
		select {
		case <-ctx.Done():
			return
		case body := <-incoming:
			if err := h.refreshSocketAuth(c, first); err != nil {
				_ = writeSocketError(conn, err)
				return
			}
			first = false
			if err := h.socketTurn(ctx, c, conn, body, &history, connectionID); err != nil {
				if writeSocketError(conn, err) != nil {
					return
				}
			}
		}
	}
}

func (h *OpenAIHandler) refreshSocketAuth(c *gin.Context, first bool) error {
	if !first && middleware.LimitedAgain(c) {
		return errs.ErrRateLimited
	}
	key, err := h.keys.ValidateAPIKey(c.Request.Context(), middleware.RequestAPIKey(c))
	if errors.Is(err, errs.ErrForbidden) {
		return errs.ErrForbidden
	}
	if err != nil || key == nil || key.ID != c.GetInt64("api_key_id") || key.UserID != c.GetInt64("user_id") || !key.AllowsIP(c.ClientIP()) {
		return errs.ErrUnauthorized
	}
	c.Set("api_key_limits", key.ConcurrencyLimits())
	c.Set("api_key_group", key.Group)
	c.Set("api_key_models", key.AllowedModels)
	c.Set("api_key_name", key.Name)
	if first {
		return nil
	}
	return h.keys.RecordUsage(c.Request.Context(), key.ID)
}

func writeSocketError(conn *websocket.Conn, err error) error {
	app := toAppError(err, errs.CodeInternalError, "WebSocket request failed")
	if err := conn.SetWriteDeadline(time.Now().Add(15 * time.Second)); err != nil {
		return err
	}
	return conn.WriteJSON(gin.H{"type": "error", "status": app.HTTPStatus(), "error": openAIErrorBody(app)})
}

func (h *OpenAIHandler) socketTurn(ctx context.Context, c *gin.Context, conn *websocket.Conn, body []byte, history *socketHistory, connectionID string) error {
	var fields map[string]json.RawMessage
	if json.Unmarshal(body, &fields) != nil || string(fields["type"]) != `"response.create"` {
		return errs.New(errs.CodeInvalidRequest, "Expected response.create")
	}
	streamID := fields["stream_id"]
	if streamID != nil {
		var id string
		if json.Unmarshal(streamID, &id) != nil || len(id) > 128 {
			return errs.ErrInvalidRequest
		}
	}
	var generate = true
	if raw := fields["generate"]; raw != nil && json.Unmarshal(raw, &generate) != nil {
		return errs.ErrInvalidRequest
	}
	warmup := !generate
	// 握手可能覆盖多个回合。只读取本次 response.create 显式带回的路由状态。
	var metadata struct {
		TurnState string `json:"x-codex-turn-state"`
	}
	if raw := fields["client_metadata"]; raw != nil && json.Unmarshal(raw, &metadata) != nil {
		metadata.TurnState = ""
	}
	for _, k := range []string{"type", "stream_id", "generate", "client_metadata"} {
		delete(fields, k)
	}
	fields["stream"] = json.RawMessage("true")
	data, err := json.Marshal(fields)
	if err != nil {
		return errs.ErrInvalidRequest
	}
	req, err := converter.DecodeResponsesRequest(data)
	if err != nil {
		return err
	}
	// 本轮可能会将历史拼接到 input，不能使用之前的 HTTP 请求字节。
	req.Inbound.Body = nil
	setProtocolHeaders(c, req)
	req.Inbound.CodexTurnState = headers.ValidTurnState(metadata.TurnState)
	if req.Background {
		return errs.New(errs.CodeInvalidRequest, "Use HTTP for background responses")
	}
	if !middleware.ModelAllowed(c, req.Model) {
		return errs.ErrForbidden
	}
	model := req.Model
	var input []json.RawMessage
	raw := req.Responses["input"]
	if raw[0] == '"' {
		msg, _ := json.Marshal(gin.H{"role": "user", "content": raw})
		input = []json.RawMessage{msg}
	} else if json.Unmarshal(raw, &input) != nil {
		return errs.ErrInvalidRequest
	}
	if req.PreviousResponseID != "" && history.id == req.PreviousResponseID {
		group := chatRequestMeta(c, "").Group
		if history.groupID != metaGroupID(c) || (group != nil && history.route != nil && !group.Contains(history.route.ChannelID)) {
			return errs.ErrForbidden
		}
		if history.model != model {
			return errs.ErrInvalidRequest
		}
		input = append(history.items, input...)
		expanded, _ := json.Marshal(input)
		if len(expanded) > maxSocketBytes {
			return errs.New(errs.CodeInvalidRequest, "WebSocket conversation exceeds the history limit")
		}
		req.Responses["input"] = expanded
		delete(req.Responses, "previous_response_id")
		req.PreviousResponseID = ""
		req.Previous = history.route
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var writeErr error
	emit := func(event string, payload any) {
		if writeErr != nil {
			return
		}
		data, err := json.Marshal(payload)
		if err != nil {
			writeErr = err
			cancel()
			return
		}
		if event == "response.completed" || event == "response.incomplete" {
			var final struct {
				Response struct {
					ID     string
					Output []json.RawMessage
				}
			}
			if json.Unmarshal(data, &final) == nil && !req.StoreResponse && req.PreviousResponseID == "" && final.Response.ID != "" {
				items := append(input, final.Response.Output...)
				if encoded, _ := json.Marshal(items); len(encoded) <= maxSocketBytes {
					*history = socketHistory{id: final.Response.ID, model: model, items: items, groupID: metaGroupID(c)}
					if req.ChannelID != 0 {
						history.route = &domain.ResponseRef{ProviderGroupID: metaGroupID(c), ActualModel: req.Model, ChannelID: req.ChannelID, ChannelFingerprint: req.ChannelFingerprint}
					}
				} else {
					*history = socketHistory{}
				}
			}
		}
		if streamID != nil {
			var obj map[string]json.RawMessage
			if err = json.Unmarshal(data, &obj); err == nil {
				obj["stream_id"] = streamID
				data, err = json.Marshal(obj)
			}
		}
		if err == nil {
			err = conn.SetWriteDeadline(time.Now().Add(15 * time.Second))
		}
		if err == nil {
			err = conn.WriteMessage(websocket.TextMessage, data)
		}
		if err != nil {
			writeErr = err
			cancel()
		}
	}
	if warmup {
		if req.StoreResponse || req.PreviousResponseID != "" {
			return errs.ErrInvalidRequest
		}
		stream := converter.NewResponsesStream(req, emit)
		stream.WriteDelta(domain.StreamDelta{Type: "done"})
		return writeErr
	}
	meta := chatRequestMeta(c, domain.ProtocolResponses)
	meta.RequestID = uuid.NewString()
	meta.StartedAt = time.Now()
	// 独立采样每轮生成，避免长连接共用一个巨大 trace。
	parent := tracing.Parent(ctx)
	ctx, turn := tracing.Start(ctx, "gateway.websocket.turn", trace.WithNewRoot(), trace.WithSpanKind(trace.SpanKindServer))
	defer turn.End()
	tracing.Link(ctx, parent)
	ctx = metrics.Start(ctx, h.logger, meta.RequestID, "websocket", connectionID, meta.StartedAt)
	x := metrics.Current(ctx)
	defer x.Finish()
	defer func() {
		if writeErr != nil {
			x.Outcome("failed", "write_error")
		}
	}()
	ch, _, err := h.chatSvc.ChatStream(ctx, req, meta)
	if err != nil {
		return err
	}
	if state := req.Codex.ResponseTurnState; state != "" && headers.IsOfficialCodex(req) {
		emit("codex.response.metadata", gin.H{"type": "codex.response.metadata", "headers": gin.H{"x-codex-turn-state": state}})
		if writeErr != nil {
			return writeErr
		}
	}
	var converted *converter.ResponsesStream
	if req.ChannelType != domain.ProtocolResponses {
		converted = converter.NewResponsesStream(req, emit)
	}
	for {
		select {
		case <-ctx.Done():
			x.Outcome("cancelled", "client_cancelled")
			return ctx.Err()
		case d, ok := <-ch:
			if !ok {
				x.Outcome("failed", "early_eof")
				return errs.ErrProviderError
			}
			if d.Type == "done" || d.Type == "error" {
				streamOutcome(x, d)
			}
			if converted != nil {
				converted.WriteDelta(d)
			} else if d.LeaseLost {
				return errs.ErrSchedulerUnavailable
			} else if d.TimedOut {
				return errs.ErrProviderTimeout
			} else if d.EventData != nil {
				emit(d.EventType, d.EventData)
			} else {
				return errs.ErrProviderError
			}
			if d.Type == "done" || d.Type == "error" || writeErr != nil {
				return writeErr
			}
		}
	}
}
