// Package dao 提供数据访问对象 (DAO) 接口和模型。
package dao

import (
	"context"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"ai-gateway/internal/errs"
)

// LoadBalanceGroup 是负载均衡组的数据库模型。
type LoadBalanceGroup struct {
	ProviderGroupID   int64  `json:"providerGroupId" gorm:"not null;default:0;index"`
	InheritProviders  bool   `json:"inheritProviders" gorm:"not null;default:false"`
	StickyScope       string `gorm:"size:12;not null;default:''"`
	StickyMaxLifetime *int
	Members           []LoadBalanceMember `gorm:"-"`
	StickyEnabled     bool                `gorm:"not null;default:false"`
	StickyMode        string              `gorm:"size:8;not null;default:''"`
	StickyTTL         int                 `gorm:"column:sticky_ttl;not null;default:0"`
	ID                int64               `gorm:"primaryKey;autoIncrement"`
	Name              string              `gorm:"uniqueIndex;size:64;not null"`
	ModelPattern      string              `gorm:"size:128;not null;index"`
	Strategy          string              `gorm:"size:32;not null"` // round-robin, random, failover, weighted
	Enabled           bool                `gorm:"default:true;index"`
	CreatedAt         time.Time           `gorm:"autoCreateTime"`
	UpdatedAt         time.Time           `gorm:"autoUpdateTime"`
}

// TableName 返回 LoadBalanceGroup 的表名。
func (LoadBalanceGroup) TableName() string {
	return "load_balance_groups"
}

// LoadBalanceMember 是负载均衡成员的数据库模型。
type LoadBalanceMember struct {
	ID           int64     `gorm:"primaryKey;autoIncrement"`
	GroupID      int64     `gorm:"not null;index"`
	ProviderName string    `gorm:"size:64;not null"`
	Weight       int       `gorm:"default:1"`
	Priority     int       `gorm:"default:0"`
	CreatedAt    time.Time `gorm:"autoCreateTime"`
}

// TableName 返回 LoadBalanceMember 的表名。
func (LoadBalanceMember) TableName() string {
	return "load_balance_members"
}

// LoadBalanceDAO 定义负载均衡的数据访问操作。
type LoadBalanceDAO interface {
	SetStickyEnabled(ctx context.Context, id int64, enabled bool) error
	ListConcurrencyGroups(ctx context.Context) ([]ConcurrencyGroup, error)
	SaveConcurrencyGroup(ctx context.Context, group *ConcurrencyGroup) error
	DeleteConcurrencyGroup(ctx context.Context, id int64) error
	CreateGroup(ctx context.Context, group *LoadBalanceGroup) error
	UpdateGroup(ctx context.Context, group *LoadBalanceGroup) error
	DeleteGroup(ctx context.Context, id int64) error
	GetGroupByID(ctx context.Context, id int64) (*LoadBalanceGroup, error)
	GetGroupByPattern(ctx context.Context, pattern string) (*LoadBalanceGroup, error)
	ListGroups(ctx context.Context) ([]LoadBalanceGroup, error)

	AddMember(ctx context.Context, member *LoadBalanceMember) error
	RemoveMember(ctx context.Context, id int64) error
	GetMembers(ctx context.Context, groupID int64) ([]LoadBalanceMember, error)
}

// GormLoadBalanceDAO 是 LoadBalanceDAO 的 GORM 实现。
type GormLoadBalanceDAO struct {
	db *gorm.DB
}

// NewGormLoadBalanceDAO 创建一个新的基于 GORM 的 LoadBalanceDAO。
func NewGormLoadBalanceDAO(db *gorm.DB) LoadBalanceDAO {
	return &GormLoadBalanceDAO{db: db}
}

func (d *GormLoadBalanceDAO) CreateGroup(ctx context.Context, g *LoadBalanceGroup) error {
	return d.saveGroup(ctx, g, true)
}

func (d *GormLoadBalanceDAO) UpdateGroup(ctx context.Context, g *LoadBalanceGroup) error {
	return d.saveGroup(ctx, g, false)
}

func (d *GormLoadBalanceDAO) DeleteGroup(ctx context.Context, id int64) error {
	return d.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := lockPool(tx, id); err != nil {
			return err
		}
		if err := tx.Where("group_id = ?", id).Delete(&LoadBalanceMember{}).Error; err != nil {
			return err
		}
		return tx.Delete(&LoadBalanceGroup{}, id).Error
	})
}

func (d *GormLoadBalanceDAO) GetGroupByID(ctx context.Context, id int64) (*LoadBalanceGroup, error) {
	var g LoadBalanceGroup
	err := d.db.WithContext(ctx).First(&g, id).Error
	if err == gorm.ErrRecordNotFound {
		return nil, nil
	}
	return &g, err
}

