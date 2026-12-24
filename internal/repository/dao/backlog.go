package dao

import (
	"context"
	"time"

	"gorm.io/gorm"

	"ai-gateway/internal/domain"
)

type BacklogDAO struct{ db *gorm.DB }

func NewBacklogDAO(db *gorm.DB) *BacklogDAO { return &BacklogDAO{db} }

// Read aggregates only. No claims, locks or payload reads on the monitoring path.
func (d *BacklogDAO) Billing(ctx context.Context, now time.Time) (map[string]domain.Backlog, error) {
	var rows []struct {
		State  string
		Count  int64
		Oldest *time.Time
	}
	err := d.db.WithContext(ctx).Model(&BillingTask{}).Select(`
 CASE WHEN next_attempt_at IS NULL THEN 'manual' WHEN attempts = 0 THEN 'new'
 WHEN next_attempt_at <= ? THEN 'retry_due' ELSE 'backoff' END AS state,
 COUNT(*) AS count, MIN(created_at) AS oldest`, now).Group("state").Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	result := make(map[string]domain.Backlog)
	for _, row := range rows {
		result[row.State] = domain.Backlog{Count: row.Count, Oldest: row.Oldest}
	}
	var due domain.Backlog
	err = d.db.WithContext(ctx).Model(&BillingTask{}).Select("COUNT(*) AS count, MIN(next_attempt_at) AS oldest").Where("next_attempt_at <= ?", now).Scan(&due).Error
	result["due"] = due
	return result, err
}

func (d *BacklogDAO) Responses(ctx context.Context, now time.Time) (map[string]domain.Backlog, error) {
	var pending, overdue domain.Backlog
	base := d.db.WithContext(ctx).Model(&ResponseRef{}).Where("pending = ?", true)
	if err := base.Session(&gorm.Session{}).Select("COUNT(*) AS count, MIN(created_at) AS oldest").Scan(&pending).Error; err != nil {
		return nil, err
	}
	err := base.Select("COUNT(*) AS count, MIN(next_poll) AS oldest").Where("next_poll <= ?", now).Scan(&overdue).Error
	return map[string]domain.Backlog{"pending": pending, "overdue": overdue}, err
}
