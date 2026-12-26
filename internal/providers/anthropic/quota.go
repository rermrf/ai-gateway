package anthropic

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"

	"ai-gateway/internal/domain"
	"ai-gateway/internal/errs"
	"ai-gateway/internal/providers/native"
)

// Claude 的响应头使用比例，usage 接口使用百分数。只采集订阅的通用窗口。
func claudeQuotaHeaders(h http.Header, now time.Time) domain.SubscriptionQuota {
	parse := func(name string, width time.Duration) *domain.QuotaWindow {
		prefix := unifiedHeader + name + "-"
		if strings.EqualFold(strings.TrimSpace(h.Get(prefix+"Status")), "rejected") {
			return refusedWindow(h, name+"-", now, width)
		}
		var reset time.Time
		if raw := h.Get(prefix + "Reset"); raw != "" {
			n, err := strconv.ParseInt(raw, 10, 64)
			if err != nil || n <= 0 {
				return nil
			}
			reset = time.Unix(n, 0)
		}
		ratio, err := strconv.ParseFloat(strings.TrimSpace(h.Get(prefix+"Utilization")), 64)
		if err != nil {
			return nil
		}
		return domain.NewQuotaWindow(100*ratio, reset, now, width, domain.QuotaHeaders)
	}
	return domain.SubscriptionQuota{FiveHour: parse("5h", 5*time.Hour), SevenDay: parse("7d", 7*24*time.Hour)}
}

type claudeWindow struct {
	Utilization *float64 `json:"utilization"`
	ResetsAt    string   `json:"resets_at"`
}

func (w claudeWindow) window(now time.Time, width time.Duration) *domain.QuotaWindow {
	if w.Utilization == nil {
		return nil
	}
	var reset time.Time
	if w.ResetsAt != "" {
		var err error
		reset, err = time.Parse(time.RFC3339Nano, w.ResetsAt)
		if err != nil {
			return nil
		}
	}
	return domain.NewQuotaWindow(*w.Utilization, reset, now, width, domain.QuotaUsage)
}

func (p *Provider) SupportsQuotaQuery() bool {
	return p.IsSubscription() && p.tokenSource != nil && p.baseURL == domain.DefaultAnthropicOAuthBaseURL
}

func (p *Provider) FetchQuota(ctx context.Context) (domain.SubscriptionQuota, error) {
	var empty domain.SubscriptionQuota
	if !p.SupportsQuotaQuery() {
		return empty, errs.ErrProviderUnavailable
	}
	cred, err := p.tokenSource.Token(ctx)
	if err != nil {
		return empty, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, domain.DefaultAnthropicOAuthBaseURL+"/api/oauth/usage", nil)
	if err != nil {
		return empty, err
	}
	req.Header.Set("Authorization", "Bearer "+cred.AccessToken)
	req.Header.Set("Anthropic-Beta", "oauth-2025-04-20")
	var u struct {
		FiveHour claudeWindow `json:"five_hour"`
		SevenDay claudeWindow `json:"seven_day"`
	}
	started := time.Now()
	if err := native.ReadQuota(p.client, req, &u); err != nil {
		return empty, err
	}
	q := domain.SubscriptionQuota{FiveHour: u.FiveHour.window(started, 5*time.Hour), SevenDay: u.SevenDay.window(started, 7*24*time.Hour)}
	if q.Empty() {
		return empty, errs.ErrProviderError
	}
	return q, nil
}
