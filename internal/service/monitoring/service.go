// Package monitoring 聚合渠道历史指标、调度快照和已入库请求。各数据源可以独立降级。
package monitoring

import (
	"context"
	"errors"
	"sync"
	"time"

	"ai-gateway/internal/domain"
	"ai-gateway/internal/errs"
	"ai-gateway/internal/pkg/logger"
	"ai-gateway/internal/pkg/metrics"
	store "ai-gateway/internal/repository/monitoring"
	"ai-gateway/internal/service/gateway"
	"ai-gateway/internal/service/provider"
)

type Service struct {
	providers provider.Service
	gw        gateway.GatewayService
	store     *store.Store
	meter     *metrics.Meter
	log       logger.Logger
}

func NewService(p provider.Service, g gateway.GatewayService, s *store.Store, m *metrics.Meter, l logger.Logger) *Service {
	return &Service{p, g, s, m, l.With(logger.String("service", "monitoring"))}
}

type Channel struct {
	ID            int64              `json:"id"`
	Name          string             `json:"name"`
	Provider      string             `json:"provider"`
	OAuth         bool               `json:"oauth"`
	ExpiresAt     *time.Time         `json:"expiresAt,omitempty"`
	RefreshedAt   *time.Time         `json:"refreshedAt,omitempty"`
	RetryAt       *time.Time         `json:"retryAt,omitempty"`
	State         string             `json:"state"`
	CooldownUntil *time.Time         `json:"cooldownUntil,omitempty"`
	Load          *Capacity          `json:"load,omitempty"`
	Tracked       bool               `json:"tracked"`
	Stats         map[string]float64 `json:"stats,omitempty"`
}

type Capacity struct {
	InFlight       int    `json:"inFlight"`
	Limit          int    `json:"limit"`
	SharedInFlight int    `json:"sharedInFlight"`
	SharedLimit    int    `json:"sharedLimit"`
	Sessions       int    `json:"sessions"`
	Quota          string `json:"quota,omitempty"`
}

type Overview struct {
	MetricsIssue     string    `json:"metricsIssue,omitempty"`
	Channels         []Channel `json:"channels"`
	AsOf             time.Time `json:"asOf"`
	MetricsAvailable bool      `json:"metricsAvailable"`
	LoadAvailable    bool      `json:"loadAvailable"`
}

func window(period string) (store.Window, error) {
	w := store.Window{End: time.Now().Truncate(time.Second)}
	switch period {
	case "15m":
		w.Duration, w.Step = 15*time.Minute, time.Minute
	case "1h":
		w.Duration, w.Step = time.Hour, 3*time.Minute
	case "6h":
		w.Duration, w.Step = 6*time.Hour, 15*time.Minute
	case "24h":
		w.Duration, w.Step = 24*time.Hour, time.Hour
	case "7d":
		w.Duration, w.Step = 7*24*time.Hour, 6*time.Hour
	default:
		return w, errs.ErrInvalidParameter
	}
	return w, nil
}

func (s *Service) report(ctx context.Context, source string, err error) {
	if err != nil && !errors.Is(err, store.ErrDisabled) && ctx.Err() == nil {
		s.log.Warn("monitoring query failed", logger.String("source", source), logger.Error(err))
	}
}

