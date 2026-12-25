// Package dao 提供数据访问对象 (DAO) 接口和模型。
package dao

import (
	"context"
	"strings"
	"time"

	"gorm.io/gorm"

	"ai-gateway/internal/domain"
)

// UsageLog 是使用记录的数据库模型。
type UsageLog struct {
	SettlementID      *string        `gorm:"type:char(36);uniqueIndex:uk_usage_settlement" json:"-"`
	PriceMultiplier   *float64       `gorm:"type:decimal(12,6)" json:"priceMultiplier,omitempty"`
	InputUnitPrice    *float64       `gorm:"type:decimal(20,8)" json:"inputUnitPrice,omitempty"`
	OutputUnitPrice   *float64       `gorm:"type:decimal(20,8)" json:"outputUnitPrice,omitempty"`
	BaseCost          *float64       `gorm:"type:decimal(28,14)" json:"baseCost,omitempty"`
	InputCost         *float64       `gorm:"type:decimal(28,14)" json:"inputCost,omitempty"`
	OutputCost        *float64       `gorm:"type:decimal(28,14)" json:"outputCost,omitempty"`
	ProviderGroupID   int64          `json:"providerGroupId" gorm:"not null;default:0;index"`
	ProviderGroupName string         `json:"providerGroupName,omitempty" gorm:"size:64"`
	SharedKey         string         `json:"-" gorm:"size:80"`
	RecordedAt        *time.Time     `gorm:"index" json:"-"`
	StickyHit         bool           `json:"stickyHit"`
	CapacitySkips     int            `json:"capacitySkips"`
	Failovers         int            `json:"failovers"`
	ScheduleMs        int64          `json:"scheduleMs"`
	ToolCalls         map[string]int `gorm:"type:json;serializer:json" json:"toolCalls,omitempty"`
	ToolCost          *float64       `gorm:"type:decimal(20,8)" json:"toolCost,omitempty"`
	TierAboveTokens   *int           `json:"tierAboveTokens,omitempty"`
	Cost              *float64       `gorm:"type:decimal(20,8)" json:"cost,omitempty"`
	ID                int64          `gorm:"primaryKey;autoIncrement" json:"id"`
	UserID            int64          `gorm:"index;not null" json:"userId"`
	APIKeyID          *int64         `gorm:"index" json:"apiKeyId,omitempty"`
	APIKeyName        string         `gorm:"size:64" json:"apiKeyName,omitempty"`
	APIKeyMasked      string         `gorm:"size:32" json:"apiKeyMasked,omitempty"`
	ChannelID         int64          `gorm:"index:idx_usage_channel_created,priority:1" json:"channelId,omitempty"`
	ChannelName       string         `gorm:"size:64" json:"channelName,omitempty"`
	ReasoningEffort   string         `gorm:"size:32" json:"reasoningEffort,omitempty"`
	ThinkingMode      string         `gorm:"size:16" json:"thinkingMode,omitempty"`
	ThinkingBudget    int            `json:"thinkingBudget,omitempty"`
	CachedTokens      *int           `json:"cachedTokens,omitempty"`
	CacheWriteTokens  *int           `json:"cacheWriteTokens,omitempty"`
	FirstTokenMs      *int           `json:"firstTokenMs,omitempty"`
	IsStream          *bool          `json:"isStream,omitempty"`
	ErrorMessage      string         `gorm:"size:256" json:"errorMessage,omitempty"`
	Model             string         `gorm:"size:255" json:"model"`
	ClientProtocol    string         `gorm:"size:32" json:"clientProtocol,omitempty"`
	Provider          string         `gorm:"size:32" json:"provider"`
	InputTokens       int            `gorm:"default:0" json:"inputTokens"`
	OutputTokens      int            `gorm:"default:0" json:"outputTokens"`
	LatencyMs         int            `gorm:"" json:"latencyMs"`
	StatusCode        int            `gorm:"" json:"statusCode"`
	ClientIP          string         `gorm:"size:45;index" json:"clientIp"`
	UserAgent         string         `gorm:"size:512" json:"userAgent"`
	ExecutionID       string         `gorm:"size:36;index"`
	UpstreamRequestID string         `gorm:"size:128;index"`
	RequestID         string         `gorm:"size:128;index" json:"requestId"`
	CreatedAt         time.Time      `gorm:"autoCreateTime;index;index:idx_usage_channel_created,priority:2" json:"createdAt"`
}

// TableName 返回 UsageLog 的表名。
func (UsageLog) TableName() string {
	return "usage_logs"
}

