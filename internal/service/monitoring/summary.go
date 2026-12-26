package monitoring

import (
	"context"
	"sync"
	"time"

	store "ai-gateway/internal/repository/monitoring"
	"ai-gateway/internal/service/gateway"
	"ai-gateway/internal/service/traffic"
)

type Live struct {
	AsOf     time.Time `json:"asOf"`
	RPM      *int64    `json:"rpm"`
	InFlight *int      `json:"inFlight"`
	Input    *float64  `json:"input"`
	Output   *float64  `json:"output"`
}

// 实时卡片独立刷新，避免每次轮询都重复读取多天的历史。
func (s *Service) Live(ctx context.Context) Live {
	out := Live{AsOf: time.Now()}
	var wg sync.WaitGroup
	if r, ok := s.gw.(traffic.Reporter); ok {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if v := r.GlobalRPM(ctx); v.Available {
				out.RPM = v.RPM
			}
		}()
	}
	if r, ok := s.gw.(gateway.LoadReporter); ok {
		wg.Add(1)
		go func() {
			defer wg.Done()
			loads, err := r.ChannelLoads(ctx)
			if err != nil {
				s.report(ctx, "scheduler", err)
				return
			}
			n := 0
			for _, l := range loads {
				n += l.InFlight
			}
			out.InFlight = &n
		}()
	}
	values, err := s.store.MinuteTokens(ctx, out.AsOf)
	s.report(ctx, "prometheus", err)
	for _, v := range values {
		switch v.Event {
		case "input":
			out.Input = &v.Value
		case "output":
			out.Output = &v.Value
		}
	}
	wg.Wait()
	return out
}

type Summary struct {
	MetricsIssue string             `json:"metricsIssue,omitempty"`
	AsOf         time.Time          `json:"asOf"`
	Totals       map[string]float64 `json:"totals"`
	Trend        []Point            `json:"trend"`
	StepSeconds  int                `json:"stepSeconds"`
}

func points(w store.Window, samples []store.Sample, id int64) []Point {
	rows := make([]Point, 0, int(w.Duration/w.Step))
	for t := w.Start().Add(w.Step); !t.After(w.End); t = t.Add(w.Step) {
		rows = append(rows, Point{t.UnixMilli(), map[string]float64{}})
	}
	for _, v := range samples {
		i := int((v.At-w.Start().Unix())/int64(w.Step.Seconds())) - 1
		if v.Channel == id && i >= 0 && i < len(rows) {
			rows[i].Stats[v.Event] = v.Value
		}
	}
	return rows
}

func (s *Service) Summary(ctx context.Context, period string) (Summary, error) {
	w, err := window(period)
	if err != nil {
		return Summary{}, err
	}
	out := Summary{AsOf: w.End, StepSeconds: int(w.Step.Seconds())}
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		samples, e := s.store.Online(ctx, w, true)
		out.MetricsIssue = metricsIssue(e)
		s.report(ctx, "prometheus", e)
		if e == nil {
			out.Trend = points(w, samples, 0)
		}
	}()
	values, err := s.store.Online(ctx, w, false)
	s.report(ctx, "prometheus", err)
	if err == nil {
		out.Totals = make(map[string]float64)
		for _, v := range values {
			out.Totals[v.Event] = v.Value
		}
	}
	wg.Wait()
	if err != nil {
		out.MetricsIssue = metricsIssue(err)
	}
	return out, ctx.Err()
}
