package converter

import (
	"bytes"
	"encoding/json"
	"strconv"
	"strings"

	"ai-gateway/internal/domain"
	"ai-gateway/internal/errs"
)

func DecodeResponsesRequest(body []byte) (*domain.ChatRequest, error) {
	return DecodeResponseOperation(body, domain.CreateResponse)
}

// 只解析鉴权、路由及用量关联所需字段，压缩记录和扩展参数保留原始 JSON。
func DecodeResponseOperation(body []byte, op domain.ResponseOperation) (*domain.ChatRequest, error) {
	fields, err := requestFields(body)
	if err != nil {
		return nil, err
	}
	req := &domain.ChatRequest{Responses: fields, ResponseOperation: op}
	if model := fields["model"]; model != nil && string(model) != "null" {
		if json.Unmarshal(model, &req.Model) != nil || strings.TrimSpace(req.Model) == "" {
			return nil, invalidResponses("invalid model")
		}
	}
	if req.Model == "" && op != domain.CountResponseTokens {
		return nil, invalidResponses("model is required")
	}
	req.Inbound = &domain.InboundRequest{Protocol: domain.ProtocolResponses, Model: req.Model, Body: body}
	if op != domain.CreateResponse {
		for _, k := range []string{"stream", "store", "background"} {
			if v := fields[k]; v != nil && string(v) != "false" && string(v) != "null" {
				return nil, invalidResponses(k + " is unsupported for this endpoint")
			}
			if fields[k] != nil {
				req.Inbound.Body = nil
				delete(fields, k)
			}
		}
	}
	if stream, ok := fields["stream"]; ok && (string(stream) == "null" || json.Unmarshal(stream, &req.Stream) != nil) {
		return nil, invalidResponses("stream must be a boolean")
	}
	if val := fields["reasoning"]; val != nil {
		var reasoning struct {
			Effort string `json:"effort"`
		}
		if json.Unmarshal(val, &reasoning) != nil {
			return nil, invalidResponses("invalid reasoning")
		}
		req.ReasoningEffort = reasoning.Effort
	}
	if v := fields["conversation"]; v != nil && string(v) != "null" {
		return nil, invalidResponses("conversation is not supported")
	}
	if v := fields["previous_response_id"]; v != nil && string(v) != "null" {
		if json.Unmarshal(v, &req.PreviousResponseID) != nil || !domain.ValidResponseID(req.PreviousResponseID) {
			return nil, invalidResponses("invalid previous_response_id")
		}
	}
	if v := fields["background"]; v != nil && json.Unmarshal(v, &req.Background) != nil {
		return nil, invalidResponses("invalid background")
	}
	req.StoreResponse = req.Background
	if v := fields["store"]; v != nil && json.Unmarshal(v, &req.StoreResponse) != nil {
		return nil, invalidResponses("invalid store")
	}
	if req.Background && !req.StoreResponse {
		return nil, invalidResponses("background requires store=true")
	}
	input := fields["input"]
	if len(input) == 0 || string(input) == "null" {
		if op == domain.CountResponseTokens || (op == domain.CompactResponse && req.PreviousResponseID != "") {
			return req, nil
		}
		return nil, invalidResponses("input is required")
	}
	if input[0] != '"' && input[0] != '[' {
		return nil, invalidResponses("input must be a string or array")
	}
	if input[0] == '[' {
		var items []struct {
			Type string `json:"type"`
		}
		if json.Unmarshal(input, &items) != nil || (len(items) == 0 && op == domain.CreateResponse) {
			return nil, invalidResponses("invalid input items")
		}
		for _, item := range items {
			if item.Type == "item_reference" {
				return nil, invalidResponses("item_reference is not supported")
			}
		}
	}
	return req, nil
}

func invalidResponses(message string) error {
	return errs.New(errs.CodeInvalidRequest, message)
}

type responseTool struct {
	Tools       []responseTool `json:"tools,omitempty"`
	Namespace   string         `json:"namespace,omitempty"`
	Type        string         `json:"type"`
	Name        string         `json:"name"`
	Description string         `json:"description,omitempty"`
	Parameters  map[string]any `json:"parameters,omitempty"`
	Strict      *bool          `json:"strict,omitempty"`
}