// UsageStats 使用统计汇总。
type UsageStats struct {
	domain.CacheStats
	CacheHitFirstMs  *float64 `json:"cacheHitFirstMs"`
	CacheMissFirstMs *float64 `json:"cacheMissFirstMs"`
	TotalRequests    int64    `json:"totalRequests"`
	TotalInputs      int64    `json:"totalInputTokens"`
	TotalOutputs     int64    `json:"totalOutputTokens"`
	AvgLatencyMs     int64    `json:"avgLatencyMs"`
	SuccessCount     int64    `json:"successCount"`
	ErrorCount       int64    `json:"errorCount"`
}

// DailyUsage 每日使用统计。
type DailyUsage struct {
	domain.CacheStats
	Date         string `json:"date"`
	Requests     int64  `json:"requests"`
	InputTokens  int64  `json:"inputTokens"`
	OutputTokens int64  `json:"outputTokens"`
}

// LeaderboardEntry 排行榜条目 (DAO)。
type LeaderboardEntry struct {
	Value        string `json:"value"`
	RequestCount int64  `json:"requestCount"`
	InputTokens  int64  `json:"inputTokens"`
	OutputTokens int64  `json:"outputTokens"`
}

// UsageLogDAO 定义使用记录的数据访问操作。
type UsageLogDAO interface {
	Transaction(ctx context.Context, fn func(context.Context) error) error
	Create(ctx context.Context, log *UsageLog) error
	GetStatsByUserID(ctx context.Context, userID int64) (*UsageStats, error)
	GetDailyUsageByUserID(ctx context.Context, userID int64, days int) ([]DailyUsage, error)

	GetGlobalStats(ctx context.Context) (*UsageStats, error)
	GetGlobalTrend(ctx context.Context, from, to time.Time, step time.Duration) ([]UsageTrendBucket, error)
	GetFilteredStats(ctx context.Context, filters map[string]any) (*UsageStats, error)
	List(ctx context.Context, page, pageSize int, filters map[string]interface{}) ([]*UsageLog, int64, error)
	GetTopUsers(ctx context.Context, limit, days int) ([]LeaderboardEntry, error)
	GetTopAPIKeys(ctx context.Context, limit, days int) ([]LeaderboardEntry, error)
	GetTopClientIPs(ctx context.Context, limit, days int) ([]LeaderboardEntry, error)
}

// GormUsageLogDAO 是 UsageLogDAO 的 GORM 实现。
type GormUsageLogDAO struct {
	db *gorm.DB
}

// NewGormUsageLogDAO 创建一个新的基于 GORM 的 UsageLogDAO。
func NewGormUsageLogDAO(db *gorm.DB) UsageLogDAO {
	return &GormUsageLogDAO{db: db}
}

// 审计元数据来自客户端及上游，按字段长度保存，避免长文本使整笔结算回滚。
func auditText(text string, limit int) string {
	text = strings.ToValidUTF8(text, "�")
	for i := range text {
		if limit == 0 {
			return text[:i]
		}
		limit--
	}
	return text
}

func (d *GormUsageLogDAO) Create(ctx context.Context, log *UsageLog) error {
	log.UserAgent = auditText(log.UserAgent, 512)
	log.RequestID = auditText(log.RequestID, 128)
	log.ErrorMessage = auditText(log.ErrorMessage, 256)
	log.Model = auditText(log.Model, 255)
	now := time.Now()
	log.RecordedAt = &now
	return settlementDB(ctx, d.db).Create(log).Error
}

// 与 domain.UsageLog.CacheStats 保持一致。未上报缓存的请求仍计入总输入，不参与命中率。
const contextTokensSQL = `(GREATEST(input_tokens, 0) + CASE WHEN provider = 'anthropic'
	THEN GREATEST(COALESCE(cached_tokens, 0), 0) + GREATEST(COALESCE(cache_write_tokens, 0), 0) ELSE 0 END)`

const validCacheSQL = `(input_tokens >= 0 AND cached_tokens >= 0 AND COALESCE(cache_write_tokens, 0) >= 0 AND (
	(provider = 'anthropic' AND (input_tokens > 0 OR cached_tokens > 0 OR cache_write_tokens > 0))
	OR (provider IN ('openai','chat_completions','responses') AND input_tokens > 0 AND cached_tokens <= input_tokens)))`

const cacheRatioSQL = `COALESCE(SUM(CASE WHEN ` + validCacheSQL + ` THEN ` + contextTokensSQL + ` ELSE 0 END), 0) AS cache_input_tokens,
	COALESCE(SUM(CASE WHEN ` + validCacheSQL + ` THEN cached_tokens ELSE 0 END), 0) AS cache_read_tokens`

