package ioc

import (
	"context"
	"crypto/rand"

	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"

	"ai-gateway/internal/repository/dao"
)

// bootstrapAdmin 仅在首次初始化空库且事务提交成功后返回初始密码。
func bootstrapAdmin(ctx context.Context, db *gorm.DB) (string, error) {
	var password string
	err := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		create, err := dao.ClaimAdminBootstrap(ctx, tx)
		if err != nil || !create {
			return err
		}

		password = rand.Text()
		hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
		if err != nil {
			return err
		}
		return dao.NewGormUserDAO(tx).Create(ctx, &dao.User{
			Username:     "admin",
			Email:        "admin@localhost.invalid",
			PasswordHash: string(hash),
			Role:         dao.UserRoleAdmin,
			Status:       dao.UserStatusActive,
		})
	})
	if err != nil {
		return "", err
	}
	return password, nil
}
