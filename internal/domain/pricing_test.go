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

func TestCacheReadPricing(t *testing.T) {
	readPrice, free := 0.4, 0.0
	rate := ModelRate{PromptPrice: 8, CompletionPrice: 40, CacheReadPrice: &readPrice,
		Tiers: []RateTier{{AboveTokens: 110000, PromptPrice: 10}, {AboveTokens: 120000, PromptPrice: 12, CacheReadPrice: &free}}}
	snapshot := NewPriceSnapshot(rate, 1, nil)
	quote := rate.EffectiveRate(0.5)
	require.Equal(t, 0.2, *quote.CacheReadPrice)
	require.Equal(t, 0.0, *quote.Tiers[1].CacheReadPrice)
	readPrice, free = 99, 99
	cached := 5504
	log := UsageLog{InputTokens: 104299, OutputTokens: 275, CachedTokens: &cached, Provider: ProtocolResponses}
	require.NoError(t, snapshot.Apply(&log, 104299))
	require.Equal(t, 0.8035616, *log.Cost)
	require.Equal(t, 0.0022016, *log.CacheReadCost)
	require.Equal(t, 0.79036, *log.InputCost)
	require.Equal(t, 0.4, *log.CacheReadUnitPrice)
	snapshot.Multiplier = 2
	log.InputTokens, log.OutputTokens, cached = 120000, 0, 100000
	require.NoError(t, snapshot.Apply(&log, 120000))
	require.Equal(t, 0.48, *log.Cost)
	require.Equal(t, 110000, *log.TierAboveTokens)
	log.InputTokens++
	require.NoError(t, snapshot.Apply(&log, 120001))
	require.Equal(t, 0.480024, *log.Cost)
	require.Zero(t, *log.CacheReadCost)
	require.Zero(t, *log.CacheReadUnitPrice)
	log.Provider = ProtocolAnthropic
	log.InputTokens = 1000
	require.NoError(t, snapshot.Apply(&log, 101000))
	require.Equal(t, 0.096, *log.Cost)
	log.InputTokens, log.UserID = 0, 1
	require.True(t, log.Billable())
	require.NoError(t, snapshot.Apply(&log, 100000))
	require.Equal(t, 0.08, *log.Cost)
}

func TestCacheReadLegacyAndInvalidSamples(t *testing.T) {
	readPrice := 0.3
	cached := 700
	log := UsageLog{InputTokens: 1000, CachedTokens: &cached, Provider: ProtocolChat}
	s := NewPriceSnapshot(ModelRate{PromptPrice: 2}, 1, nil)
	require.NoError(t, s.Apply(&log, 1000))
	require.Equal(t, 0.002, *log.Cost)
	require.Nil(t, log.CacheReadCost)
	s.CacheReadPrice = &readPrice
	for _, n := range []int{-1, 1001} {
		log.CachedTokens = &n
		require.NoError(t, s.Apply(&log, 1000))
		require.Equal(t, 0.002, *log.Cost)
		require.Nil(t, log.CacheReadCost)
	}
}

func TestClaudeCacheWriteTiers(t *testing.T) {
	short, long, free := 4.0, 8.0, 0.0
	rate := ModelRate{CacheWrite5mPrice: &short, CacheWrite1hPrice: &long, Tiers: []RateTier{{AboveTokens: 10000, CacheWrite1hPrice: &free}}}
	snapshot := NewPriceSnapshot(rate, 1, nil)
	quote := rate.EffectiveRate(0.5)
	require.Equal(t, 2.0, *quote.CacheWrite5mPrice)
	require.Equal(t, 4.0, *quote.CacheWrite1hPrice)
	require.Zero(t, *quote.Tiers[0].CacheWrite1hPrice)
	short, long, free = 9, 9, 9
	write, oneHour := 10000, 2000
	log := UsageLog{UserID: 1, Provider: ProtocolAnthropic, CacheWriteTokens: &write, CacheWrite1hTokens: &oneHour}
	require.True(t, log.Billable())
	require.NoError(t, snapshot.Apply(&log, write))
	require.Equal(t, 0.048, *log.Cost)
	write++
	require.NoError(t, snapshot.Apply(&log, write))
	require.Equal(t, 0.032004, *log.Cost)
	require.Zero(t, *log.CacheWrite1hCost)
	// 总量与明细冲突时不重复收费。
	oneHour = 20000
	require.NoError(t, snapshot.Apply(&log, write))
	require.Equal(t, 0.040004, *log.Cost)
	require.Nil(t, log.CacheWrite1hCost)
	log.CacheWrite1hTokens = nil
	require.NoError(t, snapshot.Apply(&log, write))
	require.Equal(t, 0.040004, *log.Cost)
	require.NoError(t, NewPriceSnapshot(ModelRate{}, 1, nil).Apply(&log, write))
	require.Zero(t, *log.Cost)
	log.Provider = ProtocolResponses
	require.NoError(t, snapshot.Apply(&log, write))
	require.Zero(t, *log.Cost)
	require.Nil(t, log.CacheWrite5mCost)
}