const cacheStatsSQL = `COALESCE(SUM(` + contextTokensSQL + `), 0) AS context_tokens,
	` + cacheRatioSQL + `,
	COALESCE(SUM(GREATEST(cache_write_tokens, 0)), 0) AS cache_write_tokens,
	COUNT(CASE WHEN ` + validCacheSQL + ` THEN 1 END) AS cache_samples,
	COUNT(CASE WHEN ` + validCacheSQL + ` AND cached_tokens > 0 THEN 1 END) AS cache_hits`

func (d *GormUsageLogDAO) GetStatsByUserID(ctx context.Context, userID int64) (*UsageStats, error) {
	return d.GetFilteredStats(ctx, map[string]any{"user_id": userID})
}

func (d *GormUsageLogDAO) GetGlobalStats(ctx context.Context) (*UsageStats, error) {
	return d.GetFilteredStats(ctx, nil)
}

type UsageTrendBucket struct {
	Bucket                 int
	domain.UsageTrendPoint `gorm:"embedded"`
}

// 按与审计列表相同的 created_at 范围一次聚合，避免按时间段反复扫描。
// 以查询起点计算时间差，避免 UNIX_TIMESTAMP 受 MySQL 会话时区影响。
func (d *GormUsageLogDAO) GetGlobalTrend(ctx context.Context, from, to time.Time, step time.Duration) ([]UsageTrendBucket, error) {
	var rows []UsageTrendBucket
	err := d.filteredLogs(ctx, map[string]any{"from": from, "to": to}).
		Select(`TIMESTAMPDIFF(SECOND, ?, created_at) DIV ? AS bucket,
			COUNT(*) AS requests, COALESCE(SUM(output_tokens), 0) AS output_tokens, `+cacheStatsSQL,
			from, int64(step/time.Second)).
		Group("bucket").Scan(&rows).Error
	return rows, err
}

func (d *GormUsageLogDAO) GetFilteredStats(ctx context.Context, filters map[string]any) (*UsageStats, error) {
	var stats UsageStats
	err := d.filteredLogs(ctx, filters).
		Select(`COUNT(*) AS total_requests,
			COALESCE(SUM(input_tokens), 0) AS total_inputs,
			COALESCE(SUM(output_tokens), 0) AS total_outputs,
			CAST(COALESCE(AVG(latency_ms), 0) AS UNSIGNED) AS avg_latency_ms,
			COUNT(CASE WHEN status_code BETWEEN 200 AND 299 THEN 1 END) AS success_count,
			AVG(CASE WHEN ` + validCacheSQL + ` AND cached_tokens > 0 THEN first_token_ms END) AS cache_hit_first_ms,
			AVG(CASE WHEN ` + validCacheSQL + ` AND cached_tokens = 0 THEN first_token_ms END) AS cache_miss_first_ms,
			COUNT(CASE WHEN status_code >= 400 THEN 1 END) AS error_count, ` + cacheStatsSQL).
		Scan(&stats).Error
	return &stats, err
}

func (d *GormUsageLogDAO) GetDailyUsageByUserID(ctx context.Context, userID int64, days int) ([]DailyUsage, error) {
	var usage []DailyUsage
	err := d.db.WithContext(ctx).Model(&UsageLog{}).
		Select(`
			DATE(created_at) as date,
			COUNT(*) as requests,
			CAST(COALESCE(SUM(input_tokens), 0) AS UNSIGNED) as input_tokens,
			CAST(COALESCE(SUM(output_tokens), 0) AS UNSIGNED) as output_tokens, `+cacheStatsSQL).
		Where("user_id = ? AND created_at >= DATE_SUB(NOW(), INTERVAL ? DAY)", userID, days).
		Group("DATE(created_at)").
		Order("date DESC").
		Scan(&usage).Error
	return usage, err
}

func (d *GormUsageLogDAO) filteredLogs(ctx context.Context, filters map[string]any) *gorm.DB {
	query := d.db.WithContext(ctx).Model(&UsageLog{})
	switch filters["cache"] {
	case "hit":
		query = query.Where(validCacheSQL + " AND cached_tokens > 0")
	case "miss":
		query = query.Where(validCacheSQL + " AND cached_tokens = 0")
	case "unknown":
		query = query.Where(validCacheSQL + " IS NOT TRUE")
	}
	if userID, ok := filters["user_id"]; ok && userID != nil {
		query = query.Where("user_id = ?", userID)
	}
	if clientIP, ok := filters["client_ip"]; ok && clientIP != "" {
		query = query.Where("client_ip = ?", clientIP)
	}
	if apiKeyID, ok := filters["api_key_id"]; ok && apiKeyID != nil {
		query = query.Where("api_key_id = ?", apiKeyID)
	}

	for _, column := range []string{"provider_group_id", "model", "channel_name", "reasoning_effort", "status_code"} {
		if value, ok := filters[column]; ok {
			query = query.Where(column+" = ?", value)
		}
	}
	for _, column := range []string{"request_id", "execution_id", "upstream_request_id"} {
		if id, ok := filters[column].(string); ok && id != "" {
			// Keep the indexed predicate and enforce case-sensitive ID equality on MySQL.
			query = query.Where(column+" = ?", id)
			if d.db.Dialector.Name() == "mysql" {
				query = query.Where("BINARY "+column+" = ?", id)
			}
		}
	}
	if from, ok := filters["from"]; ok {
		query = query.Where("created_at >= ?", from)
	}
	if to, ok := filters["to"]; ok {
		query = query.Where("created_at < ?", to)
	}
	return query
}

