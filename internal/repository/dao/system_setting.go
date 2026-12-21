package dao

import (
	"context"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// SystemSetting 存储管理后台可动态热更新的全局系统配置项（键值 JSON）。
type SystemSetting struct {
	SettingKey   string    `gorm:"column:setting_key;primaryKey;size:64"`
	SettingValue string    `gorm:"column:setting_value;type:text;not null"`
	UpdatedAt    time.Time `gorm:"autoUpdateTime"`
}

// TableName 返回 SystemSetting 的表名。
func (SystemSetting) TableName() string {
	return "system_settings"
}

// SystemSettingDAO 定义全局系统配置项的数据访问接口。
type SystemSettingDAO interface {
	Get(ctx context.Context, key string) (*SystemSetting, error)
	Set(ctx context.Context, key, value string) error
}

// GormSystemSettingDAO 是 SystemSettingDAO 的 GORM 实现。
type GormSystemSettingDAO struct {
	db *gorm.DB
}

// NewGormSystemSettingDAO 创建基于 GORM 的 SystemSettingDAO。
func NewGormSystemSettingDAO(db *gorm.DB) SystemSettingDAO {
	return &GormSystemSettingDAO{db: db}
}

func (d *GormSystemSettingDAO) Get(ctx context.Context, key string) (*SystemSetting, error) {
	var row SystemSetting
	err := d.db.WithContext(ctx).Where("setting_key = ?", key).First(&row).Error
	if err == gorm.ErrRecordNotFound {
		return nil, nil
	}
	return &row, err
}

func (d *GormSystemSettingDAO) Set(ctx context.Context, key, value string) error {
	row := &SystemSetting{
		SettingKey:   key,
		SettingValue: value,
	}
	return d.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "setting_key"}},
		DoUpdates: clause.AssignmentColumns([]string{"setting_value", "updated_at"}),
	}).Create(row).Error
}

var _ SystemSettingDAO = (*GormSystemSettingDAO)(nil)
