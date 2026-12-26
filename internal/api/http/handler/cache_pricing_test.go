package handler

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"ai-gateway/internal/domain"
)

func TestUpdateCacheReadPrice(t *testing.T) {
	base, tier := 0.8, 1.6
	rate := domain.ModelRate{CacheReadPrice: &base, Tiers: []domain.RateTier{{AboveTokens: 100, CacheReadPrice: &tier}}}
	for _, tc := range []struct {
		field          string
		want, wantTier *float64
	}{
		{"", &base, &tier},
		{`,"cacheReadPrice":0`, new(float64), new(float64)},
		{`,"cacheReadPrice":null`, nil, nil},
	} {
		var req CreateModelRateRequest
		require.NoError(t, json.Unmarshal([]byte(`{"modelPattern":"demo","promptPrice":8,"completionPrice":40`+tc.field+`,"tiers":[{"aboveTokens":100,"promptPrice":16,"completionPrice":80`+tc.field+`}]}`), &req))
		req.apply(&rate)
		require.Equal(t, tc.want, rate.CacheReadPrice)
		require.Equal(t, tc.wantTier, rate.Tiers[0].CacheReadPrice)
	}
}

func TestClaudeWritePriceUpdate(t *testing.T) {
	short, long := 1.25, 2.0
	rate := domain.ModelRate{CacheWrite5mPrice: &short, CacheWrite1hPrice: &long, Tiers: []domain.RateTier{{AboveTokens: 20, CacheWrite5mPrice: &short, CacheWrite1hPrice: &long}}}
	for _, tc := range []struct {
		extra       string
		short, long *float64
	}{
		{"", &short, &long},
		{`,"cacheWrite5mPrice":null,"cacheWrite1hPrice":0`, nil, new(float64)},
	} {
		var req CreateModelRateRequest
		require.NoError(t, json.Unmarshal([]byte(`{"modelPattern":"test","promptPrice":1,"completionPrice":5`+tc.extra+`,"tiers":[{"aboveTokens":20,"promptPrice":2,"completionPrice":10`+tc.extra+`}]}`), &req))
		req.apply(&rate)
		require.Equal(t, tc.short, rate.CacheWrite5mPrice)
		require.Equal(t, tc.long, rate.CacheWrite1hPrice)
		require.Equal(t, tc.short, rate.Tiers[0].CacheWrite5mPrice)
		require.Equal(t, tc.long, rate.Tiers[0].CacheWrite1hPrice)
	}
}
