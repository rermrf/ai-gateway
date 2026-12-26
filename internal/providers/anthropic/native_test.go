package anthropic

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestStreamOutputRequiresFinalUsage(t *testing.T) {
	for _, final := range []bool{false, true} {
		var observer messageObserver
		observer.decode([]byte(`{"type":"message_start","message":{"usage":{"input_tokens":8,"output_tokens":1}}}`))
		observer.decode([]byte(`{"type":"content_block_delta","delta":{"type":"text_delta","text":"answer"}}`))
		if final {
			observer.decode([]byte(`{"type":"message_delta","usage":{"output_tokens":20}}`))
		}
		observer.decode([]byte(`{"type":"message_delta","usage":{"output_tokens":0}}`))
		d := observer.decode([]byte(`{"type":"message_stop"}`))
		require.Equal(t, !final, d.Usage.PartialOutput)
		require.Equal(t, 8, d.Usage.PromptTokens)
		if final {
			require.Equal(t, 20, d.Usage.CompletionTokens)
		} else {
			require.Equal(t, 1, d.Usage.CompletionTokens)
		}
	}
}
