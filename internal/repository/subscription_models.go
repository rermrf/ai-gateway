package repository

import (
	"context"
	"encoding/json"
	"time"

	"ai-gateway/internal/domain"
)

func (r *schedulingRepository) ModelSnapshots(ctx context.Context, keys []string) (map[string]domain.SubscriptionDirectory, error) {
	rows, err := r.usage.ModelSnapshots(ctx, keys)
	if err != nil {
		return nil, err
	}
	result := make(map[string]domain.SubscriptionDirectory, len(rows))
	for _, row := range rows {
		var snapshot domain.SubscriptionDirectory
		if err := json.Unmarshal([]byte(row.Payload), &snapshot); err != nil {
			return nil, err
		}
		result[row.ScopeKey] = snapshot
	}
	return result, nil
}

func (r *schedulingRepository) MergeModelSnapshot(ctx context.Context, key string, next domain.SubscriptionDirectory) (domain.SubscriptionDirectory, error) {
	var snapshot domain.SubscriptionDirectory
	err := r.usage.MergeModelSnapshot(ctx, key, func(data string) (string, error) {
		if err := json.Unmarshal([]byte(data), &snapshot); err != nil {
			return "", err
		}
		snapshot = snapshot.Merge(next)
		now := time.Now()
		for id, check := range snapshot.Checks {
			if !check.Active(now) {
				delete(snapshot.Checks, id)
			}
		}
		raw, err := json.Marshal(snapshot)
		return string(raw), err
	})
	return snapshot, err
}
