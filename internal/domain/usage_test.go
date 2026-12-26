package domain

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestEndToEndTPS(t *testing.T) {
	yes, no := true, false
	reasoning, first := 4400, 80000
	log := UsageLog{StatusCode: 200, OutputTokens: 5500, LatencyMs: 100000}
	require.Equal(t, 55.0, log.EndToEndTPS(), "历史记录可以按总耗时计算")
	log.OutputTokensReported, log.ReasoningTokens = &yes, &reasoning
	log.IsStream, log.FirstTokenMs = &yes, &first
	require.Equal(t, 55.0, log.EndToEndTPS(), "不能减首字时间、推理 Token 或首个 Token")
	log.IsStream, log.FirstTokenMs = &no, nil
	require.Equal(t, 55.0, log.EndToEndTPS())
	log.OutputTokens, log.LatencyMs = 1, 2500
	log.ReasoningTokens = nil
	require.Equal(t, 0.4, log.EndToEndTPS())
	for _, invalid := range []UsageLog{
		{StatusCode: 200, OutputTokens: 2, LatencyMs: 150, OutputTokensReported: &no},
		{StatusCode: 200, OutputTokens: 2, LatencyMs: 150, ErrorMessage: "后台任务已取消"},
		{StatusCode: 200, OutputTokens: 2, LatencyMs: 150, LocalReject: true},
		{StatusCode: 502, OutputTokens: 2, LatencyMs: 150},
		{StatusCode: 499, OutputTokens: 2, LatencyMs: 150},
		{StatusCode: 200, OutputTokens: 2},
		{StatusCode: 200, LatencyMs: 150},
	} {
		require.Zero(t, invalid.EndToEndTPS())
	}
}
