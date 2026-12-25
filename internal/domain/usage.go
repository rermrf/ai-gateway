// Package domain 定义领域模型和业务实体。
package domain

import (
	"time"
)

// UsageLog 使用记录领域实体。
type UsageLog struct {
	SettlementID      *string        `json:"-"`
	Pricing           *PriceSnapshot `json:"-"`
	PriceMultiplier   *float64       `json:"priceMultiplier,omitempty"`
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

// Billable 表示需要根据报价核算的用量，单价为零的请求也会保留报价审计。
func (u *UsageLog) Billable() bool {
	return u.UserID > 0 && (u.InputTokens != 0 || u.OutputTokens != 0 || len(u.ToolCalls) != 0)
}

// TotalTokens 返回总 Token 数。
func (u *UsageLog) TotalTokens() int {
	return u.InputTokens + u.OutputTokens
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
	Dimension    string `json:"dimension"` // user_id, api_key_id, client_ip
	Value        string `json:"value"`     // 具体值 (User ID, API Key Name/ID, IP)
	RequestCount int64  `json:"requestCount"`
	InputTokens  int64  `json:"inputTokens"`
	OutputTokens int64  `json:"outputTokens"`
	TotalTokens  int64  `json:"totalTokens"`
}