type responseFormat struct {
	Type domain.ResponseFormatType `json:"type"`
	*domain.JSONSchemaConfig
}

type responseInput struct {
	Namespace string          `json:"namespace"`
	Type      string          `json:"type"`
	Role      domain.Role     `json:"role"`
	Content   json.RawMessage `json:"content"`
	CallID    string          `json:"call_id"`
	Name      string          `json:"name"`
	Arguments string          `json:"arguments"`
	Output    json.RawMessage `json:"output"`
}

type responsePart struct {
	Type     string `json:"type"`
	Text     string `json:"text"`
	ImageURL string `json:"image_url"`
}

func responseParts(data json.RawMessage) ([]domain.ContentPart, error) {
	if len(data) == 0 || string(data) == "null" {
		return nil, invalidResponses("missing content")
	}
	if data[0] == '"' {
		var text string
		if json.Unmarshal(data, &text) != nil {
			return nil, errs.ErrInvalidRequest
		}
		return []domain.ContentPart{{Type: domain.ContentTypeText, Text: text}}, nil
	}
	var parts []responsePart
	if json.Unmarshal(data, &parts) != nil || len(parts) == 0 {
		return nil, invalidResponses("invalid content")
	}
	var out []domain.ContentPart
	for _, p := range parts {
		switch p.Type {
		case "input_text", "output_text", "text":
			out = append(out, domain.ContentPart{Type: domain.ContentTypeText, Text: p.Text})
		case "input_image":
			img := domain.ContentPart{Type: domain.ContentTypeImage, URL: p.ImageURL}
			if img.URL == "" {
				return nil, invalidResponses("input_image requires image_url on this channel")
			}
			if raw, ok := strings.CutPrefix(img.URL, "data:"); ok {
				mime, data, ok := strings.Cut(raw, ";base64,")
				if !ok || data == "" {
					return nil, invalidResponses("invalid input_image data URL")
				}
				img.MediaType, img.Data, img.URL = mime, data, ""
			}
			out = append(out, img)
		default:
			return nil, invalidResponses("unsupported content type on this channel")
		}
	}
	return out, nil
}

func appendResponseInput(req *domain.ChatRequest, item responseInput) error {
	switch item.Type {
	case "", "message":
		parts, err := responseParts(item.Content)
		if err != nil {
			return err
		}
		msg := domain.Message{Role: item.Role, Content: parts}
		switch item.Role {
		case "developer", domain.RoleSystem:
			if req.System != "" {
				req.System += "\n"
			}
			req.System += msg.GetTextContent()
		case domain.RoleUser, domain.RoleAssistant:
			req.Messages = append(req.Messages, msg)
		default:
			return invalidResponses("invalid message role")
		}
	case "function_call":
		var args map[string]any
		if item.CallID == "" || item.Name == "" || json.Unmarshal([]byte(item.Arguments), &args) != nil || args == nil {
			return invalidResponses("invalid function_call")
		}
		// Chat Completions 要求并行调用同属一条 assistant 消息。
		n := len(req.Messages)
		if n == 0 || req.Messages[n-1].Role != domain.RoleAssistant {
			req.Messages = append(req.Messages, domain.Message{Role: domain.RoleAssistant})
		}
		msg := &req.Messages[len(req.Messages)-1]
		msg.Content = append(msg.Content, domain.ContentPart{Type: domain.ContentTypeToolUse, ToolName: qualifiedName(item.Namespace, item.Name), ToolID: item.CallID, ToolInput: args})
	case "function_call_output":
		parts, err := responseParts(item.Output)
		if err != nil || item.CallID == "" {
			return invalidResponses("invalid function_call_output")
		}
		var texts []string
		for _, part := range parts {
			if part.Type != domain.ContentTypeText {
				return invalidResponses("only text function outputs are supported on this channel")
			}
			texts = append(texts, part.Text)
		}
		req.Messages = append(req.Messages, domain.Message{Role: domain.RoleTool, Content: []domain.ContentPart{{Type: domain.ContentTypeToolResult, ToolUseID: item.CallID, Text: strings.Join(texts, "\n")}}})
	case "reasoning":
		// 历史推理项不能作为用户或助手文本发给其他协议。
	default:
		return invalidResponses("unsupported input item on this channel")
	}
	return nil
}

