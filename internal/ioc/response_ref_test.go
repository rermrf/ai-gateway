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
	"ai-gateway/internal/service/chat"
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
	leased, err := refs.Lease(ctx, now, 16, 30*time.Second)
	require.NoError(t, err)
	require.Len(t, leased, 1)
	leased, err = refs.Lease(ctx, now, 16, 30*time.Second)
	require.NoError(t, err)
	require.Empty(t, leased)
	l := logger.NewNopLogger()
	w := wallet.NewService(repository.NewWalletRepository(dao.NewGormWalletDAO(db)), l)
	keys := apikey.NewService(repository.NewAPIKeyRepository(dao.NewGormAPIKeyDAO(db), nil), nil, l)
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

func TestResponseCleanupAndLease(t *testing.T) {
	db := newBootstrapDB(t)
	require.NoError(t, db.AutoMigrate(&dao.ResponseRef{}))
	refs := repository.NewResponseRefRepository(dao.NewResponseRefDAO(db))
	ctx := t.Context()
	now := time.Now().Truncate(time.Second)
	old := now.Add(-72 * time.Hour)
	for _, r := range []domain.ResponseRef{
		{ResponseID: "pending_old", Pending: true, CreatedAt: old, NextPoll: now.Add(-time.Minute)},
		{ResponseID: "pending_new", Pending: true, CreatedAt: now, NextPoll: now},
		{ResponseID: "finished_old", CreatedAt: old, NextPoll: now},
		{ResponseID: "finished_new", CreatedAt: now, NextPoll: now},
	} {
		r.UserID, r.APIKeyID = 1, 2
		require.NoError(t, refs.Create(ctx, &r))
	}
	settings := config.DefaultConfig().Responses
	settings.Retention = 48 * time.Hour
	svc := chat.NewPersistentService(nil, nil, nil, logger.NewNopLogger(), refs, settings)
	require.NoError(t, svc.CleanupExpiredResponses(ctx))
	require.NoError(t, svc.CleanupExpiredResponses(ctx))
	for _, id := range []string{"pending_old", "pending_new", "finished_new", "finished_old"} {
		got, err := refs.Get(ctx, id, 1, 2)
		require.NoError(t, err)
		if id == "finished_old" {
			require.Nil(t, got)
		} else {
			require.NotNil(t, got, id)
		}
	}
	// 两次领取的批次均为 1。租约到期前不能重复领取，到期后可以恢复。
	for _, id := range []string{"pending_old", "pending_new"} {
		rows, err := refs.Lease(ctx, now, 1, 45*time.Second)
		require.NoError(t, err)
		require.Len(t, rows, 1)
		require.Equal(t, id, rows[0].ResponseID)
	}
	rows, err := refs.Lease(ctx, now.Add(40*time.Second), 4, 45*time.Second)
	require.NoError(t, err)
	require.Empty(t, rows)
	rows, err = refs.Lease(ctx, now.Add(46*time.Second), 4, 45*time.Second)
	require.NoError(t, err)
	require.Len(t, rows, 2)
	require.NoError(t, refs.Finish(ctx, "pending_old", func(context.Context) error { return nil }))
	require.NoError(t, svc.CleanupExpiredResponses(ctx))
	ref, err := refs.Get(ctx, "pending_old", 1, 2)
	require.NoError(t, err)
	require.Nil(t, ref)
}
