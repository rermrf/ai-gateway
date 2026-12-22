package dao

import (
	"context"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"ai-gateway/internal/errs"
)

type ConcurrencyGroup struct {
	ID             int64  `gorm:"primaryKey;autoIncrement"`
	Name           string `gorm:"size:64;not null;uniqueIndex"`
	MaxConcurrency int    `gorm:"not null"`
}

func (d *GormLoadBalanceDAO) ListConcurrencyGroups(ctx context.Context) ([]ConcurrencyGroup, error) {
	var rows []ConcurrencyGroup
	err := d.db.WithContext(ctx).Order("id").Find(&rows).Error
	return rows, err
}

func (d *GormLoadBalanceDAO) SaveConcurrencyGroup(ctx context.Context, group *ConcurrencyGroup) error {
	db := d.db.WithContext(ctx)
	if group.ID == 0 {
		return db.Create(group).Error
	}
	return db.Transaction(func(tx *gorm.DB) error {
		if err := checkConcurrencyGroup(tx, group.ID); err != nil {
			return err
		}
		return tx.Model(group).Select("Name", "MaxConcurrency").Updates(group).Error
	})
}

func checkConcurrencyGroup(tx *gorm.DB, id int64) error {
	if id == 0 {
		return nil
	}
	var row ConcurrencyGroup
	res := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", id).Limit(1).Find(&row)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return errs.New(errs.CodeInvalidParameter, "并发组不存在")
	}
	return nil
}

func (d *GormLoadBalanceDAO) DeleteConcurrencyGroup(ctx context.Context, id int64) error {
	return d.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := checkConcurrencyGroup(tx, id); err != nil {
			return err
		}
		var count int64
		if err := tx.Model(&Provider{}).Where("concurrency_group_id = ?", id).Count(&count).Error; err != nil {
			return err
		}
		if count > 0 {
			return errs.New(errs.CodeInvalidParameter, "请先移除引用此并发组的渠道")
		}
		return tx.Delete(&ConcurrencyGroup{}, id).Error
	})
}
