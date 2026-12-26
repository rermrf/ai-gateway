package repository

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"ai-gateway/internal/domain"
	"ai-gateway/internal/repository/dao"
)

func TestUsageSpeedRoundTrip(t *testing.T) {
	repo := &usageLogRepository{}
	speed, reasoning, zero := 54.95, 4400, 0
	yes, no := true, false
	for _, log := range []domain.UsageLog{
		{OutputTokensReported: &yes, ReasoningTokens: &reasoning, DecodeTokensPerSecond: &speed},
		{OutputTokensReported: &yes, ReasoningTokens: &zero},
		{OutputTokensReported: &no},
		{},
	} {
		raw, err := json.Marshal(billingSnapshot{Log: log})
		require.NoError(t, err)
		var snapshot billingSnapshot
		require.NoError(t, json.Unmarshal(raw, &snapshot))
		got := repo.toDomain(repo.toDAO(&snapshot.Log))
		require.Equal(t, log.OutputTokensReported, got.OutputTokensReported)
		require.Equal(t, log.ReasoningTokens, got.ReasoningTokens)
		require.Equal(t, log.DecodeTokensPerSecond, got.DecodeTokensPerSecond)
	}
}

func TestLegacyUsageSpeedIsNotReused(t *testing.T) {
	repo := &usageLogRepository{}
	old := 274.95
	log := repo.toDomain(&dao.UsageLog{StatusCode: 200, OutputTokens: 5500, LatencyMs: 100000, DecodeTokensPerSecond: &old})
	require.Nil(t, log.DecodeTokensPerSecond)
	require.Equal(t, 55.0, log.EndToEndTPS())
	var snapshot billingSnapshot
	require.NoError(t, json.Unmarshal([]byte(`{"log":{"statusCode":200,"outputTokens":5500,"latencyMs":100000,"outputTokensPerSecond":274.95}}`), &snapshot))
	require.Nil(t, snapshot.Log.DecodeTokensPerSecond)
	require.Equal(t, 55.0, snapshot.Log.EndToEndTPS())
}
