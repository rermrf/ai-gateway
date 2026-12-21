package dao

import (
	"context"
	"errors"
	"time"

	"gorm.io/gorm"
)

// ResponseRef 使用二进制主键，避免 MySQL 默认排序规则将不同大小写的 ID 当作同一条。
type ResponseRef struct {
	ResponseID         string    `gorm:"type:varbinary(191);primaryKey"`
	UserID             int64     `gorm:"not null"`
	APIKeyID           int64     `gorm:"not null"`
	Model              string    `gorm:"size:255;not null"`
	ActualModel        string    `gorm:"size:255;not null"`
	ChannelID          int64     `gorm:"not null"`
	ChannelName        string    `gorm:"size:64"`
	ChannelFingerprint string    `gorm:"size:64;not null"`
	RequestID          string    `gorm:"size:64"`
	IsStream           bool      `gorm:"not null"`
	Pending            bool      `gorm:"index:idx_response_poll;not null"`
	NextPoll           time.Time `gorm:"index:idx_response_poll;not null"`
	CreatedAt          time.Time `gorm:"index"`
}

type ResponseRefDAO struct{ db *gorm.DB }

func NewResponseRefDAO(db *gorm.DB) *ResponseRefDAO { return &ResponseRefDAO{db: db} }

func (d *ResponseRefDAO) Create(ctx context.Context, r *ResponseRef) error {
	return d.db.WithContext(ctx).Create(r).Error
}

func (d *ResponseRefDAO) Get(ctx context.Context, id string, userID, keyID int64) (*ResponseRef, error) {
	var r ResponseRef
	err := d.db.WithContext(ctx).Where("response_id = ? AND user_id = ? AND api_key_id = ?", id, userID, keyID).Take(&r).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return &r, err
}

func (d *ResponseRefDAO) Delete(ctx context.Context, id string) error {
	return d.db.WithContext(ctx).Where("response_id = ? AND pending = ?", id, false).Delete(&ResponseRef{}).Error
}

type responseSettlementKey struct{}

// 后台任务的终态、扣款、密钥额度和审计记录必须共同提交或回滚。
func settlementDB(ctx context.Context, db *gorm.DB) *gorm.DB {
	if tx, ok := ctx.Value(responseSettlementKey{}).(*gorm.DB); ok {
		return tx.WithContext(ctx)
	}
	return db.WithContext(ctx)
}

func (d *ResponseRefDAO) Finish(ctx context.Context, id string, record func(context.Context) error) error {
	return d.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		result := tx.Model(&ResponseRef{}).Where("response_id = ? AND pending = ?", id, true).Update("pending", false)
		if result.Error != nil || result.RowsAffected == 0 {
			return result.Error
		}
		return record(context.WithValue(ctx, responseSettlementKey{}, tx))
	})
}

// Lease 的条件更新保证多实例不会同时轮询同一批任务。实例退出后超时自动释放。
func (d *ResponseRefDAO) Lease(ctx context.Context, now time.Time, limit int, lease time.Duration) ([]ResponseRef, error) {
	db := d.db.WithContext(ctx)
	var rows []ResponseRef
	if err := db.Where("pending = ? AND next_poll <= ?", true, now).Order("next_poll").Limit(limit).Find(&rows).Error; err != nil {
		return nil, err
	}
	leased := rows[:0]
	for _, r := range rows {
		res := db.Model(&ResponseRef{}).Where("response_id = ? AND pending = ? AND next_poll <= ?", r.ResponseID, true, now).Update("next_poll", now.Add(lease))
		if res.Error != nil {
			return nil, res.Error
		}
		if res.RowsAffected == 1 {
			leased = append(leased, r)
		}
	}
	return leased, nil
}

func (d *ResponseRefDAO) Prune(ctx context.Context, before time.Time) error {
	return d.db.WithContext(ctx).Where("pending = ? AND created_at < ?", false, before).Delete(&ResponseRef{}).Error
}
