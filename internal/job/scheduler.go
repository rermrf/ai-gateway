package job

import (
	"context"
	"errors"
	"fmt"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"time"

	"ai-gateway/internal/pkg/logger"
	"ai-gateway/internal/pkg/metrics"
	"ai-gateway/internal/pkg/tracing"
)

// Scheduler 为每个启用的任务启动独立循环，同一实例内的同名任务串行执行。
// 需要跨实例互斥时，由业务层通过租约等机制协调。
type Scheduler struct {
	entries []Entry
	logger  logger.Logger

	mu     sync.Mutex
	cancel context.CancelFunc
	done   chan struct{}
}

// NewScheduler 复制注册列表和调度参数，启动后各轮复用同一个 Job 实例。
func NewScheduler(entries []Entry, l logger.Logger) *Scheduler {
	return &Scheduler{
		entries: slices.Clone(entries),
		logger:  l.With(logger.String("component", "scheduler")),
	}
}

func validate(entries []Entry) error {
	names := make(map[string]bool, len(entries))
	for _, e := range entries {
		if e.Job == nil {
			return errors.New("job is nil")
		}
		name := strings.TrimSpace(e.Job.Name())
		if name == "" {
			return errors.New("job name cannot be empty")
		}
		if names[name] {
			return fmt.Errorf("duplicate job %q", name)
		}
		names[name] = true
		if e.Options.Enabled && (e.Options.Interval <= 0 || e.Options.Timeout <= 0) {
			return fmt.Errorf("job %q requires a positive interval and timeout", name)
		}
	}
	return nil
}

// Start 校验全部注册项后异步启动调度。每个 Scheduler 只能成功启动一次。
// 取消 ctx 或调用 Shutdown 都会通知所有任务退出。
func (s *Scheduler) Start(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cancel != nil {
		return errors.New("scheduler already started")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := validate(s.entries); err != nil {
		return err
	}
	ctx, s.cancel = context.WithCancel(ctx)
	s.done = make(chan struct{})
	var wg sync.WaitGroup
	for _, entry := range s.entries {
		if !entry.Options.Enabled {
			continue
		}
		metrics.From(ctx).EnableJob(entry.Job.Name(), entry.Options.Interval)
		wg.Add(1)
		go func() {
			defer wg.Done()
			s.loop(ctx, entry)
		}()
	}
	go func() {
		wg.Wait()
		close(s.done)
	}()
	return nil
}

func (s *Scheduler) loop(ctx context.Context, entry Entry) {
	ticker := time.NewTicker(entry.Options.Interval)
	defer ticker.Stop()
	var finished time.Time
	if entry.Options.RunOnStart && ctx.Err() == nil {
		s.execute(ctx, entry)
		finished = time.Now()
	}
	for {
		select {
		case <-ctx.Done():
			return
		case tick := <-ticker.C:
			// Ticker 可能留有上一轮执行期间的触发时间，跳过它，不补跑积压的轮次。
			if tick.Before(finished) || ctx.Err() != nil {
				continue
			}
			s.execute(ctx, entry)
			finished = time.Now()
		}
	}
}

// execute 在当前调度循环中同步调用 Run。即使超时，也会等 Run 返回再开始下一轮。
// 每轮单独恢复 panic，避免一次异常终止该任务的后续调度。
func (s *Scheduler) execute(parent context.Context, entry Entry) {
	started := time.Now()
	ctx, cancel := context.WithTimeout(parent, entry.Options.Timeout)
	defer cancel()
	ctx, span := tracing.Start(ctx, "job."+entry.Job.Name())
	var err error
	defer func() {
		result := "success"
		defer func() {
			metrics.From(parent).Job(entry.Job.Name(), result, time.Since(started))
			tracing.End(span, result, result != "success" && result != "cancelled")
		}()
		fields := []logger.Field{logger.String("job", entry.Job.Name()), logger.Duration("duration", time.Since(started))}
		if id := tracing.ID(ctx); id != "" {
			fields = append(fields, logger.String("trace_id", id))
		}
		if recovered := recover(); recovered != nil {
			result = "panic"
			s.logger.Error("job panicked", append(fields, logger.String("panic_type", fmt.Sprintf("%T", recovered)), logger.String("stack", string(debug.Stack())))...)
			return
		}
		if err == nil {
			err = ctx.Err()
		}
		switch {
		case errors.Is(err, context.DeadlineExceeded):
			result = "timeout"
			s.logger.Warn("job timed out", append(fields, logger.Error(err))...)
		case parent.Err() != nil && errors.Is(err, context.Canceled):
			result = "cancelled"
			s.logger.Debug("job cancelled", fields...)
		case err != nil:
			result = "failed"
			s.logger.Error("job failed", append(fields, logger.Error(err))...)
		default:
			s.logger.Debug("job completed", fields...)
		}
	}()
	err = entry.Job.Run(ctx)
}

// Shutdown 取消所有任务并等待调度循环退出。若 ctx 先到期，可再次调用以继续等待。
func (s *Scheduler) Shutdown(ctx context.Context) error {
	s.mu.Lock()
	cancel, done := s.cancel, s.done
	s.mu.Unlock()
	if cancel == nil {
		return nil
	}
	cancel()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
