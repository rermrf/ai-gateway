package integration_test

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"ai-gateway/config"
	"ai-gateway/internal/domain"
	"ai-gateway/internal/pkg/logger"
	"ai-gateway/internal/repository"
	"ai-gateway/internal/repository/dao"
	"ai-gateway/internal/service/usage"
	"ai-gateway/internal/service/wallet"
)

func TestCacheReadPricingSettlement(t *testing.T) {
	db, _, keys := groupDatabase(t)
	ctx := t.Context()
	require.NoError(t, db.AutoMigrate(&dao.Wallet{}, &dao.WalletTransaction{}, &dao.UsageLog{}, &dao.ModelRate{}, &dao.BillingTask{}))
	require.NoError(t, db.Create(&dao.Wallet{UserID: 8, Balance: 10}).Error)
	key := &dao.APIKey{UserID: 8, Name: "test", ProviderGroupID: 9}
	require.NoError(t, db.Create(key).Error)
	rates := repository.NewModelRateRepository(dao.NewGormModelRateDAO(db), nil)
	read, free := 0.4, 0.0
	rate := &domain.ModelRate{ModelPattern: "test", Enabled: true, PromptPrice: 8, CompletionPrice: 40, CacheReadPrice: &read,
		Tiers: []domain.RateTier{{AboveTokens: 200000, PromptPrice: 16, CacheReadPrice: &free}}}
	require.NoError(t, rates.Create(ctx, rate))
	saved, err := rates.GetByID(ctx, rate.ID)
	require.NoError(t, err)
	require.Equal(t, read, *saved.CacheReadPrice)
	require.Zero(t, *saved.Tiers[0].CacheReadPrice)

	l := logger.NewNopLogger()
	logs := repository.NewUsageLogRepository(dao.NewGormUsageLogDAO(db))
	w := wallet.NewService(repository.NewWalletRepository(dao.NewGormWalletDAO(db)), l)
	u := usage.NewService(logs, w, nil, keys, l)
	tasks := repository.NewBillingRepository(dao.NewBillingDAO(db), &config.Config{BillingSpoolDir: t.TempDir()})
	id := uuid.NewString()
	cached := 5504
	ready, err := tasks.Enqueue(ctx, id, &domain.UsageLog{UserID: 8, APIKeyID: &key.ID, Provider: domain.ProtocolResponses,
		Model: "test", InputTokens: 104299, OutputTokens: 275, CachedTokens: &cached, Pricing: domain.NewPriceSnapshot(*saved, 1, nil)})
	require.NoError(t, err)
	require.True(t, ready)
	// 结算前清空缓存价，不得影响已经入队的价格快照。
	saved.CacheReadPrice = nil
	require.NoError(t, rates.Update(ctx, saved))
	updated, err := rates.GetByID(ctx, rate.ID)
	require.NoError(t, err)
	require.Nil(t, updated.CacheReadPrice)
	for range 2 {
		_, err = tasks.Settle(ctx, id, false, u.LogRequest)
		require.NoError(t, err)
	}
	rows, total, err := logs.List(ctx, 1, 5, nil)
	require.NoError(t, err)
	require.EqualValues(t, 1, total)
	require.Equal(t, 0.4, *rows[0].CacheReadUnitPrice)
	require.Equal(t, 0.0022016, *rows[0].CacheReadCost)
	require.Equal(t, 0.8035616, *rows[0].Cost)
	var walletRow dao.Wallet
	require.NoError(t, db.Where("user_id=8").First(&walletRow).Error)
	require.Equal(t, 9.1964384, walletRow.Balance)
	require.NoError(t, db.First(key, key.ID).Error)
	require.Equal(t, 0.8035616, key.UsedAmount)
}

func TestClaudeWritePriceSettlement(t *testing.T) {
	db, _, keys := groupDatabase(t)
	ctx := t.Context()
	require.NoError(t, db.AutoMigrate(&dao.Wallet{}, &dao.WalletTransaction{}, &dao.UsageLog{}, &dao.ModelRate{}, &dao.BillingTask{}))
	require.NoError(t, db.Create(&dao.Wallet{UserID: 8, Balance: 10}).Error)
	key := &dao.APIKey{UserID: 8, Name: "claude", ProviderGroupID: 9}
	require.NoError(t, db.Create(key).Error)
	rates := repository.NewModelRateRepository(dao.NewGormModelRateDAO(db), nil)
	read, short, long := 0.3, 3.75, 6.0
	rate := domain.ModelRate{ModelPattern: "claude", Enabled: true, PromptPrice: 3, CompletionPrice: 15, CacheReadPrice: &read, CacheWrite5mPrice: &short, CacheWrite1hPrice: &long}
	require.NoError(t, rates.Create(ctx, &rate))
	saved, err := rates.GetByID(ctx, rate.ID)
	require.NoError(t, err)
	logs := repository.NewUsageLogRepository(dao.NewGormUsageLogDAO(db))
	l := logger.NewNopLogger()
	u := usage.NewService(logs, wallet.NewService(repository.NewWalletRepository(dao.NewGormWalletDAO(db)), l), nil, keys, l)
	tasks := repository.NewBillingRepository(dao.NewBillingDAO(db), &config.Config{BillingSpoolDir: t.TempDir()})
	id := uuid.NewString()
	r, w, a, b := 8000, 2000, 1500, 500
	ready, err := tasks.Enqueue(ctx, id, &domain.UsageLog{UserID: 8, APIKeyID: &key.ID, Provider: domain.ProtocolAnthropic,
		Model: "claude", InputTokens: 100, OutputTokens: 8, CachedTokens: &r, CacheWriteTokens: &w, CacheWrite5mTokens: &a, CacheWrite1hTokens: &b,
		ClaudePrefixStatus: "same", Pricing: domain.NewPriceSnapshot(*saved, 1.5, nil)})
	require.NoError(t, err)
	require.True(t, ready)
	saved.CacheWrite5mPrice, saved.CacheWrite1hPrice = nil, new(float64)
	require.NoError(t, rates.Update(ctx, saved))
	updated, err := rates.GetByID(ctx, rate.ID)
	require.NoError(t, err)
	require.Nil(t, updated.CacheWrite5mPrice)
	require.Zero(t, *updated.CacheWrite1hPrice)
	for range 2 {
		_, err = tasks.Settle(ctx, id, false, u.LogRequest)
		require.NoError(t, err)
	}
	rows, total, err := logs.List(ctx, 1, 5, nil)
	require.NoError(t, err)
	require.EqualValues(t, 1, total)
	entry := rows[0]
	require.Equal(t, "same", entry.ClaudePrefixStatus)
	require.Equal(t, short, *entry.CacheWrite5mUnitPrice)
	require.Equal(t, long, *entry.CacheWrite1hUnitPrice)
	require.Equal(t, 0.005625, *entry.CacheWrite5mCost)
	require.Equal(t, 0.003, *entry.CacheWrite1hCost)
	require.Equal(t, 1500, *entry.CacheWrite5mTokens)
	require.Equal(t, 500, *entry.CacheWrite1hTokens)
	require.Equal(t, 0.0171675, *entry.Cost)
	var balance dao.Wallet
	require.NoError(t, db.Where("user_id=8").First(&balance).Error)
	require.Equal(t, 9.9828325, balance.Balance)
	require.NoError(t, db.First(key, key.ID).Error)
	require.Equal(t, 0.0171675, key.UsedAmount)
}
