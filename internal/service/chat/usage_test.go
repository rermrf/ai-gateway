package chat

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/golang/mock/gomock"
	"github.com/stretchr/testify/require"

	"ai-gateway/internal/domain"
	"ai-gateway/internal/errs"
	"ai-gateway/internal/pkg/logger"
	gatewaymocks "ai-gateway/internal/service/gateway/mocks"
	usagemocks "ai-gateway/internal/service/usage/mocks"
)

func TestBillableResponseRequiresPersistence(t *testing.T) {
	ctrl := gomock.NewController(t)
	gw := gatewaymocks.NewMockGatewayService(ctrl)
	usage := usagemocks.NewMockService(ctrl)
	svc := NewService(gw, nil, usage, logger.NewNopLogger())
	meta := RequestMeta{UserID: 10}
	u := &domain.TokenUsage{PromptTokens: 30}
	usage.EXPECT().LogRequest(gomock.Any(), gomock.Any()).Return(errors.New("private storage error")).Times(2)
	gw.EXPECT().Chat(gomock.Any(), gomock.Any()).Return(&domain.ChatResponse{Usage: u}, nil)
	resp, err := svc.Chat(t.Context(), &domain.ChatRequest{Model: "model"}, meta)
	require.Nil(t, resp)
	require.Equal(t, errs.CodeInternalError, errs.GetCode(err))
	require.NotContains(t, err.Error(), "private")
	in := make(chan domain.StreamDelta, 1)
	in <- domain.StreamDelta{Type: "done", Usage: u, NativeFrame: []byte("data: [DONE]")}
	close(in)
	gw.EXPECT().ChatStream(gomock.Any(), gomock.Any()).Return((<-chan domain.StreamDelta)(in), "openai", nil)
	out, _, err := svc.ChatStream(t.Context(), &domain.ChatRequest{Model: "model", Stream: true}, meta)
	require.NoError(t, err)
	last := <-out
	require.Equal(t, "error", last.Type)
	require.Empty(t, last.NativeFrame)
	_, ok := <-out
	require.False(t, ok)
}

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
		require.Nil(t, record.DecodeTokensPerSecond, "只有一次有效输出，不能用结束帧时间估算")
		require.Positive(t, record.EndToEndTPS())
		require.Equal(t, &cached, record.CachedTokens)
		require.Nil(t, record.CacheWriteTokens)
		require.Equal(t, 20, record.InputTokens)
		require.Equal(t, 3, record.OutputTokens)
	case <-time.After(3 * time.Second):
		t.Fatal("missing usage log")
	}
}

