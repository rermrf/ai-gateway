// Package dao 提供数据访问对象 (DAO) 接口和模型。
package dao

import (
	"context"
	"errors"
	"time"

	"github.com/go-sql-driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"ai-gateway/internal/errs"
)

// Provider 是提供商配置的数据库模型。
type Provider struct {
	CostMultiplier     *float64  `gorm:"type:decimal(12,6)"`
	ProviderGroupIDs   []int64   `gorm:"-"`
	MaxConcurrency     int       `gorm:"not null;default:0"`
	ConcurrencyGroupID int64     `gorm:"not null;default:0;index"`
	ID                 int64     `gorm:"primaryKey;autoIncrement"`
	Name               string    `gorm:"uniqueIndex;size:64;not null"`
	Type               string    `gorm:"size:32;not null"` // openai, anthropic
	AuthType           string    `gorm:"column:auth_type;size:24;not null;default:api_key"`
	OpenAIProtocol     string    `gorm:"column:openai_protocol;size:24;not null;default:auto"`
	HeaderPolicy       string    `gorm:"column:header_policy;type:json"`
	APIKey             string    `gorm:"size:512;not null;default:''"`
	BaseURL            string    `gorm:"size:256;not null"`
	ProxyMode          string    `gorm:"column:proxy_mode;size:16;not null;default:global"`
	ProxyURL           string    `gorm:"column:proxy_url;size:512;not null;default:''"`
	Models             string    `gorm:"type:text;serializer:json"` // JSON encoded list of models
	TimeoutMs          int       `gorm:"default:60000"`
	IsDefault          bool      `gorm:"default:false"`
	Enabled            bool      `gorm:"default:true;index"`
	CreatedAt          time.Time `gorm:"autoCreateTime"`
	UpdatedAt          time.Time `gorm:"autoUpdateTime"`
}

// TableName 返回 Provider 的表名。
func (Provider) TableName() string {
	return "providers"
}

// ProviderDAO 定义 Provider 的数据访问操作。
type ProviderDAO interface {
	UpdateSubscriptionModels(context.Context, int64, string, string, string) error
	CreateSubscription(ctx context.Context, provider *Provider, credential *ProviderOAuthCredential) error
	Create(ctx context.Context, provider *Provider) error
	Update(ctx context.Context, provider *Provider) error
	Delete(ctx context.Context, id int64) error
	GetByID(ctx context.Context, id int64) (*Provider, error)
	GetByName(ctx context.Context, name string) (*Provider, error)
	List(ctx context.Context) ([]Provider, error)
	GetDefaultByType(ctx context.Context, providerType string) (*Provider, error)
}

// GormProviderDAO 是 ProviderDAO 的 GORM 实现。
type GormProviderDAO struct {
	db *gorm.DB
}

// NewGormProviderDAO 创建一个新的基于 GORM 的 ProviderDAO。
func NewGormProviderDAO(db *gorm.DB) ProviderDAO {
	return &GormProviderDAO{db: db}
}

func (d *GormProviderDAO) Create(ctx context.Context, p *Provider) error {
	return d.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return insertProvider(tx, p)
	})
}

// 创建和授权只在一个事务中落库。使用 INSERT，不覆盖现有绑定。
func (d *GormProviderDAO) CreateSubscription(ctx context.Context, p *Provider, cred *ProviderOAuthCredential) error {
	return d.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := insertProvider(tx, p); err != nil {
			return err
		}
		cred.ProviderID = p.ID
		return tx.Create(cred).Error
	})
}

func insertProvider(tx *gorm.DB, p *Provider) error {
	if p.ProviderGroupIDs != nil {
		if err := lockGroups(tx); err != nil {
			return err
		}
	}
	if err := checkConcurrencyGroup(tx, p.ConcurrencyGroupID); err != nil {
		return err
	}
	if p.IsDefault {
		// Unset other defaults for this type
		if err := tx.Model(&Provider{}).Where("type = ? AND is_default = ?", p.Type, true).Update("is_default", false).Error; err != nil {
			return err
		}
	}
	enabled := p.Enabled
	if err := tx.Create(p).Error; err != nil {
		var dbErr *mysql.MySQLError
		if errors.Is(err, gorm.ErrDuplicatedKey) || (errors.As(err, &dbErr) && dbErr.Number == 1062) {
			return errs.ErrProviderNameTaken
		}
		return err
	}
	if !enabled {
		if err := tx.Model(p).Update("enabled", false).Error; err != nil {
			return err
		}
	}
	return setProviderGroups(tx, p.ID, p.ProviderGroupIDs)
}

