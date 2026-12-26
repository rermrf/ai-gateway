// Package domain 定义领域模型和业务实体。
package domain

import (
	"time"
)

// UsageLog 使用记录领域实体。
type UsageLog struct {
	SubscriptionKey string   `json:"-"`
	UpstreamCost    *float64 `json:"-"`
	LocalReject     bool     `json:"localReject,omitempty"`

	// 推理 Token 已包含在 OutputTokens 中，不另外计价。nil 表示未上报或旧记录。
	ReasoningTokens       *int     `json:"reasoningTokens,omitempty"`
	OutputTokensReported  *bool    `json:"outputTokensReported,omitempty"`
	DecodeTokensPerSecond *float64 `json:"decodeTokensPerSecond,omitempty"`

	CacheWrite5mTokens    *int     `json:"cacheWrite5mTokens,omitempty"`
	CacheWrite1hTokens    *int     `json:"cacheWrite1hTokens,omitempty"`
	CacheWrite5mUnitPrice *float64 `json:"cacheWrite5mUnitPrice,omitempty"`
	CacheWrite1hUnitPrice *float64 `json:"cacheWrite1hUnitPrice,omitempty"`
	CacheWrite5mCost      *float64 `json:"cacheWrite5mCost,omitempty"`
	CacheWrite1hCost      *float64 `json:"cacheWrite1hCost,omitempty"`
	ClaudePrefixStatus    string   `json:"claudePrefixStatus,omitempty"`

	SettlementID    *string        `json:"-"`
	Pricing         *PriceSnapshot `json:"-"`
	PriceMultiplier *float64       `json:"priceMultiplier,omitempty"`

	CacheReadUnitPrice *float64 `json:"cacheReadUnitPrice,omitempty"`
	CacheReadCost      *float64 `json:"cacheReadCost,omitempty"`

	InputUnitPrice    *float64       `json:"inputUnitPrice,omitempty"`
	OutputUnitPrice   *float64       `json:"outputUnitPrice,omitempty"`
	BaseCost          *float64       `json:"baseCost,omitempty"`
	InputCost         *float64       `json:"inputCost,omitempty"`
	OutputCost        *float64       `json:"outputCost,omitempty"`
	ProviderGroupID   int64          `json:"providerGroupId"`
	ProviderGroupName string         `json:"providerGroupName,omitempty"`
	SharedKey         string         `json:"-"`
	StickyHit         bool           `json:"stickyHit"`
	CapacitySkips     int            `json:"capacitySkips"`
	Failovers         int            `json:"failovers"`
	ScheduleMs        int64          `json:"scheduleMs"`
	Background        bool           `json:"-"`
	ToolCalls         map[string]int `json:"toolCalls,omitempty"`
	ToolCost          *float64       `json:"toolCost,omitempty"`
	TierAboveTokens   *int           `json:"tierAboveTokens,omitempty"`
	Cost              *float64       `json:"cost,omitempty"`
	ID                int64          `json:"id"`
	UserID            int64          `json:"userId"`
	APIKeyID          *int64         `json:"apiKeyId,omitempty"`
	APIKeyName        string         `json:"apiKeyName,omitempty"`
	APIKeyMasked      string         `json:"apiKeyMasked,omitempty"`
	ChannelID         int64          `json:"channelId,omitempty"`
	ChannelName       string         `json:"channelName,omitempty"`
	ReasoningEffort   string         `json:"reasoningEffort,omitempty"`
	ThinkingMode      string         `json:"thinkingMode,omitempty"`
	ThinkingBudget    int            `json:"thinkingBudget,omitempty"`
	CachedTokens      *int           `json:"cachedTokens,omitempty"`
	CacheWriteTokens  *int           `json:"cacheWriteTokens,omitempty"`
	FirstTokenMs      *int           `json:"firstTokenMs,omitempty"`
	IsStream          *bool          `json:"isStream,omitempty"`
	ErrorMessage      string         `json:"errorMessage,omitempty"`
	Model             string         `json:"model"`
	ClientProtocol    string         `json:"clientProtocol,omitempty"`
	Provider          string         `json:"provider"`
	InputTokens       int            `json:"inputTokens"`
	OutputTokens      int            `json:"outputTokens"`
	LatencyMs         int            `json:"latencyMs"`
	StatusCode        int            `json:"statusCode"`
	ClientIP          string         `json:"clientIp,omitempty"`
	UserAgent         string         `json:"userAgent,omitempty"`
	ExecutionID       string         `json:"executionId,omitempty"`
	UpstreamRequestID string         `json:"upstreamRequestId,omitempty"`
	RequestID         string         `json:"requestId,omitempty"`
	CreatedAt         time.Time      `json:"createdAt"`
}

