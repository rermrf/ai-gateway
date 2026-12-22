package dao

import (
	"context"
	"strconv"

	"gorm.io/gorm"
)

type settlementKey struct{}

// 后台任务由 Finish 持有事务，普通请求在写入用量时启动事务。
func inSettlement(ctx context.Context, db *gorm.DB, fn func(context.Context) error) error {
	if _, ok := ctx.Value(settlementKey{}).(*gorm.DB); ok {
		return fn(ctx)
	}
	return db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return fn(context.WithValue(ctx, settlementKey{}, tx))
	})
}

func settlementDB(ctx context.Context, db *gorm.DB) *gorm.DB {
	if tx, ok := ctx.Value(settlementKey{}).(*gorm.DB); ok {
		return tx.WithContext(ctx)
	}
	return db.WithContext(ctx)
}

func (d *GormUsageLogDAO) Transaction(ctx context.Context, fn func(context.Context) error) error {
	return inSettlement(ctx, d.db, fn)
}

func moneyString(amount float64) string {
	return strconv.FormatFloat(amount, 'f', 8, 64)
}
