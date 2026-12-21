package chat

import (
	"context"
	"testing"
	"time"

	"github.com/golang/mock/gomock"
	"github.com/stretchr/testify/require"

	"ai-gateway/internal/domain"
	"ai-gateway/internal/pkg/logger"
	gatewaymocks "ai-gateway/internal/service/gateway/mocks"
	usagemocks "ai-gateway/internal/service/usage/mocks"
)

func TestStreamUsageSnapshot(t *testing.T) {
	ctrl := gomock.NewController(t)
	gw := gatewaymocks.NewMockGatewayService(ctrl)
	usage := usagemocks.NewMockService(ctrl)
	svc := NewService(gw, nil, usage, logger.NewNopLogger())
	in := make(chan domain.StreamDelta, 3)
	in <- domain.StreamDelta{Type: "content"}
	in <- domain.StreamDelta{Type: "content", Content: &domain.ContentPart{Text: "ok"}}
	cached := 0
	in <- domain.StreamDelta{Type: "done", Usage: &domain.TokenUsage{PromptTokens: 20, CompletionTokens: 3, CachedTokens: &cached}}
	close(in)
	req := &domain.ChatRequest{Model: "test", Stream: true, ReasoningEffort: "high", ChannelID: 3, ChannelName: "primary"}
	gw.EXPECT().ChatStream(gomock.Any(), req).Return((<-chan domain.StreamDelta)(in), "openai", nil)
	recorded := make(chan domain.UsageLog, 1)
	usage.EXPECT().LogRequest(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, log *domain.UsageLog) error { recorded <- *log; return nil })
	out, _, err := svc.ChatStream(t.Context(), req, RequestMeta{ClientProtocol: "anthropic", UserID: 5, APIKeyName: "dev", APIKeyMasked: "demo****test", StartedAt: time.Now().Add(-time.Second)})
	require.NoError(t, err)
	for range out {
	}
	select {
	case record := <-recorded:
		require.Equal(t, "dev", record.APIKeyName)
		require.Equal(t, "demo****test", record.APIKeyMasked)
		require.Equal(t, "primary", record.ChannelName)
		require.Equal(t, "anthropic", record.ClientProtocol)
		require.Equal(t, "openai", record.Provider)
		require.Equal(t, "high", record.ReasoningEffort)
		require.NotNil(t, record.FirstTokenMs)
		require.GreaterOrEqual(t, *record.FirstTokenMs, 1000)
		require.GreaterOrEqual(t, record.LatencyMs, *record.FirstTokenMs)
		require.Equal(t, &cached, record.CachedTokens)
		require.Nil(t, record.CacheWriteTokens)
		require.Equal(t, 20, record.InputTokens)
		require.Equal(t, 3, record.OutputTokens)
	case <-time.After(3 * time.Second):
		t.Fatal("missing usage log")
	}
}
