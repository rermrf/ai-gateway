package monitoring

import (
	"context"
	"errors"
	"strconv"
	"time"

	"ai-gateway/internal/errs"
	store "ai-gateway/internal/repository/monitoring"
)

type Traces struct {
	Disabled  bool               `json:"disabled,omitempty"`
	Available bool               `json:"available"`
	Rows      []store.Generation `json:"rows"`
}

type TraceDetail struct {
	Disabled  bool            `json:"disabled,omitempty"`
	Available bool            `json:"available"`
	Timeline  *store.Timeline `json:"timeline"`
}

func (s *Service) Traces(ctx context.Context, period, execution, filter, bucketEnd string) (Traces, error) {
	w, err := window(period)
	if err != nil {
		return Traces{}, err
	}
	if bucketEnd != "" {
		ts, e := strconv.ParseInt(bucketEnd, 10, 64)
		if e != nil || ts <= w.End.Add(-7*24*time.Hour).Unix() || ts > w.End.Unix() {
			return Traces{}, errs.ErrInvalidParameter
		}
		w.Duration = w.Step
		w.End = time.Unix(ts, 0)
	}
	rows, err := s.store.Generations(ctx, w, execution, filter)
	if errors.Is(err, errs.ErrInvalidParameter) {
		return Traces{}, err
	}
	s.report(ctx, "tempo", err)
	return Traces{Disabled: errors.Is(err, store.ErrDisabled), Available: err == nil, Rows: rows}, ctx.Err()
}

func (s *Service) Trace(ctx context.Context, id, execution string) (TraceDetail, error) {
	timeline, err := s.store.Timeline(ctx, id, execution)
	if errors.Is(err, errs.ErrInvalidParameter) {
		return TraceDetail{}, err
	}
	s.report(ctx, "tempo", err)
	return TraceDetail{Disabled: errors.Is(err, store.ErrDisabled), Available: err == nil, Timeline: timeline}, ctx.Err()
}
