package openai

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"ai-gateway/internal/converter"
	"ai-gateway/internal/domain"
	"ai-gateway/internal/errs"
	"ai-gateway/internal/pkg/logger"
)

func (p *Provider) sendResponses(ctx context.Context, req *domain.ChatRequest) (io.ReadCloser, error) {
	body, err := converter.EncodeResponsesRequest(req)
	if err != nil {
		return nil, err
	}
	r, err := http.NewRequestWithContext(ctx, http.MethodPost, p.baseURL+"/responses", bytes.NewReader(body))
	if err != nil {
		return nil, errs.ErrProviderError
	}
	p.setHeaders(r)
	if req.Stream {
		r.Header.Set("Accept", "text/event-stream")
	}
	resp, err := p.client.Do(r)
	if err != nil {
		if errors.Is(err, context.Canceled) {
			return nil, context.Canceled
		}
		if errors.Is(err, context.DeadlineExceeded) {
			return nil, errs.ErrProviderTimeout
		}
		p.logger.Warn("Responses request failed", logger.Error(err))
		return nil, errs.ErrProviderError
	}
	if resp.StatusCode == http.StatusOK {
		return resp.Body, nil
	}
	defer func() { _ = resp.Body.Close() }()
	p.logger.Warn("Responses upstream returned error", logger.Int("status", resp.StatusCode))
	switch resp.StatusCode {
	case http.StatusBadRequest, http.StatusUnprocessableEntity:
		return nil, errs.New(errs.CodeInvalidRequest, "Upstream rejected the Responses request")
	case http.StatusTooManyRequests:
		return nil, errs.ErrRateLimited
	case http.StatusRequestTimeout, http.StatusGatewayTimeout:
		return nil, errs.ErrProviderTimeout
	default:
		return nil, errs.ErrProviderError
	}
}

type responsesUsage struct {
	OutputDetails struct {
		Reasoning int `json:"reasoning_tokens"`
	} `json:"output_tokens_details"`
	Input   int `json:"input_tokens"`
	Output  int `json:"output_tokens"`
	Total   int `json:"total_tokens"`
	Details struct {
		Cached *int `json:"cached_tokens"`
	} `json:"input_tokens_details"`
}

func (u *responsesUsage) tokens() *domain.TokenUsage {
	if u == nil {
		return nil
	}
	return &domain.TokenUsage{PromptTokens: u.Input, CompletionTokens: u.Output, TotalTokens: u.Total, CachedTokens: u.Details.Cached, ReasoningTokens: u.OutputDetails.Reasoning}
}

type responseObject struct {
	ID     string            `json:"id"`
	Model  string            `json:"model"`
	Status string            `json:"status"`
	Output []json.RawMessage `json:"output"`
	Usage  *responsesUsage   `json:"usage"`
}

type outputItem struct {
	Type      string `json:"type"`
	CallID    string `json:"call_id"`
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
	Content   []struct {
		Type    string `json:"type"`
		Text    string `json:"text"`
		Refusal string `json:"refusal"`
	} `json:"content"`
}

func (p *Provider) responses(ctx context.Context, req *domain.ChatRequest) (*domain.ChatResponse, error) {
	body, err := p.sendResponses(ctx, req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = body.Close() }()
	data, err := io.ReadAll(body)
	var obj responseObject
	if err != nil || json.Unmarshal(data, &obj) != nil || obj.ID == "" || (obj.Status != "completed" && obj.Status != "incomplete") {
		return nil, errs.ErrProviderError
	}
	result := &domain.ChatResponse{ID: obj.ID, Model: obj.Model, Usage: obj.Usage.tokens(), FinishReason: domain.FinishReasonStop}
	if req.Responses != nil {
		result.ResponsesBody = data
		return result, nil
	}
	for _, raw := range obj.Output {
		var item outputItem
		if json.Unmarshal(raw, &item) != nil {
			return nil, errs.ErrProviderError
		}
		switch item.Type {
		case "message":
			for _, part := range item.Content {
				text := part.Text
				if part.Type == "refusal" {
					text = part.Refusal
				}
				result.Content = append(result.Content, domain.ContentPart{Type: domain.ContentTypeText, Text: text})
			}
		case "function_call":
			var args map[string]any
			if json.Unmarshal([]byte(item.Arguments), &args) != nil {
				return nil, errs.ErrProviderError
			}
			result.Content = append(result.Content, domain.ContentPart{Type: domain.ContentTypeToolUse, ToolName: item.Name, ToolID: item.CallID, ToolInput: args})
			result.FinishReason = domain.FinishReasonToolCalls
		}
	}
	if obj.Status == "incomplete" {
		result.FinishReason = domain.FinishReasonLength
	}
	return result, nil
}

