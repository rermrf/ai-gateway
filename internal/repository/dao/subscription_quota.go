package dao

import (
	"context"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// SubscriptionQuotaSnapshot 每个订阅、每个窗口只保留一次最新观测。
// 时间戳与 Redis 使用相同的纳秒精度，重启或跨实例写入时可以直接比较。
type SubscriptionQuotaSnapshot struct {
	SubscriptionKey string  `gorm:"type:char(64);primaryKey"`
	WindowType      string  `gorm:"size:8;primaryKey"`
	ObservedNS      int64   `gorm:"column:observed_ns;not null"`
	ResetNS         int64   `gorm:"column:reset_ns;not null"`
	UsedPercent     float64 `gorm:"not null"`
	Source          string  `gorm:"size:16;not null"`
}

func (d *GormSchedulingDAO) SaveQuotaSnapshots(ctx context.Context, rows []SubscriptionQuotaSnapshot) error {
	if len(rows) == 0 {
		return nil
	}
	// MySQL 按顺序计算赋值，必须在所有字段比较完之后再更新 observed_ns。
	updates := clause.Set{}
	for _, column := range []string{"reset_ns", "used_percent", "source", "observed_ns"} {
		updates = append(updates, clause.Assignment{
			Column: clause.Column{Name: column},
			Value:  gorm.Expr("IF(VALUES(observed_ns) > observed_ns, VALUES(" + column + "), " + column + ")"),
		})
	}
	return d.db.WithContext(ctx).Clauses(clause.OnConflict{DoUpdates: updates}).CreateInBatches(rows, 250).Error
}

func (d *GormSchedulingDAO) QuotaSnapshots(ctx context.Context, keys []string) ([]SubscriptionQuotaSnapshot, error) {
	var rows []SubscriptionQuotaSnapshot
	if len(keys) == 0 {
		return rows, nil
	}
	err := d.db.WithContext(ctx).Where("subscription_key IN ?", keys).Find(&rows).Error
	return rows, err
}
