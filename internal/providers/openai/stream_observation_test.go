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
