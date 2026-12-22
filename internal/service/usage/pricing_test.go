package usage

import (
	"context"
	"testing"

	"github.com/golang/mock/gomock"
	"github.com/stretchr/testify/require"

	"ai-gateway/internal/domain"
	"ai-gateway/internal/pkg/logger"
	"ai-gateway/internal/repository/mocks"
	apikeymocks "ai-gateway/internal/service/apikey/mocks"
	modelratemocks "ai-gateway/internal/service/modelrate/mocks"
	walletmocks "ai-gateway/internal/service/wallet/mocks"
)

func TestContextTierBilling(t *testing.T) {
	rate := domain.ModelRate{PromptPrice: 1, CompletionPrice: 2, Tiers: []domain.RateTier{
		{AboveTokens: 200000, PromptPrice: 2, CompletionPrice: 4},
		{AboveTokens: 300000, PromptPrice: 4, CompletionPrice: 8},
	}}
	for _, tc := range []struct {
		name             string
		input, threshold int
		amount           float64
	}{
		{"at first threshold", 200000, 0, 0.202},
		{"first tier", 200001, 200000, 0.404002},
		{"at second threshold", 300000, 200000, 0.604},
		{"second tier", 300001, 300000, 1.208004},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			repo := mocks.NewMockUsageLogRepository(ctrl)
			wallet := walletmocks.NewMockService(ctrl)
			rates := modelratemocks.NewMockService(ctrl)
			keys := apikeymocks.NewMockService(ctrl)
			svc := NewService(repo, wallet, rates, keys, logger.NewNopLogger())
			ctx := t.Context()
			keyID := int64(7)
			log := &domain.UsageLog{Model: "model", UserID: 1, APIKeyID: &keyID, InputTokens: tc.input, OutputTokens: 1000}
			rates.EXPECT().Resolve(ctx, log.Model).Return(rate, nil).Times(1)
			wallet.EXPECT().Deduct(ctx, log, tc.amount).Return(nil)
			keys.EXPECT().IncrementUsage(ctx, keyID, tc.amount).Return(nil)
			repo.EXPECT().Transaction(ctx, gomock.Any()).DoAndReturn(func(ctx context.Context, fn func(context.Context) error) error { return fn(ctx) })
			repo.EXPECT().Create(ctx, log).Return(nil)
			require.NoError(t, svc.LogRequest(ctx, log))
			require.Equal(t, &tc.threshold, log.TierAboveTokens)
			require.Equal(t, &tc.amount, log.Cost)
		})
	}
}

func TestContextCountsCacheOnce(t *testing.T) {
	cached, written := 50000, 1
	log := &domain.UsageLog{Provider: "openai", InputTokens: 150000, OutputTokens: 100000, CachedTokens: &cached, CacheWriteTokens: &written}
	require.Equal(t, 150000, contextLength(log))
	log.Provider = "anthropic"
	require.Equal(t, 200001, contextLength(log))
	flat := domain.ModelRate{PromptPrice: 1, CompletionPrice: 3}
	price := flat.PriceFor(contextLength(log))
	require.Zero(t, price.AboveTokens)
	require.NoError(t, domain.NewPriceSnapshot(flat, 1, nil).Apply(log, contextLength(log)))
	require.Equal(t, 0.45, *log.Cost)
}
