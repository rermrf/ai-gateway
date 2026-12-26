package openai

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"ai-gateway/internal/domain"
	"ai-gateway/internal/errs"
	"ai-gateway/internal/pkg/logger"
	"ai-gateway/internal/providers/native"
)

type codexWindow struct {
	Used       *float64 `json:"used_percent"`
	Seconds    int64    `json:"limit_window_seconds"`
	ResetAt    int64    `json:"reset_at"`
	ResetAfter int64    `json:"reset_after_seconds"`
}

type codexUsage struct {
	RateLimit struct {
		Primary   *codexWindow `json:"primary_window"`
		Secondary *codexWindow `json:"secondary_window"`
	} `json:"rate_limit"`
}

// Codex 的主次窗口可能互换，单窗口套餐也可能只返回周额度。
func (u codexUsage) quota(observed time.Time, source string) domain.SubscriptionQuota {
	var q domain.SubscriptionQuota
	for _, w := range []*codexWindow{u.RateLimit.Primary, u.RateLimit.Secondary} {
		if w == nil || w.Used == nil {
			continue
		}
		var reset time.Time
		switch {
		case w.ResetAt != 0:
			reset = time.Unix(w.ResetAt, 0)
		case w.ResetAfter > 0 && w.ResetAfter <= 7*86400+300:
			reset = observed.Add(time.Duration(w.ResetAfter) * time.Second)
		case w.ResetAfter != 0:
			continue
		}
		switch w.Seconds {
		case 18000:
			q.FiveHour = domain.NewQuotaWindow(*w.Used, reset, observed, 5*time.Hour, source)
		case 604800:
			q.SevenDay = domain.NewQuotaWindow(*w.Used, reset, observed, 7*24*time.Hour, source)
		}
	}
	return q
}

func codexQuotaHeaders(h http.Header, now time.Time) domain.SubscriptionQuota {
	parse := func(name string) *codexWindow {
		prefix := "X-Codex-" + name + "-"
		value, err := strconv.ParseFloat(strings.TrimSpace(h.Get(prefix+"Used-Percent")), 64)
		if err != nil {
			return nil
		}
		minutes, err := strconv.ParseInt(h.Get(prefix+"Window-Minutes"), 10, 32)
		if err != nil {
			return nil
		}
		w := &codexWindow{Used: &value, Seconds: minutes * 60}
		if raw := h.Get(prefix + "Reset-At"); raw != "" {
			if w.ResetAt, err = strconv.ParseInt(raw, 10, 64); err != nil || w.ResetAt <= 0 {
				return nil
			}
		} else if raw := h.Get(prefix + "Reset-After-Seconds"); raw != "" {
			if w.ResetAfter, err = strconv.ParseInt(raw, 10, 32); err != nil || w.ResetAfter <= 0 {
				return nil
			}
		}
		return w
	}
	var u codexUsage
	u.RateLimit.Primary = parse("Primary")
	u.RateLimit.Secondary = parse("Secondary")
	return u.quota(now, domain.QuotaHeaders)
}

func (p *Provider) SupportsQuotaQuery() bool {
	return p.IsSubscription() && p.tokenSource != nil && p.baseURL == domain.DefaultOpenAIOAuthBaseURL
}

// FetchQuota 仅为官方订阅地址发起只读查询，绝不从自定义 Base URL 推导新的授权目标。
func (p *Provider) FetchQuota(ctx context.Context) (domain.SubscriptionQuota, error) {
	var empty domain.SubscriptionQuota
	if !p.SupportsQuotaQuery() {
		return empty, errs.ErrProviderUnavailable
	}
	cred, err := p.tokenSource.Token(ctx)
	if err != nil {
		return empty, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://chatgpt.com/backend-api/wham/usage", nil)
	if err != nil {
		return empty, err
	}
	req.Header.Set("Authorization", "Bearer "+cred.AccessToken)
	if cred.AccountID != "" {
		req.Header.Set("ChatGPT-Account-Id", cred.AccountID)
	}
	var u codexUsage
	started := time.Now()
	if err := native.ReadQuota(p.client, req, &u); err != nil {
		return empty, err
	}
	q := u.quota(started, domain.QuotaUsage)
	if q.Empty() {
		return empty, errs.ErrProviderError
	}
	return q, nil
}

// 只使用结构化错误和已校验的窗口判定耗尽。没有窗口信息时不推测是 5 小时还是周额度。
func (p *Provider) codexRateLimit(resp *http.Response, q domain.SubscriptionQuota) error {
	var body struct {
		Error struct {
			Type    string `json:"type"`
			Code    string `json:"code"`
			ResetAt int64  `json:"resets_at"`
			ResetIn int64  `json:"resets_in_seconds"`
		} `json:"error"`
	}
	valid := json.Unmarshal(native.ReadErrorBody(resp), &body) == nil
	e := body.Error
	limited := valid && (e.Type == "usage_limit_reached" || e.Code == "usage_limit_reached")
	if !limited && q.State() != domain.QuotaExhausted {
		return native.Rejection(resp, p.logger)
	}
	defer func() { _ = resp.Body.Close() }()
	now := time.Now()
	var delay time.Duration
	for _, w := range []*domain.QuotaWindow{q.FiveHour, q.SevenDay} {
		if w != nil && w.UsedPercent >= 100 && w.ResetAt != nil {
			delay = max(delay, w.ResetAt.Sub(now))
		}
	}
	if limited && delay == 0 {
		const maxSeconds = 7*86400 + 300
		switch {
		case e.ResetAt > now.Unix() && e.ResetAt <= now.Unix()+maxSeconds:
			delay = time.Unix(e.ResetAt, 0).Sub(now)
		case e.ResetIn > 0 && e.ResetIn <= maxSeconds:
			delay = time.Duration(e.ResetIn) * time.Second
		}
	}
	if delay == 0 {
		delay = native.ParseRetryAfterHeaders(resp.Header, now)
	}
	p.logger.Warn("subscription quota exhausted", logger.String("retryAfter", delay.Round(time.Second).String()))
	return &errs.UpstreamError{Status: http.StatusTooManyRequests, Reason: "上游订阅额度已耗尽", Cause: errs.ErrSubscriptionQuotaExhausted, RetryAfter: delay}
}
