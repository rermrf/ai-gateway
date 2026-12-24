package domain

import (
	"time"

	"github.com/shopspring/decimal"
)

const (
	UsageBucketWidth      = 5 * time.Minute
	UsageSnapshotInterval = 15 * time.Second
)

// SchedulingSettings 持久化的站点调度偏好。时长均为秒，权重仅参与选路。
type SchedulingSettings struct {
	QuotaMonitorOnly bool    `json:"quotaMonitorOnly"`
	QuotaAutoRefresh bool    `json:"quotaAutoRefresh"`
	Enabled          bool    `json:"enabled"`
	TTL              int     `json:"ttl"`
	MaxLifetime      int     `json:"maxLifetime"`
	Mode             string  `json:"mode"`
	Scope            string  `json:"scope"`
	Prefix           bool    `json:"prefix"`
	PromptCacheKey   bool    `json:"promptCacheKey"`
	APIKeyFallback   bool    `json:"apiKeyFallback"`
	InputWeight      float64 `json:"inputWeight"`
	CachedWeight     float64 `json:"cachedWeight"`
	OutputWeight     float64 `json:"outputWeight"`
}

func ValidStickyScope(scope string) bool {
	return scope == "session" || scope == "thread" || scope == "api_key"
}

func (s SchedulingSettings) Valid() bool {
	return s.TTL >= 1 && s.TTL <= 604800 && s.MaxLifetime >= 0 && s.MaxLifetime <= 2592000 &&
		(s.Mode == "soft" || s.Mode == "strict") && ValidStickyScope(s.Scope) &&
		s.InputWeight >= 0 && s.InputWeight <= 100 && s.CachedWeight >= 0 && s.CachedWeight <= 100 &&
		s.OutputWeight >= 0 && s.OutputWeight <= 100 && s.InputWeight+s.CachedWeight+s.OutputWeight > 0
}

// UsageBucket 汇总用量和实付金额，不存储会话、账号明文或推理内容。
type UsageBucket struct {
	CacheInputTokens int64
	CacheReadTokens  int64
	Cost             float64
	ProviderGroupID  int64
	Start            int64
	ChannelID        int64
	SharedKey        string
	Requests         int64
	Input            int64
	Cached           int64
	Output           int64
}

type UsageTotals struct {
	CacheInputTokens int64   `json:"cacheInputTokens"`
	CacheReadTokens  int64   `json:"cacheReadTokens"`
	Cost             float64 `json:"cost"`
	Input            int64   `json:"input"`
	Cached           int64   `json:"cached"`
	Output           int64   `json:"output"`
	Requests         int64   `json:"requests"`
}

func (t *UsageTotals) Add(row UsageBucket) {
	t.CacheInputTokens += row.CacheInputTokens
	t.CacheReadTokens += row.CacheReadTokens
	t.Input += row.Input
	t.Output += row.Output
	t.Cached += row.Cached
	t.Requests += row.Requests
	if row.Cost != 0 {
		t.Cost = decimal.NewFromFloat(t.Cost).Add(decimal.NewFromFloat(row.Cost)).InexactFloat64()
	}
}

func (t UsageTotals) Weighted(cfg SchedulingSettings) float64 {
	return float64(t.Input)*cfg.InputWeight + float64(t.Cached)*cfg.CachedWeight + float64(t.Output)*cfg.OutputWeight
}

type RecentUsage struct {
	Hour      UsageTotals `json:"hour"`
	FiveHours UsageTotals `json:"fiveHours"`
	Day       UsageTotals `json:"day"`
}

type UsageSnapshot struct {
	AsOf  time.Time              `json:"asOf"`
	Usage map[string]RecentUsage `json:"usage"`
}
