package dao

import (
	"context"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"ai-gateway/internal/domain"
	"ai-gateway/internal/errs"
)

type ProviderGroup struct {
	AccessMode      string   `gorm:"size:16;not null;default:exclusive"`
	PriceMultiplier float64  `gorm:"type:decimal(12,6);not null;default:1.000000"`
	ID              int64    `gorm:"primaryKey;autoIncrement"`
	Name            string   `gorm:"size:64;uniqueIndex;not null"`
	Description     string   `gorm:"size:255;not null;default:''"`
	Enabled         bool     `gorm:"not null"`
	IsDefault       bool     `gorm:"not null;index"`
	MaxConcurrency  int      `gorm:"not null;default:0"`
	AllowedModels   []string `gorm:"type:json;serializer:json"`
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

type ProviderGroupMember struct {
	GroupID    int64 `gorm:"primaryKey;autoIncrement:false"`
	ProviderID int64 `gorm:"primaryKey;autoIncrement:false;index"`
}

type UserProviderGroup struct {
	GroupID int64 `gorm:"primaryKey;autoIncrement:false"`
	UserID  int64 `gorm:"primaryKey;autoIncrement:false;index"`
}

type ProviderGroupDAO interface {
	ForUser(ctx context.Context, userID, id int64) ([]ProviderGroup, []ProviderGroupMember, error)
	Index(ctx context.Context, details bool) (GroupIndex, error)
	Save(ctx context.Context, g *ProviderGroup, providers, users []int64) error
	Delete(ctx context.Context, id int64) error
	SetKeyGroup(ctx context.Context, keyID, groupID int64) error
	Access(ctx context.Context, uid int64) (User, []int64, []int64, error)
	SetAccess(ctx context.Context, uid int64, restrict bool, ids []int64) error
	GroupUsers(ctx context.Context, id int64, search string, grantedOnly bool, page, size int) ([]GroupUser, int64, error)
	ChangeGrants(ctx context.Context, id int64, add, remove []int64) error
}

type GormProviderGroupDAO struct{ db *gorm.DB }

func NewProviderGroupDAO(db *gorm.DB) ProviderGroupDAO { return &GormProviderGroupDAO{db: db} }

const groupStep = "provider_groups_v1"

// BootstrapProviderGroups 仅首次升级时迁移存量数据。重启不会恢复已撤销的授权。
func BootstrapProviderGroups(ctx context.Context, db *gorm.DB) error {
	return db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		res := tx.Clauses(clause.Insert{Modifier: "IGNORE"}).Create(&BootstrapStep{Name: groupStep})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return migrateGroupAccess(tx)
		}
		group := ProviderGroup{Name: "默认分组", Enabled: true, IsDefault: true, AccessMode: domain.GroupPublic}
		if err := tx.Create(&group).Error; err != nil {
			return err
		}
		for _, sql := range []string{
			"INSERT INTO provider_group_members (group_id,provider_id) SELECT ?,id FROM providers",
			"UPDATE api_keys SET provider_group_id=? WHERE provider_group_id=0",
			"UPDATE response_refs SET provider_group_id=?, provider_group_name='默认分组' WHERE provider_group_id=0",
		} {
			if err := tx.Exec(sql, group.ID).Error; err != nil {
				return err
			}
		}
		return tx.Create(&BootstrapStep{Name: groupAccessStep}).Error
	})
}

const groupAccessStep = "provider_group_access_v1"

// 旧版只有显式授权。仅将原默认组公开，未持有该组的用户保留原有白名单。
func migrateGroupAccess(tx *gorm.DB) error {
	res := tx.Clauses(clause.Insert{Modifier: "IGNORE"}).Create(&BootstrapStep{Name: groupAccessStep})
	if res.Error != nil || res.RowsAffected == 0 {
		return res.Error
	}
	var def ProviderGroup
	if err := tx.Where("is_default = ? AND enabled = ?", true, true).Take(&def).Error; err != nil {
		return err
	}
	if err := tx.Exec("UPDATE users u LEFT JOIN user_provider_groups a ON a.user_id=u.id AND a.group_id=? SET u.restrict_public_groups = TRUE WHERE a.user_id IS NULL", def.ID).Error; err != nil {
		return err
	}
	if err := tx.Model(&def).Update("access_mode", domain.GroupPublic).Error; err != nil {
		return err
	}
	return tx.Where("group_id=?", def.ID).Delete(&UserProviderGroup{}).Error
}

func lockGroups(tx *gorm.DB) error {
	var step BootstrapStep
	return tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("name = ?", groupStep).Take(&step).Error
}

func lockGroup(tx *gorm.DB, id int64) error {
	var group ProviderGroup
	result := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", id).Limit(1).Find(&group)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return errs.New(errs.CodeInvalidParameter, "供应商分组不存在")
	}
	return nil
}

