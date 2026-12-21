package converter

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"ai-gateway/internal/domain"
	"ai-gateway/internal/errs"
)

func TestResponsesNamespaceRoundTrip(t *testing.T) {
	req, err := DecodeResponsesRequest([]byte(`{
  "model":"test",
  "tools":[{"type":"namespace","name":"crm","tools":[{"type":"function","name":"lookup","parameters":{"type":"object"}}]}],
  "input":[
   {"type":"function_call","namespace":"crm","name":"lookup","call_id":"call_a","arguments":"{}"},
   {"type":"function_call","name":"time","call_id":"call_b","arguments":"{}"},
   {"type":"function_call_output","call_id":"call_a","output":[{"type":"input_text","text":"output"}]},
   {"type":"function_call_output","call_id":"call_b","output":"noon"}
  ]
 }`))
	require.NoError(t, err)
	require.NoError(t, ResponsesToChat(req))
	require.Equal(t, "crm__lookup", req.Tools[0].Name)
	require.Len(t, req.Messages, 3)
	require.Len(t, req.Messages[0].Content, 2)
	require.Equal(t, "crm__lookup", req.Messages[0].Content[0].ToolName)
	require.Equal(t, "call_a", req.Messages[1].Content[0].ToolUseID)
	data, err := EncodeResponsesResponse(req, &domain.ChatResponse{Content: []domain.ContentPart{{
		Type: domain.ContentTypeToolUse, ToolName: "crm__lookup", ToolID: "call_new", ToolInput: map[string]any{"id": 42},
	}}})
	require.NoError(t, err)
	var response struct{ Output []responseInput }
	require.NoError(t, json.Unmarshal(data, &response))
	require.Len(t, response.Output, 1)
	require.Equal(t, "crm", response.Output[0].Namespace)
	require.Equal(t, "lookup", response.Output[0].Name)
	require.Equal(t, "call_new", response.Output[0].CallID)
	require.JSONEq(t, `{"id":42}`, response.Output[0].Arguments)
}

func TestResponsesStructuredOutput(t *testing.T) {
	req, err := DecodeResponsesRequest([]byte(`{"model":"test","input":"hello","text":{"format":{"type":"json_schema","schema":{"type":"object"},"name":"demo","strict":true}}}`))
	require.NoError(t, err)
	require.NoError(t, ResponsesToChat(req))
	require.Equal(t, "demo", req.ResponseFormat.JSONSchema.Name)
	require.True(t, req.ResponseFormat.JSONSchema.Strict)
	req.Responses = nil
	data, err := EncodeResponsesRequest(req)
	require.NoError(t, err)
	require.JSONEq(t, `{"model":"test","stream":false,"store":false,"input":[{"type":"message","role":"user","content":[{"type":"input_text","text":"hello"}]}],"text":{"format":{"type":"json_schema","schema":{"type":"object"},"name":"demo","strict":true}}}`, string(data))
}

func TestInvalidResponsesConversion(t *testing.T) {
	for _, body := range []string{
		`{"model":"m","input":[{"role":"user","content":[{"type":"input_file","file_id":"file"}]}]}`,
		`{"model":"m","input":[{"type":"function_call","name":"tool","arguments":"{","call_id":"a"}]}`,
		`{"model":"m","input":[{"type":"function_call_output","output":"x"}]}`,
		`{"model":"m","input":"hi","tools":[{"type":"function","name":"g__a"},{"type":"namespace","name":"g","tools":[{"type":"function","name":"a"}]}]}`,
		`{"model":"m","input":"hi","tool_choice":{"type":"file_search"}}`,
	} {
		req, err := DecodeResponsesRequest([]byte(body))
		require.NoError(t, err)
		require.ErrorIs(t, ResponsesToChat(req), errs.ErrInvalidRequest)
	}
}
