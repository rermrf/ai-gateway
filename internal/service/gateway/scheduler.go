package gateway

import (
	"context"
	"math"
	"sync/atomic"
	"time"

	"ai-gateway/internal/domain"
	"ai-gateway/internal/errs"
	"ai-gateway/internal/pkg/loadbalancer"
	"ai-gateway/internal/repository/cache/scheduling"
)

type pool struct {
	tieCursor atomic.Uint64
	weights   map[string]int
	group     domain.LoadBalanceGroup
	balancer  loadbalancer.LoadBalancer[*providerNode]
}

type routePlan struct {
	quotas map[string]domain.SubscriptionQuota
	model  string
	nodes  []*providerNode
	pool   *pool
	prefix bool
}

// eligible 返回当前允许的成员。固定路由保留原有的单渠道冷却探测行为。
func (g *gatewayService) eligible(plan routePlan, req *domain.ChatRequest, skip map[string]bool) ([]*providerNode, error) {
	var available []*providerNode
	var cooling *providerNode
	var denied error
	isolated := false
	var resume time.Time
	var modelResume time.Time
	for _, n := range plan.nodes {
		if skip[n.name] {
			continue
		}
		if !n.allowsClient(req) {
			denied = officialClientRequiredError(n.providerType)
			continue
		}
		if at := plan.quotas[n.quotaKey].ResumeAt(); !at.IsZero() {
			if resume.IsZero() || at.Before(resume) {
				resume = at
			}
			continue
		}
		if value, ok := n.modelLimits.Load(plan.model); ok {
			until := value.(time.Time)
			if time.Now().Before(until) {
				if modelResume.IsZero() || until.Before(modelResume) {
					modelResume = until
				}
				continue
			}
			n.modelLimits.CompareAndDelete(plan.model, until)
		}
		_, blocked, cold := g.health.status(n.channelID)
		switch {
		case blocked:
			isolated = true
		case cold && (plan.pool != nil || plan.prefix):
			if cooling == nil {
				cooling = n
			}
		default:
			available = append(available, n)
		}
	}
	if len(available) > 0 {
		return available, nil
	}
	if cooling != nil {
		if plan.prefix {
			return []*providerNode{cooling}, nil
		}
		return nil, errs.ErrRateLimited
	}
	if !modelResume.IsZero() && (resume.IsZero() || modelResume.Before(resume)) {
		return nil, &errs.QuotaPause{ResumeAt: modelResume, ModelOnly: true}
	}
	if !resume.IsZero() {
		return nil, &errs.QuotaPause{ResumeAt: resume}
	}
	if isolated {
		return nil, errs.ErrProviderUnavailable
	}
	if denied != nil {
		return nil, denied
	}
	return nil, errs.ErrProviderUnavailable
}

func (n *providerNode) limited() bool {
	for _, b := range n.buckets {
		if b.Limit > 0 {
			return true
		}
	}
	return false
}

// 最低使用率以渠道和共享组中更拥挤的一项为准。没有上限时按当前并发分流。
func rank(n *providerNode, usage map[string]int, strategy string) float64 {
	inflight := usage[scheduling.Channel(n.channelID)]
	if strategy == "least-connections" {
		return float64(inflight)
	}
	if !n.limited() {
		return float64(inflight) / float64(inflight+1)
	}
	var score float64
	for _, b := range n.buckets {
		if b.Limit > 0 {
			score = max(score, float64(usage[b.Key])/float64(b.Limit))
		}
	}
	return score
}

func selectNode(plan routePlan, nodes []*providerNode, scores map[string]float64, preferred string) (*providerNode, error) {
	candidates := make(map[string]bool, len(nodes))
	var tied []*providerNode
	best := math.Inf(1)
	for _, n := range nodes {
		if preferred != "" && preferred == n.binding() {
			return n, nil
		}
		if scores == nil {
			candidates[n.name] = true
			continue
		}
		score := scores[n.name]
		if score < best {
			best = score
			tied = tied[:0]
		}
		if score == best {
			tied = append(tied, n)
		}
	}
	if plan.pool == nil {
		return nodes[0], nil
	}
	// 只在同分节点内轮询。若按全部成员推进游标，排在繁忙节点之后的第一个空闲节点会被反复选中。
	if scores == nil && plan.pool.group.Strategy == "round-robin" {
		tied = nodes
	}
	if len(tied) > 0 {
		idx := (plan.pool.tieCursor.Add(1) - 1) % uint64(len(tied))
		return tied[idx], nil
	}
	n, err := plan.pool.balancer.SelectIf(func(n *providerNode) bool { return candidates[n.name] })
	if err != nil {
		return nil, errs.ErrProviderUnavailable
	}
	return n, nil
}

func (g *gatewayService) selectProvider(model string) (*providerNode, string, error) {
	plan, err := g.resolveRoute(context.Background(), &domain.ChatRequest{Model: model})
	if err != nil {
		return nil, "", err
	}
	nodes, err := g.eligible(plan, nil, nil)
	if err != nil {
		return nil, "", err
	}
	n, err := selectNode(plan, nodes, nil, "")
	return n, plan.model, err
}