func qualifiedName(namespace, name string) string {
	if namespace == "" {
		return name
	}
	return namespace + "__" + name
}

// Chat 和 Messages 只接受平铺函数。保留命名空间以便恢复返回的调用和后续对话。
func flattenTools(tools []responseTool) ([]domain.ToolDefinition, error) {
	var out []domain.ToolDefinition
	seen := make(map[string]bool)
	for _, group := range tools {
		functions := []responseTool{group}
		namespace := ""
		if group.Type == "namespace" {
			if group.Name == "" || len(group.Tools) == 0 {
				return nil, invalidResponses("invalid tool namespace")
			}
			namespace, functions = group.Name, group.Tools
		}
		for _, fn := range functions {
			if fn.Type != "function" || fn.Name == "" {
				return nil, invalidResponses("Only function tools are supported on this channel. Disable built-in tools or use a native Responses channel.")
			}
			name := qualifiedName(namespace, fn.Name)
			if seen[name] || len(name) > 64 {
				return nil, invalidResponses("duplicate or oversized function name on this channel")
			}
			seen[name] = true
			out = append(out, domain.ToolDefinition{Namespace: namespace, Name: name, InputSchema: fn.Parameters, Description: fn.Description, Strict: fn.Strict})
		}
	}
	return out, nil
}

// ResponsesToChat 仅在选定非 Responses 渠道后调用。
func ResponsesToChat(req *domain.ChatRequest) error {
	fields := req.Responses
	var tools []responseTool
	var text struct {
		Format *responseFormat `json:"format"`
	}
	for k, dst := range map[string]any{"instructions": &req.System, "max_output_tokens": &req.MaxTokens,
		"temperature": &req.Temperature, "top_p": &req.TopP, "parallel_tool_calls": &req.ParallelToolCalls,
		"tools": &tools, "text": &text} {
		if raw := fields[k]; raw != nil && json.Unmarshal(raw, dst) != nil {
			return invalidResponses("invalid " + k)
		}
	}
	if text.Format != nil {
		f := text.Format
		switch f.Type {
		case domain.ResponseFormatText:
		case domain.ResponseFormatJSONObject, domain.ResponseFormatJSONSchema:
			if req.ChannelType == "anthropic" {
				return invalidResponses("structured output is unavailable on this channel")
			}
			if f.Type == domain.ResponseFormatJSONSchema && (f.JSONSchemaConfig == nil || f.Schema == nil) {
				return invalidResponses("missing text.format.schema")
			}
			req.ResponseFormat = &domain.ResponseFormat{Type: f.Type, JSONSchema: f.JSONSchemaConfig}
		default:
			return invalidResponses("unsupported text.format")
		}
	}
	input := fields["input"]
	if len(input) == 0 {
		return errs.ErrInvalidRequest
	}
	var items []responseInput
	if input[0] == '"' {
		items = []responseInput{{Role: domain.RoleUser, Content: input}}
	} else if json.Unmarshal(input, &items) != nil {
		return invalidResponses("invalid input")
	}
	for _, item := range items {
		if err := appendResponseInput(req, item); err != nil {
			return err
		}
	}
	if len(req.Messages) == 0 {
		return invalidResponses("at least one input message is required")
	}
	var err error
	req.Tools, err = flattenTools(tools)
	if err != nil {
		return err
	}
	choice := fields["tool_choice"]
	if len(choice) > 0 && !bytes.Equal(choice, []byte("null")) {
		var tc responseTool
		switch string(choice) {
		case `"none"`:
			req.ToolChoice = &domain.ToolChoice{Type: domain.ToolChoiceNone}
		case `"required"`:
			req.ToolChoice = &domain.ToolChoice{Type: domain.ToolChoiceAny}
		case `"auto"`:
			req.ToolChoice = &domain.ToolChoice{Type: domain.ToolChoiceAuto}
		default:
			if json.Unmarshal(choice, &tc) != nil || tc.Type != "function" || tc.Name == "" {
				return invalidResponses("unsupported tool_choice")
			}
			req.ToolChoice = &domain.ToolChoice{Type: domain.ToolChoiceTool, Name: qualifiedName(tc.Namespace, tc.Name)}
		}
	}
	if req.ParallelToolCalls != nil && !*req.ParallelToolCalls && len(tools) > 0 {
		if req.ToolChoice == nil {
			req.ToolChoice = &domain.ToolChoice{Type: domain.ToolChoiceAuto}
		}
		req.ToolChoice.DisableParallelToolUse = true
	}
	// input 已解析，避免在流式传输时继续保留整份请求体。
	delete(req.Responses, "input")
	req.Inbound = nil
	return nil
}

