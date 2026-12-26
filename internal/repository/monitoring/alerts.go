package monitoring

import (
	"context"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"time"
)

// Rule 不包含表达式、原始错误或规则文件路径。
type Rule struct {
	Name           string    `json:"name"`
	Summary        string    `json:"summary"`
	Severity       string    `json:"severity"`
	State          string    `json:"state"`
	Health         string    `json:"health"`
	HoldSeconds    float64   `json:"holdSeconds"`
	LastEvaluation time.Time `json:"lastEvaluation"`
}

type Alert struct {
	Name     string     `json:"name"`
	State    string     `json:"state"`
	Severity string     `json:"severity"`
	Target   Target     `json:"target"`
	Since    time.Time  `json:"since"`
	Until    *time.Time `json:"until,omitempty"`
	Clipped  bool       `json:"clipped,omitempty"`
}

type Target struct {
	Instance string `json:"instance,omitempty"`
	Provider string `json:"provider,omitempty"`
	Channel  string `json:"channel,omitempty"`
	Task     string `json:"task,omitempty"`
	Source   string `json:"source,omitempty"`
	System   string `json:"system,omitempty"`
}

var ruleName = regexp.MustCompile(`^AIGateway[A-Za-z0-9]{1,80}$`)

func (s *Store) Rules(ctx context.Context) ([]Rule, []Alert, error) {
	var res struct {
		Status string
		Data   struct {
			Groups []struct {
				Name  string
				Rules []struct {
					Name, State, Health, Type string
					LastEvaluation            time.Time
					Duration                  float64
					Annotations               struct{ Summary string }
					Labels                    struct{ Severity string }
					Alerts                    []struct {
						State    string
						ActiveAt time.Time
						Labels   struct {
							Target
							Job string
						}
					}
				}
			}
		}
	}
	params := url.Values{"type": {"alert"}, "rule_group[]": {"ai-gateway"}}
	if err := s.get(ctx, s.prom, "/api/v1/rules", params, &res); err != nil {
		return nil, nil, err
	}
	if res.Status != "success" {
		return nil, nil, errUnavailable
	}
	rules := []Rule{}
	active := []Alert{}
	for _, g := range res.Data.Groups {
		if g.Name != "ai-gateway" {
			continue
		}
		for _, r := range g.Rules {
			if r.Type != "alerting" || !ruleName.MatchString(r.Name) {
				continue
			}
			if r.State != "inactive" && r.State != "pending" && r.State != "firing" {
				return nil, nil, errUnavailable
			}
			rules = append(rules, Rule{Name: r.Name, Summary: r.Annotations.Summary, Severity: r.Labels.Severity, State: r.State, Health: r.Health, HoldSeconds: r.Duration, LastEvaluation: r.LastEvaluation})
			for _, a := range r.Alerts {
				if a.Labels.Job != "ai-gateway" || (a.State != "firing" && a.State != "pending") {
					continue
				}
				active = append(active, Alert{Name: r.Name, State: a.State, Severity: r.Labels.Severity, Target: a.Labels.Target, Since: a.ActiveAt})
			}
		}
	}
	return rules, active, nil
}

type FiringSeries struct {
	Name, Severity string
	Target         Target
	Times          []time.Time
}

// 每个时间格内只要出现过 firing 就保留，避免长窗口稀疏采样漏掉短告警。
func (s *Store) FiringHistory(ctx context.Context, w Window) ([]FiringSeries, error) {
	seconds := strconv.Itoa(int(w.Step.Seconds()))
	params := url.Values{
		"query": {fmt.Sprintf(`max_over_time(ALERTS{job="ai-gateway",alertname=~"AIGateway.+",alertstate="firing"}[%ss])`, seconds)},
		"start": {strconv.FormatInt(w.Start().Add(w.Step).Unix(), 10)},
		"end":   {strconv.FormatInt(w.End.Unix(), 10)}, "step": {seconds}, "timeout": {"3s"},
	}
	var res struct {
		Status string
		Data   struct {
			ResultType string
			Result     []struct {
				Metric struct {
					Target
					Alertname, Severity string
				}
				Values [][]any
			}
		}
	}
	if err := s.get(ctx, s.prom, "/api/v1/query_range", params, &res); err != nil {
		return nil, err
	}
	if res.Status != "success" || res.Data.ResultType != "matrix" {
		return nil, errUnavailable
	}
	var series []FiringSeries
	for _, r := range res.Data.Result {
		if !ruleName.MatchString(r.Metric.Alertname) {
			continue
		}
		line := FiringSeries{Name: r.Metric.Alertname, Severity: r.Metric.Severity, Target: r.Metric.Target}
		for _, pair := range r.Values {
			if len(pair) != 2 || pair[1] != "1" {
				return nil, errUnavailable
			}
			ts, ok := pair[0].(float64)
			if !ok {
				return nil, errUnavailable
			}
			line.Times = append(line.Times, time.Unix(int64(ts), 0).UTC())
		}
		series = append(series, line)
	}
	return series, nil
}
