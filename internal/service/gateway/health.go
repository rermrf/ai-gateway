package gateway

import (
	"sync"
	"time"

	"ai-gateway/internal/domain"
)

const (
	defaultOverloadCooldown  = 30 * time.Second
	defaultForbiddenCooldown = 30 * time.Second
)

// defaultRateLimitCooldownSteps 在上游 429 未返回 Retry-After 时提供逐级退避冷却时长。
var defaultRateLimitCooldownSteps = []time.Duration{
	60 * time.Second,
	2 * time.Minute,
	5 * time.Minute,
}

// ChannelHealth 表示单个渠道在网关内存中的实时调度健康状态（用于可观测性与管理后台展示）。
type ChannelHealth struct {
	ChannelID      int64      `json:"channelId"`
	Isolated       bool       `json:"isolated"`
	IsolatedReason string     `json:"isolatedReason,omitempty"`
	IsolatedAt     *time.Time `json:"isolatedAt,omitempty"`
	CooldownUntil  *time.Time `json:"cooldownUntil,omitempty"`
	CooldownReason string     `json:"cooldownReason,omitempty"`
	Consecutive429 int        `json:"consecutive429,omitempty"`
}

// HealthReporter 允许管理接口读取网关当前的实时渠道隔离/冷却快照，而不破坏已有 GatewayService 接口。
type HealthReporter interface {
	ChannelHealthMap() map[int64]ChannelHealth
}

type channelHealthState struct {
	isolated        bool
	isolatedByOAuth bool
	isolatedReason  string
	isolatedAt      time.Time
	cooldownUntil   time.Time
	cooldownReason  string
	consecutive429  int
}

type channelHealthTracker struct {
	mu           sync.RWMutex
	states       map[int64]*channelHealthState
	fingerprints map[int64]string
	nowFn        func() time.Time
}

func newChannelHealthTracker() *channelHealthTracker {
	return &channelHealthTracker{
		states:       make(map[int64]*channelHealthState),
		fingerprints: make(map[int64]string),
	}
}

func (t *channelHealthTracker) now() time.Time {
	if t.nowFn != nil {
		return t.nowFn()
	}
	return time.Now()
}

// status 返回渠道当前是否可调度，以及不可调度原因（永久隔离 / 临时冷却）。
func (t *channelHealthTracker) status(channelID int64) (available bool, isolated bool, cooling bool) {
	if channelID <= 0 {
		return true, false, false
	}
	now := t.now()
	t.mu.RLock()
	st := t.states[channelID]
	if st == nil {
		t.mu.RUnlock()
		return true, false, false
	}
	isolated = st.isolated
	cooling = !st.cooldownUntil.IsZero() && st.cooldownUntil.After(now)
	t.mu.RUnlock()
	return !isolated && !cooling, isolated, cooling
}

func (t *channelHealthTracker) isAvailable(channelID int64) bool {
	avail, _, _ := t.status(channelID)
	return avail
}

func (t *channelHealthTracker) markIsolated(channelID int64, reason string, byOAuth bool) {
	if channelID <= 0 {
		return
	}
	now := t.now()
	t.mu.Lock()
	st := t.ensureStateLocked(channelID)
	st.isolated = true
	st.isolatedByOAuth = byOAuth
	st.isolatedReason = reason
	st.isolatedAt = now
	t.mu.Unlock()
}

// markRateLimitCooldown 记录 429 冷却，优先遵守上游 Retry-After，否则按连续次数阶梯冷却。
func (t *channelHealthTracker) markRateLimitCooldown(channelID int64, retryAfter time.Duration, reason string) time.Duration {
	if channelID <= 0 {
		return 0
	}
	now := t.now()
	t.mu.Lock()
	defer t.mu.Unlock()

	st := t.ensureStateLocked(channelID)
	st.consecutive429++
	d := retryAfter
	if d <= 0 {
		idx := st.consecutive429 - 1
		if idx >= len(defaultRateLimitCooldownSteps) {
			idx = len(defaultRateLimitCooldownSteps) - 1
		}
		d = defaultRateLimitCooldownSteps[idx]
	}
	until := now.Add(d)
	if until.After(st.cooldownUntil) {
		st.cooldownUntil = until
	}
	st.cooldownReason = reason
	return d
}