func TestStreamOutputSpeed(t *testing.T) {
	start := time.Now().Add(-100 * time.Second)
	at := func(d domain.StreamDelta, offset time.Duration) domain.StreamDelta {
		d.ObservedAt = start.Add(offset)
		return d
	}
	usageFrame := domain.StreamDelta{Type: "event", Usage: &domain.TokenUsage{CompletionTokens: 111}}
	text := domain.StreamDelta{Type: "content", Content: &domain.ContentPart{Text: "word"}}
	native := domain.StreamDelta{Type: "event", HasOutput: true}
	first, last := at(native, 10*time.Second), at(native, 12*time.Second)
	done := domain.StreamDelta{Type: "done"}
	reasoning, invalid := 4400, 112
	withReasoning := domain.StreamDelta{Type: "done", Usage: &domain.TokenUsage{CompletionTokens: 5500, ReasoningTokens: &reasoning}}
	thinking := at(domain.StreamDelta{Type: "thinking", Content: &domain.ContentPart{Thinking: "thought"}}, time.Second)
	nativeThinking := at(domain.StreamDelta{Type: "event", HasOutput: true, ReasoningOnly: true}, time.Second)
	for _, tc := range []struct {
		name     string
		deltas   []domain.StreamDelta
		decode   float64
		endToEnd bool
	}{
		{"usage before done", []domain.StreamDelta{first, last, usageFrame, done}, 55, true},
		{"usage at done", []domain.StreamDelta{at(text, time.Second), at(text, 3*time.Second), {Type: "done", Usage: usageFrame.Usage}}, 55, true},
		{"native reasoning", []domain.StreamDelta{nativeThinking, first, at(native, 30*time.Second), withReasoning}, 54.95, true},
		{"converted reasoning", []domain.StreamDelta{thinking, at(text, 10*time.Second), at(text, 30*time.Second), withReasoning}, 54.95, true},
		{"unsplit reasoning", []domain.StreamDelta{thinking, last, usageFrame, done}, 10, true},
		{"only one visible frame", []domain.StreamDelta{thinking, last, withReasoning}, 0, true},
		{"invalid reasoning", []domain.StreamDelta{first, last, {Type: "done", Usage: &domain.TokenUsage{CompletionTokens: 111, ReasoningTokens: &invalid}}}, 0, true},
		{"buffered burst", []domain.StreamDelta{first, at(native, 10*time.Second+time.Microsecond), usageFrame, done}, 0, true},
		{"heartbeat", []domain.StreamDelta{first, {Type: "event", EventType: "ping"}, usageFrame, done}, 0, true},
		{"empty tool delta", []domain.StreamDelta{first, {Type: "tool_use", ToolCalls: []domain.ToolCallDelta{{}}}, usageFrame, done}, 0, true},
		{"tool arguments", []domain.StreamDelta{first, at(domain.StreamDelta{Type: "tool_use", ToolCalls: []domain.ToolCallDelta{{Arguments: "{}"}}}, 12*time.Second), usageFrame, done}, 55, true},
		{"estimated only", []domain.StreamDelta{text, text, done}, 0, false},
		{"early usage only", []domain.StreamDelta{usageFrame, text, text, done}, 0, false},
		{"partial snapshot", []domain.StreamDelta{first, last, {Type: "done", Usage: &domain.TokenUsage{CompletionTokens: 111, PartialOutput: true}}}, 0, false},
		{"failed", []domain.StreamDelta{first, last, usageFrame, {Type: "error"}}, 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			gw := gatewaymocks.NewMockGatewayService(ctrl)
			usage := usagemocks.NewMockService(ctrl)
			svc := NewService(gw, nil, usage, logger.NewNopLogger())
			in := make(chan domain.StreamDelta, len(tc.deltas))
			for _, d := range tc.deltas {
				in <- d
			}
			close(in)
			gw.EXPECT().ChatStream(gomock.Any(), gomock.Any()).Return((<-chan domain.StreamDelta)(in), "openai", nil)
			var recorded *domain.UsageLog
			usage.EXPECT().LogRequest(gomock.Any(), gomock.Any()).Do(func(_ context.Context, log *domain.UsageLog) { recorded = log })
			out, _, err := svc.ChatStream(t.Context(), &domain.ChatRequest{Model: "test", Stream: true}, RequestMeta{UserID: 5, StartedAt: start})
			require.NoError(t, err)
			for range out {
			}
			require.NotNil(t, recorded)
			require.Equal(t, tc.endToEnd, recorded.EndToEndTPS() > 0)
			if tc.decode > 0 {
				require.Equal(t, &tc.decode, recorded.DecodeTokensPerSecond)
			} else {
				require.Nil(t, recorded.DecodeTokensPerSecond)
			}
			if recorded.OutputTokens == 5500 {
				require.Equal(t, &reasoning, recorded.ReasoningTokens)
				require.Equal(t, 1000, *recorded.FirstTokenMs, "首字仍包含思考进度")
				require.Equal(t, 5500, recorded.TotalTokens(), "推理已包含在输出中")
			} else {
				require.Nil(t, recorded.ReasoningTokens)
			}
		})
	}
}

func TestStreamCancellationPreservesBufferedUsage(t *testing.T) {
	ctrl := gomock.NewController(t)
	gw := gatewaymocks.NewMockGatewayService(ctrl)
	usage := usagemocks.NewMockService(ctrl)
	svc := NewService(gw, nil, usage, logger.NewNopLogger())
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	in := make(chan domain.StreamDelta, 32)
	for range 31 {
		in <- domain.StreamDelta{Type: "content"}
	}
	in <- domain.StreamDelta{Type: "done", Usage: &domain.TokenUsage{PromptTokens: 20, CompletionTokens: 3}}
	close(in)
	req := &domain.ChatRequest{Model: "test", Stream: true}
	gw.EXPECT().ChatStream(gomock.Any(), req).Return((<-chan domain.StreamDelta)(in), "openai", nil)
	recorded := make(chan domain.UsageLog, 1)
	usage.EXPECT().LogRequest(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, log *domain.UsageLog) error { recorded <- *log; return nil })
	_, _, err := svc.ChatStream(ctx, req, RequestMeta{UserID: 5, StartedAt: time.Now()})
	require.NoError(t, err)
	cancel()
	select {
	case log := <-recorded:
		require.Equal(t, httpStatusClientClosed, log.StatusCode)
		require.Nil(t, log.DecodeTokensPerSecond)
		require.Zero(t, log.EndToEndTPS())
		require.Equal(t, 20, log.InputTokens)
		require.Equal(t, 3, log.OutputTokens)
	case <-time.After(3 * time.Second):
		t.Fatal("missing usage after cancellation")
	}
}
