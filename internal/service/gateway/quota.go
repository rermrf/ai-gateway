package gateway

import (
	"cmp"
	"context"
	"errors"
	"maps"
	"slices"
	"time"

	"ai-gateway/internal/domain"
	"ai-gateway/internal/errs"
	"ai-gateway/internal/pkg/logger"
	providerfactory "ai-gateway/internal/service/providerfactory"
)

// 额度属于上游订阅。手动并发组只共享在途名额，不改变订阅归属。
func subscriptionKey(p domain.Provider, st *domain.ProviderOAuthStatus) string {
	return providerfactory.SubscriptionKey(p, st)
}

func (g *gatewayService) observeQuota(id int64, key string) func(context.Context, domain.SubscriptionQuota) {
	return func(ctx context.Context, q domain.SubscriptionQuota) {
		g.meter.ObserveQuota(id, q)
		g.enqueueQuota(key, q)
		if err := g.store.SaveQuota(ctx, key, q); err != nil && ctx.Err() == nil {
			g.logger.Warn("failed to share subscription quota", logger.Error(err))
		}
	}
}

func (g *gatewayService) quotaSamples(ctx context.Context, nodes []*providerNode) map[string]domain.SubscriptionQuota {
	seen := make(map[string]bool)
	var keys []string
	for _, n := range nodes {
		if n.quotaKey != "" && !seen[n.quotaKey] {
			keys = append(keys, n.quotaKey)
			seen[n.quotaKey] = true
		}
	}
	if len(keys) == 0 {
		return nil
	}
	return g.store.Quotas(ctx, keys)
}

// 粘性命中时只读取已绑定账号。未命中、满载转移或该账号已耗尽时再批量读取全组。
func (g *gatewayService) admissionCandidates(
	ctx context.Context,
	plan *routePlan,
	req *domain.ChatRequest,
	tried map[string]bool,
	preferred string,
	monitorOnly bool,
) ([]*providerNode, error) {
	if monitorOnly || plan.quotas != nil {
		return g.eligible(*plan, req, tried)
	}
	if preferred != "" && len(plan.nodes) > 1 {
		eligible, err := g.eligible(*plan, req, tried)
		if err != nil && !errors.Is(err, errs.ErrRateLimited) {
			return nil, err
		}
		for _, n := range eligible {
			if n.binding() != preferred {
				continue
			}
			if n.quotaKey == "" || g.store.Quotas(ctx, []string{n.quotaKey})[n.quotaKey].State() != domain.QuotaExhausted {
				return []*providerNode{n}, nil
			}
			break
		}
	}
	plan.quotas = g.quotaSamples(ctx, plan.nodes)
	return g.eligible(*plan, req, tried)
}

// 额度耗尽是硬限制，不能像临时冷却那样回退探测。已有会话在预警阶段仍保留原渠道。
func preferQuota(nodes []*providerNode, quota map[string]domain.SubscriptionQuota, preferred string) []*providerNode {
	if len(quota) == 0 || len(nodes) < 2 {
		return nodes
	}
	for _, n := range nodes {
		if preferred != "" && n.binding() == preferred {
			return nodes
		}
	}
	// eligible 总是返回独立切片。先选择未预警的渠道，满载后 admit 会重新计算剩余候选。
	for _, n := range nodes {
		if quota[n.quotaKey].State() != domain.QuotaWarning {
			return slices.DeleteFunc(nodes, func(n *providerNode) bool { return quota[n.quotaKey].State() == domain.QuotaWarning })
		}
	}
	return nodes
}

// ManagedGateway 为 Wire 提供推理和订阅管理的同一个实例。
type ManagedGateway interface {
	GatewayService
	QuotaManager
	DrainQuotaSnapshots(context.Context) error
}

type QuotaManager interface {
	SubscriptionQuotas(context.Context) (QuotaReport, error)
	RefreshQuota(context.Context, int64) error
	RefreshQuotas(context.Context) error
	RefreshQuotaBatch(context.Context, []int64, bool) (QuotaRefreshResult, error)
}

type QuotaReport struct {
	HistoryUnavailable bool           `json:"historyUnavailable,omitempty"`
	Accounts           []AccountQuota `json:"accounts"`
	MonitorOnly        bool           `json:"monitorOnly"`
	AutoRefresh        bool           `json:"autoRefresh"`
	WarningPercent     int            `json:"warningPercent"`
}

