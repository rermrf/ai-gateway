// Package ioc 提供数据库初始化。
package ioc

import (
	"context"
	"fmt"
	"strings"
	"time"

	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"

	"ai-gateway/config"
	"ai-gateway/internal/pkg/logger"
	"ai-gateway/internal/pkg/metrics"
	"ai-gateway/internal/repository/dao"
)

// InitDB 根据配置初始化 GORM 数据库连接。
func InitDB(cfg *config.Config, l logger.Logger, m *metrics.Meter) (*gorm.DB, error) {
	// 从配置构建 DSN
	dsn := fmt.Sprintf("%s:%s@tcp(%s:%d)/%s?charset=%s&parseTime=True&loc=Local",
		cfg.MySQL.User,
		cfg.MySQL.Password,
		cfg.MySQL.Host,
		cfg.MySQL.Port,
		cfg.MySQL.Database,
		cfg.MySQL.Charset,
	)

	// 配置 GORM 日志记录器
	logLevel := gormlogger.Silent
	if cfg.Log.Level == "debug" {
		logLevel = gormlogger.Info
	}

	db, err := gorm.Open(mysql.Open(dsn), &gorm.Config{
		Logger: gormlogger.Default.LogMode(logLevel),
	})
	if err != nil {
		return nil, fmt.Errorf("无法连接数据库: %w", err)
	}

	// 获取底层 SQL DB 以配置连接池
	sqlDB, err := db.DB()
	if err != nil {
		return nil, fmt.Errorf("无法获取 sql.DB: %w", err)
	}

	// 设置连接池设置
	sqlDB.SetMaxIdleConns(cfg.MySQL.MaxIdle)
	sqlDB.SetMaxOpenConns(cfg.MySQL.MaxOpen)
	sqlDB.SetConnMaxLifetime(time.Hour)

	// 自动迁移表
	if err := db.AutoMigrate(
		&dao.ProviderGroup{}, &dao.ProviderGroupMember{}, &dao.UserProviderGroup{},
		&dao.Provider{},
		&dao.ProviderOAuthCredential{},
		&dao.SubscriptionQuotaSnapshot{},
		&dao.SubscriptionModelSnapshot{},
		&dao.SystemSetting{},
		&dao.ResponseRef{},
		&dao.RoutingRule{},
		&dao.APIKey{},
		&dao.ConcurrencyGroup{},
		&dao.LoadBalanceGroup{},
		&dao.LoadBalanceMember{},
		&dao.User{},
		&dao.BootstrapStep{},
		&dao.UsageLog{},
		&dao.BillingTask{},
		&dao.Wallet{},
		&dao.WalletTransaction{},
		&dao.ModelRate{},
	); err != nil {
		return nil, fmt.Errorf("数据库迁移失败: %w", err)
	}

	password, err := bootstrapAdmin(context.Background(), db)
	if err != nil {
		return nil, fmt.Errorf("初始化管理员失败: %w", err)
	}
	if err := dao.BootstrapProviderGroups(context.Background(), db); err != nil {
		return nil, fmt.Errorf("初始化供应商分组失败: %w", err)
	}
	if password != "" {
		// 独立输出到启动日志，避免 log.level=error 时丢失唯一一次初始密码提示。
		startup := InitLogger(&config.Config{Log: config.LogConfig{Level: "warn", Format: cfg.Log.Format}}, nil)
		startup.Warn("已创建初始管理员，请立即登录并在「设置 → 修改密码」中更改密码",
			logger.String("username", "admin"),
			logger.String("initial_admin_password", password),
		)
	}

	if m != nil || cfg.Tracing.Endpoint != "" {
		if err := db.Use(metrics.GORMPlugin{Meter: m}); err != nil {
			return nil, fmt.Errorf("注册 GORM 采集插件失败: %w", err)
		}
	}

	l.Info("database initialized",
		logger.String("host", cfg.MySQL.Host),
		logger.Int("port", cfg.MySQL.Port),
		logger.String("database", cfg.MySQL.Database),
		logger.String("dsn", maskDSN(dsn)),
	)

	return db, nil
}

// maskDSN 屏蔽 DSN 中的密码以进行日志记录。
func maskDSN(dsn string) string {
	// 在第一个 : 和 @ 之间找到密码部分
	parts := strings.SplitN(dsn, ":", 2)
	if len(parts) < 2 {
		return dsn
	}

	afterColon := parts[1]
	atIndex := strings.Index(afterColon, "@")
	if atIndex == -1 {
		return dsn
	}

	return parts[0] + ":****" + afterColon[atIndex:]
}
