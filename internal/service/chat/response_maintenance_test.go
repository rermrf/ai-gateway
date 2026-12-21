package chat

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"ai-gateway/config"
	"ai-gateway/internal/domain"
	"ai-gateway/internal/errs"
	"ai-gateway/internal/pkg/logger"
	"ai-gateway/internal/repository"
	"ai-gateway/internal/service/gateway"
)

type maintenanceRefs struct {
	repository.ResponseRefRepository
	batch   int
	lease   time.Duration
	rows    []domain.ResponseRef
	failure error
}

func (r *maintenanceRefs) Lease(_ context.Context, _ time.Time, limit int, lease time.Duration) ([]domain.ResponseRef, error) {
	r.batch, r.lease = limit, lease
	return r.rows, r.failure
}

type pollGateway struct {
	gateway.GatewayService
	finished chan string
}

func (g pollGateway) ResponseAction(ctx context.Context, ref domain.ResponseRef, _ domain.ResponseAction) (*domain.ChatResponse, error) {
	switch ref.ResponseID {
	case "panic":
		panic("simulated provider panic")
	case "slow":
		<-ctx.Done()
		return nil, ctx.Err()
	case "failed":
		return nil, errs.ErrProviderError
	default:
		g.finished <- ref.ResponseID
		return &domain.ChatResponse{Status: "in_progress"}, nil
	}
}

func TestPollPendingResponses(t *testing.T) {
	cfg := config.DefaultConfig().Responses
	cfg.BatchSize = 4
	cfg.LeaseDuration = time.Minute
	cfg.QueryTimeout = 40 * time.Millisecond
	gw := pollGateway{finished: make(chan string, 1)}
	refs := &maintenanceRefs{rows: []domain.ResponseRef{
		{ResponseID: "panic", Pending: true}, {ResponseID: "slow", Pending: true},
		{ResponseID: "failed", Pending: true}, {ResponseID: "healthy", Pending: true},
	}}
	svc := NewPersistentService(gw, nil, nil, logger.NewNopLogger(), refs, cfg)
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	err := svc.PollPendingResponses(ctx)
	require.NoError(t, ctx.Err())
	require.Equal(t, 4, refs.batch)
	require.Equal(t, time.Minute, refs.lease)
	require.ErrorContains(t, err, "poll response panic")
	require.ErrorIs(t, err, context.DeadlineExceeded)
	require.ErrorIs(t, err, errs.ErrProviderError)
	require.Len(t, gw.finished, 1)
	require.Equal(t, "healthy", <-gw.finished)
	refs.failure = errors.New("database unavailable")
	require.ErrorIs(t, svc.PollPendingResponses(ctx), refs.failure)
}

func TestPollRespectsBatchDeadline(t *testing.T) {
	cfg := config.DefaultConfig().Responses
	refs := &maintenanceRefs{rows: []domain.ResponseRef{{ResponseID: "slow", Pending: true}}}
	svc := NewPersistentService(pollGateway{}, nil, nil, logger.NewNopLogger(), refs, cfg)
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Millisecond)
	defer cancel()
	require.ErrorIs(t, svc.PollPendingResponses(ctx), context.DeadlineExceeded)
}
