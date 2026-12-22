package apikey

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/golang/mock/gomock"
	"github.com/stretchr/testify/assert"

	"ai-gateway/internal/domain"
	"ai-gateway/internal/errs"
	"ai-gateway/internal/pkg/logger"
	"ai-gateway/internal/repository/mocks"
)

type testGroups struct{}

func (testGroups) Authorized(_ context.Context, _, id int64) (*domain.ProviderGroup, error) {
	if id != 1 {
		return nil, errs.ErrForbidden
	}
	return &domain.ProviderGroup{ID: 1, Enabled: true}, nil
}

func (testGroups) Default(ctx context.Context, uid int64) (*domain.ProviderGroup, error) {
	return testGroups{}.Authorized(ctx, uid, 1)
}

func TestService_Create(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	mockRepo := mocks.NewMockAPIKeyRepository(ctrl)
	svc := NewService(mockRepo, testGroups{}, logger.NewNopLogger())
	ctx := context.Background()

	t.Run("Success", func(t *testing.T) {
		mockRepo.EXPECT().Create(ctx, gomock.Any()).DoAndReturn(func(ctx context.Context, k *domain.APIKey) error {
			assert.NotEmpty(t, k.Key)
			assert.NotEmpty(t, k.KeyHash)
			assert.Equal(t, "test-key", k.Name)
			assert.Equal(t, int64(1), k.UserID)
			return nil
		})

		apiKey, fullKey, err := svc.Create(ctx, 1, domain.APIKeySettings{Name: "test-key"})
		assert.NoError(t, err)
		assert.NotNil(t, apiKey)
		assert.NotEmpty(t, fullKey)
	})
}

func TestService_ValidateAPIKey(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	mockRepo := mocks.NewMockAPIKeyRepository(ctrl)
	svc := NewService(mockRepo, testGroups{}, logger.NewNopLogger())
	ctx := context.Background()

	t.Run("Success", func(t *testing.T) {
		key := &domain.APIKey{
			ID:              1,
			ProviderGroupID: 1,
			Enabled:         true,
		}
		mockRepo.EXPECT().GetByKey(ctx, "valid-key").Return(key, nil)

		result, err := svc.ValidateAPIKey(ctx, "valid-key")
		assert.NoError(t, err)
		assert.Equal(t, key, result)
	})

	t.Run("MissingGroup", func(t *testing.T) {
		mockRepo.EXPECT().GetByKey(ctx, "no-group").Return(&domain.APIKey{ID: 1, Enabled: true}, nil)
		_, err := svc.ValidateAPIKey(ctx, "no-group")
		assert.ErrorIs(t, err, errs.ErrForbidden)
	})

	t.Run("NotFound", func(t *testing.T) {
		mockRepo.EXPECT().GetByKey(ctx, "invalid-key").Return(nil, nil)

		result, err := svc.ValidateAPIKey(ctx, "invalid-key")
		assert.Error(t, err)
		assert.Nil(t, result)
		assert.True(t, errors.Is(err, errs.ErrAPIKeyInvalid))
	})

	t.Run("Disabled", func(t *testing.T) {
		key := &domain.APIKey{
			ID:      1,
			Enabled: false,
		}
		mockRepo.EXPECT().GetByKey(ctx, "disabled-key").Return(key, nil)

		result, err := svc.ValidateAPIKey(ctx, "disabled-key")
		assert.Error(t, err)
		assert.Nil(t, result)
		assert.True(t, errors.Is(err, errs.ErrAPIKeyDisabled))
	})

	t.Run("Expired", func(t *testing.T) {
		yesterday := time.Now().Add(-24 * time.Hour)
		key := &domain.APIKey{
			ID:        1,
			Enabled:   true,
			ExpiresAt: &yesterday,
		}
		mockRepo.EXPECT().GetByKey(ctx, "expired-key").Return(key, nil)

		result, err := svc.ValidateAPIKey(ctx, "expired-key")
		assert.Error(t, err)
		assert.Nil(t, result)
		assert.True(t, errors.Is(err, errs.ErrAPIKeyExpired))
	})

	t.Run("QuotaExceeded", func(t *testing.T) {
		quota := 100.0
		key := &domain.APIKey{
			ID:         1,
			Enabled:    true,
			Quota:      &quota,
			UsedAmount: 150.0, // 已超过配额
		}
		mockRepo.EXPECT().GetByKey(ctx, "over-quota-key").Return(key, nil)

		result, err := svc.ValidateAPIKey(ctx, "over-quota-key")
		assert.Error(t, err)
		assert.Nil(t, result)
		assert.True(t, errors.Is(err, errs.ErrAPIKeyQuotaExceeded))
	})
}

