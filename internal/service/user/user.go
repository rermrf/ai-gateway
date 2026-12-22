// Package user 提供用户相关业务逻辑服务。
package user

import (
	"context"
	"fmt"

	"golang.org/x/crypto/bcrypt"

	"ai-gateway/internal/domain"
	"ai-gateway/internal/errs"
	"ai-gateway/internal/pkg/logger"
	"ai-gateway/internal/repository"
)

// Service 用户服务接口。
//
//go:generate mockgen -source=./user.go -destination=./mocks/user.mock.go -package=usermocks Service
type Service interface {
	// 用户管理
	Register(ctx context.Context, username, email, password string) (*domain.User, error)
	GetByID(ctx context.Context, id int64) (*domain.User, error)
	GetByUsername(ctx context.Context, username string) (*domain.User, error)
	UpdateProfile(ctx context.Context, userID int64, email string) (*domain.User, error)
	ChangePassword(ctx context.Context, userID int64, oldPassword, newPassword string) error
	List(ctx context.Context) ([]domain.User, error)
	UpdateUser(ctx context.Context, userID int64, role domain.UserRole, status domain.UserStatus, maxConcurrency *int) (*domain.User, error)
	Delete(ctx context.Context, userID int64) error

	// OAuth 登录
	FindOrCreateByLinuxDo(ctx context.Context, linuxDoID int64, username, email, avatarURL string) (*domain.User, error)
	BindLinuxDo(ctx context.Context, userID, linuxDoID int64, linuxDoUsername string) error

	// 使用统计
	GetUsageStats(ctx context.Context, userID int64) (*domain.UsageStats, error)
	GetDailyUsage(ctx context.Context, userID int64, days int) ([]domain.DailyUsage, error)
}

// service 用户服务实现。
type service struct {
	userRepo     repository.UserRepository
	usageLogRepo repository.UsageLogRepository
	logger       logger.Logger
}

// NewService 创建用户服务实例。
func NewService(
	userRepo repository.UserRepository,
	usageLogRepo repository.UsageLogRepository,
	l logger.Logger,
) Service {
	return &service{
		userRepo:     userRepo,
		usageLogRepo: usageLogRepo,
		logger:       l.With(logger.String("service", "user")),
	}
}

// Register 用户注册。
func (s *service) Register(ctx context.Context, username, email, password string) (*domain.User, error) {
	s.logger.Info("registering user", logger.String("username", username))

	// 检查用户名是否已存在
	existing, _ := s.userRepo.GetByUsername(ctx, username)
	if existing != nil {
		return nil, errs.ErrUserAlreadyExists
	}

	// 检查邮箱是否已存在
	existing, _ = s.userRepo.GetByEmail(ctx, email)
	if existing != nil {
		return nil, errs.ErrEmailAlreadyExists
	}

	// 加密密码
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		s.logger.Error("failed to hash password", logger.Error(err))
		return nil, err
	}

	user := &domain.User{
		Username:     username,
		Email:        email,
		PasswordHash: string(hash),
		Role:         domain.UserRoleUser,
		Status:       domain.UserStatusPending,
	}

	if err := s.userRepo.Create(ctx, user); err != nil {
		s.logger.Error("failed to create user", logger.Error(err))
		return nil, err
	}

	s.logger.Info("user registered", logger.Int64("userId", user.ID))
	return user, nil
}

// GetByID 根据 ID 获取用户。
func (s *service) GetByID(ctx context.Context, id int64) (*domain.User, error) {
	user, err := s.userRepo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if user == nil {
		return nil, errs.ErrUserNotFound
	}
	return user, nil
}

// GetByUsername 根据用户名获取用户。
func (s *service) GetByUsername(ctx context.Context, username string) (*domain.User, error) {
	user, err := s.userRepo.GetByUsername(ctx, username)
	if err != nil {
		return nil, err
	}
	if user == nil {
		return nil, errs.ErrUserNotFound
	}
	return user, nil
}

// UpdateProfile 更新用户资料。
func (s *service) UpdateProfile(ctx context.Context, userID int64, email string) (*domain.User, error) {
	user, err := s.GetByID(ctx, userID)
	if err != nil {
		return nil, err
	}

	if email == "" || email == user.Email {
		return user, nil
	}
	existing, err := s.userRepo.GetByEmail(ctx, email)
	if err != nil {
		return nil, err
	}
	if existing != nil && existing.ID != userID {
		return nil, errs.ErrEmailAlreadyExists
	}

	if err := s.userRepo.Update(ctx, &domain.User{ID: userID, Email: email}); err != nil {
		s.logger.Error("failed to update user", logger.Error(err))
		return nil, err
	}
	user.Email = email
	return user, nil
}

// ChangePassword 修改密码。
func (s *service) ChangePassword(ctx context.Context, userID int64, oldPassword, newPassword string) error {
	user, err := s.GetByID(ctx, userID)
	if err != nil {
		return err
	}

	// 验证旧密码
	if err := bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(oldPassword)); err != nil {
		return errs.ErrInvalidPassword
	}

	// 加密新密码
	hash, err := bcrypt.GenerateFromPassword([]byte(newPassword), bcrypt.DefaultCost)
	if err != nil {
		return err
	}

	return s.userRepo.Update(ctx, &domain.User{ID: userID, PasswordHash: string(hash)})
}

