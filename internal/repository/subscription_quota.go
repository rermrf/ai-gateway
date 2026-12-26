package repository

import (
	"context"
	"maps"
	"slices"
	"time"

	"ai-gateway/internal/domain"
	"ai-gateway/internal/repository/dao"
)

func (r *schedulingRepository) SaveQuotaSnapshots(ctx context.Context, samples map[string]domain.SubscriptionQuota) error {
	rows := make([]dao.SubscriptionQuotaSnapshot, 0, 2*len(samples))
	// 多实例批量 upsert 保持一致的锁顺序。统一拒绝不属于可展示的用量窗口。
	for _, key := range slices.Sorted(maps.Keys(samples)) {
		q := samples[key]
		add := func(kind string, w *domain.QuotaWindow) {
			if key == "" || w == nil {
				return
			}
			row := dao.SubscriptionQuotaSnapshot{
				SubscriptionKey: key, WindowType: kind, ObservedNS: w.ObservedAt.UnixNano(),
				UsedPercent: w.UsedPercent, Source: w.Source,
			}
			if w.ResetAt != nil {
				row.ResetNS = w.ResetAt.UnixNano()
			}
			rows = append(rows, row)
		}
		add("5h", q.FiveHour)
		add("7d", q.SevenDay)
	}
	return r.usage.SaveQuotaSnapshots(ctx, rows)
}

func (r *schedulingRepository) QuotaSnapshots(ctx context.Context, keys []string) (map[string]domain.SubscriptionQuota, error) {
	rows, err := r.usage.QuotaSnapshots(ctx, keys)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	result := make(map[string]domain.SubscriptionQuota, len(keys))
	for _, row := range rows {
		observed := time.Unix(0, row.ObservedNS)
		if row.ObservedNS <= 0 || observed.After(now.Add(time.Minute)) || (row.Source != domain.QuotaHeaders && row.Source != domain.QuotaUsage) {
			continue
		}
		var reset time.Time
		if row.ResetNS != 0 {
			reset = time.Unix(0, row.ResetNS)
		}
		q := result[row.SubscriptionKey]
		switch row.WindowType {
		case "5h":
			q.FiveHour = domain.NewQuotaWindow(row.UsedPercent, reset, observed, 5*time.Hour, row.Source)
		case "7d":
			q.SevenDay = domain.NewQuotaWindow(row.UsedPercent, reset, observed, 7*24*time.Hour, row.Source)
		}
		result[row.SubscriptionKey] = q
	}
	return result, nil
}
