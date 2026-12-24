package gateway

import (
	"context"
	"errors"
	"sync/atomic"
	"time"

	"golang.org/x/sync/errgroup"

	"ai-gateway/internal/domain"
	"ai-gateway/internal/errs"
	"ai-gateway/internal/pkg/logger"
	"ai-gateway/internal/pkg/metrics"
)

type quotaSource interface {
	SupportsQuotaQuery() bool
	FetchQuota(context.Context) (domain.SubscriptionQuota, error)
}

func (g *gatewayService) canQueryQuota(n *providerNode) bool {
	source, ok := n.Provider.(quotaSource)
	_, isolated, _ := g.health.status(n.channelID)
	return ok && !isolated && source.SupportsQuotaQuery()
}

func (g *gatewayService) queryQuota(ctx context.Context, n *providerNode) error {
	source, ok := n.Provider.(quotaSource)
	if !ok || !source.SupportsQuotaQuery() {
		return errs.ErrProviderUnavailable
	}
	ok, err := g.store.ClaimQuotaQuery(ctx, n.quotaKey)
	if err != nil {
		return errs.ErrSchedulerUnavailable
	}
	if !ok {
		return errs.New(errs.CodeRateLimited, "该账号近期已查询，请稍后重试")
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	sample, err := source.FetchQuota(ctx)
	if err != nil {
		if errors.Is(err, errs.ErrRateLimited) {
			return errs.ErrRateLimited
		}
		return errs.New(errs.CodeProviderError, "暂时无法读取订阅额度，请检查账号权限或稍后重试")
	}
	g.meter.ObserveQuota(n.channelID, sample)
	if err := g.store.SaveQuota(ctx, n.quotaKey, sample); err != nil {
		return errs.ErrSchedulerUnavailable
	}
	return nil
}

// RefreshQuotas 每轮最多三个并行查询，跳过近期已有完整响应头、明确耗尽及不可用的账号。
func (g *gatewayService) RefreshQuotas(ctx context.Context) error {
	if err := g.syncVersion(ctx); err != nil {
		return err
	}
	if !g.settings().QuotaAutoRefresh {
		return nil
	}
	nodes := g.subscriptionNodes()
	samples := g.quotaSamples(ctx, nodes)
	targets := make(map[string]*providerNode)
	fresh := time.Now().Add(-4 * time.Minute)
	for _, n := range nodes {
		if !g.canQueryQuota(n) || !g.health.isAvailable(n.channelID) {
			continue
		}
		q := samples[n.quotaKey]
		if q.State() == domain.QuotaExhausted || (q.FiveHour != nil && q.SevenDay != nil && q.FiveHour.ObservedAt.After(fresh) && q.SevenDay.ObservedAt.After(fresh)) {
			continue
		}
		if targets[n.quotaKey] == nil {
			targets[n.quotaKey] = n
		}
	}
	var wg errgroup.Group
	wg.SetLimit(3)
	var failed atomic.Int64
	for _, n := range targets {
		if ctx.Err() != nil {
			break
		}
		wg.Go(func() error {
			if ctx.Err() != nil {
				return nil
			}
			result := "success"
			if err := g.queryQuota(ctx, n); errors.Is(err, errs.ErrRateLimited) {
				result = "limited"
			} else if err != nil {
				failed.Add(1)
				result = "failed"
			}
			metrics.From(ctx).Item("subscription_quota", result)
			return nil
		})
	}
	_ = wg.Wait()
	if count := failed.Load(); count > 0 && ctx.Err() == nil {
		g.logger.Warn("subscription quota queries failed", logger.Int64("count", count))
	}
	return ctx.Err()
}
