package gateway

import (
	"context"
	"crypto/sha256"
	"fmt"
	"strconv"

	"ai-gateway/internal/domain"
	"ai-gateway/internal/errs"
	"ai-gateway/internal/pkg/redislease"
	"ai-gateway/internal/repository/cache/scheduling"
)

func (g *gatewayService) capacities(ctx context.Context, providers []domain.Provider, statuses map[int64]*domain.ProviderOAuthStatus) (map[int64][]redislease.Bucket, error) {
	limits := make(map[int64]int)
	accountKeys := make(map[int64]string)
	shared := make(map[string]int)
	needGroups := false
	for _, p := range providers {
		if !p.Enabled {
			continue
		}
		if p.ConcurrencyGroupID > 0 {
			needGroups = true
			continue
		}
		if st := statuses[p.ID]; p.IsOAuth() && st != nil && st.Connected && st.AccountID != "" {
			key := fmt.Sprintf("account:%x", sha256.Sum256([]byte(p.Type+"\x00"+st.AccountID)))
			accountKeys[p.ID] = key
			if p.MaxConcurrency > 0 && (shared[key] == 0 || shared[key] > p.MaxConcurrency) {
				shared[key] = p.MaxConcurrency
			}
		}
	}
	if needGroups {
		groups, err := g.loadBalanceRepo.ListConcurrencyGroups(ctx)
		if err != nil {
			return nil, err
		}
		for _, group := range groups {
			limits[group.ID] = group.MaxConcurrency
		}
	}
	out := make(map[int64][]redislease.Bucket)
	for _, p := range providers {
		if !p.Enabled {
			continue
		}
		capacity := []redislease.Bucket{{Key: scheduling.Channel(p.ID), Limit: p.MaxConcurrency}}
		if id := p.ConcurrencyGroupID; id > 0 {
			if limits[id] <= 0 {
				return nil, fmt.Errorf("渠道 %d 引用无效并发组 %d", p.ID, id)
			}
			capacity = append(capacity, redislease.Bucket{Key: "group:" + strconv.FormatInt(id, 10), Limit: limits[id]})
		} else if key := accountKeys[p.ID]; key != "" {
			capacity = append(capacity, redislease.Bucket{Key: key, Limit: shared[key]})
		}
		if !g.scheduler.Concurrency.Enabled {
			for i := range capacity {
				capacity[i].Limit = 0
			}
		}
		out[p.ID] = capacity
	}
	return out, nil
}

func bucketKeys(nodes []*providerNode) []string {
	seen := map[string]bool{}
	keys := make([]string, 0, len(nodes))
	for _, n := range nodes {
		for _, b := range n.buckets {
			if !seen[b.Key] {
				seen[b.Key] = true
				keys = append(keys, b.Key)
			}
		}
	}
	return keys
}

type ChannelLoad struct {
	SharedRecent      *domain.RecentUsage `json:"sharedRecent,omitempty"`
	QuotaState        string              `json:"quotaState,omitempty"`
	Recent            *domain.RecentUsage `json:"recent,omitempty"`
	WeightedHour      float64             `json:"weightedHour"`
	WeightedFiveHours float64             `json:"weightedFiveHours"`
	InFlight          int                 `json:"inFlight"`
	Limit             int                 `json:"limit"`
	SharedInFlight    int                 `json:"sharedInFlight"`
	SharedLimit       int                 `json:"sharedLimit"`
	Sessions          int                 `json:"sessions"`
	Health            ChannelHealth       `json:"health"`
}

type LoadReporter interface {
	ChannelLoads(ctx context.Context) (map[int64]ChannelLoad, error)
}

func (g *gatewayService) ChannelLoads(ctx context.Context) (map[int64]ChannelLoad, error) {
	if err := g.syncVersion(ctx); err != nil {
		return nil, err
	}
	g.mu.RLock()
	nodes := make([]*providerNode, 0, len(g.providers))
	for _, n := range g.providers {
		nodes = append(nodes, n)
	}
	g.mu.RUnlock()
	keys := bucketKeys(nodes)
	for _, n := range nodes {
		keys = append(keys, scheduling.Sessions(n.channelID))
	}
	values, err := g.store.Counts(ctx, keys)
	if err != nil {
		return nil, errs.ErrSchedulerUnavailable
	}
	snapshot := g.store.RecentUsage(ctx)
	cfg := g.settings()
	health := g.health.snapshot()
	var quotas map[string]domain.SubscriptionQuota
	if !cfg.QuotaMonitorOnly {
		quotas = g.quotaSamples(ctx, nodes)
	}
	out := make(map[int64]ChannelLoad, len(nodes))
	for _, n := range nodes {
		b := n.buckets[0]
		item := ChannelLoad{InFlight: values[b.Key], Limit: b.Limit, Sessions: values[scheduling.Sessions(n.channelID)], Health: health[n.channelID]}
		if q := quotas[n.quotaKey]; !q.Empty() {
			item.QuotaState = q.State()
		}
		if len(n.buckets) > 1 {
			b = n.buckets[1]
			item.SharedLimit = b.Limit
			item.SharedInFlight = values[b.Key]
		}
		if snapshot != nil {
			recent := snapshot.Usage[scheduling.Channel(n.channelID)]
			if len(n.buckets) > 1 {
				shared := snapshot.Usage[b.Key]
				item.SharedRecent = &shared
			}
			item.Recent = &recent
			item.WeightedHour = recent.Hour.Weighted(cfg)
			item.WeightedFiveHours = recent.FiveHours.Weighted(cfg)
		}
		out[n.channelID] = item
	}
	return out, nil
}
