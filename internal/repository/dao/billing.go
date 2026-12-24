package dao

import (
	"context"
	"errors"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type BillingTask struct {
	ID            string     `gorm:"type:char(36);primaryKey"`
	UserID        int64      `gorm:"not null"`
	ExecutionID   string     `gorm:"size:36"`
	RequestID     string     `gorm:"size:128"`
	Model         string     `gorm:"size:255"`
	Attempts      int        `gorm:"not null;default:0"`
	LastError     string     `gorm:"size:128"`
	NextAttemptAt *time.Time `gorm:"index:idx_billing_due"`
	CreatedAt     time.Time  `gorm:"not null"`
	Payload       string     `gorm:"type:json;not null"`
}

type BillingDAO struct{ db *gorm.DB }

func NewBillingDAO(db *gorm.DB) *BillingDAO { return &BillingDAO{db: db} }

func (d *BillingDAO) Insert(ctx context.Context, task *BillingTask) error {
	task.Model = auditText(task.Model, 255)
	task.RequestID = auditText(task.RequestID, 128)
	return d.db.WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(task).Error
}

func (d *BillingDAO) Due(ctx context.Context, now time.Time, limit int) ([]string, error) {
	var ids []string
	err := d.db.WithContext(ctx).Model(&BillingTask{}).Where("next_attempt_at <= ?", now).
		Order("next_attempt_at, id").Limit(limit).Pluck("id", &ids).Error
	return ids, err
}

func (d *BillingDAO) List(ctx context.Context, offset, limit int) ([]BillingTask, int64, error) {
	db := d.db.WithContext(ctx).Model(&BillingTask{}).Where("attempts > 0")
	var total int64
	if err := db.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var tasks []BillingTask
	err := db.Omit("payload").Order("next_attempt_at IS NULL DESC, created_at, id").Offset(offset).Limit(limit).Find(&tasks).Error
	return tasks, total, err
}

// Settle 锁定单笔任务，扣款和删除任务一起提交。若事务回滚，后续重试仍可读取原始快照。
func (d *BillingDAO) Settle(ctx context.Context, id string, manual bool, record func(context.Context, string) error) (int, error) {
	attempts := -1
	err := inSettlement(ctx, d.db, func(tx context.Context) error {
		db := settlementDB(tx, d.db)
		var task BillingTask
		err := db.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", id).Take(&task).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			if manual {
				var settled int64
				if err := db.Model(&UsageLog{}).Where("settlement_id = ?", id).Count(&settled).Error; err != nil {
					return err
				}
				if settled == 0 {
					return gorm.ErrRecordNotFound
				}
			}
			return nil
		}
		if err != nil {
			return err
		}
		if !manual && (task.NextAttemptAt == nil || time.Now().Before(*task.NextAttemptAt)) {
			return nil
		}
		attempts = task.Attempts
		// 首次 INSERT 的结果可能因网络超时未知，磁盘恢复时可能再次收到已结算的 ID。
		var count int64
		if err := db.Model(&UsageLog{}).Where("settlement_id = ?", id).Count(&count).Error; err != nil {
			return err
		}
		if count == 0 {
			if err := record(tx, task.Payload); err != nil {
				return err
			}
		}
		return db.Delete(&task).Error
	})
	return attempts, err
}

func (d *BillingDAO) Failed(ctx context.Context, id string, attempts int, next *time.Time, reason string) error {
	return d.db.WithContext(ctx).Model(&BillingTask{}).Where("id = ? AND attempts = ?", id, attempts).
		Updates(map[string]any{"attempts": attempts + 1, "next_attempt_at": next, "last_error": auditText(reason, 128)}).Error
}