// EncodeResponsesRequest 使用实际路由模型，不能从客户端透传网关的认证信息。
func EncodeResponsesRequest(req *domain.ChatRequest) ([]byte, error) {
	if req.Responses != nil {
		if raw := req.Inbound; raw != nil && raw.Body != nil && raw.Model == req.Model &&
			(req.ResponseOperation != domain.CreateResponse || string(req.Responses["store"]) == strconv.FormatBool(req.StoreResponse)) {
			return raw.Body, nil
		}
		if req.Model != "" {
			req.Responses["model"], _ = json.Marshal(req.Model)
		}
		if req.ResponseOperation == domain.CreateResponse {
			req.Responses["store"], _ = json.Marshal(req.StoreResponse)
		}
		return json.Marshal(req.Responses)
	}
	var input []any
	for _, m := range req.Messages {
		if m.Role == domain.RoleSystem && req.System != "" {
			continue
		}
		var parts []any
		flush := func() {
			if len(parts) > 0 {
				input = append(input, map[string]any{"type": "message", "role": m.Role, "content": parts})
				parts = nil
			}
		}
		for _, p := range m.Content {
			switch p.Type {
			case domain.ContentTypeText:
				kind := "input_text"
				if m.Role == domain.RoleAssistant {
					kind = "output_text"
				}
				parts = append(parts, map[string]any{"type": kind, "text": p.Text})
			case domain.ContentTypeImage:
				url := p.URL
				if url == "" {
					url = "data:" + p.MediaType + ";base64," + p.Data
				}
				parts = append(parts, map[string]any{"type": "input_image", "image_url": url, "detail": "auto"})
			case domain.ContentTypeToolUse:
				flush()
				args, err := json.Marshal(p.ToolInput)
				if err != nil {
					return nil, err
				}
				input = append(input, map[string]any{"type": "function_call", "call_id": p.ToolID, "name": p.ToolName, "arguments": string(args)})
			case domain.ContentTypeToolResult:
				flush()
				input = append(input, map[string]any{"type": "function_call_output", "call_id": p.ToolUseID, "output": p.Text})
			}
		}
		flush()
	}
	data := map[string]any{"model": req.Model, "input": input, "stream": req.Stream, "store": false}
	if req.System != "" {
		data["instructions"] = req.System
	}
	if req.MaxTokens > 0 {
		data["max_output_tokens"] = req.MaxTokens
	}
	if req.Temperature != nil {
		data["temperature"] = req.Temperature
	}
	if req.TopP != nil {
		data["top_p"] = req.TopP
	}
	if req.ReasoningEffort != "" {
		data["reasoning"] = map[string]string{"effort": req.ReasoningEffort}
	}
	if req.ResponseFormat != nil {
		data["text"] = map[string]any{"format": responseFormat{req.ResponseFormat.Type, req.ResponseFormat.JSONSchema}}
	}
	if req.ParallelToolCalls != nil {
		data["parallel_tool_calls"] = req.ParallelToolCalls
	}
	if len(req.Tools) > 0 {
		tools := make([]responseTool, 0, len(req.Tools))
		for _, t := range req.Tools {
			strict := t.Strict
			if strict == nil {
				strict = new(bool)
			}
			tools = append(tools, responseTool{Type: "function", Name: t.Name, Description: t.Description, Parameters: t.InputSchema, Strict: strict})
		}
		data["tools"] = tools
	}
	if tc := req.ToolChoice; tc != nil {
		switch tc.Type {
		case domain.ToolChoiceAny:
			data["tool_choice"] = "required"
		case domain.ToolChoiceTool:
			data["tool_choice"] = map[string]string{"type": "function", "name": tc.Name}
		default:
			data["tool_choice"] = tc.Type
		}
		if tc.DisableParallelToolUse {
			data["parallel_tool_calls"] = false
		}
	}
	return json.Marshal(data)
}
