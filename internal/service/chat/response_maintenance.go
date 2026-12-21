package chat

import (
	"context"
	"errors"
	"fmt"
	"runtime/debug"
	"sync"
	"time"

	"ai-gateway/internal/domain"
	"ai-gateway/internal/pkg/logger"
)

// PollPendingResponses 只领取并处理一批。领取和幂等结算仍由数据库协调多个网关实例。
func (s *service) PollPendingResponses(ctx context.Context) error {
	refs, err := s.refs.Lease(ctx, time.Now(), s.responses.BatchSize, s.responses.LeaseDuration)
	if err != nil {
		return fmt.Errorf("lease pending responses: %w", err)
	}
	var wg sync.WaitGroup
	failures := make([]error, len(refs))
	for i, ref := range refs {
		if ctx.Err() != nil {
			break
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := s.pollOne(ctx, ref); err != nil {
				failures[i] = fmt.Errorf("poll response %s: %w", ref.ResponseID, err)
			}
		}()
	}
	wg.Wait()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return errors.Join(failures...)
}

func (s *service) pollOne(ctx context.Context, ref domain.ResponseRef) (err error) {
	// 调度器的 recover 不能跨 goroutine，单个上游异常不能影响同批其他任务。
	defer func() {
		if recovered := recover(); recovered != nil {
			s.logger.Error("response poll panicked", logger.String("response_id", ref.ResponseID), logger.String("stack", string(debug.Stack())))
			err = fmt.Errorf("response poll panicked (%T)", recovered)
		}
	}()
	queryCtx, cancel := context.WithTimeout(ctx, s.responses.QueryTimeout)
	defer cancel()
	resp, err := s.gw.ResponseAction(queryCtx, ref, domain.RetrieveResponse)
	return s.reconcileResponse(ctx, ref, resp, err)
}

// CleanupExpiredResponses 仅清理已结束响应。超期但尚未结算的记录仍可被轮询。
func (s *service) CleanupExpiredResponses(ctx context.Context) error {
	return s.refs.Prune(ctx, time.Now().Add(-s.responses.Retention))
}
