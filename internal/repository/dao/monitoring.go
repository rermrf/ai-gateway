package dao

import (
	"context"
	"time"

	"gorm.io/gorm"

	"ai-gateway/internal/domain"
)

type MonitoringDAO struct{ db *gorm.DB }

func NewMonitoringDAO(db *gorm.DB) *MonitoringDAO { return &MonitoringDAO{db} }

func (d *MonitoringDAO) Models(ctx context.Context, start, end time.Time) ([]domain.ModelPerformance, error) {
	rows := []domain.ModelPerformance{}
	err := d.db.WithContext(ctx).Model(&UsageLog{}).
		Select(`model, COUNT(*) AS requests,
			SUM(CASE WHEN status_code BETWEEN 200 AND 299 THEN 1 ELSE 0 END) AS successful,
			AVG(first_token_ms) AS first_ms, AVG(latency_ms) AS latency_ms,
			SUM(output_tokens) AS output, SUM(CASE WHEN failovers > 0 THEN 1 ELSE 0 END) AS switches, `+cacheStatsSQL).
		Where("created_at >= ? AND created_at < ? AND model <> ''", start, end).
		Group("model").Order("requests DESC, model").Limit(100).Scan(&rows).Error
	return rows, err
}

// 渠道详情只需要最近一页，不读取原始错误、密钥与用户信息，也不执行全量计数。
func (d *MonitoringDAO) Requests(ctx context.Context, id int64, start, end time.Time) ([]domain.ChannelRequest, error) {
	rows := []domain.ChannelRequest{}
	err := d.db.WithContext(ctx).Model(&UsageLog{}).
		Select("created_at, execution_id, model, status_code AS status, latency_ms, failovers").
		Where("channel_id = ? AND created_at >= ? AND created_at < ?", id, start, end).
		Order("created_at DESC, id DESC").Limit(20).Scan(&rows).Error
	return rows, err
}
