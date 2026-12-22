package domain

import (
	"math"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestPriceSnapshot(t *testing.T) {
	rate := ModelRate{PromptPrice: 2, CompletionPrice: 10, Tiers: []RateTier{{AboveTokens: 100000, PromptPrice: 3, CompletionPrice: 15}}}
	tools := map[string]float64{"web_search_call": 0.01}
	snapshot := NewPriceSnapshot(rate, 0.6, tools)
	effective := rate.EffectiveRate(.6)
	require.Equal(t, 1.2, effective.PromptPrice)
	require.Equal(t, 9.0, effective.Tiers[0].CompletionPrice)
	require.Equal(t, 15.0, rate.Tiers[0].CompletionPrice)
	tools["web_search_call"] = 1
	rate.Tiers[0].PromptPrice = 50
	log := &UsageLog{InputTokens: 100000, OutputTokens: 10000, ToolCalls: map[string]int{"web_search_call": 2}}
	require.NoError(t, snapshot.Apply(log, 100000))
	require.Equal(t, 0.30, *log.BaseCost)
	require.Equal(t, 0.02, *log.ToolCost)
	require.Equal(t, 0.20, *log.Cost)
	require.Zero(t, *log.TierAboveTokens)
	require.NoError(t, snapshot.Apply(log, 100001))
	require.Equal(t, 0.45, *log.BaseCost)
	require.Equal(t, 0.29, *log.Cost)
	require.Equal(t, 100000, *log.TierAboveTokens)
	require.Equal(t, 3.0, *log.InputUnitPrice)
	require.Equal(t, 15.0, *log.OutputUnitPrice)
}

func TestPriceRounding(t *testing.T) {
	for _, tc := range []struct{ price, multiplier, want float64 }{
		{0.004, 2, 0.00000001}, // 先取整基础费用会丢失这一笔
		{0.005, 1, 0.00000001},
		{0.005, 0.6, 0},
		{0.01, 0.5, 0.00000001},
		{1000000, 0.000001, 0.000001},
		{1, 100, 0.0001},
	} {
		log := &UsageLog{InputTokens: 1}
		require.NoError(t, NewPriceSnapshot(ModelRate{PromptPrice: tc.price}, tc.multiplier, nil).Apply(log, 1))
		require.Equal(t, tc.want, *log.Cost)
	}
	for _, m := range []float64{0, -1, 0.0000001, 1.0000009, 100.1, math.Inf(1), math.NaN()} {
		require.False(t, ValidPriceMultiplier(m))
	}
}
