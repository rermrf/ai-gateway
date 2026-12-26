package repository

import (
	"context"
	"encoding/json"
	"time"

	"ai-gateway/internal/domain"
	"ai-gateway/internal/repository/dao"
)

const schedulingSettingKey = "gateway_scheduling"

type SchedulingRepository interface {
	ModelSnapshots(context.Context, []string) (map[string]domain.SubscriptionDirectory, error)
	MergeModelSnapshot(context.Context, string, domain.SubscriptionDirectory) (domain.SubscriptionDirectory, error)
	SaveQuotaSnapshots(context.Context, map[string]domain.SubscriptionQuota) error
	QuotaSnapshots(context.Context, []string) (map[string]domain.SubscriptionQuota, error)
	ConcurrencyLimits(ctx context.Context, ownerID int64, keys bool) (map[int64]int, map[int64]int, error)
	Settings(context.Context) (*domain.SchedulingSettings, error)
	SaveSettings(context.Context, domain.SchedulingSettings) error
	UsageBuckets(context.Context, time.Time, time.Time) ([]domain.UsageBucket, error)
}

type schedulingRepository struct {
	settings dao.SystemSettingDAO
	usage    dao.SchedulingDAO
}

func NewSchedulingRepository(settings dao.SystemSettingDAO, usage dao.SchedulingDAO) SchedulingRepository {
	return &schedulingRepository{settings: settings, usage: usage}
}

func (r *schedulingRepository) Settings(ctx context.Context) (*domain.SchedulingSettings, error) {
	row, err := r.settings.Get(ctx, schedulingSettingKey)
	if err != nil || row == nil {
		return nil, err
	}
	var settings domain.SchedulingSettings
	if err := json.Unmarshal([]byte(row.SettingValue), &settings); err != nil {
		return nil, err
	}
	return &settings, nil
}

func (r *schedulingRepository) SaveSettings(ctx context.Context, settings domain.SchedulingSettings) error {
	data, err := json.Marshal(settings)
	if err != nil {
		return err
	}
	return r.settings.Set(ctx, schedulingSettingKey, string(data))
}

func (r *schedulingRepository) UsageBuckets(ctx context.Context, from, to time.Time) ([]domain.UsageBucket, error) {
	rows, err := r.usage.UsageBuckets(ctx, from, to)
	if err != nil {
		return nil, err
	}
	result := make([]domain.UsageBucket, len(rows))
	for i, row := range rows {
		result[i] = domain.UsageBucket(row)
	}
	return result, nil
}

func (r *schedulingRepository) ConcurrencyLimits(ctx context.Context, ownerID int64, keys bool) (map[int64]int, map[int64]int, error) {
	users, apiKeys, err := r.usage.ConcurrencyLimits(ctx, ownerID, keys)
	if err != nil {
		return nil, nil, err
	}
	userLimits := make(map[int64]int, len(users))
	for _, u := range users {
		if u.MaxConcurrency != nil {
			userLimits[u.ID] = *u.MaxConcurrency
		}
	}
	keyLimits := make(map[int64]int, len(apiKeys))
	for _, k := range apiKeys {
		key := domain.APIKey{MaxConcurrency: k.MaxConcurrency, AdminMaxConcurrency: k.AdminMaxConcurrency}
		keyLimits[k.ID] = key.ConcurrencyLimits().APIKey
	}
	return userLimits, keyLimits, nil
}