func (d *GormUsageLogDAO) List(ctx context.Context, page, pageSize int, filters map[string]interface{}) ([]*UsageLog, int64, error) {
	var logs []*UsageLog
	var total int64
	query := d.filteredLogs(ctx, filters)
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	err := query.Order("created_at DESC, id DESC").Offset((page - 1) * pageSize).Limit(pageSize).Find(&logs).Error
	if err != nil {
		return nil, 0, err
	}
	// 历史日志只有密钥 ID。按页批量补查名称和掩码，不读取完整密钥。
	ids := make([]int64, 0)
	for _, log := range logs {
		if log.APIKeyID != nil && log.APIKeyName == "" {
			ids = append(ids, *log.APIKeyID)
		}
	}
	if len(ids) > 0 {
		var keys []struct {
			ID, UserID   int64
			Name, Masked string
		}
		if err := d.db.WithContext(ctx).Model(&APIKey{}).
			Select("id,user_id,name,CASE WHEN CHAR_LENGTH(`key`) > 8 THEN CONCAT(LEFT(`key`,4),'****',RIGHT(`key`,4)) ELSE '****' END AS masked").
			Where("id IN ?", ids).Scan(&keys).Error; err != nil {
			return nil, 0, err
		}
		for _, log := range logs {
			if log.APIKeyID == nil || log.APIKeyName != "" {
				continue
			}
			for _, key := range keys {
				if key.ID == *log.APIKeyID && key.UserID == log.UserID {
					log.APIKeyName, log.APIKeyMasked = key.Name, key.Masked
					break
				}
			}
		}
	}
	return logs, total, nil
}

func (d *GormUsageLogDAO) GetTopUsers(ctx context.Context, limit, days int) ([]LeaderboardEntry, error) {
	var entries []LeaderboardEntry
	err := d.db.WithContext(ctx).Model(&UsageLog{}).
		Select(`
			CAST(user_id AS CHAR) as value,
			COUNT(*) as request_count,
			CAST(COALESCE(SUM(input_tokens), 0) AS UNSIGNED) as input_tokens,
			CAST(COALESCE(SUM(output_tokens), 0) AS UNSIGNED) as output_tokens
		`).
		Where("created_at >= DATE_SUB(NOW(), INTERVAL ? DAY)", days).
		Group("user_id").
		Order("request_count DESC").
		Limit(limit).
		Scan(&entries).Error
	return entries, err
}

func (d *GormUsageLogDAO) GetTopAPIKeys(ctx context.Context, limit, days int) ([]LeaderboardEntry, error) {
	var entries []LeaderboardEntry
	err := d.db.WithContext(ctx).Model(&UsageLog{}).
		Select(`
			CAST(api_key_id AS CHAR) as value,
			COUNT(*) as request_count,
			CAST(COALESCE(SUM(input_tokens), 0) AS UNSIGNED) as input_tokens,
			CAST(COALESCE(SUM(output_tokens), 0) AS UNSIGNED) as output_tokens
		`).
		Where("created_at >= DATE_SUB(NOW(), INTERVAL ? DAY) AND api_key_id IS NOT NULL", days).
		Group("api_key_id").
		Order("request_count DESC").
		Limit(limit).
		Scan(&entries).Error
	return entries, err
}

func (d *GormUsageLogDAO) GetTopClientIPs(ctx context.Context, limit, days int) ([]LeaderboardEntry, error) {
	var entries []LeaderboardEntry
	err := d.db.WithContext(ctx).Model(&UsageLog{}).
		Select(`
			client_ip as value,
			COUNT(*) as request_count,
			CAST(COALESCE(SUM(input_tokens), 0) AS UNSIGNED) as input_tokens,
			CAST(COALESCE(SUM(output_tokens), 0) AS UNSIGNED) as output_tokens
		`).
		Where("created_at >= DATE_SUB(NOW(), INTERVAL ? DAY) AND client_ip != ''", days).
		Group("client_ip").
		Order("request_count DESC").
		Limit(limit).
		Scan(&entries).Error
	return entries, err
}

var _ UsageLogDAO = (*GormUsageLogDAO)(nil)
