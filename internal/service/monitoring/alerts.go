package monitoring

import (
	"context"
	"sort"
	"time"

	store "ai-gateway/internal/repository/monitoring"
)

type Alerts struct {
	MetricsIssue string        `json:"metricsIssue,omitempty"`
	Rules        []store.Rule  `json:"rules"`
	Active       []store.Alert `json:"active"`
	Resolved     []store.Alert `json:"resolved"`
	StepSeconds  int           `json:"stepSeconds"`
	AsOf         time.Time     `json:"asOf"`
}

func (s *Service) Alerts(ctx context.Context, period string) (Alerts, error) {
	w, err := window(period)
	if err != nil {
		return Alerts{}, err
	}
	// 6 小时以内维持规则评估精度，长窗口限制查询的时间格数量。
	w.Step = 15 * time.Second
	if w.Duration > 24*time.Hour {
		w.Step = 5 * time.Minute
	} else if w.Duration > 6*time.Hour {
		w.Step = time.Minute
	}
	out := Alerts{AsOf: w.End, StepSeconds: int(w.Step.Seconds())}
	done := make(chan struct{})
	go func() {
		defer close(done)
		rules, active, e := s.store.Rules(ctx)
		s.report(ctx, "prometheus_rules", e)
		out.Rules, out.Active = rules, active
		out.MetricsIssue = metricsIssue(e)
	}()
	history, err := s.store.FiringHistory(ctx, w)
	s.report(ctx, "prometheus_alerts", err)
	<-done
	if err == nil && out.Rules != nil {
		out.Resolved = resolvedAlerts(w, history, out.Rules, out.Active)
	}
	return out, ctx.Err()
}

// 规则接口只保留当前状态。用历史 firing 样本重建连续区间，排除仍在触发、
// 已被移除和评估异常的规则。恢复时刻取最后一个有样本的时间格末端。
func resolvedAlerts(w store.Window, history []store.FiringSeries, rules []store.Rule, active []store.Alert) []store.Alert {
	healthy := map[string]bool{}
	for _, r := range rules {
		healthy[r.Name] = r.Health == "ok"
	}
	type identity struct {
		name   string
		target store.Target
	}
	current := map[identity]time.Time{}
	for _, a := range active {
		if a.State == "firing" {
			current[identity{a.Name, a.Target}] = a.Since
		}
	}
	resolved := []store.Alert{}
	for _, line := range history {
		if !healthy[line.Name] {
			continue
		}
		started, ongoing := current[identity{line.Name, line.Target}]
		for i := 0; i < len(line.Times); {
			begin := line.Times[i].Add(-w.Step)
			i++
			for i < len(line.Times) && line.Times[i].Sub(line.Times[i-1]) <= w.Step {
				i++
			}
			end := line.Times[i-1]
			if ongoing && !end.Before(started) {
				continue
			}
			resolved = append(resolved, store.Alert{Name: line.Name, Target: line.Target, Severity: line.Severity, State: "resolved", Since: begin, Until: &end, Clipped: !begin.After(w.Start())})
		}
	}
	sort.Slice(resolved, func(i, j int) bool { return resolved[i].Until.After(*resolved[j].Until) })
	return resolved
}
