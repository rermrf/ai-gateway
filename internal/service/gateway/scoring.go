package gateway

import (
	"context"

	"ai-gateway/internal/domain"
)

// recentScores 以渠道和实际共享账户中占用较高者作为该渠道的历史负载。
// 短、长窗口分别按候选池峰值归一化，同分时仍使用池的轮询顺序。
func recentScores(p *pool, nodes []*providerNode, active map[string]int, snapshot *domain.UsageSnapshot, cfg domain.SchedulingSettings) map[string]float64 {
	type windows struct{ short, long float64 }
	history := make(map[string]windows, len(nodes))
	var peak windows
	for _, n := range nodes {
		var u windows
		weight := float64(max(1, p.weights[n.name]))
		for _, b := range n.buckets {
			totals := snapshot.Usage[b.Key]
			u.short = max(u.short, totals.Hour.Weighted(cfg)/weight)
			u.long = max(u.long, totals.FiveHours.Weighted(cfg)/weight)
		}
		peak.short = max(peak.short, u.short)
		peak.long = max(peak.long, u.long)
		history[n.name] = u
	}
	scores := make(map[string]float64, len(nodes))
	for _, n := range nodes {
		h := history[n.name]
		score := 0.2 * rank(n, active, "least-utilization")
		if peak.short > 0 {
			score += 0.3 * h.short / peak.short
		}
		if peak.long > 0 {
			score += 0.5 * h.long / peak.long
		}
		scores[n.name] = score
	}
	return scores
}

func (g *gatewayService) scores(ctx context.Context, p *pool, nodes []*providerNode) map[string]float64 {
	strategy := p.group.Strategy
	switch strategy {
	case "least-usage", "least-connections", "least-utilization":
	default:
		return nil
	}
	active, err := g.store.Counts(ctx, bucketKeys(nodes))
	if err != nil {
		return nil
	}
	if strategy == "least-usage" {
		if snapshot := g.store.RecentUsage(ctx); snapshot != nil {
			return recentScores(p, nodes, active, snapshot, g.settings())
		}
	}
	result := make(map[string]float64, len(nodes))
	for _, n := range nodes {
		result[n.name] = rank(n, active, strategy)
	}
	return result
}
