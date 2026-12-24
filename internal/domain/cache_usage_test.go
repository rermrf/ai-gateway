package domain

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestCacheStats(t *testing.T) {
	zero, read, write, bad := 0, 80, 5, -1
	for _, tc := range []struct {
		name string
		log  UsageLog
		want CacheStats
	}{
		{"chat", UsageLog{Provider: "openai", InputTokens: 100, CachedTokens: &read}, CacheStats{100, 100, 80, 0, 1, 1}},
		{"responses", UsageLog{Provider: "responses", InputTokens: 80, CachedTokens: &read}, CacheStats{80, 80, 80, 0, 1, 1}},
		{"converted", UsageLog{Provider: "anthropic", ClientProtocol: "openai", InputTokens: 15, CachedTokens: &read, CacheWriteTokens: &write}, CacheStats{100, 100, 80, 5, 1, 1}},
		{"read only", UsageLog{Provider: "anthropic", CachedTokens: &read}, CacheStats{80, 80, 80, 0, 1, 1}},
		{"write only", UsageLog{Provider: "anthropic", CachedTokens: &zero, CacheWriteTokens: &write}, CacheStats{5, 5, 0, 5, 1, 0}},
		{"miss", UsageLog{Provider: "openai", InputTokens: 100, CachedTokens: &zero}, CacheStats{100, 100, 0, 0, 1, 0}},
		{"unreported", UsageLog{Provider: "openai", InputTokens: 100}, CacheStats{ContextTokens: 100}},
		{"empty", UsageLog{Provider: "responses", CachedTokens: &zero}, CacheStats{}},
		{"inconsistent", UsageLog{Provider: "openai", InputTokens: 5, CachedTokens: &read}, CacheStats{ContextTokens: 5}},
		{"negative", UsageLog{Provider: "anthropic", InputTokens: 5, CachedTokens: &bad}, CacheStats{ContextTokens: 5}},
		{"unknown", UsageLog{InputTokens: 100, CachedTokens: &read}, CacheStats{ContextTokens: 100}},
	} {
		t.Run(tc.name, func(t *testing.T) { require.Equal(t, tc.want, tc.log.CacheStats()) })
	}
}
