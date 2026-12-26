package openai

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"strings"

	"ai-gateway/internal/converter"
	"ai-gateway/internal/domain"
	"ai-gateway/internal/providers/native"
)

func (p *Provider) sendChat(ctx context.Context, req *domain.ChatRequest) (io.ReadCloser, error) {
	var body []byte
	var err error
	if req.IsNative() {
		body, err = converter.NativeMessageBody(req)
	} else {
		converted := p.toOpenAIRequest(req)
		converted.Stream = req.Stream
		if req.Stream {
			converted.StreamOptions = &streamOptions{IncludeUsage: true}
		}
		body, err = json.Marshal(converted)
	}
	if err != nil {
		return nil, err
	}
	return native.Post(ctx, p.client, p.baseURL+"/chat/completions", req, body, p.setRequestHeaders, p.logger)
}

// Chat 的 finish_reason 之后仍可能出现其他候选项和独立 usage 帧。只在 [DONE] 结束。
func observeChat(data []byte) domain.StreamDelta {
	if bytes.Equal(bytes.TrimSpace(data), []byte("[DONE]")) {
		return domain.StreamDelta{Type: "done"}
	}
	var chunk struct {
		Error   json.RawMessage `json:"error"`
		Usage   *usage          `json:"usage"`
		Choices []struct {
			Delta struct {
				Content   json.RawMessage   `json:"content"`
				Reasoning json.RawMessage   `json:"reasoning_content"`
				Refusal   string            `json:"refusal"`
				ToolCalls []json.RawMessage `json:"tool_calls"`
				Function  json.RawMessage   `json:"function_call"`
				Audio     json.RawMessage   `json:"audio"`
			} `json:"delta"`
		} `json:"choices"`
	}
	if json.Unmarshal(data, &chunk) != nil || (chunk.Error != nil && string(chunk.Error) != "null") {
		return domain.StreamDelta{Type: "error"}
	}
	d := domain.StreamDelta{Type: "event"}
	if chunk.Usage != nil {
		d.Usage = chunk.Usage.tokens()
	}
	for _, choice := range chunk.Choices {
		v := choice.Delta
		if hasValue(v.Content) || v.Refusal != "" || len(v.ToolCalls) > 0 || hasValue(v.Audio) || hasValue(v.Function) {
			d.HasOutput = true
			d.ReasoningOnly = false
			break
		}
		if hasValue(v.Reasoning) {
			d.HasOutput, d.ReasoningOnly = true, true
		}
	}
	return d
}

func hasValue(raw json.RawMessage) bool {
	return len(raw) > 0 && string(raw) != "null" && string(raw) != `""` && string(raw) != "[]"
}

// observeResponse 不重建工具调用或文本。HTTP 使用原生 SSE 帧，WebSocket 使用帧内的 JSON。
func observeResponse(data []byte) domain.StreamDelta {
	var e struct {
		Type     string          `json:"type"`
		Delta    json.RawMessage `json:"delta"`
		Sequence int             `json:"sequence_number"`
		Response responseObject  `json:"response"`
		Item     struct {
			Type string `json:"type"`
		} `json:"item"`
		Error json.RawMessage `json:"error"`
	}
	if json.Unmarshal(data, &e) != nil || e.Type == "" || strings.ContainsAny(e.Type, "\r\n") || hasValue(e.Error) {
		return domain.StreamDelta{Type: "error"}
	}
	d := domain.StreamDelta{Type: "event", EventType: e.Type, EventData: data, ResponseID: e.Response.ID}
	switch e.Type {
	case "response.completed", "response.incomplete":
		d.Type = "done"
		d.Usage = e.Response.tokens()
	case "response.failed", "response.cancelled", "error":
		d.Type = "error"
		d.EventData = nil
		d.Usage = e.Response.tokens()
		if e.Type == "response.failed" {
			// 保留失败终态和序号，不暴露上游原始错误。
			d.EventData, _ = json.Marshal(map[string]any{
				"type": e.Type, "sequence_number": e.Sequence,
				"response": map[string]any{
					"id": e.Response.ID, "model": e.Response.Model, "object": "response", "status": "failed",
					"output": []any{}, "usage": e.Response.Usage,
					"error": map[string]string{"code": "server_error", "message": "Upstream response failed"},
				},
			})
		}
	case "response.output_item.added":
		d.HasOutput = strings.HasSuffix(e.Item.Type, "_call")
	default:
		d.HasOutput = (strings.HasSuffix(e.Type, ".delta") && hasValue(e.Delta)) || strings.HasSuffix(e.Type, ".partial_image")
		d.ReasoningOnly = d.HasOutput && strings.HasPrefix(e.Type, "response.reasoning")
	}
	return d
}