func (p *Provider) responsesStream(ctx context.Context, req *domain.ChatRequest) (<-chan domain.StreamDelta, error) {
	body, err := p.sendResponses(ctx, req)
	if err != nil {
		return nil, err
	}
	ch := make(chan domain.StreamDelta, 16)
	go func() {
		defer close(ch)
		defer func() { _ = body.Close() }()
		send := func(d domain.StreamDelta) bool {
			select {
			case ch <- d:
				return true
			case <-ctx.Done():
				return false
			}
		}
		decoder := responseStreamDecoder{native: req.Responses != nil, calls: make(map[int]*responseCall)}
		scanner := bufio.NewScanner(body)
		scanner.Buffer(make([]byte, 4096), 16<<20)
		var data []byte
		for scanner.Scan() {
			line := scanner.Text()
			if line != "" {
				if s, ok := strings.CutPrefix(line, "data:"); ok {
					if len(data) > 0 {
						data = append(data, '\n')
					}
					data = append(data, strings.TrimPrefix(s, " ")...)
					if len(data) > 16<<20 {
						break
					}
				}
				continue
			}
			if len(data) == 0 {
				continue
			}
			d := decoder.decode(data)
			data = nil
			if d.Type != "" && !send(d) {
				return
			}
			if d.Type == "done" || d.Type == "error" {
				return
			}
		}
		if ctx.Err() == nil {
			p.logger.Warn("Responses stream ended without terminal event", logger.Error(scanner.Err()))
			send(domain.StreamDelta{Type: "error", FinishReason: domain.FinishReasonError})
		}
	}()
	return ch, nil
}

type responseCall struct {
	index        int
	hasArguments bool
}

type responseStreamDecoder struct {
	native bool
	// Responses output_index 也包含消息和推理，Chat 工具索引必须单独连续编号。
	calls map[int]*responseCall
}

func (s *responseStreamDecoder) decode(data []byte) domain.StreamDelta {
	var e struct {
		Type      string          `json:"type"`
		Sequence  int             `json:"sequence_number"`
		Index     int             `json:"output_index"`
		Delta     json.RawMessage `json:"delta"`
		Arguments string          `json:"arguments"`
		Item      json.RawMessage `json:"item"`
		Response  responseObject  `json:"response"`
	}
	failed := domain.StreamDelta{Type: "error", FinishReason: domain.FinishReasonError}
	if json.Unmarshal(data, &e) != nil || e.Type == "" || strings.ContainsAny(e.Type, "\r\n") {
		return failed
	}
	var d domain.StreamDelta
	if s.native {
		d.Type = "event"
		d.EventType = e.Type
		d.EventData = data
	}
	switch e.Type {
	case "response.output_text.delta", "response.refusal.delta", "response.reasoning_summary_text.delta":
		var text string
		if json.Unmarshal(e.Delta, &text) != nil {
			return failed
		}
		d.Type = "content"
		d.Content = &domain.ContentPart{Type: domain.ContentTypeText, Text: text}
		if e.Type == "response.reasoning_summary_text.delta" {
			d.Type = "thinking"
			d.Content = &domain.ContentPart{Type: domain.ContentTypeThinking, Thinking: text}
		}
	case "response.output_item.added", "response.output_item.done":
		var item struct {
			Type      string `json:"type"`
			Name      string `json:"name"`
			CallID    string `json:"call_id"`
			Arguments string `json:"arguments"`
		}
		if json.Unmarshal(e.Item, &item) != nil {
			return failed
		}
		if item.Type != "function_call" {
			break
		}
		if call := s.calls[e.Index]; call != nil {
			if !call.hasArguments && item.Arguments != "" {
				d.Type = "tool_use"
				d.ToolCalls = []domain.ToolCallDelta{{Index: call.index, Arguments: item.Arguments}}
				call.hasArguments = true
			}
			break
		}
		idx := len(s.calls)
		s.calls[e.Index] = &responseCall{index: idx, hasArguments: item.Arguments != ""}
		d.Type = "tool_use"
		d.ToolCalls = []domain.ToolCallDelta{{Index: idx, ID: item.CallID, Name: item.Name, Arguments: item.Arguments}}
	case "response.function_call_arguments.delta", "response.function_call_arguments.done":
		call := s.calls[e.Index]
		if call == nil {
			if s.native {
				return d
			}
			return failed
		}
		// 部分上游仅发送 done 的完整参数。已发过增量时不要重复拼接。
		args := e.Arguments
		if e.Type == "response.function_call_arguments.done" {
			if call.hasArguments {
				break
			}
		} else if json.Unmarshal(e.Delta, &args) != nil {
			return failed
		}
		if args != "" {
			call.hasArguments = true
			d.Type = "tool_use"
			d.ToolCalls = []domain.ToolCallDelta{{Index: call.index, Arguments: args}}
		}
	case "response.completed", "response.incomplete":
		d.Type = "done"
		d.Usage = e.Response.Usage.tokens()
		d.FinishReason = domain.FinishReasonStop
		if len(s.calls) > 0 {
			d.FinishReason = domain.FinishReasonToolCalls
		}
		if e.Type == "response.incomplete" {
			d.FinishReason = domain.FinishReasonLength
		}
	case "response.failed", "response.cancelled", "error":
		failed.Usage = e.Response.Usage.tokens()
		if s.native && e.Type == "response.failed" {
			// 保留失败终态和序号，不暴露上游错误正文。
			failed.EventType = e.Type
			failed.EventData, _ = json.Marshal(map[string]any{
				"type": e.Type, "sequence_number": e.Sequence,
				"response": map[string]any{
					"id": e.Response.ID, "model": e.Response.Model, "object": "response", "status": "failed",
					"output": []any{}, "usage": e.Response.Usage,
					"error": map[string]string{"code": "server_error", "message": "Upstream response failed"},
				},
			})
		}
		return failed
	}
	return d
}