// EndToEndTPS 包含首字等待和推理时间。按记录现算，历史记录的首末输出速度不是端到端速度。
// 旧记录没有用量来源标记，按已记录的输出量估算；明确为分块估算的用量不作为 Token 样本。
func (u *UsageLog) EndToEndTPS() float64 {
	if !u.IsSuccess() || u.ErrorMessage != "" || u.LocalReject || u.OutputTokens <= 0 || u.LatencyMs <= 0 ||
		(u.OutputTokensReported != nil && !*u.OutputTokensReported) {
		return 0
	}
	return float64(u.OutputTokens) * 1000 / float64(u.LatencyMs)
}

// Billable 表示需要根据报价核算的用量，单价为零的请求也会保留报价审计。
func (u *UsageLog) Billable() bool {
	return u.UserID > 0 && (u.InputTokens != 0 || u.OutputTokens != 0 || len(u.ToolCalls) != 0 ||
		(u.Provider == ProtocolAnthropic && ((u.CachedTokens != nil && *u.CachedTokens > 0) || (u.CacheWriteTokens != nil && *u.CacheWriteTokens > 0))))
}

// TotalTokens 返回总 Token 数。
func (u *UsageLog) TotalTokens() int {
	return int(u.CacheStats().ContextTokens) + u.OutputTokens
}

// IsSuccess 判断请求是否成功。
func (u *UsageLog) IsSuccess() bool {
	return u.StatusCode >= 200 && u.StatusCode < 300
}

// UsageStats 使用统计汇总。
type UsageStats struct {
	CacheStats
	CacheHitFirstMs  *float64 `json:"cacheHitFirstMs"`
	CacheMissFirstMs *float64 `json:"cacheMissFirstMs"`
	TotalRequests    int64    `json:"totalRequests"`
	TotalInputs      int64    `json:"totalInputTokens"`
	TotalOutputs     int64    `json:"totalOutputTokens"`
	AvgLatencyMs     int64    `json:"avgLatencyMs"`
	SuccessCount     int64    `json:"successCount"`
	ErrorCount       int64    `json:"errorCount"`
}

// TotalTokens 返回总 Token 数。
func (s *UsageStats) TotalTokens() int64 {
	return s.TotalInputs + s.TotalOutputs
}

// SuccessRate 返回成功率。
func (s *UsageStats) SuccessRate() float64 {
	if s.TotalRequests == 0 {
		return 0
	}
	return float64(s.SuccessCount) / float64(s.TotalRequests) * 100
}

// DailyUsage 每日使用统计。
type DailyUsage struct {
	CacheStats
	Date         string `json:"date"`
	Requests     int64  `json:"requests"`
	InputTokens  int64  `json:"inputTokens"`
	OutputTokens int64  `json:"outputTokens"`
}

// UsageTrend 按请求时间覆盖 [From, To)，Points 从最早的时间段开始，包含空时段。
type UsageTrend struct {
	From        time.Time         `json:"from"`
	To          time.Time         `json:"to"`
	StepSeconds int               `json:"stepSeconds"`
	Points      []UsageTrendPoint `json:"points"`
}

type UsageTrendPoint struct {
	CacheStats
	Requests     int64 `json:"requests"`
	OutputTokens int64 `json:"outputTokens"`
}

// UsageLeaderboardEntry 排行榜条目。
type UsageLeaderboardEntry struct {
	CacheStats
	Name               string   `json:"name,omitempty"`
	SuccessCount       int64    `json:"successCount"`
	ErrorCount         int64    `json:"errorCount"`
	LimitedCount       int64    `json:"limitedCount"`
	FailoverCount      int64    `json:"failoverCount"`
	UncachedTokens     int64    `json:"uncachedTokens"`
	UnknownInputTokens int64    `json:"unknownInputTokens"`
	CacheWrite5mTokens int64    `json:"cacheWrite5mTokens"`
	CacheWrite1hTokens int64    `json:"cacheWrite1hTokens"`
	AvgLatencyMs       *float64 `json:"avgLatencyMs"`
	AvgFirstMs         *float64 `json:"avgFirstMs"`
	Cost               float64  `json:"cost"`
	StandardCost       *float64 `json:"standardCost"`
	UpstreamCost       *float64 `json:"upstreamCost"`
	Profit             *float64 `json:"profit"`
	PricedRequests     int64    `json:"pricedRequests"`
	EstimatedRequests  int64    `json:"estimatedRequests"`

	Dimension    string `json:"dimension"`
	Value        string `json:"value"` // 具体值 (User ID, API Key Name/ID, IP)
	RequestCount int64  `json:"requestCount"`
	InputTokens  int64  `json:"inputTokens"`
	OutputTokens int64  `json:"outputTokens"`
	TotalTokens  int64  `json:"totalTokens"`
}
