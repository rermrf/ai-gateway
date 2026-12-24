package gateway

import (
	"context"
	"errors"
	"time"

	"ai-gateway/internal/domain"
	"ai-gateway/internal/errs"
	"ai-gateway/internal/pkg/logger"
	"ai-gateway/internal/pkg/metrics"
	"ai-gateway/internal/pkg/redislease"
	"ai-gateway/internal/repository/cache/scheduling"
)

type admission struct {
	node  *providerNode
	lease *redislease.Lease
	ctx   context.Context
}

type dispatchState struct {
	tried     map[string]bool
	temporary bool
}

// admissionError 将通用租约的资源名映射为网关错误，决定能否继续换渠道。
func admissionError(err error, meta domain.ScheduleMeta) error {
	var full *redislease.LimitError
	if !errors.As(err, &full) {
		return err
	}
	switch full.Key {
	case scheduling.User(meta.UserID):
		return errs.ErrUserConcurrencyLimit
	case scheduling.APIKey(meta.APIKeyID):
		return errs.ErrKeyConcurrencyLimit
	}
	if meta.Group != nil && full.Key == scheduling.ProviderGroup(meta.Group.ID) {
		return errs.ErrGroupConcurrencyLimit
	}
	return errs.ErrConcurrencyLimitExceeded
}

func requestLimitHit(err error) bool {
	return errors.Is(err, errs.ErrUserConcurrencyLimit) || errors.Is(err, errs.ErrKeyConcurrencyLimit) || errors.Is(err, errs.ErrGroupConcurrencyLimit)
}

// 用户和密钥均按全局 ID 计数。即使不限额也记录在途量，便于实时观测及下调上限。
func (g *gatewayService) requestBuckets(meta domain.ScheduleMeta) ([]redislease.Bucket, bool) {
	out := make([]redislease.Bucket, 0, 5)
	required := false
	add := func(key string, limit int) {
		if !g.scheduler.Concurrency.Enabled {
			limit = 0
		}
		required = required || limit > 0
		out = append(out, redislease.Bucket{Key: key, Limit: limit})
	}
	if meta.UserID > 0 {
		add(scheduling.User(meta.UserID), meta.Limits.User)
	}
	if meta.APIKeyID > 0 {
		add(scheduling.APIKey(meta.APIKeyID), meta.Limits.APIKey)
	}
	if meta.Group != nil {
		add(scheduling.ProviderGroup(meta.Group.ID), meta.Group.MaxConcurrency)
	}
	return out, required
}