// 创建、换组、目录和每次请求共用此查询。公开也要求账号存在且激活。
func allowedGroups(tx *gorm.DB, userID int64) *gorm.DB {
	return tx.Model(&ProviderGroup{}).
		Joins("JOIN users u ON u.id=? AND u.status=?", userID, UserStatusActive).
		Joins("LEFT JOIN user_provider_groups a ON a.group_id=provider_groups.id AND a.user_id=u.id").
		Where("provider_groups.enabled=? AND provider_groups.access_mode IN ?", true, []string{domain.GroupPublic, domain.GroupExclusive}).
		Where("(a.user_id IS NOT NULL OR (provider_groups.access_mode=? AND u.restrict_public_groups=FALSE))", domain.GroupPublic)
}

func requireGroupAccess(tx *gorm.DB, uid, gid int64) error {
	var count int64
	if err := allowedGroups(tx, uid).Where("provider_groups.id=?", gid).Count(&count).Error; err != nil {
		return err
	}
	if count == 0 {
		return errs.New(errs.CodeForbidden, "用户未激活或没有该分组的访问权限")
	}
	return nil
}

// ForUser 从数据库实时读取授权，禁用或撤销后不使用缓存的成员名单。
func (d *GormProviderGroupDAO) ForUser(ctx context.Context, userID, id int64) ([]ProviderGroup, []ProviderGroupMember, error) {
	var groups []ProviderGroup
	var members []ProviderGroupMember
	err := d.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		q := allowedGroups(tx, userID)
		if id > 0 {
			q = q.Where("provider_groups.id=?", id)
		}
		if err := q.Order("is_default DESC,provider_groups.id").Find(&groups).Error; err != nil {
			return err
		}
		if len(groups) == 0 {
			return nil
		}
		ids := make([]int64, len(groups))
		for i, g := range groups {
			ids[i] = g.ID
		}
		return tx.Where("group_id IN ?", ids).Order("provider_id").Find(&members).Error
	})
	return groups, members, err
}

type GroupCount struct {
	ProviderGroupID int64
	Total           int64
}
type GroupIndex struct {
	Groups  []ProviderGroup
	Members []ProviderGroupMember
	Grants  []GroupCount
	Counts  []GroupCount
}

func (d *GormProviderGroupDAO) Index(ctx context.Context, details bool) (GroupIndex, error) {
	var idx GroupIndex
	err := d.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Order("is_default DESC,id").Find(&idx.Groups).Error; err != nil {
			return err
		}
		if err := tx.Order("provider_id").Find(&idx.Members).Error; err != nil {
			return err
		}
		if !details {
			return nil
		}
		if err := tx.Model(&UserProviderGroup{}).Select("group_id AS provider_group_id, COUNT(*) AS total").Group("group_id").Scan(&idx.Grants).Error; err != nil {
			return err
		}
		return tx.Model(&APIKey{}).Select("provider_group_id, COUNT(*) AS total").Group("provider_group_id").Scan(&idx.Counts).Error
	})
	return idx, err
}

func validateIDs(tx *gorm.DB, model any, ids []int64) error {
	if len(ids) == 0 {
		return nil
	}
	var n int64
	if err := tx.Model(model).Where("id IN ?", ids).Count(&n).Error; err != nil {
		return err
	}
	if n != int64(len(ids)) {
		return errs.New(errs.CodeInvalidParameter, "所选成员不存在或重复")
	}
	return nil
}

func (d *GormProviderGroupDAO) Save(ctx context.Context, g *ProviderGroup, providers, users []int64) error {
	return d.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := lockGroups(tx); err != nil {
			return err
		}
		if g.ID > 0 {
			if err := lockGroup(tx, g.ID); err != nil {
				return err
			}
			var current ProviderGroup
			if err := tx.First(&current, g.ID).Error; err != nil {
				return err
			}
			if g.AccessMode == "" {
				g.AccessMode = current.AccessMode
			}
			// 旧客户端省略倍率时保留当前值，显式的 0 在入口拒绝。
			if g.PriceMultiplier == 0 {
				g.PriceMultiplier = current.PriceMultiplier
			}
			// 与密钥和成员名单保持一致，只有显式传入空列表才清除模型限制。
			if g.AllowedModels == nil {
				g.AllowedModels = current.AllowedModels
			}
			if current.IsDefault && !g.IsDefault {
				return errs.New(errs.CodeInvalidParameter, "请先指定其他默认分组")
			}
		}
		if g.IsDefault && (g.AccessMode != domain.GroupPublic || !g.Enabled) {
			return errs.New(errs.CodeInvalidParameter, "默认组必须是已启用的公开分组")
		}
		if g.AccessMode == domain.GroupPublic {
			if len(users) > 0 {
				return errs.New(errs.CodeInvalidParameter, "公开分组请通过用户访问权限设置例外")
			}
			// 切换类型不清空既有显式授权，受限用户的例外须走单用户权限接口。
			users = nil
		}
		var duplicates int64
		if err := tx.Model(&ProviderGroup{}).Where("name=? AND id<>?", g.Name, g.ID).Count(&duplicates).Error; err != nil {
			return err
		}
		if duplicates > 0 {
			return errs.New(errs.CodeInvalidParameter, "分组名称已存在")
		}
		if g.IsDefault {
			if err := tx.Model(&ProviderGroup{}).Where("is_default = ?", true).Update("is_default", false).Error; err != nil {
				return err
			}
		}
		if g.ID == 0 {
			if err := tx.Create(g).Error; err != nil {
				return err
			}
		} else if err := tx.Model(g).Select("AccessMode", "Name", "Description", "IsDefault", "Enabled", "MaxConcurrency", "AllowedModels", "PriceMultiplier").Updates(g).Error; err != nil {
			return err
		}
		if providers != nil {
			if err := validateIDs(tx, &Provider{}, providers); err != nil {
				return err
			}
			if err := tx.Where("group_id=?", g.ID).Delete(&ProviderGroupMember{}).Error; err != nil {
				return err
			}
			rows := make([]ProviderGroupMember, 0, len(providers))
			for _, id := range providers {
				rows = append(rows, ProviderGroupMember{GroupID: g.ID, ProviderID: id})
			}
			if len(rows) > 0 {
				if err := tx.CreateInBatches(rows, 500).Error; err != nil {
					return err
				}
			}
		}
		if users != nil {
			if err := validateIDs(tx, &User{}, users); err != nil {
				return err
			}
			if err := tx.Where("group_id=?", g.ID).Delete(&UserProviderGroup{}).Error; err != nil {
				return err
			}
			rows := make([]UserProviderGroup, 0, len(users))
			for _, id := range users {
				rows = append(rows, UserProviderGroup{GroupID: g.ID, UserID: id})
			}
			if len(rows) > 0 {
				return tx.CreateInBatches(rows, 500).Error
			}
		}
		return nil
	})
}