// markCooldown 记录非 429 临时冷却（如 503/529 过载或 403 访问受限）。
func (t *channelHealthTracker) markCooldown(channelID int64, d time.Duration, reason string) time.Duration {
	if channelID <= 0 || d <= 0 {
		return 0
	}
	now := t.now()
	t.mu.Lock()
	defer t.mu.Unlock()

	st := t.ensureStateLocked(channelID)
	until := now.Add(d)
	if until.After(st.cooldownUntil) {
		st.cooldownUntil = until
	}
	st.cooldownReason = reason
	return d
}

func (t *channelHealthTracker) markSuccess(channelID int64) {
	if channelID <= 0 {
		return
	}
	t.mu.Lock()
	// 其他并发请求可能已经触发隔离或冷却，迟到的成功只能重置已结束的退避。
	if st := t.states[channelID]; st != nil && !st.isolated && !st.cooldownUntil.After(t.now()) {
		delete(t.states, channelID)
	}
	t.mu.Unlock()
}

func (t *channelHealthTracker) markRecovered(channelID int64) {
	if channelID <= 0 {
		return
	}
	t.mu.Lock()
	delete(t.states, channelID)
	t.mu.Unlock()
}

// syncOnReload 在配置热重载时对齐渠道健康状态：
// 1. 移除已删除/禁用的渠道状态；
// 2. 若渠道指纹发生变化（换 Key / 换订阅账号），清空历史健康状态；
// 3. 按最新 OAuth 状态同步隔离状态，但保留无关重载期间仍在生效的 429 冷却。
func (t *channelHealthTracker) syncOnReload(activeFingerprints map[int64]string, oauthStatuses map[int64]*domain.ProviderOAuthStatus) {
	now := t.now()
	t.mu.Lock()
	defer t.mu.Unlock()

	for id := range t.states {
		if _, ok := activeFingerprints[id]; !ok {
			delete(t.states, id)
		}
	}
	for id, fp := range activeFingerprints {
		if prev, ok := t.fingerprints[id]; ok && prev != fp {
			delete(t.states, id)
		}
	}
	t.fingerprints = activeFingerprints

	for id, status := range oauthStatuses {
		if _, ok := activeFingerprints[id]; !ok || status == nil {
			continue
		}
		if status.Status == domain.OAuthStatusError {
			st := t.ensureStateLocked(id)
			st.isolated = true
			st.isolatedByOAuth = true
			if status.LastError != "" {
				st.isolatedReason = status.LastError
			} else if st.isolatedReason == "" {
				st.isolatedReason = "OAuth 凭据已失效，请重新授权"
			}
			if st.isolatedAt.IsZero() {
				st.isolatedAt = now
			}
		} else if status.Status == domain.OAuthStatusActive {
			if st := t.states[id]; st != nil && st.isolated && st.isolatedByOAuth {
				st.isolated = false
				st.isolatedByOAuth = false
				st.isolatedReason = ""
				st.isolatedAt = time.Time{}
				if st.cooldownUntil.IsZero() || !st.cooldownUntil.After(now) {
					delete(t.states, id)
				}
			}
		}
	}
}

func (t *channelHealthTracker) snapshot() map[int64]ChannelHealth {
	now := t.now()
	t.mu.RLock()
	defer t.mu.RUnlock()

	out := make(map[int64]ChannelHealth)
	for id, st := range t.states {
		cooling := !st.cooldownUntil.IsZero() && st.cooldownUntil.After(now)
		if !st.isolated && !cooling {
			continue
		}
		h := ChannelHealth{
			ChannelID:      id,
			Isolated:       st.isolated,
			IsolatedReason: st.isolatedReason,
			Consecutive429: st.consecutive429,
		}
		if st.isolated && !st.isolatedAt.IsZero() {
			ts := st.isolatedAt
			h.IsolatedAt = &ts
		}
		if cooling {
			until := st.cooldownUntil
			h.CooldownUntil = &until
			h.CooldownReason = st.cooldownReason
		}
		out[id] = h
	}
	return out
}

func (t *channelHealthTracker) ensureStateLocked(channelID int64) *channelHealthState {
	st := t.states[channelID]
	if st == nil {
		st = &channelHealthState{}
		t.states[channelID] = st
	}
	return st
}