type AccountQuota struct {
	domain.SubscriptionQuota
	NeedsQuery   bool                      `json:"needsQuery,omitempty"`
	RetryAt      *time.Time                `json:"retryAt,omitempty"`
	LastKnown    *domain.SubscriptionQuota `json:"lastKnown,omitempty"`
	Channels     []int64                   `json:"channels"`
	QueryChannel int64                     `json:"queryChannel,omitempty"`
	State        string                    `json:"state"`
	ResumeAt     *time.Time                `json:"resumeAt,omitempty"`
}

func (g *gatewayService) subscriptionNodes() []*providerNode {
	var nodes []*providerNode
	for _, n := range g.routing().providers {
		if n.quotaKey != "" {
			nodes = append(nodes, n)
		}
	}
	slices.SortFunc(nodes, func(a, b *providerNode) int { return cmp.Compare(a.channelID, b.channelID) })
	return nodes
}

// SubscriptionQuotas 按账号去重，只对外返回渠道 ID，不暴露内部账号标识、密钥或响应原文。
func (g *gatewayService) SubscriptionQuotas(ctx context.Context) (QuotaReport, error) {
	if err := g.syncVersion(ctx); err != nil {
		return QuotaReport{}, err
	}
	cfg := g.settings()
	report := QuotaReport{
		Accounts:       []AccountQuota{},
		MonitorOnly:    cfg.QuotaMonitorOnly,
		AutoRefresh:    cfg.QuotaAutoRefresh,
		WarningPercent: domain.QuotaWarningPercent,
	}
	nodes := g.subscriptionNodes()
	samples := g.quotaSamples(ctx, nodes)
	history, err := g.quotaHistory(ctx, samples)
	if err != nil {
		g.logger.Warn("failed to load quota history", logger.Error(err))
		report.HistoryUnavailable = true
	}
	retries := g.store.QuotaRetries(ctx, slices.Collect(maps.Keys(samples)))
	now := time.Now()
	index := make(map[string]int)
	for _, n := range nodes {
		i, ok := index[n.quotaKey]
		if !ok {
			i = len(report.Accounts)
			index[n.quotaKey] = i
			live := samples[n.quotaKey]
			latest := live.Merge(history[n.quotaKey])
			q := latest.Current(now)
			account := AccountQuota{SubscriptionQuota: q, State: q.State()}
			if retry, ok := retries[n.quotaKey]; ok {
				account.RetryAt = &retry
			} else if !report.HistoryUnavailable {
				account.NeedsQuery = needsQuotaQuery(latest, now)
			}
			if latest.FiveHour != q.FiveHour || latest.SevenDay != q.SevenDay {
				old := domain.SubscriptionQuota{}
				if q.FiveHour == nil {
					old.FiveHour = latest.FiveHour
				}
				if q.SevenDay == nil {
					old.SevenDay = latest.SevenDay
				}
				account.LastKnown = &old
			}
			if resume := live.ResumeAt(); !cfg.QuotaMonitorOnly && !resume.IsZero() {
				account.ResumeAt = &resume
			}
			report.Accounts = append(report.Accounts, account)
		}
		row := &report.Accounts[i]
		row.Channels = append(row.Channels, n.channelID)
		if g.canQueryQuota(n) && (row.QueryChannel == 0 || !g.health.isAvailable(row.QueryChannel)) {
			row.QueryChannel = n.channelID
		}
	}
	for i := range report.Accounts {
		account := &report.Accounts[i]
		if account.QueryChannel == 0 || !g.health.isAvailable(account.QueryChannel) {
			account.NeedsQuery = false
		}
	}
	return report, ctx.Err()
}

func (g *gatewayService) RefreshQuota(ctx context.Context, id int64) error {
	if err := g.syncVersion(ctx); err != nil {
		return err
	}
	for _, n := range g.subscriptionNodes() {
		if n.channelID != id {
			continue
		}
		if !g.canQueryQuota(n) {
			return errs.New(errs.CodeInvalidParameter, "该渠道暂不支持主动查询额度")
		}
		return g.queryQuota(ctx, n)
	}
	return errs.ErrProviderNotFound
}
