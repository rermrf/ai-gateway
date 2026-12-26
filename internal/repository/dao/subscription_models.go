package dao

import (
	"context"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type SubscriptionModelSnapshot struct {
	ScopeKey string `gorm:"primaryKey;type:char(64)"`
	Payload  string `gorm:"type:json;not null"`
}

func (d *GormSchedulingDAO) ModelSnapshots(ctx context.Context, keys []string) ([]SubscriptionModelSnapshot, error) {
	var rows []SubscriptionModelSnapshot
	if len(keys) == 0 {
		return rows, nil
	}
	err := d.db.WithContext(ctx).Where("scope_key IN ?", keys).Find(&rows).Error
	return rows, err
}

// MergeModelSnapshot 仅在写入时锁一行，绝不在事务中等待上游。
func (d *GormSchedulingDAO) MergeModelSnapshot(ctx context.Context, key string, merge func(string) (string, error)) error {
	return d.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		row := SubscriptionModelSnapshot{ScopeKey: key, Payload: "{}"}
		if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&row).Error; err != nil {
			return err
		}
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&row, "scope_key = ?", key).Error; err != nil {
			return err
		}
		data, err := merge(row.Payload)
		if err != nil {
			return err
		}
		return tx.Model(&row).Update("payload", data).Error
	})
}
