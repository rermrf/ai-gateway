package gateway

import (
	"context"

	"ai-gateway/internal/domain"
	"ai-gateway/internal/errs"
	"ai-gateway/internal/repository/cache/scheduling"
)

type GroupLoad struct {
	InFlight  int                 `json:"inFlight"`
	Available int                 `json:"available"`
	Recent    *domain.RecentUsage `json:"recent,omitempty"`
}

func (g *gatewayService) GroupLoads(ctx context.Context, groups []domain.ProviderGroup) (map[int64]GroupLoad, error) {
	if err := g.syncVersion(ctx); err != nil {
		return nil, err
	}
	keys := make([]string, len(groups))
	for i, group := range groups {
		keys[i] = scheduling.ProviderGroup(group.ID)
	}
	load, err := g.store.Counts(ctx, keys)
	if err != nil {
		return nil, errs.ErrSchedulerUnavailable
	}
	snapshot := g.store.RecentUsage(ctx)
	out := make(map[int64]GroupLoad, len(groups))
	g.mu.RLock()
	defer g.mu.RUnlock()
	for i, group := range groups {
		item := GroupLoad{InFlight: load[keys[i]]}
		if snapshot != nil {
			u := snapshot.Usage[keys[i]]
			item.Recent = &u
		}
		for _, n := range g.providers {
			if group.Contains(n.channelID) && g.health.isAvailable(n.channelID) {
				item.Available++
			}
		}
		out[group.ID] = item
	}
	return out, nil
}
