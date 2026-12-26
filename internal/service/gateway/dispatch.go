package gateway

import (
	"context"
	"errors"
	"time"

	"go.opentelemetry.io/otel/trace"

	"ai-gateway/internal/domain"
	"ai-gateway/internal/errs"
	"ai-gateway/internal/pkg/loadbalancer"
	"ai-gateway/internal/pkg/logger"
	"ai-gateway/internal/pkg/metrics"
	"ai-gateway/internal/pkg/redislease"
	"ai-gateway/internal/pkg/tracing"
)

type execution struct {
	response *domain.ChatResponse
	stream   <-chan domain.StreamDelta
}

// dispatch 同时处理普通请求、SSE 和 WebSocket 的单轮请求。容量扫描不消耗上游尝试次数。
func (g *gatewayService) dispatch(ctx context.Context, req *domain.ChatRequest, stream bool) (execution, error) {
	// 每轮只记一次，包含准入拒绝与上游失败。重试、切换渠道和流式数据块不重复计数。
	if req.ResponseOperation != domain.CountResponseTokens {
		g.RecordRequest(ctx, req.Scheduling.UserID)
		defer func() { metrics.From(ctx).Scheduled(time.Duration(req.Scheduling.ScheduleMs) * time.Millisecond) }()
	}
	start := time.Now()
	routeCtx, routeSpan := tracing.Start(ctx, "gateway.route")
	if err := g.syncVersion(routeCtx); err != nil {
		tracing.Finish(routeSpan, err)
		return execution{}, err
	}
	plan, err := g.resolveRoute(routeCtx, req)
	tracing.Finish(routeSpan, err)
	if err == nil && g.rates != nil && req.Scheduling.UserID > 0 && req.ResponseOperation != domain.CountResponseTokens {
		// 路由决定实际计费模型。所有故障转移和后续异步结算共用这份不可变快照。
		multiplier := 1.0
		if group := req.Scheduling.Group; group != nil {
			multiplier = group.PriceMultiplier
		}
		if !domain.ValidPriceMultiplier(multiplier) {
			return execution{}, errs.New(errs.CodeInternalError, "分组计费配置无效")
		}
		priceCtx, priceSpan := tracing.Start(ctx, "gateway.pricing")
		rate, priceErr := g.rates.Resolve(priceCtx, plan.model)
		tracing.Finish(priceSpan, priceErr)
		if priceErr != nil {
			g.logger.Error("cannot resolve request pricing", logger.Error(priceErr))
			return execution{}, errs.New(errs.CodeInternalError, "暂时无法获取模型价格")
		}
		req.Scheduling.Pricing = domain.NewPriceSnapshot(rate, multiplier, g.toolPrices)
	}
	req.Scheduling.ScheduleMs = time.Since(start).Milliseconds()
	if err != nil {
		return execution{}, err
	}
	var lb loadbalancer.LoadBalancer[*providerNode]
	if plan.pool != nil {
		lb = plan.pool.balancer
	}
	state := dispatchState{tried: make(map[string]bool)}
	base := *req
	var lastErr error
	for i := 0; i < maxLBFailoverAttempts; i++ {
		admitCtx, admitSpan := tracing.Start(ctx, "gateway.admission")
		slot, err := g.admit(admitCtx, &base, plan, &state)
		tracing.Finish(admitSpan, err)
		req.Scheduling = base.Scheduling
		if err != nil {
			if lastErr != nil && ctx.Err() == nil && !requestLimitHit(err) && !errors.Is(err, errs.ErrSchedulerUnavailable) {
				return execution{}, lastErr
			}
			req.Scheduling.LocalReject = true
			copyRouteMeta(req, &base)
			return execution{}, err
		}
		// 保留渠道租约的取消信号。上游调用与准入是同一轮生成下的独立阶段。
		if admitSpan.SpanContext().IsValid() {
			slot.ctx = trace.ContextWithSpan(slot.ctx, trace.SpanFromContext(ctx))
		}
		base.Scheduling.Failovers = i
		base.Scheduling.SubscriptionKey = slot.node.quotaKey
		if req.Scheduling.Pricing != nil {
			// 分组报价在所有尝试间保持不变，账号和采购倍率取最终渠道。
			price := *req.Scheduling.Pricing
			price.CostMultiplier = slot.node.costMultiplier
			price.SubscriptionKey = slot.node.quotaKey
			base.Scheduling.Pricing = &price
		}
		base.Scheduling.SharedKey = ""
		if len(slot.node.buckets) > 1 {
			base.Scheduling.SharedKey = slot.node.buckets[1].Key
		}
		attempt := cloneChatRequestForAttempt(&base)
		result, err, started := g.executeAttempt(ctx, slot, &attempt, plan.model, stream)
		attempt.Scheduling = base.Scheduling
		req.Scheduling = attempt.Scheduling
		copyRouteMeta(req, &attempt)
		if !started || errors.Is(err, errs.ErrSchedulerUnavailable) {
			req.Scheduling.LocalReject = !started
			return execution{}, err
		}
		if err == nil {
			g.recordOutcome(slot.node, plan.model, lb, nil, false)
			g.observeCodex(ctx, &attempt)
			g.observeClaudePrefix(&attempt, slot.node)
			*req = attempt
			return result, nil
		}
		if req.ResponseOperation == domain.CreateResponse {
			slot.node.recordModelRejection(ctx, plan.model, start.UTC(), err)
		}
		lastErr = err
		canRetry := g.recordOutcome(slot.node, plan.model, lb, err, requiresSingleExecution(&attempt))
		if lb == nil || !canRetry || ctx.Err() != nil {
			break
		}
		state.tried[slot.node.name] = true
	}
	return execution{}, lastErr
}

// executeAttempt 在转交流式执行权之前负责释放名额，覆盖转换失败、建流失败和 panic。
func (g *gatewayService) executeAttempt(ctx context.Context, slot admission, req *domain.ChatRequest, model string, stream bool) (result execution, err error, started bool) {
	defer func() {
		if result.stream == nil {
			g.release(slot.lease)
		}
	}()
	_, convertSpan := tracing.Start(ctx, "gateway.convert")
	err = g.prepareNodeRequest(req, slot.node, model)
	tracing.Finish(convertSpan, err)
	if err != nil {
		return result, err, false
	}
	g.prepareCodex(slot.ctx, req, slot.node)
	if stream {
		result.stream, err = g.timedStream(ctx, slot, req)
	} else {
		result.response, err = g.executeChat(slot.ctx, slot.node, req)
		if err == nil {
			g.confirm(slot.ctx, slot.lease)
		}
	}
	if err != nil && errors.Is(context.Cause(slot.ctx), redislease.ErrLost) {
		return execution{}, errs.ErrSchedulerUnavailable, true
	}
	return result, err, true
}
