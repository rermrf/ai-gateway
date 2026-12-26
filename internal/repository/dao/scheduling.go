package dao

import (
	"context"
	"time"

	"gorm.io/gorm"
)

type SchedulingDAO interface {
	ModelSnapshots(context.Context, []string) ([]SubscriptionModelSnapshot, error)
	MergeModelSnapshot(context.Context, string, func(string) (string, error)) error
	SaveQuotaSnapshots(context.Context, []SubscriptionQuotaSnapshot) error
	QuotaSnapshots(context.Context, []string) ([]SubscriptionQuotaSnapshot, error)
	UsageBuckets(ctx context.Context, from, to time.Time) ([]UsageBucket, error)
	ConcurrencyLimits(ctx context.Context, ownerID int64, keys bool) ([]User, []APIKey, error)
}

type GormSchedulingDAO struct{ db *gorm.DB }

func NewSchedulingDAO(db *gorm.DB) SchedulingDAO { return &GormSchedulingDAO{db: db} }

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

// UsageBuckets 按入账时间聚合已提交的使用记录。旧记录回退到请求时间。
// 以整桶的查询起点作为时间原点，避免 MySQL 会话时区和 DSN 时区不同造成窗口偏移。
// Responses 的缓存读已包含在 input 中，Messages 的缓存读写由上游分开报告。
func (d *GormSchedulingDAO) UsageBuckets(ctx context.Context, from, to time.Time) ([]UsageBucket, error) {
	var rows []UsageBucket
	err := d.db.WithContext(ctx).Model(&UsageLog{}).
		Where("channel_id > 0 AND ((recorded_at >= ? AND recorded_at < ?) OR (recorded_at IS NULL AND created_at >= ? AND created_at < ?))", from, to, from, to).
		Where("input_tokens > 0 OR output_tokens > 0 OR cached_tokens > 0 OR cache_write_tokens > 0 OR cost > 0").
		Select(`CAST(? + FLOOR(TIMESTAMPDIFF(SECOND, ?, COALESCE(recorded_at,created_at))/300)*300 AS SIGNED) AS start,
			channel_id, provider_group_id, COALESCE(shared_key,'') AS shared_key, COUNT(*) AS requests,
			SUM(CASE WHEN provider='anthropic' THEN input_tokens+COALESCE(cache_write_tokens,0)
				ELSE GREATEST(CAST(input_tokens AS SIGNED)-COALESCE(cached_tokens,0),0) END) AS input,
			SUM(CASE WHEN provider='anthropic' THEN COALESCE(cached_tokens,0)
				ELSE LEAST(input_tokens,COALESCE(cached_tokens,0)) END) AS cached,
			SUM(output_tokens) AS output, COALESCE(SUM(cost),0) AS cost, `+cacheRatioSQL, from.Unix(), from).
		Group("1,2,3,4").Scan(&rows).Error
	return rows, err
}

// ConcurrencyLimits 仅读取 ID 和限额，避免轮询时加载用户资料及密钥内容。
func (d *GormSchedulingDAO) ConcurrencyLimits(ctx context.Context, ownerID int64, keys bool) ([]User, []APIKey, error) {
	var users []User
	var apiKeys []APIKey
	if !keys || ownerID > 0 {
		q := d.db.WithContext(ctx).Select("id", "max_concurrency")
		if ownerID > 0 {
			q = q.Where("id=?", ownerID)
		}
		if err := q.Find(&users).Error; err != nil {
			return nil, nil, err
		}
	}
	if keys {
		q := d.db.WithContext(ctx).Select("id", "max_concurrency", "admin_max_concurrency")
		if ownerID > 0 {
			q = q.Where("user_id=?", ownerID)
		}
		if err := q.Find(&apiKeys).Error; err != nil {
			return nil, nil, err
		}
	}
	return users, apiKeys, nil
}
