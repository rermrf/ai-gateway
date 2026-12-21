package converter

import (
	"maps"
	"slices"
	"strings"

	"ai-gateway/internal/domain"
)

// AnthropicStream 按请求维护内容块状态，避免并行请求共享工具参数。
type AnthropicStream struct {
	converter *AnthropicConverter
	emit      func(string, any)
	index     int
	block     string
	tools     map[int]*pendingTool
}

type pendingTool struct {
	id, name  string
	arguments strings.Builder
}

func (c *AnthropicConverter) NewStream(model string, emit func(string, any)) *AnthropicStream {
	emit("message_start", map[string]any{"type": "message_start", "message": map[string]any{
		"id": GenerateID(), "type": "message", "role": "assistant", "model": model,
		"content": []contentBlock{}, "stop_reason": nil, "stop_sequence": nil, "usage": claudeUsage{},
	}})
	return &AnthropicStream{converter: c, emit: emit, tools: make(map[int]*pendingTool)}
}

func (s *AnthropicStream) startBlock(kind string, block map[string]any) {
	s.block = kind
	block["type"] = kind
	s.emit("content_block_start", map[string]any{"type": "content_block_start", "index": s.index, "content_block": block})
}

func (s *AnthropicStream) stopBlock() {
	if s.block == "" {
		return
	}
	s.emit("content_block_stop", map[string]any{"type": "content_block_stop", "index": s.index})
	s.block = ""
	s.index++
}

func (s *AnthropicStream) WriteDelta(delta domain.StreamDelta) {
	switch delta.Type {
	case "content", "thinking":
		if delta.Content == nil {
			return
		}
		kind := "text"
		if delta.Type == "thinking" {
			kind = "thinking"
		}
		if s.block != kind {
			s.stopBlock()
			s.startBlock(kind, map[string]any{kind: ""})
		}
		s.emit("content_block_delta", s.converter.deltaEvent(&delta, s.index))
	case "tool_use":
		// OpenAI 的多个调用可以交错出现，Anthropic 需要逐个输出完整的内容块。
		for _, call := range delta.ToolCalls {
			tool := s.tools[call.Index]
			if tool == nil {
				tool = &pendingTool{}
				s.tools[call.Index] = tool
			}
			if call.ID != "" {
				tool.id = call.ID
			}
			if call.Name != "" {
				tool.name = call.Name
			}
			tool.arguments.WriteString(call.Arguments)
		}
	case "done":
		s.stopBlock()
		for _, index := range slices.Sorted(maps.Keys(s.tools)) {
			tool := s.tools[index]
			s.startBlock("tool_use", map[string]any{"id": tool.id, "name": tool.name, "input": map[string]any{}})
			if tool.arguments.Len() > 0 {
				blockIndex := s.index
				s.emit("content_block_delta", streamEvent{Type: "content_block_delta", Index: &blockIndex,
					Delta: &streamDelta{Type: "input_json_delta", PartialJSON: tool.arguments.String()},
				})
			}
			s.stopBlock()
		}
		s.emit("message_delta", s.converter.deltaEvent(&delta, s.index))
		s.emit("message_stop", map[string]string{"type": "message_stop"})
	}
}
