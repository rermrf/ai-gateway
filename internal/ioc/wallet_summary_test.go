package ioc

import (
	"testing"

	"github.com/stretchr/testify/require"

	"ai-gateway/internal/domain"
	"ai-gateway/internal/errs"
	"ai-gateway/internal/pkg/logger"
	"ai-gateway/internal/repository"
	"ai-gateway/internal/repository/dao"
	"ai-gateway/internal/service/wallet"
)

func TestWalletSummary(t *testing.T) {
	db := newBootstrapDB(t)
	require.NoError(t, db.AutoMigrate(&dao.Wallet{}, &dao.WalletTransaction{}))
	svc := wallet.NewService(repository.NewWalletRepository(dao.NewGormWalletDAO(db)), logger.NewNopLogger())
	ctx := t.Context()

	empty, err := svc.GetPlatformSummary(ctx)
	require.NoError(t, err)
	require.Equal(t, &domain.WalletSummary{}, empty)
	_, err = svc.GetUserSummary(ctx, 0)
	require.ErrorIs(t, err, errs.ErrUnauthorized)

	// 同一钱包有多条流水时余额只计一次；另一个被充值的钱包没有消费。
	require.NoError(t, svc.TopUp(ctx, 1, 10, "first"))
	require.NoError(t, svc.TopUp(ctx, 1, 5, "second"))
	require.NoError(t, svc.Deduct(ctx, &domain.UsageLog{UserID: 1}, 2.50))
	require.NoError(t, svc.Deduct(ctx, &domain.UsageLog{UserID: 1}, 0.00000001))
	require.NoError(t, svc.TopUp(ctx, 2, 20, "third"))
	require.NoError(t, svc.TopUp(ctx, 3, 1, "fourth"))
	require.NoError(t, svc.Deduct(ctx, &domain.UsageLog{UserID: 3}, 0.75))
	third, err := svc.GetBalance(ctx, 3)
	require.NoError(t, err)
	require.NoError(t, db.Model(&dao.Wallet{}).Where("id = ?", third.ID).Update("balance", 0.50).Error)
	require.NoError(t, db.Create(&dao.WalletTransaction{
		WalletID: third.ID, Type: string(domain.TransactionTypeRefund), Amount: 0.25,
		BalanceBefore: 0.25, BalanceAfter: 0.50,
	}).Error)

	for id, want := range map[int64]domain.WalletSummary{
		1: {Balance: 12.49999999, UsedBalance: 2.50000001},
		2: {Balance: 20},
		3: {Balance: 0.50, UsedBalance: 0.50},
		4: {},
	} {
		got, err := svc.GetUserSummary(ctx, id)
		require.NoError(t, err)
		require.Equal(t, want, *got)
	}
	total, err := svc.GetPlatformSummary(ctx)
	require.NoError(t, err)
	require.Equal(t, domain.WalletSummary{Balance: 32.99999999, UsedBalance: 3.00000001}, *total)
}