func (d *GormProviderGroupDAO) Delete(ctx context.Context, id int64) error {
	return d.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := lockGroups(tx); err != nil {
			return err
		}
		if err := lockGroup(tx, id); err != nil {
			return err
		}
		var g ProviderGroup
		if err := tx.First(&g, id).Error; err != nil {
			return err
		}
		if g.IsDefault {
			return errs.New(errs.CodeInvalidParameter, "默认分组不能删除")
		}
		for _, model := range []any{&APIKey{}, &RoutingRule{}, &LoadBalanceGroup{}} {
			var n int64
			if err := tx.Model(model).Where("provider_group_id=?", id).Count(&n).Error; err != nil {
				return err
			}
			if n > 0 {
				return errs.New(errs.CodeInvalidParameter, "分组仍被密钥、路由或负载均衡组引用，请先迁移或停用分组")
			}
		}
		if err := tx.Where("group_id=?", id).Delete(&UserProviderGroup{}).Error; err != nil {
			return err
		}
		if err := tx.Where("group_id=?", id).Delete(&ProviderGroupMember{}).Error; err != nil {
			return err
		}
		return tx.Delete(&g).Error
	})
}

// SetKeyGroup 只修改归属，不能覆盖所有者同时设置的额度、有效期或白名单。
func (d *GormProviderGroupDAO) SetKeyGroup(ctx context.Context, keyID, groupID int64) error {
	return d.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var group ProviderGroup
		result := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND enabled = ?", groupID, true).Limit(1).Find(&group)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			return errs.ErrForbidden
		}
		var key APIKey
		result = tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("id", "user_id", "allowed_models").Where("id = ?", keyID).Limit(1).Find(&key)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			return errs.ErrAPIKeyNotFound
		}
		if err := requireGroupAccess(tx, key.UserID, groupID); err != nil {
			return err
		}
		scope := domain.ProviderGroup{ID: group.ID, Enabled: group.Enabled, AllowedModels: group.AllowedModels}
		for _, model := range key.AllowedModels {
			if !scope.AllowsModel(model) {
				return errs.New(errs.CodeInvalidParameter, "密钥模型白名单超出分组允许范围")
			}
		}
		return tx.Model(&key).Update("provider_group_id", groupID).Error
	})
}

func setProviderGroups(tx *gorm.DB, providerID int64, ids []int64) error {
	if ids == nil {
		return nil
	}
	if err := validateIDs(tx, &ProviderGroup{}, ids); err != nil {
		return err
	}
	if err := tx.Where("provider_id=?", providerID).Delete(&ProviderGroupMember{}).Error; err != nil {
		return err
	}
	for _, id := range ids {
		if err := tx.Create(&ProviderGroupMember{GroupID: id, ProviderID: providerID}).Error; err != nil {
			return err
		}
	}
	return nil
}

func verifyGroupMember(tx *gorm.DB, id int64, name string) error {
	var count int64
	err := tx.Model(&ProviderGroupMember{}).Joins("JOIN providers p ON p.id=provider_group_members.provider_id").
		Where("group_id=? AND p.name=?", id, name).Count(&count).Error
	if err != nil {
		return err
	}
	if count != 1 {
		return errs.New(errs.CodeInvalidParameter, "目标渠道不属于所选供应商分组")
	}
	return nil
}
