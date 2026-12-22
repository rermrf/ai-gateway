package dao

import (
	"context"
	"strconv"
	"strings"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"ai-gateway/internal/domain"
	"ai-gateway/internal/errs"
)

// Access 供管理员查看配置。即使用户被停用也可查看并调整显式授权。
func (d *GormProviderGroupDAO) Access(ctx context.Context, uid int64) (User, []int64, []int64, error) {
	var u User
	grants, available := []int64{}, []int64{}
	err := d.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		res := tx.Select("id", "status", "restrict_public_groups").Where("id=?", uid).Limit(1).Find(&u)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return errs.ErrUserNotFound
		}
		if err := tx.Model(&UserProviderGroup{}).Where("user_id=?", uid).Order("group_id").Pluck("group_id", &grants).Error; err != nil {
			return err
		}
		return allowedGroups(tx, uid).Order("provider_groups.id").Pluck("provider_groups.id", &available).Error
	})
	return u, grants, available, err
}

// SetAccess 原子替换单个用户的规则与例外。自动获得的公开组无需授权记录。
func (d *GormProviderGroupDAO) SetAccess(ctx context.Context, uid int64, restrict bool, ids []int64) error {
	return d.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := lockGroups(tx); err != nil {
			return err
		}
		var u User
		res := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("id").Where("id=?", uid).Limit(1).Find(&u)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return errs.ErrUserNotFound
		}
		var groups []ProviderGroup
		if len(ids) > 0 {
			if err := tx.Select("id", "access_mode").Where("id IN ?", ids).Find(&groups).Error; err != nil {
				return err
			}
			if len(groups) != len(ids) {
				return errs.New(errs.CodeInvalidParameter, "分组不存在或重复")
			}
		}
		if err := tx.Model(&u).Update("restrict_public_groups", restrict).Error; err != nil {
			return err
		}
		if err := tx.Where("user_id=?", uid).Delete(&UserProviderGroup{}).Error; err != nil {
			return err
		}
		rows := make([]UserProviderGroup, 0, len(groups))
		for _, g := range groups {
			if restrict || g.AccessMode == domain.GroupExclusive {
				rows = append(rows, UserProviderGroup{GroupID: g.ID, UserID: uid})
			}
		}
		if len(rows) == 0 {
			return nil
		}
		return tx.CreateInBatches(rows, 500).Error
	})
}

type GroupUser struct {
	ID       int64
	Username string
	Status   UserStatus
	Granted  bool
}

func exclusiveGroup(tx *gorm.DB, id int64) error {
	var group ProviderGroup
	res := tx.Select("id", "access_mode").Where("id=?", id).Limit(1).Find(&group)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return errs.ErrNotFound
	}
	if group.AccessMode != domain.GroupExclusive {
		return errs.New(errs.CodeInvalidParameter, "仅专属分组可以直接管理成员授权")
	}
	return nil
}

// GroupUsers 仅返回当前页的最少用户信息，搜索按用户名或用户 ID 匹配。
func (d *GormProviderGroupDAO) GroupUsers(ctx context.Context, id int64, search string, grantedOnly bool, page, size int) ([]GroupUser, int64, error) {
	var rows []GroupUser
	var total int64
	err := d.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := exclusiveGroup(tx, id); err != nil {
			return err
		}
		q := tx.Table("users u").Joins("LEFT JOIN user_provider_groups a ON u.id=a.user_id AND a.group_id=?", id)
		if grantedOnly {
			q = q.Where("a.user_id IS NOT NULL")
		}
		if search != "" {
			uid, parseErr := strconv.ParseInt(strings.TrimPrefix(search, "#"), 10, 64)
			if parseErr == nil && uid > 0 {
				q = q.Where("(u.id=? OR LOCATE(?,u.username)>0)", uid, search)
			} else {
				q = q.Where("LOCATE(?,u.username)>0", search)
			}
		}
		if err := q.Count(&total).Error; err != nil {
			return err
		}
		return q.Select("u.id, u.username, u.status, (a.user_id IS NOT NULL) AS granted").
			Order("u.id").Limit(size).Offset((page - 1) * size).Scan(&rows).Error
	})
	return rows, total, err
}

// ChangeGrants 只更改管理员实际操作的行，避免跨页编辑覆盖其他管理员新增的授权。
func (d *GormProviderGroupDAO) ChangeGrants(ctx context.Context, id int64, add, remove []int64) error {
	return d.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := lockGroups(tx); err != nil {
			return err
		}
		if err := exclusiveGroup(tx, id); err != nil {
			return err
		}
		ids := append(append([]int64{}, add...), remove...)
		if err := validateIDs(tx, &User{}, ids); err != nil {
			return err
		}
		if len(remove) > 0 {
			if err := tx.Where("group_id=? AND user_id IN ?", id, remove).Delete(&UserProviderGroup{}).Error; err != nil {
				return err
			}
		}
		if len(add) == 0 {
			return nil
		}
		rows := make([]UserProviderGroup, len(add))
		for i, uid := range add {
			rows[i] = UserProviderGroup{GroupID: id, UserID: uid}
		}
		return tx.Clauses(clause.OnConflict{DoNothing: true}).CreateInBatches(rows, 500).Error
	})
}
