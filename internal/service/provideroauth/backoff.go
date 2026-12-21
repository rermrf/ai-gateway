package provideroauth

import (
	"context"
	"math/rand/v2"
	"time"

	"ai-gateway/internal/domain"
	"ai-gateway/internal/pkg/logger"
)

const (
	// DefaultOpenAIRefreshBefore 是 OpenAI ChatGPT/Codex 订阅令牌（约 10 天有效期）的默认提前刷新窗口。
	DefaultOpenAIRefreshBefore = 6 * time.Hour
	// DefaultAnthropicRefreshBefore 是 Anthropic Claude 订阅令牌（约 8 小时有效期）的默认提前刷新窗口。
	DefaultAnthropicRefreshBefore = 45 * time.Minute

	backoffJitterRatio = 0.2

	backgroundStaggerMin = 200 * time.Millisecond
	backgroundStaggerMax = 800 * time.Millisecond
	batchStaggerMin      = 100 * time.Millisecond
	batchStaggerMax      = 400 * time.Millisecond
)

// refreshBackoffSteps 定义临时性刷新失败（网络抖动、代理中断、上游 5xx/429）的指数退避阶梯。
var refreshBackoffSteps = []time.Duration{
	1 * time.Minute,
	5 * time.Minute,
	15 * time.Minute,
	30 * time.Minute,
	1 * time.Hour,
}

// CredentialObserver 接收 OAuth 凭据状态变化通知，用于联动网关自动隔离与恢复。
type CredentialObserver interface {
	OnCredentialInvalidated(providerID int64, reason string)
	OnCredentialRecovered(providerID int64)
}

func (s *service) RegisterObserver(obs CredentialObserver) {
	if obs == nil {
		return
	}
	s.obsMu.Lock()
	s.observers = append(s.observers, obs)
	s.obsMu.Unlock()
}

func (s *service) notifyInvalidated(providerID int64, reason string) {
	s.obsMu.RLock()
	observers := make([]CredentialObserver, len(s.observers))
	copy(observers, s.observers)
	s.obsMu.RUnlock()
	for _, obs := range observers {
		obs.OnCredentialInvalidated(providerID, reason)
	}
}

func (s *service) notifyRecovered(providerID int64) {
	s.obsMu.RLock()
	observers := make([]CredentialObserver, len(s.observers))
	copy(observers, s.observers)
	s.obsMu.RUnlock()
	for _, obs := range observers {
		obs.OnCredentialRecovered(providerID)
	}
}

func (s *service) now() time.Time {
	if s.nowFn != nil {
		return s.nowFn()
	}
	return time.Now()
}

func (s *service) randFloat64() float64 {
	if s.randFn != nil {
		return s.randFn()
	}
	return rand.Float64()
}

func (s *service) sleepWithContext(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	if s.sleepFn != nil {
		return s.sleepFn(ctx, d)
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// staggerDelay 在 [minDelay, maxDelay] 内生成随机错峰间隔，避免多账号同步刷新形成固定周期突刺。
func (s *service) staggerDelay(minDelay, maxDelay time.Duration) time.Duration {
	if maxDelay <= 0 || maxDelay < minDelay {
		return 0
	}
	if minDelay == maxDelay {
		return minDelay
	}
	span := float64(maxDelay - minDelay)
	return minDelay + time.Duration(s.randFloat64()*span)
}

// computeRefreshBackoff 根据连续失败次数计算退避时长，并叠加 ±20% 随机抖动。
func computeRefreshBackoff(retryCount int, randFloat func() float64) time.Duration {
	if retryCount < 1 {
		retryCount = 1
	}
	idx := retryCount - 1
	if idx >= len(refreshBackoffSteps) {
		idx = len(refreshBackoffSteps) - 1
	}
	base := refreshBackoffSteps[idx]
	r := 0.5
	if randFloat != nil {
		r = randFloat()
	}
	if r < 0 {
		r = 0
	} else if r > 1 {
		r = 1
	}
	factor := 1 + (r*2-1)*backoffJitterRatio
	return time.Duration(float64(base) * factor)
}

func (s *service) nextBackoff(retryCount int) time.Duration {
	return computeRefreshBackoff(retryCount, s.randFloat64)
}

// backgroundRefreshWindowFor 返回指定厂商的后台预刷新窗口（2x RefreshBefore）。
// 这样后台定时任务总是比请求路径上的懒刷新提前介入，按厂商独立计算避免跨厂商误刷。
func (s *service) backgroundRefreshWindowFor(providerType string) time.Duration {
	return 2 * s.refreshBeforeFor(providerType)
}

func (s *service) handleRefreshFailure(
	ctx context.Context,
	cred *domain.ProviderOAuthCredential,
	permanent bool,
	refreshErr error,
) {
	now := s.now()
	nextRetry := cred.RetryCount + 1
	errMsg := truncateError(refreshErr.Error(), 480)

	if permanent {
		if !s.recordFailure(ctx, cred, domain.OAuthStatusError, errMsg, nil) {
			return
		}
		s.logger.Warn("provider oauth refresh failed permanently; isolating channel",
			logger.Int64("providerId", cred.ProviderID),
			logger.String("providerType", cred.ProviderType),
			logger.Int("retryCount", nextRetry),
			logger.String("error", errMsg),
		)
		return
	}

	status := domain.OAuthStatusActive
	if !now.Before(cred.ExpiresAt) {
		status = domain.OAuthStatusExpired
	}
	delay := s.nextBackoff(nextRetry)
	nextAt := now.Add(delay)
	if !s.recordFailure(ctx, cred, status, errMsg, &nextAt) {
		return
	}

	s.logger.Warn("provider oauth refresh failed transiently; scheduled backoff",
		logger.Int64("providerId", cred.ProviderID),
		logger.String("providerType", cred.ProviderType),
		logger.Int("retryCount", nextRetry),
		logger.String("backoff", delay.Round(time.Second).String()),
		logger.String("nextRefreshAfter", nextAt.Format(time.RFC3339)),
	)
}
