package dao

import (
	"context"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// ProviderOAuthCredential 存储供应商的加密 OAuth 凭据。
type ProviderOAuthCredential struct {
	BindingID         string     `gorm:"size:36;not null;default:''"`
	OrganizationID    string     `gorm:"size:128;not null;default:''"`
	RefreshLeaseUntil *time.Time `gorm:"column:refresh_lease_until"`
	Revision          string     `gorm:"size:36;not null;default:''"`
	ProviderID        int64      `gorm:"primaryKey;autoIncrement:false"`
	ProviderType      string     `gorm:"size:32;not null"`
	AuthMethod        string     `gorm:"size:24;not null"`
	AccountID         string     `gorm:"size:128;not null;default:''"`
	Email             string     `gorm:"size:255;not null;default:''"`
	PlanType          string     `gorm:"size:64;not null;default:''"`
	AccessTokenEnc    string     `gorm:"column:access_token_enc;type:text;not null"`
	RefreshTokenEnc   string     `gorm:"column:refresh_token_enc;type:text;not null"`
	ExpiresAt         time.Time  `gorm:"not null;index:idx_provider_oauth_refresh,priority:2"`
	LastRefreshedAt   *time.Time `gorm:"column:last_refreshed_at"`
	Status            string     `gorm:"size:24;not null;default:active;index:idx_provider_oauth_refresh,priority:1"`
	LastError         string     `gorm:"size:512;not null;default:''"`
	RetryCount        int        `gorm:"column:retry_count;not null;default:0"`
	NextRefreshAfter  *time.Time `gorm:"column:next_refresh_after"`
	CreatedAt         time.Time  `gorm:"autoCreateTime"`
	UpdatedAt         time.Time  `gorm:"autoUpdateTime"`
}

// TableName 返回 ProviderOAuthCredential 的表名。
func (ProviderOAuthCredential) TableName() string {
	return "provider_oauth_credentials"
}

// ProviderOAuthDAO 定义供应商 OAuth 凭据的数据访问接口。
type ProviderOAuthDAO interface {
	Upsert(ctx context.Context, cred *ProviderOAuthCredential) error
	GetByProviderID(ctx context.Context, providerID int64) (*ProviderOAuthCredential, error)
	ListByProviderIDs(ctx context.Context, providerIDs []int64) ([]ProviderOAuthCredential, error)
	ListExpiring(ctx context.Context, before, now time.Time) ([]ProviderOAuthCredential, error)
	TryLeaseRefresh(ctx context.Context, providerID int64, revision string, ttl time.Duration) (bool, error)
	UpdateIfCurrent(ctx context.Context, cred *ProviderOAuthCredential, revision string) (bool, error)
	DeleteByProviderID(ctx context.Context, providerID int64) error
}

// GormProviderOAuthDAO 是 ProviderOAuthDAO 的 GORM 实现。
type GormProviderOAuthDAO struct {
	db *gorm.DB
}

// NewGormProviderOAuthDAO 创建基于 GORM 的 ProviderOAuthDAO。
func NewGormProviderOAuthDAO(db *gorm.DB) ProviderOAuthDAO {
	return &GormProviderOAuthDAO{db: db}
}

func (d *GormProviderOAuthDAO) Upsert(ctx context.Context, cred *ProviderOAuthCredential) error {
	return d.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "provider_id"}},
		DoUpdates: clause.AssignmentColumns([]string{
			"revision",
			"refresh_lease_until",
			"provider_type",
			"auth_method",
			"account_id",
			"organization_id",
			"binding_id",
			"email",
			"plan_type",
			"access_token_enc",
			"refresh_token_enc",
			"expires_at",
			"last_refreshed_at",
			"status",
			"last_error",
			"retry_count",
			"next_refresh_after",
			"updated_at",
		}),
	}).Create(cred).Error
}

func (d *GormProviderOAuthDAO) GetByProviderID(ctx context.Context, providerID int64) (*ProviderOAuthCredential, error) {
	var cred ProviderOAuthCredential
	err := d.db.WithContext(ctx).Where("provider_id = ?", providerID).First(&cred).Error
	if err == gorm.ErrRecordNotFound {
		return nil, nil
	}
	return &cred, err
}

func (d *GormProviderOAuthDAO) ListByProviderIDs(ctx context.Context, providerIDs []int64) ([]ProviderOAuthCredential, error) {
	if len(providerIDs) == 0 {
		return nil, nil
	}
	var creds []ProviderOAuthCredential
	err := d.db.WithContext(ctx).Where("provider_id IN ?", providerIDs).Find(&creds).Error
	return creds, err
}

func (d *GormProviderOAuthDAO) ListExpiring(ctx context.Context, before, now time.Time) ([]ProviderOAuthCredential, error) {
	var creds []ProviderOAuthCredential
	err := d.db.WithContext(ctx).
		Where(
			"status IN ? AND expires_at <= ? AND refresh_token_enc <> '' AND (next_refresh_after IS NULL OR next_refresh_after <= ?)",
			[]string{"active", "expired"},
			before,
			now,
		).
		Find(&creds).Error
	return creds, err
}

// TryLeaseRefresh 用数据库时钟和凭据版本领取短租约，兼容未配置 Redis 或启动时 Redis 不可用的实例。
// 重新授权、刷新成功或失败均会清空租约。进程异常退出后租约自动过期。
func (d *GormProviderOAuthDAO) TryLeaseRefresh(ctx context.Context, providerID int64, revision string, ttl time.Duration) (bool, error) {
	result := d.db.WithContext(ctx).Model(&ProviderOAuthCredential{}).
		Where("provider_id = ? AND revision = ?", providerID, revision).
		Where("refresh_lease_until IS NULL OR refresh_lease_until <= CURRENT_TIMESTAMP(3)").
		UpdateColumn("refresh_lease_until", gorm.Expr("TIMESTAMPADD(MICROSECOND, ?, CURRENT_TIMESTAMP(3))", ttl.Microseconds()))
	return result.RowsAffected == 1, result.Error
}

// UpdateIfCurrent 只更新本次刷新读到的版本。不能用 Save，记录被删除后不能重新插入。
// 显式包含零值，以便刷新成功后清空错误和退避字段。
func (d *GormProviderOAuthDAO) UpdateIfCurrent(ctx context.Context, cred *ProviderOAuthCredential, revision string) (bool, error) {
	result := d.db.WithContext(ctx).Model(&ProviderOAuthCredential{}).
		Where("provider_id = ? AND revision = ?", cred.ProviderID, revision).
		Select("*").Omit("ProviderID", "CreatedAt").Updates(cred)
	return result.RowsAffected == 1, result.Error
}

func (d *GormProviderOAuthDAO) DeleteByProviderID(ctx context.Context, providerID int64) error {
	return d.db.WithContext(ctx).Where("provider_id = ?", providerID).Delete(&ProviderOAuthCredential{}).Error
}

var _ ProviderOAuthDAO = (*GormProviderOAuthDAO)(nil)
