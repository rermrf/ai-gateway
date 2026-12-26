package gateway

import (
	"context"
	"errors"
	"maps"
	"slices"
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
	_, err, _ := g.quotaQueries.Do(n.quotaKey, func() (any, error) {
		select {
		case g.quotaSlots <- struct{}{}:
			defer func() { <-g.quotaSlots }()
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		return nil, g.fetchQuota(ctx, n)
	})
	return err
}

func (g *gatewayService) fetchQuota(ctx context.Context, n *providerNode) error {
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
	fetchCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	sample, err := source.FetchQuota(fetchCtx)
	// 上游读完后独立保存结果。客户端退出或上游超时不应清空快照、取消退避。
	saveCtx, finish := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer finish()
	if err != nil || sample.Empty() {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		var delay time.Duration
		var upstream *errs.UpstreamError
		if errors.As(err, &upstream) {
			delay = upstream.RetryAfter
		}
		if errors.Is(err, errs.ErrRateLimited) {
			delay = max(delay, 5*time.Minute)
		}
		if e := g.store.RecordQuotaFailure(saveCtx, n.quotaKey, delay); e != nil {
			g.logger.Warn("cannot share quota query backoff", logger.Error(e))
		}
		if errors.Is(err, errs.ErrRateLimited) {
			return errs.ErrRateLimited
		}
		return errs.New(errs.CodeProviderError, "暂时无法读取订阅额度，请检查账号权限或稍后重试")
	}
	g.meter.ObserveQuota(n.channelID, sample)
	if err := g.store.ClearQuotaFailures(saveCtx, n.quotaKey); err != nil {
		g.logger.Warn("cannot clear quota query backoff", logger.Error(err))
	}
	cacheErr := g.store.SaveQuota(saveCtx, n.quotaKey, sample)
	if g.scheduleRepo != nil {
		if err := g.scheduleRepo.SaveQuotaSnapshots(saveCtx, map[string]domain.SubscriptionQuota{n.quotaKey: sample}); err != nil {
			g.enqueueQuota(n.quotaKey, sample)
			g.logger.Warn("quota persistence deferred", logger.Error(err))
		}
	}
	if cacheErr != nil {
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
	result := g.queryQuotaTargets(ctx, targets)
	if result.Failed > 0 && ctx.Err() == nil {
		g.logger.Warn("subscription quota queries failed", logger.Int64("count", int64(result.Failed)))
	}
	return ctx.Err()
}

type QuotaRefreshResult struct {
	Updated int `json:"updated"`
	Limited int `json:"limited"`
	Failed  int `json:"failed"`
	Skipped int `json:"skipped"`
}

// 页面补查只针对没有快照或已跨过重置时间的账号。普通快照超过调度时效不触发上游请求。
// 部分套餐只提供一个窗口，不能因另一个窗口始终缺失而反复查询。
func needsQuotaQuery(q domain.SubscriptionQuota, now time.Time) bool {
	if q.Current(now).State() == domain.QuotaExhausted {
		return false
	}
	if q.FiveHour == nil && q.SevenDay == nil {
		return true
	}
	// 另一个窗口在本轮重置后已经更新时，等待正常采样，不再重复补查。
	missing := func(w, other *domain.QuotaWindow, width time.Duration) bool {
		if w == nil {
			return false
		}
		reset := w.ObservedAt.Add(width)
		if w.ResetAt != nil {
			reset = *w.ResetAt
		}
		return !reset.After(now) && (other == nil || other.ObservedAt.Before(reset))
	}
	return missing(q.FiveHour, q.SevenDay, 5*time.Hour) || missing(q.SevenDay, q.FiveHour, 7*24*time.Hour)
}

// RefreshQuotaBatch 的入参为可查询的渠道 ID，同一订阅只查询一次。
// 管理端按小批次提交，避免在 HTTP 请求中排队过久。
func (g *gatewayService) RefreshQuotaBatch(ctx context.Context, ids []int64, missingOnly bool) (QuotaRefreshResult, error) {
	var result QuotaRefreshResult
	if len(ids) == 0 || len(ids) > 12 {
		return result, errs.ErrInvalidParameter
	}
	if err := g.syncVersion(ctx); err != nil {
		return result, err
	}
	byID := make(map[int64]*providerNode)
	for _, n := range g.subscriptionNodes() {
		byID[n.channelID] = n
	}
	targets := make(map[string]*providerNode)
	for _, id := range ids {
		n := byID[id]
		if n == nil || !g.canQueryQuota(n) || !g.health.isAvailable(id) {
			result.Skipped++
			continue
		}
		targets[n.quotaKey] = n
	}
	if missingOnly {
		keys := slices.Collect(maps.Keys(targets))
		live := g.store.Quotas(ctx, keys)
		history, err := g.quotaHistory(ctx, live)
		if err != nil {
			return result, err
		}
		for key := range targets {
			if !needsQuotaQuery(live[key].Merge(history[key]), time.Now()) {
				delete(targets, key)
				result.Skipped++
			}
		}
	}
	outcome := g.queryQuotaTargets(ctx, targets)
	outcome.Skipped = result.Skipped
	return outcome, ctx.Err()
}

func (g *gatewayService) queryQuotaTargets(ctx context.Context, targets map[string]*providerNode) QuotaRefreshResult {
	var result QuotaRefreshResult
	outcomes := make(chan error, len(targets))
	var wg errgroup.Group
	wg.SetLimit(3)
	for _, n := range targets {
		if ctx.Err() != nil {
			break
		}
		wg.Go(func() error {
			outcomes <- g.queryQuota(ctx, n)
			return nil
		})
	}
	_ = wg.Wait()
	close(outcomes)
	for err := range outcomes {
		switch {
		case err == nil:
			result.Updated++
			metrics.From(ctx).Item("subscription_quota", "success")
		case errors.Is(err, errs.ErrRateLimited):
			result.Limited++
			metrics.From(ctx).Item("subscription_quota", "limited")
		default:
			result.Failed++
			metrics.From(ctx).Item("subscription_quota", "failed")
		}
	}
	return result
}