// List 获取所有用户。
func (s *service) List(ctx context.Context) ([]domain.User, error) {
	return s.userRepo.List(ctx)
}

// UpdateUser 更新用户（管理员）。
func (s *service) UpdateUser(ctx context.Context, userID int64, role domain.UserRole, status domain.UserStatus, maxConcurrency *int) (*domain.User, error) {
	user, err := s.GetByID(ctx, userID)
	if err != nil {
		return nil, err
	}

	if !domain.ValidConcurrency(maxConcurrency) {
		return nil, errs.ErrInvalidParameter
	}
	if role == "" && status == "" && maxConcurrency == nil {
		return user, nil
	}
	if err := s.userRepo.Update(ctx, &domain.User{ID: userID, Role: role, Status: status, MaxConcurrency: maxConcurrency}); err != nil {
		return nil, err
	}
	if maxConcurrency != nil {
		user.MaxConcurrency = maxConcurrency
	}
	if role != "" {
		user.Role = role
	}
	if status != "" {
		user.Status = status
	}

	return user, nil
}

// Delete 删除用户。
func (s *service) Delete(ctx context.Context, userID int64) error {
	return s.userRepo.Delete(ctx, userID)
}

// GetUsageStats 获取使用统计。
func (s *service) GetUsageStats(ctx context.Context, userID int64) (*domain.UsageStats, error) {
	return s.usageLogRepo.GetStatsByUserID(ctx, userID)
}

// GetDailyUsage 获取每日使用统计。
func (s *service) GetDailyUsage(ctx context.Context, userID int64, days int) ([]domain.DailyUsage, error) {
	return s.usageLogRepo.GetDailyUsageByUserID(ctx, userID, days)
}

// FindOrCreateByLinuxDo 通过 LinuxDo ID 查找或创建用户。
func (s *service) FindOrCreateByLinuxDo(ctx context.Context, linuxDoID int64, username, email, avatarURL string) (*domain.User, error) {
	if linuxDoID <= 0 {
		return nil, errs.ErrInvalidParameter
	}
	// 先尝试通过 LinuxDo ID 查找
	user, err := s.userRepo.GetByLinuxDoID(ctx, linuxDoID)
	if err != nil {
		s.logger.Error("failed to get user by LinuxDo ID", logger.Error(err))
		return nil, err
	}
	if user != nil {
		// 更新头像（如果有变化）
		if avatarURL != "" && user.AvatarURL != avatarURL {
			if err := s.userRepo.Update(ctx, &domain.User{ID: user.ID, AvatarURL: avatarURL}); err != nil {
				s.logger.Warn("failed to update avatar", logger.Error(err))
				// 不阻塞登录流程
			} else {
				user.AvatarURL = avatarURL
			}
		}
		return user, nil
	}

	// 不存在则创建新用户
	// 生成唯一用户名（添加前缀并处理冲突）
	baseUsername := fmt.Sprintf("ldo_%s", username)
	newUsername := baseUsername

	// 检查用户名冲突，最多尝试 10 次
	for i := 1; i <= 10; i++ {
		existing, _ := s.userRepo.GetByUsername(ctx, newUsername)
		if existing == nil {
			break
		}
		newUsername = fmt.Sprintf("%s_%d", baseUsername, i)
		if i == 10 {
			// 极端情况：使用 LinuxDo ID 作为后缀
			newUsername = fmt.Sprintf("ldo_%d", linuxDoID)
		}
	}

	user = &domain.User{
		Username:        newUsername,
		Email:           email,
		PasswordHash:    "", // OAuth 用户无密码
		Role:            domain.UserRoleUser,
		Status:          domain.UserStatusActive, // OAuth 用户自动激活
		LinuxDoID:       linuxDoID,
		LinuxDoUsername: username,
		AvatarURL:       avatarURL,
	}

	if err := s.userRepo.Create(ctx, user); err != nil {
		s.logger.Error("failed to create user from LinuxDo",
			logger.Error(err),
			logger.Int64("linuxDoId", linuxDoID),
			logger.String("username", newUsername),
		)
		return nil, err
	}

	s.logger.Info("user created from LinuxDo",
		logger.Int64("userId", user.ID),
		logger.Int64("linuxDoId", linuxDoID),
		logger.String("username", newUsername),
	)
	return user, nil
}

// BindLinuxDo 绑定 LinuxDo 账号到现有用户。
func (s *service) BindLinuxDo(ctx context.Context, userID, linuxDoID int64, linuxDoUsername string) error {
	if linuxDoID <= 0 {
		return errs.ErrInvalidParameter
	}
	if _, err := s.GetByID(ctx, userID); err != nil {
		return err
	}
	return s.userRepo.Update(ctx, &domain.User{
		ID: userID, LinuxDoID: linuxDoID, LinuxDoUsername: linuxDoUsername,
	})
}
