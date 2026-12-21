package dao

import (
	"context"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// BootstrapStep 记录已执行的一次性初始化步骤，与用户的生命周期无关。
type BootstrapStep struct {
	Name      string `gorm:"primaryKey;size:64"`
	CreatedAt time.Time
}

// ClaimAdminBootstrap 必须与创建管理员在同一事务中执行。唯一主键保证只有一个实例能初始化。
func ClaimAdminBootstrap(ctx context.Context, tx *gorm.DB) (bool, error) {
	tx = tx.WithContext(ctx)
	result := tx.Clauses(clause.Insert{Modifier: "IGNORE"}).Create(&BootstrapStep{Name: "initial_admin"})
	if result.Error != nil || result.RowsAffected == 0 {
		return false, result.Error
	}

	// 已有用户的数据库升级时只记录步骤，不新增账号或变更权限。
	var exists bool
	if err := tx.Raw("SELECT EXISTS (SELECT 1 FROM users)").Scan(&exists).Error; err != nil {
		return false, err
	}
	return !exists, nil
}