func (s *Service) Overview(ctx context.Context, period string) (Overview, error) {
	w, err := window(period)
	if err != nil {
		return Overview{}, err
	}
	list, err := s.providers.List(ctx)
	if err != nil {
		return Overview{}, err
	}
	out := Overview{AsOf: w.End, Channels: make([]Channel, 0, len(list))}
	if len(list) == 0 {
		return out, nil
	}
	// 预留返回部分结果的时间，调度或监控超时不影响其他查询。
	readCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	var loads map[int64]gateway.ChannelLoad
	var samples []store.Sample
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		if reporter, ok := s.gw.(gateway.LoadReporter); ok {
			var e error
			loads, e = reporter.ChannelLoads(readCtx)
			out.LoadAvailable = e == nil
			s.report(ctx, "scheduler", e)
		}
	}()
	go func() {
		defer wg.Done()
		var e error
		samples, e = s.store.Quality(readCtx, w, 0)
		out.MetricsAvailable = e == nil
		out.MetricsIssue = metricsIssue(e)
		s.report(ctx, "prometheus", e)
	}()
	wg.Wait()
	var health map[int64]gateway.ChannelHealth
	if reporter, ok := s.gw.(gateway.HealthReporter); ok {
		health = reporter.ChannelHealthMap()
	}
	stats := make(map[int64]map[string]float64)
	for _, v := range samples {
		if stats[v.Channel] == nil {
			stats[v.Channel] = make(map[string]float64)
		}
		stats[v.Channel][v.Event] = v.Value
	}
	for _, p := range list {
		l, loaded := loads[p.ID]
		h := health[p.ID]
		row := Channel{ID: p.ID, Name: p.Name, Provider: p.Type, OAuth: p.IsOAuth(), CooldownUntil: h.CooldownUntil,
			Tracked: s.meter.TracksChannel(p.ID), Stats: stats[p.ID]}
		if loaded && out.LoadAvailable {
			row.Load = &Capacity{l.InFlight, l.Limit, l.SharedInFlight, l.SharedLimit, l.Sessions, l.QuotaState}
		}
		if p.OAuth != nil {
			row.RefreshedAt, row.RetryAt = p.OAuth.LastRefreshedAt, p.OAuth.NextRefreshAfter
			if p.OAuth.ExpiresAt != nil && !p.OAuth.ExpiresAt.IsZero() {
				row.ExpiresAt = p.OAuth.ExpiresAt
			}
		}
		switch {
		case !p.Enabled:
			row.State = "disabled"
		case h.Isolated || (p.OAuth != nil && p.OAuth.Status == domain.OAuthStatusError):
			row.State = "isolated"
		case p.IsOAuth() && p.OAuth == nil:
			row.State = "unknown"
		case p.IsOAuth() && p.OAuth.Status == domain.OAuthStatusExpired:
			row.State = "expired"
		case p.IsOAuth() && !p.OAuth.Connected:
			row.State = "unbound"
		case h.CooldownUntil != nil && h.CooldownUntil.After(w.End):
			row.State = "cooling"
		case !out.LoadAvailable:
			row.State = "unknown"
		case !loaded:
			row.State = "inactive"
		case l.QuotaState == domain.QuotaExhausted:
			row.State = "exhausted"
		case (l.Limit > 0 && l.InFlight >= l.Limit) || (l.SharedLimit > 0 && l.SharedInFlight >= l.SharedLimit):
			row.State = "full"
		case l.QuotaState == domain.QuotaWarning:
			row.State = "warning"
		default:
			row.State = "ready"
		}
		out.Channels = append(out.Channels, row)
	}
	return out, ctx.Err()
}

func (s *Service) Models(ctx context.Context, period string) ([]domain.ModelPerformance, error) {
	w, err := window(period)
	if err != nil {
		return nil, err
	}
	return s.store.Models(ctx, w)
}

type Point struct {
	At    int64              `json:"at"`
	Stats map[string]float64 `json:"stats"`
}

type Detail struct {
	MetricsIssue string                  `json:"metricsIssue,omitempty"`
	LogsDisabled bool                    `json:"logsDisabled,omitempty"`
	Trend        []Point                 `json:"trend"`
	Attempts     []store.Event           `json:"attempts"`
	Refreshes    []store.Event           `json:"refreshes"`
	Requests     []domain.ChannelRequest `json:"requests"`
	Quota        *gateway.AccountQuota   `json:"quota,omitempty"`
	MonitorOnly  bool                    `json:"monitorOnly"`
}

func (s *Service) Detail(ctx context.Context, id int64, period string) (Detail, error) {
	w, err := window(period)
	if err != nil || id <= 0 {
		return Detail{}, errs.ErrInvalidParameter
	}
	p, err := s.providers.GetByID(ctx, id)
	if err != nil {
		return Detail{}, err
	}
	if p == nil {
		return Detail{}, errs.ErrProviderNotFound
	}
	readCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	var out Detail
	var wg sync.WaitGroup
	run := func(source string, read func() error) {
		wg.Add(1)
		go func() { defer wg.Done(); s.report(ctx, source, read()) }()
	}
	run("prometheus", func() error {
		samples, e := s.store.Quality(readCtx, w, id)
		out.MetricsIssue = metricsIssue(e)
		if e != nil {
			return e
		}
		out.Trend = points(w, samples, id)
		return nil
	})
	run("loki", func() error {
		var e error
		out.Attempts, e = s.store.Events(readCtx, w, id, false)
		out.LogsDisabled = errors.Is(e, store.ErrDisabled)
		return e
	})
	if p.IsOAuth() {
		run("oauth", func() error {
			var e error
			out.Refreshes, e = s.store.Events(readCtx, w, id, true)
			return e
		})
		if manager, ok := s.gw.(gateway.QuotaManager); ok {
			run("quota", func() error {
				report, e := manager.SubscriptionQuotas(readCtx)
				if e != nil {
					return e
				}
				out.MonitorOnly = report.MonitorOnly
				for _, q := range report.Accounts {
					for _, channel := range q.Channels {
						if channel == id {
							out.Quota = &q
							return nil
						}
					}
				}
				return nil
			})
		}
	}
	run("usage", func() error {
		rows, e := s.store.Requests(readCtx, w, id)
		if e == nil {
			out.Requests = rows
		}
		return e
	})
	wg.Wait()
	return out, ctx.Err()
}

func metricsIssue(err error) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, store.ErrDisabled):
		return "disabled"
	case errors.Is(err, store.ErrTimeout):
		return "timeout"
	case errors.Is(err, store.ErrConnect):
		return "connection"
	default:
		return "unavailable"
	}
}
