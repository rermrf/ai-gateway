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
	}
	require.Zero(t, source.refreshCount.Load())
	p.baseURL = "https://custom.invalid"
	_, err = p.FetchQuota(t.Context())
	require.ErrorIs(t, err, errs.ErrProviderUnavailable)
	require.Equal(t, 4, calls)
}