func (d *GormProviderDAO) Update(ctx context.Context, p *Provider) error {
	return d.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if p.ProviderGroupIDs != nil {
			if err := lockGroups(tx); err != nil {
				return err
			}
		}
		if err := checkConcurrencyGroup(tx, p.ConcurrencyGroupID); err != nil {
			return err
		}
		// 防止较早打开的编辑页在渠道被删除后重新插入旧记录。
		var existing Provider
		result := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("id").Where("id = ?", p.ID).Limit(1).Find(&existing)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			return errs.ErrProviderNotFound
		}
		if p.IsDefault {
			if err := tx.Model(&Provider{}).Where("type = ? AND is_default = ? AND id != ?", p.Type, true, p.ID).Update("is_default", false).Error; err != nil {
				return err
			}
		}
		if err := tx.Model(p).Select("*").Omit("ID", "CreatedAt").Updates(p).Error; err != nil {
			return err
		}
		return setProviderGroups(tx, p.ID, p.ProviderGroupIDs)
	})
}

func (d *GormProviderDAO) Delete(ctx context.Context, id int64) error {
	return d.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := lockGroups(tx); err != nil {
			return err
		}
		if err := tx.Where("provider_id=?", id).Delete(&ProviderGroupMember{}).Error; err != nil {
			return err
		}
		return tx.Delete(&Provider{}, id).Error
	})
}

func (d *GormProviderDAO) GetByID(ctx context.Context, id int64) (*Provider, error) {
	var p Provider
	err := d.db.WithContext(ctx).First(&p, id).Error
	if err == gorm.ErrRecordNotFound {
		return nil, nil
	}
	return &p, err
}

func (d *GormProviderDAO) GetByName(ctx context.Context, name string) (*Provider, error) {
	var p Provider
	err := d.db.WithContext(ctx).Where("name = ?", name).First(&p).Error
	if err == gorm.ErrRecordNotFound {
		return nil, nil
	}
	return &p, err
}

func (d *GormProviderDAO) List(ctx context.Context) ([]Provider, error) {
	var providers []Provider
	err := d.db.WithContext(ctx).Order("id ASC").Find(&providers).Error
	return providers, err
}

func (d *GormProviderDAO) GetDefaultByType(ctx context.Context, providerType string) (*Provider, error) {
	var p Provider
	err := d.db.WithContext(ctx).
		Where("type = ? AND is_default = ? AND enabled = ?", providerType, true, true).
		First(&p).Error
	if err == gorm.ErrRecordNotFound {
		return nil, nil
	}
	return &p, err
}

var _ ProviderDAO = (*GormProviderDAO)(nil)

// UpdateSubscriptionModels 只更新模型列，防止覆盖同时修改的并发、代理或凭据设置。
func (d *GormProviderDAO) UpdateSubscriptionModels(ctx context.Context, id int64, binding, authType, models string) error {
	return d.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var p Provider
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("id", "auth_type").Where("id = ?", id).Limit(1).Find(&p).Error; err != nil {
			return err
		}
		if p.ID == 0 || p.AuthType != authType {
			return errs.ErrProviderNotFound
		}
		var cred ProviderOAuthCredential
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("provider_id", "binding_id").Where("provider_id = ?", id).Limit(1).Find(&cred).Error; err != nil {
			return err
		}
		if cred.ProviderID != id || cred.BindingID != binding {
			return errs.ErrProviderUnavailable
		}
		return tx.Model(&p).Select("Models", "UpdatedAt").Updates(&Provider{Models: models, UpdatedAt: time.Now()}).Error
	})
}
