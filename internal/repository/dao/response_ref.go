package dao

import (
	"context"
	"errors"
	"time"

	"gorm.io/gorm"

	"ai-gateway/internal/domain"
)

// ResponseRef 使用二进制主键，避免 MySQL 默认排序规则将不同大小写的 ID 当作同一条。
type ResponseRef struct {
	Pricing            *domain.PriceSnapshot `gorm:"type:json;serializer:json" json:"-"`
	ProviderGroupID    int64                 `json:"providerGroupId" gorm:"not null;default:0;index"`
	ProviderGroupName  string                `json:"providerGroupName,omitempty" gorm:"size:64"`
	SharedKey          string                `json:"-" gorm:"size:80"`
	StickyHit          bool                  `json:"stickyHit"`
	CapacitySkips      int                   `json:"capacitySkips"`
	Failovers          int                   `json:"failovers"`
	ScheduleMs         int64                 `json:"scheduleMs"`
	ResponseID         string                `gorm:"type:varbinary(191);primaryKey"`
	UserID             int64                 `gorm:"not null"`
	APIKeyID           int64                 `gorm:"not null"`
	Model              string                `gorm:"size:255;not null"`
	ActualModel        string                `gorm:"size:255;not null"`
	ChannelID          int64                 `gorm:"not null"`
	ChannelName        string                `gorm:"size:64"`
	ChannelFingerprint string                `gorm:"size:64;not null"`
	TraceParent        string                `gorm:"size:55" json:"-"`
	ExecutionID        string                `gorm:"size:36"`
	UpstreamRequestID  string                `gorm:"size:128"`
	RequestID          string                `gorm:"size:128"`
	IsStream           bool                  `gorm:"not null"`
	Pending            bool                  `gorm:"index:idx_response_poll;not null"`
	NextPoll           time.Time             `gorm:"index:idx_response_poll;not null"`
	CreatedAt          time.Time             `gorm:"index"`
}

type ResponseRefDAO struct{ db *gorm.DB }

func NewResponseRefDAO(db *gorm.DB) *ResponseRefDAO { return &ResponseRefDAO{db: db} }

func (d *ResponseRefDAO) Create(ctx context.Context, r *ResponseRef) error {
	r.RequestID = auditText(r.RequestID, 128)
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

// Finish 只有将 pending 从 true 改为 false 的调用才执行 record。
// record 必须使用回调收到的上下文参与同一事务，失败时结算标记和扣费一起回滚。
func (d *ResponseRefDAO) Finish(ctx context.Context, id string, record func(context.Context) error) error {
	return inSettlement(ctx, d.db, func(txCtx context.Context) error {
		result := settlementDB(txCtx, d.db).Model(&ResponseRef{}).Where("response_id = ? AND pending = ?", id, true).Update("pending", false)
		if result.Error != nil || result.RowsAffected == 0 {
			return result.Error
		}
		return record(txCtx)
	})
}

// Lease 按 next_poll 从早到晚选取候选记录。多个实例可能查到相同记录，
// 只有条件更新成功的实例才能领取。实例中途退出时，其他实例可在租约到期后接手。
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

// Prune 只删除已结算的过期记录，防止清理任务抢先删除轮询和扣费所需的依据。
func (d *ResponseRefDAO) Prune(ctx context.Context, before time.Time) error {
	return d.db.WithContext(ctx).Where("pending = ? AND created_at < ?", false, before).Delete(&ResponseRef{}).Error
}
