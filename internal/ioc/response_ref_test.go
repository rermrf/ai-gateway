package ioc

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"ai-gateway/config"
	"ai-gateway/internal/domain"
	"ai-gateway/internal/pkg/logger"
	"ai-gateway/internal/repository"
	"ai-gateway/internal/repository/dao"
	"ai-gateway/internal/service/apikey"
	"ai-gateway/internal/service/modelrate"
	"ai-gateway/internal/service/usage"
	"ai-gateway/internal/service/wallet"
)

func TestResponseSettlement(t *testing.T) {
	db := newBootstrapDB(t)
	require.NoError(t, db.AutoMigrate(&dao.ResponseRef{}, &dao.UsageLog{}, &dao.Wallet{}, &dao.WalletTransaction{}, &dao.APIKey{}, &dao.ModelRate{}))
	ctx := t.Context()
	refs := repository.NewResponseRefRepository(dao.NewResponseRefDAO(db))
	now := time.Now()
	ref := domain.ResponseRef{ResponseID: "resp_ABC", UserID: 100, APIKeyID: 12, Model: "alias", ActualModel: "model", ChannelID: 1, ChannelName: "primary", Pending: true, NextPoll: now.Add(-time.Second), CreatedAt: now}
	require.NoError(t, refs.Create(ctx, &ref))
	require.Error(t, refs.Create(ctx, &ref))
	for _, q := range []struct {
		id        string
		user, key int64
	}{{"resp_abc", 100, 12}, {"resp_ABC", 101, 12}, {"resp_ABC", 100, 13}} {
		got, err := refs.Get(ctx, q.id, q.user, q.key)
		require.NoError(t, err)
		require.Nil(t, got)
	}
	leased, err := refs.Lease(ctx, now)
	require.NoError(t, err)
	require.Len(t, leased, 1)
	leased, err = refs.Lease(ctx, now)
	require.NoError(t, err)
	require.Empty(t, leased)
	l := logger.NewNopLogger()
	w := wallet.NewService(repository.NewWalletRepository(dao.NewGormWalletDAO(db)), l)
	keys := apikey.NewService(repository.NewAPIKeyRepository(dao.NewGormAPIKeyDAO(db), nil), l)
	rates := modelrate.NewService(repository.NewModelRateRepository(dao.NewGormModelRateDAO(db), nil), l)
	u := usage.NewPricedService(repository.NewUsageLogRepository(dao.NewGormUsageLogDAO(db)), w, rates, keys, l, &config.Config{ResponsesToolPrices: map[string]float64{"web_search_call": 0.01}})
	require.NoError(t, db.Create(&dao.ModelRate{ModelPattern: "model", PromptPrice: 1, CompletionPrice: 2}).Error)
	require.NoError(t, db.Create(&dao.APIKey{ID: 12, UserID: 100, Name: "test"}).Error)
	require.NoError(t, db.Create(&dao.Wallet{UserID: 100, Balance: 1}).Error)
	record := func(ctx context.Context) error {
		return u.LogRequest(ctx, &domain.UsageLog{Background: true, UserID: 100, APIKeyID: &ref.APIKeyID, Model: "model", ToolCalls: map[string]int{"web_search_call": 2}, InputTokens: 1000, OutputTokens: 500})
	}
	rollback := errors.New("simulated failure")
	err = refs.Finish(ctx, ref.ResponseID, func(ctx context.Context) error {
		if err := record(ctx); err != nil {
			return err
		}
		return rollback
	})
	require.ErrorIs(t, err, rollback)
	balance, err := w.GetBalance(ctx, 100)
	require.NoError(t, err)
	require.Equal(t, 1.0, balance.Balance)
	got, err := refs.Get(ctx, ref.ResponseID, 100, 12)
	require.NoError(t, err)
	require.True(t, got.Pending)
	results := make(chan error, 12)
	for range cap(results) {
		go func() { results <- refs.Finish(ctx, ref.ResponseID, record) }()
	}
	for range cap(results) {
		require.NoError(t, <-results)
	}
	balance, err = w.GetBalance(ctx, 100)
	require.NoError(t, err)
	require.Equal(t, 0.978, balance.Balance)
	var key dao.APIKey
	require.NoError(t, db.First(&key, 12).Error)
	require.InDelta(t, 0.022, key.UsedAmount, 1e-8)
	var logs []dao.UsageLog
	require.NoError(t, db.Find(&logs).Error)
	require.Len(t, logs, 1)
	require.Equal(t, 2, logs[0].ToolCalls["web_search_call"])
	require.Equal(t, 0.02, *logs[0].ToolCost)
	require.Equal(t, 0.022, *logs[0].Cost)
	var txs []dao.WalletTransaction
	require.NoError(t, db.Find(&txs).Error)
	require.Len(t, txs, 1)
	require.NoError(t, refs.Delete(ctx, ref.ResponseID))
	got, err = refs.Get(ctx, ref.ResponseID, 100, 12)
	require.NoError(t, err)
	require.Nil(t, got)
}
