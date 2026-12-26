package domain

import (
	"math"
	"time"
)

const (
	QuotaUnknown   = "unknown"
	QuotaNormal    = "normal"
	QuotaWarning   = "warning"
	QuotaExhausted = "exhausted"

	QuotaHeaders        = "headers"
	QuotaUsage          = "usage"
	QuotaWarningPercent = 90
	QuotaFreshness      = 15 * time.Minute
)

// SubscriptionQuota 只表示上游订阅的通用额度，模型专属或额外付费额度不参与账号调度。
// 各窗口独立更新，nil 表示没有可靠数据。
type SubscriptionQuota struct {
	// 仅用于未注明具体窗口的账号级统一拒绝。
	Unified  *QuotaWindow `json:"unified,omitempty"`
	FiveHour *QuotaWindow `json:"fiveHour,omitempty"`
	SevenDay *QuotaWindow `json:"sevenDay,omitempty"`
}

type QuotaWindow struct {
	UsedPercent float64    `json:"usedPercent"`
	ResetAt     *time.Time `json:"resetAt,omitempty"`
	ObservedAt  time.Time  `json:"observedAt"`
	Source      string     `json:"source"`
}

// NewQuotaWindow 保留明确的零用量。对超出窗口范围的重置时间、无效比例和已过期窗口不做猜测。
func NewQuotaWindow(percent float64, reset time.Time, observed time.Time, width time.Duration, source string) *QuotaWindow {
	if math.IsNaN(percent) || percent < 0 || percent > 100 || observed.IsZero() {
		return nil
	}
	w := &QuotaWindow{UsedPercent: percent, ObservedAt: observed.UTC(), Source: source}
	if !reset.IsZero() {
		if !reset.After(observed) || reset.Sub(observed) > width+5*time.Minute {
			return nil
		}
		utc := reset.UTC()
		w.ResetAt = &utc
	}
	return w
}

// ValidUntil 已耗尽且有明确重置时间时等到重置。无重置时间的满额样本只暂停五分钟。
func (w *QuotaWindow) ValidUntil() time.Time {
	if w.UsedPercent >= 100 {
		if w.ResetAt != nil {
			return *w.ResetAt
		}
		return w.ObservedAt.Add(5 * time.Minute)
	}
	until := w.ObservedAt.Add(QuotaFreshness)
	if w.ResetAt != nil && w.ResetAt.Before(until) {
		return *w.ResetAt
	}
	return until
}

func (q SubscriptionQuota) Empty() bool {
	return q.FiveHour == nil && q.SevenDay == nil && q.Unified == nil
}

// Merge 只接受各窗口的新样本，防止较早开始的慢查询覆盖新结果。
func (q SubscriptionQuota) Merge(next SubscriptionQuota) SubscriptionQuota {
	newer := func(prev, cur *QuotaWindow) *QuotaWindow {
		if cur != nil && (prev == nil || cur.ObservedAt.After(prev.ObservedAt)) {
			return cur
		}
		return prev
	}
	return SubscriptionQuota{Unified: newer(q.Unified, next.Unified), FiveHour: newer(q.FiveHour, next.FiveHour), SevenDay: newer(q.SevenDay, next.SevenDay)}
}

func (q SubscriptionQuota) Current(now time.Time) SubscriptionQuota {
	if q.Unified != nil && !now.Before(q.Unified.ValidUntil()) {
		q.Unified = nil
	}
	if q.FiveHour != nil && !now.Before(q.FiveHour.ValidUntil()) {
		q.FiveHour = nil
	}
	if q.SevenDay != nil && !now.Before(q.SevenDay.ValidUntil()) {
		q.SevenDay = nil
	}
	return q
}

// State 的优先级为耗尽、临近上限、正常、未知。任意一个通用窗口耗尽都会阻止新推理。
func (q SubscriptionQuota) State() string {
	if q.Empty() {
		return QuotaUnknown
	}
	var peak float64
	for _, w := range []*QuotaWindow{q.FiveHour, q.SevenDay, q.Unified} {
		if w != nil {
			peak = max(peak, w.UsedPercent)
		}
	}
	if peak >= 100 {
		return QuotaExhausted
	}
	if peak >= QuotaWarningPercent {
		return QuotaWarning
	}
	return QuotaNormal
}

// ResumeAt 多个窗口都耗尽时等到较晚者恢复。未知重置时间时返回样本过期时间。
func (q SubscriptionQuota) ResumeAt() time.Time {
	var resume time.Time
	for _, w := range []*QuotaWindow{q.FiveHour, q.SevenDay, q.Unified} {
		if w != nil && w.UsedPercent >= 100 && w.ValidUntil().After(resume) {
			resume = w.ValidUntil()
		}
	}
	return resume
}
