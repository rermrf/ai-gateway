package repository

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"ai-gateway/internal/domain"
)

func TestUsageSpeedRoundTrip(t *testing.T) {
	repo := &usageLogRepository{}
	speed := 55.25
	for _, value := range []*float64{nil, &speed} {
		raw, err := json.Marshal(billingSnapshot{Log: domain.UsageLog{OutputTokensPerSecond: value}})
		require.NoError(t, err)
		var snapshot billingSnapshot
		require.NoError(t, json.Unmarshal(raw, &snapshot))
		row := repo.toDAO(&snapshot.Log)
		require.Equal(t, value, row.OutputTokensPerSecond)
		require.Equal(t, value, repo.toDomain(row).OutputTokensPerSecond)
	}
}