func (d *GormLoadBalanceDAO) GetGroupByPattern(ctx context.Context, pattern string) (*LoadBalanceGroup, error) {
	var g LoadBalanceGroup
	err := d.db.WithContext(ctx).
		Where("provider_group_id = 0 AND model_pattern = ? AND enabled = ?", pattern, true).
		First(&g).Error
	if err == gorm.ErrRecordNotFound {
		return nil, nil
	}
	return &g, err
}

func (d *GormLoadBalanceDAO) ListGroups(ctx context.Context) ([]LoadBalanceGroup, error) {
	var groups []LoadBalanceGroup
	err := d.db.WithContext(ctx).Order("id").Find(&groups).Error
	return groups, err
}

func (d *GormLoadBalanceDAO) AddMember(ctx context.Context, m *LoadBalanceMember) error {
	return d.db.WithContext(ctx).Create(m).Error
}

func (d *GormLoadBalanceDAO) RemoveMember(ctx context.Context, id int64) error {
	return d.db.WithContext(ctx).Delete(&LoadBalanceMember{}, id).Error
}

func (d *GormLoadBalanceDAO) GetMembers(ctx context.Context, groupID int64) ([]LoadBalanceMember, error) {
	var members []LoadBalanceMember
	err := d.db.WithContext(ctx).
		Where("group_id = ?", groupID).
		Order("priority ASC, id ASC").
		Find(&members).Error
	return members, err
}

var _ LoadBalanceDAO = (*GormLoadBalanceDAO)(nil)

func lockPool(tx *gorm.DB, id int64) error {
	var pool LoadBalanceGroup
	result := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("id").Where("id = ?", id).Limit(1).Find(&pool)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return errs.ErrNotFound
	}
	return nil
}

// saveGroup 将组配置和成员作为一次变更保存。省略 members 时保留已有成员。
func (d *GormLoadBalanceDAO) saveGroup(ctx context.Context, g *LoadBalanceGroup, create bool) error {
	return d.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// 配置写入共用分组锁，保证同一范围的并发创建不能同时通过查重。
		if err := lockGroups(tx); err != nil {
			return err
		}
		if !create {
			if err := lockPool(tx, g.ID); err != nil {
				return err
			}
		}
		if g.Enabled {
			var count int64
			err := tx.Model(&LoadBalanceGroup{}).
				Where("provider_group_id = ? AND CAST(model_pattern AS BINARY) = ? AND enabled = ? AND id <> ?", g.ProviderGroupID, g.ModelPattern, true, g.ID).Count(&count).Error
			if err != nil {
				return err
			}
			if count > 0 {
				return errs.New(errs.CodeInvalidParameter, "当前分组已配置此模型的策略组")
			}
		}
		members := g.Members
		if !create && members == nil && !g.InheritProviders {
			if err := tx.Where("group_id = ?", g.ID).Find(&members).Error; err != nil {
				return err
			}
			if len(members) == 0 {
				return errs.New(errs.CodeInvalidParameter, "请至少选择一个渠道")
			}
		}
		if g.ProviderGroupID > 0 {
			if err := lockGroup(tx, g.ProviderGroupID); err != nil {
				return err
			}
			for _, member := range members {
				if err := verifyGroupMember(tx, g.ProviderGroupID, member.ProviderName); err != nil {
					return err
				}
			}
		}
		if create {
			enabled := g.Enabled
			if err := tx.Create(g).Error; err != nil {
				return err
			}
			if !enabled {
				if err := tx.Model(g).Update("enabled", false).Error; err != nil {
					return err
				}
			}
		} else {
			if err := tx.Model(g).Select("Name", "ModelPattern", "Strategy", "Enabled", "StickyEnabled", "StickyMode", "StickyTTL", "StickyScope", "StickyMaxLifetime", "ProviderGroupID", "InheritProviders").Updates(g).Error; err != nil {
				return err
			}
		}
		if g.Members == nil {
			return nil
		}
		if err := tx.Where("group_id = ?", g.ID).Delete(&LoadBalanceMember{}).Error; err != nil {
			return err
		}
		if len(g.Members) == 0 {
			return nil
		}
		for i := range g.Members {
			g.Members[i].ID = 0
			g.Members[i].GroupID = g.ID
			g.Members[i].CreatedAt = time.Time{}
		}
		return tx.Create(&g.Members).Error
	})
}

func (d *GormLoadBalanceDAO) SetStickyEnabled(ctx context.Context, id int64, enabled bool) error {
	return d.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := lockPool(tx, id); err != nil {
			return err
		}
		return tx.Model(&LoadBalanceGroup{}).Where("id = ?", id).Update("sticky_enabled", enabled).Error
	})
}
