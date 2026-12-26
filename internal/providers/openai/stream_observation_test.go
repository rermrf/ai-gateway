package openai

import (
	"io"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"ai-gateway/internal/domain"
	"ai-gateway/internal/pkg/logger"
)

func TestConvertedUsageFrameCannotCompleteTruncatedStream(t *testing.T) {
	p := &Provider{logger: logger.NewNopLogger()}
	ch := make(chan domain.StreamDelta, 2)
	p.readStream(t.Context(), io.NopCloser(strings.NewReader("data: {\"choices\":[],\"usage\":{\"prompt_tokens\":6,\"completion_tokens\":4}}\n\n")), ch)
	d := <-ch
	require.Equal(t, "error", d.Type)
	require.Equal(t, "early_eof", d.FailureReason)
	require.NotNil(t, d.Usage)
	require.Equal(t, 4, d.Usage.CompletionTokens)
	_, ok := <-ch
	require.False(t, ok)
}

func TestNativeOutputBoundaries(t *testing.T) {
	d := observeChat([]byte(`{"choices":[{"delta":{"reasoning_content":"thought"}}]}`))
	require.True(t, d.HasOutput && d.ReasoningOnly)
	d = observeChat([]byte(`{"choices":[{"delta":{"reasoning_content":"thought"}},{"delta":{"content":"answer"}}]}`))
	require.True(t, d.HasOutput && !d.ReasoningOnly)
	d = observeChat([]byte(`{"choices":[],"usage":{"completion_tokens":10,"completion_tokens_details":{"reasoning_tokens":4}}}`))
	require.False(t, d.HasOutput)
	require.Equal(t, 4, *d.Usage.ReasoningTokens)
	d = observeResponse([]byte(`{"type":"response.reasoning_summary_text.delta","delta":"summary"}`))
	require.True(t, d.HasOutput && d.ReasoningOnly)
	d = observeResponse([]byte(`{"type":"response.output_text.delta","delta":""}`))
	require.False(t, d.HasOutput)
	d = observeResponse([]byte(`{"type":"response.output_text.delta","delta":"answer"}`))
	require.True(t, d.HasOutput && !d.ReasoningOnly)
}

func TestConvertedStreamKeepsEarlyUsageOutOfSpeed(t *testing.T) {
	p := &Provider{logger: logger.NewNopLogger()}
	ch := make(chan domain.StreamDelta, 2)
	p.readStream(t.Context(), io.NopCloser(strings.NewReader(`data: {"choices":[],"usage":{"completion_tokens":4}}

data: {"choices":[{"delta":{"content":"more"}}]}

data: [DONE]
`)), ch)
	require.False(t, (<-ch).ObservedAt.IsZero())
	d := <-ch
	require.Equal(t, "done", d.Type)
	require.True(t, d.Usage.PartialOutput)
	require.Equal(t, 4, d.Usage.CompletionTokens)
}
