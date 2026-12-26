package converter

import (
	"encoding/json"
	"strings"
	"time"

	"github.com/google/uuid"

	"ai-gateway/internal/domain"
)

// ResponsesStream 只用于协议转换。非流式编码复用相同的输出项和终态构造逻辑。
type ResponsesStream struct {
	emit       func(string, any)
	sequence   int
	response   map[string]any
	items      []*responseOutput
	text       *responseOutput
	calls      map[int]*responseOutput
	namespaces map[string]string
}

type responseOutput struct {
	index                   int
	id, kind                string
	callID, name, namespace string
	value                   strings.Builder
}

func NewResponsesStream(req *domain.ChatRequest, emit func(string, any)) *ResponsesStream {
	parallel := req.ParallelToolCalls == nil || *req.ParallelToolCalls
	s := &ResponsesStream{
		emit: emit, calls: make(map[int]*responseOutput),
		response: map[string]any{
			"id": "resp_" + uuid.NewString(), "object": "response", "model": req.Model, "created_at": time.Now().Unix(),
			"status": "in_progress", "output": []any{}, "usage": nil, "error": nil, "incomplete_details": nil,
			"parallel_tool_calls": parallel, "store": false, "metadata": map[string]any{}, "tools": []any{}, "tool_choice": "auto",
		},
	}
	for _, k := range []string{"instructions", "max_output_tokens", "metadata", "reasoning", "temperature", "text", "tool_choice", "tools", "top_p"} {
		if raw := req.Responses[k]; raw != nil {
			s.response[k] = raw
		}
	}
	for _, t := range req.Tools {
		if t.Namespace != "" {
			if s.namespaces == nil {
				s.namespaces = make(map[string]string)
			}
			s.namespaces[t.Name] = t.Namespace
		}
	}
	s.event("response.created", map[string]any{"response": s.response})
	s.event("response.in_progress", map[string]any{"response": s.response})
	return s
}

func (s *ResponsesStream) event(name string, fields map[string]any) {
	if s.emit == nil {
		return
	}
	fields["type"] = name
	fields["sequence_number"] = s.sequence
	s.sequence++
	s.emit(name, fields)
}

func (o *responseOutput) part() map[string]any {
	if o.kind == "reasoning" {
		return map[string]any{"type": "summary_text", "text": o.value.String()}
	}
	return map[string]any{"type": "output_text", "text": o.value.String(), "annotations": []any{}, "logprobs": []any{}}
}

func (o *responseOutput) item(status string) map[string]any {
	m := map[string]any{"type": o.kind, "id": o.id, "status": status}
	parts := []any{}
	if status != "in_progress" {
		parts = append(parts, o.part())
	}
	switch o.kind {
	case "function_call":
		m["call_id"], m["name"], m["arguments"] = o.callID, o.name, o.value.String()
		if o.namespace != "" {
			m["namespace"] = o.namespace
		}
	case "reasoning":
		m["summary"] = parts
	case "message":
		m["role"], m["content"] = "assistant", parts
	}
	return m
}

func (o *responseOutput) fields() map[string]any {
	m := map[string]any{"output_index": o.index, "item_id": o.id}
	switch o.kind {
	case "reasoning":
		m["summary_index"] = 0
	case "message":
		m["content_index"] = 0
	}
	return m
}

func (s *ResponsesStream) setName(o *responseOutput, name string) {
	o.namespace = s.namespaces[name]
	o.name = name
	if o.namespace != "" {
		o.name = strings.TrimPrefix(name, o.namespace+"__")
	}
}

func (s *ResponsesStream) add(kind, id, name string) *responseOutput {
	prefix := map[string]string{"function_call": "fc_", "message": "msg_", "reasoning": "rs_"}[kind]
	o := &responseOutput{index: len(s.items), id: prefix + uuid.NewString(), kind: kind, callID: id}
	s.setName(o, name)
	s.items = append(s.items, o)
	s.event("response.output_item.added", map[string]any{"output_index": o.index, "item": o.item("in_progress")})
	if kind != "function_call" {
		fields := o.fields()
		fields["part"] = o.part()
		event := "response.content_part.added"
		if kind == "reasoning" {
			event = "response.reasoning_summary_part.added"
		}
		s.event(event, fields)
	}
	return o
}

func (s *ResponsesStream) append(o *responseOutput, value string) {
	if value == "" {
		return
	}
	o.value.WriteString(value)
	if s.emit == nil {
		return
	}
	fields := o.fields()
	fields["delta"] = value
	switch o.kind {
	case "message":
		fields["logprobs"] = []any{}
		s.event("response.output_text.delta", fields)
	case "reasoning":
		s.event("response.reasoning_summary_text.delta", fields)
	case "function_call":
		s.event("response.function_call_arguments.delta", fields)
	}
}