func TestService_Delete(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	mockRepo := mocks.NewMockAPIKeyRepository(ctrl)
	svc := NewService(mockRepo, testGroups{}, logger.NewNopLogger())
	ctx := context.Background()

	t.Run("Success", func(t *testing.T) {
		key := &domain.APIKey{ID: 1, UserID: 100}
		mockRepo.EXPECT().GetByID(ctx, int64(1)).Return(key, nil)
		mockRepo.EXPECT().Delete(ctx, int64(1)).Return(nil)

		err := svc.Delete(ctx, 100, 1)
		assert.NoError(t, err)
	})

	t.Run("NotOwned", func(t *testing.T) {
		key := &domain.APIKey{ID: 1, UserID: 200} // Owned by user 200
		mockRepo.EXPECT().GetByID(ctx, int64(1)).Return(key, nil)

		err := svc.Delete(ctx, 100, 1) // User 100 tries to delete
		assert.Error(t, err)
		assert.True(t, errors.Is(err, errs.ErrAPIKeyNotOwned))
	})

	t.Run("NotFound", func(t *testing.T) {
		mockRepo.EXPECT().GetByID(ctx, int64(1)).Return(nil, nil)

		err := svc.Delete(ctx, 100, 1)
		assert.Error(t, err)
		assert.True(t, errors.Is(err, errs.ErrAPIKeyNotFound))
	})
}

func TestRevealMyKey(t *testing.T) {
	repo := mocks.NewMockAPIKeyRepository(gomock.NewController(t))
	svc := NewService(repo, testGroups{}, logger.NewNopLogger())
	ctx := t.Context()
	key := domain.APIKey{ID: 1, UserID: 100, Key: "sample-test-value"}

	repo.EXPECT().ListByUserID(ctx, key.UserID).Return([]domain.APIKey{key}, nil)
	listed, err := svc.ListByUserID(ctx, key.UserID)
	assert.NoError(t, err)
	assert.Equal(t, key.MaskKey(), listed[0].Key)

	repo.EXPECT().GetByID(ctx, key.ID).Return(&key, nil).Times(2)
	full, err := svc.Reveal(ctx, key.UserID, key.ID)
	assert.NoError(t, err)
	assert.Equal(t, key.Key, full)

	full, err = svc.Reveal(ctx, 200, key.ID)
	assert.ErrorIs(t, err, errs.ErrAPIKeyNotOwned)
	assert.Empty(t, full)

	repo.EXPECT().GetByID(ctx, key.ID).Return(nil, nil)
	full, err = svc.Reveal(ctx, key.UserID, key.ID)
	assert.ErrorIs(t, err, errs.ErrAPIKeyNotFound)
	assert.Empty(t, full)
}

func TestUpdateKeySettings(t *testing.T) {
	repo := mocks.NewMockAPIKeyRepository(gomock.NewController(t))
	svc := NewService(repo, testGroups{}, logger.NewNopLogger())
	ctx := t.Context()
	key := &domain.APIKey{ID: 9, UserID: 21, ProviderGroupID: 1, Key: "example", Name: "before", Enabled: true, UsedAmount: 5}
	repo.EXPECT().GetByID(ctx, key.ID).Return(key, nil).Times(3)
	settings := domain.APIKeySettings{Name: "after", AllowedModels: []string{"test"}}
	assert.ErrorIs(t, svc.Update(ctx, 22, key.ID, settings), errs.ErrAPIKeyNotOwned)
	assert.ErrorIs(t, svc.Update(ctx, 21, key.ID, domain.APIKeySettings{Name: "after", AllowedIPs: []string{"bad"}}), errs.ErrInvalidParameter)
	repo.EXPECT().Update(ctx, gomock.Any()).DoAndReturn(func(_ context.Context, saved *domain.APIKey) error {
		assert.Equal(t, "example", saved.Key)
		assert.Equal(t, 5.0, saved.UsedAmount)
		assert.Equal(t, "after", saved.Name)
		assert.True(t, saved.Enabled)
		assert.Equal(t, []string{"test"}, saved.AllowedModels)
		return nil
	})
	assert.NoError(t, svc.Update(ctx, 21, key.ID, settings))
}
