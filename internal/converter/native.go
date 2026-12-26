package converter

import (
	"bytes"
	"encoding/json"
	"io"
	"strings"

	"ai-gateway/internal/domain"
	"ai-gateway/internal/errs"
)

// requestFields 不展开消息内容。拒绝重复顶层键，避免网关与上游对 model 等字段取值不一致。
func requestFields(body []byte) (map[string]json.RawMessage, error) {
	dec := json.NewDecoder(bytes.NewReader(body))
	if start, err := dec.Token(); err != nil || start != json.Delim('{') {
		return nil, errs.ErrInvalidRequest
	}
	fields := make(map[string]json.RawMessage)
	for dec.More() {
		token, err := dec.Token()
		name, ok := token.(string)
		if err != nil || !ok || fields[name] != nil {
			return nil, errs.ErrInvalidRequest
		}
		var value json.RawMessage
		if dec.Decode(&value) != nil {
			return nil, errs.ErrInvalidRequest
		}
		fields[name] = value
	}
	if end, err := dec.Token(); err != nil || end != json.Delim('}') {
		return nil, errs.ErrInvalidRequest
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, errs.ErrInvalidRequest
	}
	return fields, nil
}

// DecodeMessageRequest 只读取鉴权、路由和审计需要的字段，保留原始消息、工具和扩展参数。
func DecodeMessageRequest(body []byte, protocol string) (*domain.ChatRequest, error) {
	fields, err := requestFields(body)
	if err != nil {
		return nil, err
	}
	req := &domain.ChatRequest{}
	if json.Unmarshal(fields["model"], &req.Model) != nil || strings.TrimSpace(req.Model) == "" {
		return nil, errs.New(errs.CodeInvalidRequest, "model is required")
	}
	if stream := fields["stream"]; stream != nil && (string(stream) == "null" || json.Unmarshal(stream, &req.Stream) != nil) {
		return nil, errs.New(errs.CodeInvalidRequest, "stream must be a boolean")
	}
	switch protocol {
	case domain.ProtocolOpenAI:
		_ = json.Unmarshal(fields["reasoning_effort"], &req.ReasoningEffort)
	case domain.ProtocolAnthropic:
		var output struct {
			Effort string `json:"effort"`
		}
		_ = json.Unmarshal(fields["output_config"], &output)
		req.ReasoningEffort = output.Effort
		_ = json.Unmarshal(fields["thinking"], &req.Thinking)
	default:
		return nil, errs.ErrInvalidRequest
	}
	req.Inbound = &domain.InboundRequest{Protocol: protocol, Model: req.Model, Body: body, Fields: fields}
	return req, nil
}

// PrepareMessageRequest 只在 Chat 或 Messages 需要跨协议时构造统一消息。
func PrepareMessageRequest(req *domain.ChatRequest, upstream string) error {
	raw := req.Inbound
	if raw == nil || raw.Protocol == upstream || raw.Protocol == domain.ProtocolResponses {
		return nil
	}
	var decoder Converter
	switch raw.Protocol {
	case domain.ProtocolOpenAI:
		decoder = NewOpenAIConverter()
	case domain.ProtocolAnthropic:
		decoder = NewAnthropicConverter()
	default:
		return errs.ErrInvalidRequest
	}
	converted, err := decoder.DecodeRequest(raw.Body)
	if err != nil {
		return errs.Wrap(errs.CodeInvalidRequest, "Cannot convert request to the selected upstream protocol", err)
	}
	// model、stream 由入口按精确键解析，禁止转换器的大小写兼容覆盖已校验值。
	converted.Model, converted.Stream = req.Model, req.Stream
	// 调度信息仅来自网关。跨协议重建请求时保留本次切换次数和价格快照。
	converted.Scheduling = req.Scheduling
	*req = *converted
	return nil
}

// NativeMessageBody 只在需要替换模型别名或开启用量统计时修改对应字段。
func NativeMessageBody(req *domain.ChatRequest) ([]byte, error) {
	raw := req.Inbound
	includeUsage := req.Stream && raw.Protocol == domain.ProtocolOpenAI
	if raw.Model == req.Model && !includeUsage {
		return raw.Body, nil
	}
	fields := raw.Fields
	if includeUsage {
		var opts map[string]json.RawMessage
		if data := fields["stream_options"]; data != nil && json.Unmarshal(data, &opts) != nil {
			return nil, errs.New(errs.CodeInvalidRequest, "invalid stream_options")
		}
		if opts == nil {
			opts = map[string]json.RawMessage{}
		}
		if raw.Model == req.Model && string(opts["include_usage"]) == "true" {
			return raw.Body, nil
		}
		opts["include_usage"] = json.RawMessage("true")
		fields["stream_options"], _ = json.Marshal(opts)
	}
	fields["model"], _ = json.Marshal(req.Model)
	return json.Marshal(fields)
}

// ClaudeSessionID 只取明确的会话部分，普通用户标识不能作为跨会话粘性键。
func ClaudeSessionID(metadata json.RawMessage) string {
	var m struct {
		UserID string `json:"user_id"`
	}
	if len(metadata) == 0 || len(metadata) > 8192 || json.Unmarshal(metadata, &m) != nil {
		return ""
	}
	id := strings.TrimSpace(m.UserID)
	var info struct {
		Session string `json:"session_id"`
	}
	if strings.HasPrefix(id, "{") {
		if json.Unmarshal([]byte(id), &info) != nil {
			return ""
		}
	} else if strings.HasPrefix(id, "user_") && strings.Contains(id, "_account_") {
		_, info.Session, _ = strings.Cut(id, "_session_")
	}
	session := strings.TrimSpace(info.Session)
	if len(session) > 256 || strings.IndexFunc(session, func(ch rune) bool { return ch < 33 || ch > 126 }) >= 0 {
		return ""
	}
	return session
}