func (s *ResponsesStream) WriteDelta(d domain.StreamDelta) {
	if d.Content != nil {
		kind, value := "message", d.Content.Text
		if d.Type == "thinking" {
			kind, value = "reasoning", d.Content.Thinking
		}
		if value != "" {
			if s.text == nil || s.text.kind != kind {
				s.text = s.add(kind, "", "")
			}
			s.append(s.text, value)
		}
	}
	for _, call := range d.ToolCalls {
		o := s.calls[call.Index]
		if o == nil {
			s.text = nil
			o = s.add("function_call", call.ID, call.Name)
			s.calls[call.Index] = o
		}
		if call.ID != "" {
			o.callID = call.ID
		}
		if call.Name != "" {
			s.setName(o, call.Name)
		}
		s.append(o, call.Arguments)
	}
	switch d.Type {
	case "done":
		s.finish(d.FinishReason, d.Usage)
	case "error":
		if d.LeaseLost {
			s.response["error"] = map[string]string{"code": "scheduler_unavailable", "message": "Gateway scheduler unavailable"}
		} else if d.TimedOut {
			s.response["error"] = map[string]string{"code": "timeout", "message": "Upstream response timed out"}
		}
		s.finish(domain.FinishReasonError, d.Usage)
	}
}

func (s *ResponsesStream) endItem(o *responseOutput, item map[string]any) {
	fields := o.fields()
	if o.kind == "function_call" {
		fields["arguments"], fields["name"] = o.value.String(), o.name
		s.event("response.function_call_arguments.done", fields)
	} else {
		text, part := "output_text", "content_part"
		if o.kind == "reasoning" {
			text, part = "reasoning_summary_text", "reasoning_summary_part"
		} else {
			fields["logprobs"] = []any{}
		}
		fields["text"] = o.value.String()
		s.event("response."+text+".done", fields)
		fields = o.fields()
		fields["part"] = o.part()
		s.event("response."+part+".done", fields)
	}
	s.event("response.output_item.done", map[string]any{"output_index": o.index, "item": item})
}

func (s *ResponsesStream) finish(reason domain.FinishReason, u *domain.TokenUsage) {
	status := "completed"
	switch reason {
	case domain.FinishReasonLength:
		status = "incomplete"
		s.response["incomplete_details"] = map[string]string{"reason": "max_output_tokens"}
	case domain.FinishReasonError:
		status = "failed"
		if s.response["error"] == nil {
			s.response["error"] = map[string]string{"code": "server_error", "message": "Upstream stream failed"}
		}
	}
	output := make([]any, 0, len(s.items))
	for _, o := range s.items {
		item := o.item(status)
		if s.emit != nil && status != "failed" {
			s.endItem(o, item)
		}
		output = append(output, item)
	}
	s.response["output"] = output
	s.response["status"] = status
	if u != nil {
		cached := 0
		if u.CachedTokens != nil && *u.CachedTokens >= 0 && *u.CachedTokens <= u.ContextTokens() {
			cached = *u.CachedTokens
		}
		reasoning := 0
		if u.ReasoningTokens != nil {
			reasoning = *u.ReasoningTokens
		}
		s.response["usage"] = map[string]any{
			"input_tokens": u.ContextTokens(), "output_tokens": u.CompletionTokens, "total_tokens": u.ContextTokens() + u.CompletionTokens,
			"input_tokens_details": map[string]int{"cached_tokens": cached}, "output_tokens_details": map[string]int{"reasoning_tokens": reasoning},
		}
	}
	s.event("response."+status, map[string]any{"response": s.response})
}

func EncodeResponsesResponse(req *domain.ChatRequest, resp *domain.ChatResponse) ([]byte, error) {
	if resp.NativeBody != nil {
		return resp.NativeBody, nil
	}
	s := NewResponsesStream(req, nil)
	for i, p := range resp.Content {
		switch p.Type {
		case domain.ContentTypeToolUse:
			args, err := json.Marshal(p.ToolInput)
			if err != nil {
				return nil, err
			}
			s.WriteDelta(domain.StreamDelta{Type: "tool_use", ToolCalls: []domain.ToolCallDelta{{Index: i, ID: p.ToolID, Name: p.ToolName, Arguments: string(args)}}})
		case domain.ContentTypeText:
			s.WriteDelta(domain.StreamDelta{Type: "content", Content: &p})
		case domain.ContentTypeThinking:
			s.WriteDelta(domain.StreamDelta{Type: "thinking", Content: &p})
		}
	}
	s.finish(resp.FinishReason, resp.Usage)
	return json.Marshal(s.response)
}
