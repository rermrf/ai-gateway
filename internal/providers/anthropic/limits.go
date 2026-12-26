package anthropic

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"ai-gateway/internal/domain"
	"ai-gateway/internal/errs"
	"ai-gateway/internal/providers/native"
)

const unifiedHeader = "Anthropic-Ratelimit-Unified-"

// 统一窗口拒绝只在 429 生效。专属模型、额外用量或未识别的 claim 不得冻结整个账号。
func claudeRejectionQuota(h http.Header, observed time.Time) domain.SubscriptionQuota {
	q := claudeQuotaHeaders(h, observed)
	if h.Get(unifiedHeader+"5h-Status") == "" && strings.EqualFold(h.Get(unifiedHeader+"5h-Surpassed-Threshold"), "true") {
		q.FiveHour = refusedWindow(h, "5h-", observed, 5*time.Hour)
	}
	if h.Get(unifiedHeader+"7d-Status") == "" && strings.EqualFold(h.Get(unifiedHeader+"7d-Surpassed-Threshold"), "true") {
		q.SevenDay = refusedWindow(h, "7d-", observed, 7*24*time.Hour)
	}
	if q.State() == domain.QuotaExhausted {
		return q
	}
	claim := strings.ToLower(strings.TrimSpace(h.Get(unifiedHeader + "Representative-Claim")))
	switch claim {
	case "", "five_hour", "seven_day", "5h", "7d":
	default:
		return q
	}
	if !strings.EqualFold(strings.TrimSpace(h.Get(unifiedHeader+"Status")), "rejected") ||
		strings.EqualFold(h.Get(unifiedHeader+"Overage-Status"), "rejected") ||
		h.Get(unifiedHeader+"Overage-Disabled-Reason") != "" {
		return q
	}
	for key := range h {
		k := strings.ToLower(key)
		if strings.HasPrefix(k, "anthropic-ratelimit-unified-") && strings.HasSuffix(k, "-status") &&
			k != "anthropic-ratelimit-unified-status" && strings.EqualFold(h.Get(key), "rejected") {
			return q
		}
	}
	// 未声明具体窗口的统一拒绝单独记录，避免误报 5h/7d 使用率。
	q.Unified = refusedWindow(h, "", observed, 7*24*time.Hour)
	return q
}

func refusedWindow(h http.Header, name string, observed time.Time, width time.Duration) *domain.QuotaWindow {
	if n, err := strconv.ParseInt(strings.TrimSpace(h.Get(unifiedHeader+name+"Reset")), 10, 64); err == nil && n > 0 {
		if w := domain.NewQuotaWindow(100, time.Unix(n, 0), observed, width, domain.QuotaHeaders); w != nil {
			return w
		}
	}
	return domain.NewQuotaWindow(100, time.Time{}, observed, width, domain.QuotaHeaders)
}

func claudeRateLimit(resp *http.Response, q domain.SubscriptionQuota) error {
	defer func() { _ = resp.Body.Close() }()
	now := time.Now()
	delay := native.ParseRetryAfterHeaders(resp.Header, now)
	modelOnly := false
	reason, cause := "上游请求限流", errs.ErrRateLimited
	if q.State() == domain.QuotaExhausted {
		cause = errs.ErrSubscriptionQuotaExhausted
		reason = "上游订阅额度已耗尽"
		for _, w := range []*domain.QuotaWindow{q.FiveHour, q.SevenDay, q.Unified} {
			if w != nil && w.UsedPercent >= 100 && w.ResetAt != nil {
				delay = max(delay, w.ResetAt.Sub(now))
			}
		}
		if delay <= 0 {
			delay = max(0, q.ResumeAt().Sub(now))
		}
	} else if strings.EqualFold(resp.Header.Get(unifiedHeader+"7d_oi-Status"), "rejected") {
		reason = "上游模型专属额度已耗尽"
		modelOnly = true
		window := refusedWindow(resp.Header, "7d_oi-", now, 7*24*time.Hour)
		if window.ResetAt != nil {
			delay = max(delay, window.ResetAt.Sub(now))
		}
		if delay <= 0 {
			delay = time.Minute
		}
	} else if strings.EqualFold(resp.Header.Get(unifiedHeader+"Overage-Status"), "rejected") {
		reason = "上游额外用量受限"
	}
	return &errs.UpstreamError{ModelOnly: modelOnly, Status: http.StatusTooManyRequests, Reason: reason, Cause: cause, RetryAfter: delay}
}
