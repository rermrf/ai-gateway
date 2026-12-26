package anthropic

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"ai-gateway/internal/errs"
)

func TestClaudeCacheControls(t *testing.T) {
	for _, tc := range []struct {
		name, raw string
		valid     bool
	}{
		{"top with three", `{"tools":[{"cache_control":{"type":"ephemeral","ttl":"1h"}}],"system":[{"type":"text","text":"hi","cache_control":{"type":"ephemeral"}}],"messages":[{"content":[{"type":"text","text":"hi","cache_control":{"type":"ephemeral"}}]}],"cache_control":{"type":"ephemeral"}}`, true},
		{"top with four", `{"system":[{"cache_control":{}},{"cache_control":{}},{"cache_control":{}},{"cache_control":{}}],"cache_control":{}}`, false},
		{"invalid ttl", `{"cache_control":{"type":"ephemeral","ttl":"2h"}}`, false},
		{"wrong order", `{"tools":[{"cache_control":{"type":"ephemeral"}}],"messages":[{"content":[{"type":"text","cache_control":{"type":"ephemeral","ttl":"1h"}}]}]}`, false},
		{"wrong top order", `{"system":[{"cache_control":{"type":"ephemeral","ttl":"5m"}}],"cache_control":{"ttl":"1h"}}`, false},
		{"illegal thinking", `{"messages":[{"content":[{"type":"thinking","cache_control":{"type":"ephemeral"}}]}]}`, false},
		{"schema field", `{"tools":[{"input_schema":{"properties":{"cache_control":{"ttl":"9h"}}}}],"messages":[{"content":[{"type":"tool_result","content":"cache_control"}]}]}`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := inspectCache([]byte(tc.raw))
			if tc.valid {
				require.NoError(t, err)
			} else {
				require.Equal(t, errs.CodeInvalidRequest, errs.GetCode(err))
			}
		})
	}
	existing := []byte(`{"system":[{"type":"text","text":"custom"},{"type":"text","text":"You are Claude Code, test"}]}`)
	out, err := ensureClaudeCodeSystem(existing)
	require.NoError(t, err)
	require.Equal(t, existing, out)
}

func TestClaudeConvertedBreakpoints(t *testing.T) {
	for _, tc := range []struct {
		ttl, system string
		count       int
	}{
		{"off", "developer", 0}, {"5m", "developer", 3}, {"1h", "", 3},
	} {
		req := &messagesRequest{System: tc.system, Tools: []claudeTool{{Name: "one"}, {Name: "two"}},
			Messages: []claudeMessage{
				{Role: "user", Content: []contentBlock{{Type: "text", Text: "old"}}},
				{Role: "assistant", Content: []contentBlock{{Type: "text", Text: "old reply"}}},
				{Role: "user", Content: []contentBlock{{Type: "text", Text: "second"}}},
				{Role: "assistant", Content: []contentBlock{{Type: "thinking", Thinking: "thinking"}}},
				{Role: "user", Content: []contentBlock{{Type: "tool_result", Content: "result"}}},
			}}
		raw, err := encodeConvertedMessages(req, tc.ttl)
		require.NoError(t, err)
		require.Equal(t, tc.count, strings.Count(string(raw), `"cache_control"`))
		_, err = inspectCache(raw)
		require.NoError(t, err)
		if tc.ttl == "off" {
			continue
		}
		require.Equal(t, tc.count, strings.Count(string(raw), `"ttl":"`+tc.ttl+`"`))
		var body struct {
			System   []contentBlock
			Messages []claudeMessage
			Tools    []claudeTool
		}
		require.NoError(t, json.Unmarshal(raw, &body))
		if tc.system != "" {
			require.NotNil(t, body.System[0].CacheControl)
			require.Nil(t, body.Tools[1].CacheControl)
		} else {
			require.NotNil(t, body.Tools[1].CacheControl)
		}
		for i, msg := range body.Messages {
			require.Equal(t, i == 2 || i == 4, msg.Content[0].CacheControl != nil)
		}
	}
}

func TestClaudeCacheUsageMerge(t *testing.T) {
	var observer messageObserver
	first := observer.decode([]byte(`{"type":"message_start","message":{"usage":{"input_tokens":5,"cache_read_input_tokens":12,"cache_creation_input_tokens":19,"cache_creation":{"ephemeral_5m_input_tokens":8}}}}`))
	observer.decode([]byte(`{"type":"message_delta","usage":{"output_tokens":7,"cache_read_input_tokens":0,"cache_creation_input_tokens":0,"cache_creation":{"ephemeral_1h_input_tokens":11}}}`))
	observer.decode([]byte(`{"type":"message_delta","usage":{"cache_creation":{"ephemeral_1h_input_tokens":0}}}`))
	final := observer.decode([]byte(`{"type":"message_stop"}`)).Usage
	require.Equal(t, 12, *final.CachedTokens)
	require.Equal(t, 19, *final.CacheWriteTokens)
	require.Equal(t, 8, *final.CacheWrite5mTokens)
	require.Equal(t, 11, *final.CacheWrite1hTokens)
	require.Equal(t, 43, final.TotalTokens)
	require.Nil(t, first.Usage.CacheWrite1hTokens)
}
