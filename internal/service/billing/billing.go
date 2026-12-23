// Package billing 管理普通推理请求的持久化结算和失败补偿。
package billing

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"

	"ai-gateway/internal/domain"
	"ai-gateway/internal/errs"
	"ai-gateway/internal/pkg/logger"
	"ai-gateway/internal/repository"
	"ai-gateway/internal/service/usage"
)

type Service interface {
	LogRequest(context.Context, *domain.UsageLog) error
	Recover(context.Context) error
	ListFailures(context.Context, int, int) ([]domain.BillingTask, int64, error)
	Retry(context.Context, string) error
}

type service struct {
	repo   repository.BillingRepository
	usage  usage.Service
	logger logger.Logger
	slots  chan struct{}
}

func NewService(repo repository.BillingRepository, u usage.Service, l logger.Logger) Service {
	return &service{repo: repo, usage: u, logger: l.With(logger.String("service", "billing")), slots: make(chan struct{}, 16)}
}

func (s *service) LogRequest(ctx context.Context, log *domain.UsageLog) error {
	// 后台 Responses 的 pending 标记与账务共用事务，由原来的轮询器负责恢复。
	if log.Background || !log.Billable() {
		return s.usage.LogRequest(ctx, log)
	}
	id := uuid.NewString()
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	ready, err := s.repo.Enqueue(ctx, id, log)
	if err != nil {
		s.logger.Error("cannot persist billing task", logger.String("id", id), logger.Error(err))
		return errs.New(errs.CodeInternalError, "无法保存计费任务")
	}
	if !ready {
		s.logger.Warn("billing task saved to local spool", logger.String("id", id))
		return nil
	}
	// 只加速首次结算。名额不足或进程退出时，任务仍可由任意实例接手。
	select {
	case s.slots <- struct{}{}:
		go func() {
			defer func() { <-s.slots }()
			_ = s.attempt(context.Background(), id, false)
		}()
	default:
	}
	return nil
}

const maxAttempts = 8

func (s *service) attempt(ctx context.Context, id string, manual bool) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	attempts, err := s.repo.Settle(ctx, id, manual, s.usage.LogRequest)
	if err == nil {
		return nil
	}
	if attempts < 0 && errors.Is(err, errs.ErrNotFound) {
		return errs.ErrNotFound
	}
	s.logger.Error("billing settlement failed", logger.String("id", id), logger.Int("attempt", attempts+1), logger.Error(err))
	if attempts < 0 {
		return errs.New(errs.CodeInternalError, "无法读取计费任务")
	}
	var next *time.Time
	if attempts+1 < maxAttempts {
		at := time.Now().Add((10 * time.Second) << attempts)
		next = &at
	}
	reason := "结算失败，请检查服务日志"
	switch {
	case errors.Is(err, errs.ErrWalletNotFound):
		reason = "用户钱包不存在"
	case errors.Is(err, errs.ErrInvalidParameter):
		reason = "用量或报价无效"
	case errors.Is(err, context.DeadlineExceeded):
		reason = "结算超时"
	}
	saveCtx, stop := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer stop()
	if saveErr := s.repo.Failed(saveCtx, id, attempts, next, reason); saveErr != nil {
		s.logger.Error("cannot schedule billing retry", logger.String("id", id), logger.Error(saveErr))
	}
	return errs.New(errs.CodeInternalError, reason)
}

func (s *service) Recover(ctx context.Context) error {
	const batch = 100
	restoreErr := s.repo.Recover(ctx, batch)
	ids, err := s.repo.Due(ctx, time.Now(), batch)
	if err != nil {
		return errors.Join(restoreErr, err)
	}
	for _, id := range ids {
		if err := ctx.Err(); err != nil {
			return errors.Join(restoreErr, err)
		}
		_ = s.attempt(ctx, id, false)
	}
	return restoreErr
}

func (s *service) ListFailures(ctx context.Context, page, size int) ([]domain.BillingTask, int64, error) {
	if page < 1 || page > 1000000 || size < 1 || size > 100 {
		return nil, 0, errs.ErrInvalidParameter
	}
	return s.repo.List(ctx, (page-1)*size, size)
}

func (s *service) Retry(ctx context.Context, id string) error {
	if uuid.Validate(id) != nil || len(id) != 36 {
		return errs.ErrInvalidParameter
	}
	return s.attempt(ctx, id, true)
}