func (g *gatewayService) admit(ctx context.Context, req *domain.ChatRequest, plan routePlan, state *dispatchState) (admission, error) {
	start := time.Now()
	defer func() { req.Scheduling.ScheduleMs += time.Since(start).Milliseconds() }()
	tried := state.tried
	common, required := g.requestBuckets(req.Scheduling)
	if required && !g.store.Available() {
		metrics.From(ctx).Admission("scheduler", "unavailable")
		return admission{}, errs.ErrSchedulerUnavailable
	}
	monitorOnly := g.settings().QuotaMonitorOnly
	a, strict := g.affinity(req, plan)
	if state.temporary {
		a = redislease.Affinity{}
	}
	var scores map[string]float64
	busy, unavailable := false, false
	conflicts := 0
	for {
		if err := ctx.Err(); err != nil {
			return admission{}, err
		}
		if a.Key != "" {
			expected, err := g.store.Lookup(ctx, a.Key)
			if err != nil {
				a = redislease.Affinity{}
			} else {
				a.Expected = expected
			}
		}
		preferred := redislease.BindingTarget(a.Expected)
		nodes, err := g.admissionCandidates(ctx, &plan, req, tried, preferred, monitorOnly)
		if err != nil {
			if unavailable {
				return admission{}, errs.ErrSchedulerUnavailable
			}
			if busy {
				return admission{}, errs.ErrConcurrencyLimitExceeded
			}
			return admission{}, err
		}
		// 只有未命中绑定时才读取负载快照，容量最终由原子租约决定。
		if plan.pool != nil && scores == nil {
			found := false
			for _, candidate := range nodes {
				if preferred != "" && candidate.binding() == preferred {
					found = true
					break
				}
			}
			if !found {
				scores = g.scores(ctx, plan.pool, nodes)
			}
		}
		nodes = preferQuota(nodes, plan.quotas, preferred)
		n, err := selectNode(plan, nodes, scores, preferred)
		if err != nil {
			return admission{}, err
		}
		hit := preferred != "" && preferred == n.binding()
		req.Scheduling.StickyHit = hit
		if a.Key != "" {
			a.Target = n.binding()
		}
		// 限制和统计使用同一份租约。common 留有两个位置给渠道及共享账号。
		buckets := append(common, n.buckets...)
		limited := required || n.limited()
		if (!g.store.Available() || unavailable) && !limited {
			metrics.From(ctx).Admission("scheduler", "bypass")
			return admission{node: n, ctx: ctx}, nil
		}
		if unavailable {
			tried[n.name] = true
			continue
		}
		callCtx, lease, err := g.store.Acquire(ctx, buckets, a)
		if err != nil {
			var full *redislease.LimitError
			if errors.As(err, &full) {
				scope := "channel"
				switch full.Key {
				case scheduling.User(req.Scheduling.UserID):
					scope = "user"
				case scheduling.APIKey(req.Scheduling.APIKeyID):
					scope = "key"
				default:
					if req.Scheduling.Group != nil && full.Key == scheduling.ProviderGroup(req.Scheduling.Group.ID) {
						scope = "group"
					} else if len(n.buckets) > 1 && full.Key == n.buckets[1].Key {
						scope = "shared"
					}
				}
				decision := "rejected"
				if scope == "channel" || scope == "shared" {
					decision = "full"
				}
				metrics.From(ctx).Admission(scope, decision)
			} else if !errors.Is(err, redislease.ErrBindingChanged) && ctx.Err() == nil {
				metrics.From(ctx).Admission("scheduler", "unavailable")
			}
			err = admissionError(err, req.Scheduling)
		}
		switch {
		case err == nil:
			// 等待 Redis 期间可能收到并发请求的隔离或冷却通知。
			if plan.pool != nil && !g.health.isAvailable(n.channelID) {
				g.release(lease)
				continue
			}
			if plan.pool == nil {
				if err := g.checkSingleNodeAvailability(n); err != nil {
					g.release(lease)
					return admission{}, err
				}
			}
			metrics.From(ctx).Admission("scheduler", "admitted")
			return admission{node: n, ctx: callCtx, lease: lease}, nil
		case ctx.Err() != nil:
			return admission{}, ctx.Err()
		case errors.Is(err, redislease.ErrInvalid):
			return admission{}, errs.ErrSchedulerUnavailable
		case errors.Is(err, redislease.ErrBindingChanged):
			plan.quotas = nil
			scores = nil
			conflicts++
			if conflicts > 4 {
				return admission{}, errs.ErrSchedulerUnavailable
			}
			continue
		case requestLimitHit(err):
			// 用户、密钥或分组满载时切换渠道也无法释放这些名额。
			// 仅分组沿用既有跳过计数，用户及 Key 拒绝不算满载渠道。
			if errors.Is(err, errs.ErrGroupConcurrencyLimit) {
				req.Scheduling.CapacitySkips++
			}
			return admission{}, err
		case errors.Is(err, errs.ErrConcurrencyLimitExceeded):
			if len(plan.nodes) == 1 {
				copyAdmissionRoute(req, n, plan.model)
			}
			busy = true
			req.Scheduling.CapacitySkips++
			if hit {
				if strict {
					copyAdmissionRoute(req, n, plan.model)
					return admission{}, err
				}
				// 暂时借用其他渠道，后续故障转移也不迁移原会话。
				state.temporary = true
				a = redislease.Affinity{}
			}
		default:
			if required {
				return admission{}, errs.ErrSchedulerUnavailable
			}
			if !limited {
				metrics.From(ctx).Admission("scheduler", "bypass")
				return admission{node: n, ctx: ctx}, nil
			}
			if len(plan.nodes) == 1 {
				copyAdmissionRoute(req, n, plan.model)
			}
			unavailable = true
			a = redislease.Affinity{}
			if hit && strict {
				return admission{}, errs.ErrSchedulerUnavailable
			}
		}
		tried[n.name] = true
	}
}

func copyAdmissionRoute(req *domain.ChatRequest, n *providerNode, model string) {
	req.ChannelID = n.channelID
	req.ChannelName = n.name
	req.ChannelFingerprint = n.fingerprint
	req.ChannelType = n.upstreamProtocol(req)
	req.Model = model
}

func (g *gatewayService) release(l *redislease.Lease) {
	if err := l.Release(); err != nil {
		g.logger.Warn("failed to release scheduler lease", logger.Error(err))
	}
}

func (g *gatewayService) confirm(ctx context.Context, l *redislease.Lease) {
	if err := l.Confirm(ctx); err != nil {
		g.logger.Warn("failed to confirm sticky session", logger.Error(err))
	}
}
