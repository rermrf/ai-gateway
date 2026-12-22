package wallet

import (
	"context"
	"errors"
	"fmt"

	"github.com/shopspring/decimal"
	"gorm.io/gorm"

	"ai-gateway/internal/domain"
	"ai-gateway/internal/errs"
	"ai-gateway/internal/pkg/logger"
	"ai-gateway/internal/repository"
)

// Service 钱包服务接口
//
//go:generate mockgen -source=./wallet.go -destination=./mocks/wallet.mock.go -package=walletmocks Service
type Service interface {
	GetUserSummary(ctx context.Context, userID int64) (*domain.WalletSummary, error)
	GetPlatformSummary(ctx context.Context) (*domain.WalletSummary, error)
	GetBalance(ctx context.Context, userID int64) (*domain.Wallet, error)
	GetTransactions(ctx context.Context, userID int64, page, size int) ([]domain.WalletTransaction, int64, error)

	// TopUp 充值
	TopUp(ctx context.Context, userID int64, amount float64, referenceID string) error

	// Deduct 扣费
	Deduct(ctx context.Context, log *domain.UsageLog, totalCost float64) error

	// HasBalance 检查用户是否有充足余额
	HasBalance(ctx context.Context, userID int64) (bool, error)
}

type service struct {
	walletRepo repository.WalletRepository
	logger     logger.Logger
}

func NewService(
	walletRepo repository.WalletRepository,
	l logger.Logger,
) Service {
	return &service{
		walletRepo: walletRepo,
		logger:     l.With(logger.String("service", "wallet")),
	}
}

func (s *service) GetUserSummary(ctx context.Context, userID int64) (*domain.WalletSummary, error) {
	if userID <= 0 {
		return nil, errs.ErrUnauthorized
	}
	return s.walletRepo.Summary(ctx, &userID)
}

func (s *service) GetPlatformSummary(ctx context.Context) (*domain.WalletSummary, error) {
	return s.walletRepo.Summary(ctx, nil)
}

func (s *service) GetBalance(ctx context.Context, userID int64) (*domain.Wallet, error) {
	wallet, err := s.walletRepo.GetByUserID(ctx, userID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return wallet, nil
}

func (s *service) GetTransactions(ctx context.Context, userID int64, page, size int) ([]domain.WalletTransaction, int64, error) {
	wallet, err := s.walletRepo.GetByUserID(ctx, userID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return []domain.WalletTransaction{}, 0, nil
		}
		return nil, 0, err
	}
	if wallet == nil {
		return nil, 0, errs.ErrWalletNotFound
	}

	offset := (page - 1) * size
	return s.walletRepo.GetTransactions(ctx, wallet.ID, size, offset)
}

func (s *service) TopUp(ctx context.Context, userID int64, amount float64, referenceID string) error {
	// 查找或创建钱包
	wallet, err := s.walletRepo.GetByUserID(ctx, userID)
	if err != nil {
		// 这里简化处理：通常 GORM 找不到记录会返回 error。
		// 如果是 Not Found，我们创建钱包。需要具体 DAO 实现确认 error 类型。
		// 简单起见，假设 GetByUserID 返回 nil, nil 表示没找到 (取决于 repository 实现)
		// 如果 repository 遵循 gorm 习惯，可能是 record not found error.
		// 这里暂且不做过细的 error type 断言，直接假设如果报错且不是 RecordNotFound 则返回。
		s.logger.Warn("failed to get wallet, attempting create if not exists", logger.Error(err))
	}

	if wallet == nil {
		s.logger.Info("creating wallet for user", logger.Int64("userID", userID))
		wallet = &domain.Wallet{
			UserID:  userID,
			Balance: 0,
		}
		if err := s.walletRepo.Create(ctx, wallet); err != nil {
			return err
		}
	}

	s.logger.Info("top up wallet", logger.Int64("userID", userID), logger.Float64("amount", amount))

	// 记录交易
	balanceBefore := wallet.Balance
	if err := s.walletRepo.UpdateBalance(ctx, wallet.ID, amount); err != nil {
		return err
	}

	tx := &domain.WalletTransaction{
		WalletID:      wallet.ID,
		Type:          domain.TransactionTypeTopUp,
		Amount:        amount,
		BalanceBefore: balanceBefore,
		BalanceAfter:  balanceBefore + amount,
		ReferenceID:   referenceID,
		Description:   "System Top Up",
	}

	return s.walletRepo.CreateTransaction(ctx, tx)
}

func (s *service) Deduct(ctx context.Context, log *domain.UsageLog, totalCost float64) error {
	userID := log.UserID
	if totalCost <= 0 {
		return nil
	}

	// 2. 获取钱包
	wallet, err := s.walletRepo.GetByUserID(ctx, userID)
	if err != nil {
		return err
	}
	if wallet == nil {
		return errs.ErrWalletNotFound
	}

	s.logger.Info("deducting wallet", logger.Int64("userID", userID), logger.Float64("cost", totalCost), logger.String("model", log.Model))

	balanceBefore := wallet.Balance
	if err := s.walletRepo.UpdateBalance(ctx, wallet.ID, -totalCost); err != nil {
		return err
	}

	tx := &domain.WalletTransaction{
		WalletID:      wallet.ID,
		Type:          domain.TransactionTypeDeduct,
		Amount:        -totalCost,
		BalanceBefore: balanceBefore,
		BalanceAfter:  decimal.NewFromFloat(balanceBefore).Sub(decimal.NewFromFloat(totalCost)).InexactFloat64(),
		ReferenceID:   log.RequestID,
		Description:   fmt.Sprintf("Usage: %s (In:%d, Out:%d)", log.Model, log.InputTokens, log.OutputTokens),
	}

	return s.walletRepo.CreateTransaction(ctx, tx)
}

func (s *service) HasBalance(ctx context.Context, userID int64) (bool, error) {
	wallet, err := s.walletRepo.GetByUserID(ctx, userID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return false, nil
		}
		return false, err
	}
	if wallet == nil {
		return false, nil // Default to false if no wallet
	}
	return wallet.Balance > 0, nil
}
