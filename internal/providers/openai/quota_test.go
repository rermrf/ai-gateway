package openai

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"ai-gateway/internal/domain"
	"ai-gateway/internal/errs"
	"ai-gateway/internal/pkg/logger"
)

type usageTransport func(*http.Request) (*http.Response, error)

func (f usageTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestCodexQuotaHeaders(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	h := make(http.Header)
	h.Set("x-codex-primary-used-percent", "75.5")
	h.Set("x-codex-primary-window-minutes", "10080")
	h.Set("x-codex-primary-reset-at", fmt.Sprint(now.Add(time.Hour).Unix()))
	h.Set("x-codex-secondary-used-percent", "0")
	h.Set("x-codex-secondary-window-minutes", "300")
	h.Set("x-codex-secondary-reset-after-seconds", "120")
	q := codexQuotaHeaders(h, now)
	require.Equal(t, 0.0, q.FiveHour.UsedPercent)
	require.Equal(t, now.Add(2*time.Minute), *q.FiveHour.ResetAt)
	require.Equal(t, 75.5, q.SevenDay.UsedPercent)
	h.Set("x-codex-primary-reset-at", "invalid")
	h.Set("x-codex-secondary-used-percent", "NaN")
	require.True(t, codexQuotaHeaders(h, now).Empty())
	h.Set("x-codex-primary-window-minutes", "60")
	h.Del("x-codex-primary-reset-at")
	require.True(t, codexQuotaHeaders(h, now).Empty())
}

func TestCodexQuotaQuery(t *testing.T) {
	source := &stubTokenSource{token: "example", accountID: "sample"}
	status := 200
	calls := 0
	client := &http.Client{Transport: usageTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		require.Equal(t, "GET", r.Method)
		require.Equal(t, "https://chatgpt.com/backend-api/wham/usage", r.URL.String())
		require.Equal(t, "sample", r.Header.Get("ChatGPT-Account-Id"))
		h := http.Header{}
		h.Set("Location", "https://other.invalid/")
		h.Set("Retry-After", "7200")
		return &http.Response{StatusCode: status, Header: h, Body: io.NopCloser(strings.NewReader(`{"rate_limit":{"primary_window":{"limit_window_seconds":18000,"used_percent":17,"reset_after_seconds":30},"secondary_window":{"limit_window_seconds":604800,"used_percent":99}}}`))}, nil
	})}
	p := NewSubscriptionProvider("", source, client, logger.NewNopLogger(), "")
	q, err := p.FetchQuota(t.Context())
	require.NoError(t, err)
	require.Equal(t, domain.QuotaUsage, q.FiveHour.Source)
	require.Equal(t, 17.0, q.FiveHour.UsedPercent)
	require.Equal(t, 99.0, q.SevenDay.UsedPercent)
	for _, code := range []int{302, 401, 429} {
		status = code
		_, err = p.FetchQuota(t.Context())
		require.Error(t, err)
		if code == 429 {
			var upstream *errs.UpstreamError
			require.ErrorAs(t, err, &upstream)
			require.ErrorIs(t, err, errs.ErrRateLimited)
			require.Equal(t, 2*time.Hour, upstream.RetryAfter)
		}
	}
	require.Zero(t, source.refreshCount.Load())
	p.baseURL = "https://custom.invalid"
	_, err = p.FetchQuota(t.Context())
	require.ErrorIs(t, err, errs.ErrProviderUnavailable)
	require.Equal(t, 4, calls)
}

func TestCodexRateLimit(t *testing.T) {
	p := NewSubscriptionProvider("", nil, nil, logger.NewNopLogger(), "")
	now := time.Now()
	full := domain.NewQuotaWindow(100, now.Add(3*time.Hour), now, 5*time.Hour, domain.QuotaHeaders)
	for _, tc := range []struct {
		name, body string
		window     *domain.QuotaWindow
		quota      bool
		wait       time.Duration
	}{
		{"transient", `{"error":{"type":"rate_limit_exceeded","message":"private"}}`, nil, false, 15 * time.Second},
		{"malformed", `{"error":{"type":"usage_limit_reached"`, nil, false, 15 * time.Second},
		{"structured", `{"error":{"type":"usage_limit_reached","resets_in_seconds":7200,"message":"private"}}`, nil, true, 2 * time.Hour},
		{"absolute", fmt.Sprintf(`{"error":{"code":"usage_limit_reached","resets_at":%d}}`, now.Add(4*time.Hour).Unix()), nil, true, 4 * time.Hour},
		{"invalid", `{"error":{"code":"usage_limit_reached","resets_in_seconds":9223372036854775807}}`, nil, true, 15 * time.Second},
		{"window", `{"error":{"type":"usage_limit_reached","resets_in_seconds":5}}`, full, true, 3 * time.Hour},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resp := &http.Response{StatusCode: 429, Header: http.Header{"Retry-After": {"15"}}, Body: io.NopCloser(strings.NewReader(tc.body))}
			err := p.codexRateLimit(resp, domain.SubscriptionQuota{FiveHour: tc.window})
			var upstream *errs.UpstreamError
			require.ErrorAs(t, err, &upstream)
			require.ErrorIs(t, err, errs.ErrRateLimited)
			require.Equal(t, tc.quota, upstream.Cause == errs.ErrSubscriptionQuotaExhausted)
			require.InDelta(t, tc.wait.Seconds(), upstream.RetryAfter.Seconds(), 2)
			require.NotContains(t, err.Error(), "private")
		})
	}
}
