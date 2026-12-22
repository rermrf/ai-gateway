// Package dao 提供数据访问对象 (DAO) 接口和模型。
package dao

import (
	"context"
	"time"

	"gorm.io/gorm"

	"ai-gateway/internal/errs"
)

// APIKey 是网关 API 密钥的数据库模型。
type APIKey struct {
	MaxConcurrency      int      `gorm:"not null;default:0" json:"maxConcurrency"`
	AdminMaxConcurrency int      `gorm:"not null;default:0" json:"adminMaxConcurrency"`
	UserMaxConcurrency  int      `gorm:"->;-:migration" json:"-"`
	ProviderGroupID     int64    `json:"providerGroupId" gorm:"not null;default:0;index"`
	ID                  int64    `gorm:"primaryKey;autoIncrement" json:"id"`
	UserID              int64    `gorm:"index;not null" json:"userId"`
	Key                 string   `gorm:"uniqueIndex;size:128;not null" json:"key"` // 原始 Key (通常不存，但此处为了展示暂存)
	KeyHash             string   `gorm:"uniqueIndex;size:128;not null" json:"-"`   // Key 的哈希值，用于验证
	Name                string   `gorm:"size:64;not null" json:"name"`
	Enabled             *bool    `gorm:"default:true;index" json:"enabled"`
	Quota               *float64 `gorm:"default:null" json:"quota"` // 额度限制
	AllowedIPs          []string `gorm:"column:allowed_ips;type:json;serializer:json" json:"allowedIps"`
	AllowedModels       []string `gorm:"column:allowed_models;type:json;serializer:json" json:"allowedModels"`
	// 与 MySQL DECIMAL 的默认值精度一致，避免 GORM 将 DOUBLE DEFAULT 0 识别为无需升级。
	UsedAmount float64    `gorm:"type:decimal(20,8);default:0.00000000" json:"usedAmount"` // 已使用额度
	ExpiresAt  *time.Time `gorm:"default:null" json:"expiresAt,omitempty"`
	LastUsedAt *time.Time `gorm:"default:null" json:"lastUsedAt,omitempty"`
	CreatedAt  time.Time  `gorm:"autoCreateTime" json:"createdAt"`
}

// TableName 返回 APIKey 的表名。
func (APIKey) TableName() string {
	return "api_keys"
}

// APIKeyDAO 定义 API 密钥的数据访问操作。
type APIKeyDAO interface {
	SetAdminConcurrency(ctx context.Context, keyID int64, limit int) error
	Create(ctx context.Context, key *APIKey) error
	Update(ctx context.Context, key *APIKey) error
	Delete(ctx context.Context, id int64) error
	GetByID(ctx context.Context, id int64) (*APIKey, error)
	GetByKey(ctx context.Context, key string) (*APIKey, error)
	List(ctx context.Context) ([]APIKey, error)
	ListByUserID(ctx context.Context, userID int64) ([]APIKey, error)
	UpdateLastUsed(ctx context.Context, id int64) error
	IncrementUsage(ctx context.Context, id int64, amount float64) error
}

// GormAPIKeyDAO 是 APIKeyDAO 的 GORM 实现。
type GormAPIKeyDAO struct {
	db *gorm.DB
}

// NewGormAPIKeyDAO 创建一个新的基于 GORM 的 APIKeyDAO。
func NewGormAPIKeyDAO(db *gorm.DB) APIKeyDAO {
	return &GormAPIKeyDAO{db: db}
}

func (d *GormAPIKeyDAO) Create(ctx context.Context, k *APIKey) error {
	return d.writeKey(ctx, k, true)
}

func (d *GormAPIKeyDAO) Update(ctx context.Context, k *APIKey) error {
	return d.writeKey(ctx, k, false)
}

func (d *GormAPIKeyDAO) writeKey(ctx context.Context, k *APIKey, create bool) error {
	return d.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if k.ProviderGroupID > 0 {
			if err := lockGroup(tx, k.ProviderGroupID); err != nil {
				return err
			}
			if create || k.Enabled == nil || *k.Enabled {
				if err := requireGroupAccess(tx, k.UserID, k.ProviderGroupID); err != nil {
					return err
				}
			}
		}
		if create {
			return tx.Create(k).Error
		}
		// 仅更新设置，保留密钥、归属和并发产生的累计用量。
		return tx.Model(&APIKey{}).Where("id = ? AND user_id = ?", k.ID, k.UserID).
			Select("MaxConcurrency", "ProviderGroupID", "Name", "Enabled", "Quota", "ExpiresAt", "AllowedIPs", "AllowedModels").Updates(k).Error
	})
}

func (d *GormAPIKeyDAO) Delete(ctx context.Context, id int64) error {
	return d.db.WithContext(ctx).Delete(&APIKey{}, id).Error
}

func (d *GormAPIKeyDAO) GetByKey(ctx context.Context, key string) (*APIKey, error) {
	var k APIKey
	err := d.db.WithContext(ctx).Select("api_keys.*, u.max_concurrency AS user_max_concurrency").
		Joins("LEFT JOIN users u ON u.id = api_keys.user_id").
		Where("api_keys.`key` = ?", key).First(&k).Error
	if err == gorm.ErrRecordNotFound {
		return nil, nil
	}
	return &k, err
}

func (d *GormAPIKeyDAO) List(ctx context.Context) ([]APIKey, error) {
	var keys []APIKey
	err := d.db.WithContext(ctx).Find(&keys).Error
	return keys, err
}

func (d *GormAPIKeyDAO) GetByID(ctx context.Context, id int64) (*APIKey, error) {
	var k APIKey
	err := d.db.WithContext(ctx).First(&k, id).Error
	if err == gorm.ErrRecordNotFound {
		return nil, nil
	}
	return &k, err
}

func (d *GormAPIKeyDAO) ListByUserID(ctx context.Context, userID int64) ([]APIKey, error) {
	var keys []APIKey
	err := d.db.WithContext(ctx).Where("user_id = ?", userID).Find(&keys).Error
	return keys, err
}

// 单独更新管理员配置，持有人编辑密钥时不会覆盖该字段。
func (d *GormAPIKeyDAO) SetAdminConcurrency(ctx context.Context, keyID int64, limit int) error {
	tx := d.db.WithContext(ctx).Model(&APIKey{}).Where("id=?", keyID).Update("admin_max_concurrency", limit)
	if tx.Error != nil || tx.RowsAffected > 0 {
		return tx.Error
	}
	// MySQL 同值更新的影响行数为 0。
	var count int64
	if err := d.db.WithContext(ctx).Model(&APIKey{}).Where("id=?", keyID).Count(&count).Error; err != nil {
		return err
	}
	if count == 0 {
		return errs.ErrAPIKeyNotFound
	}
	return nil
}

func (d *GormAPIKeyDAO) UpdateLastUsed(ctx context.Context, id int64) error {
	return d.db.WithContext(ctx).Model(&APIKey{}).Where("id = ?", id).Update("last_used_at", time.Now()).Error
}

func (d *GormAPIKeyDAO) IncrementUsage(ctx context.Context, id int64, amount float64) error {
	// 金额以十进制定点相加，避免 MySQL 将 DECIMAL 运算提升为 DOUBLE。
	return settlementDB(ctx, d.db).Model(&APIKey{}).Where("id = ?", id).
		Update("used_amount", gorm.Expr("COALESCE(used_amount, 0) + CAST(? AS DECIMAL(20,8))", moneyString(amount))).Error
}

var _ APIKeyDAO = (*GormAPIKeyDAO)(nil)
