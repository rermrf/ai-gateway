package anthropic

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

func TestClaudeQuotaHeaders(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	h := make(http.Header)
	h.Set("anthropic-ratelimit-unified-5h-utilization", "0.375")
	h.Set("anthropic-ratelimit-unified-7d-status", "rejected")
	h.Set("anthropic-ratelimit-unified-7d-reset", fmt.Sprint(now.Add(24*time.Hour).Unix()))
	q := claudeQuotaHeaders(h, now)
	require.Equal(t, 37.5, q.FiveHour.UsedPercent)
	require.Equal(t, 100.0, q.SevenDay.UsedPercent)
	require.Equal(t, now.Add(24*time.Hour), *q.SevenDay.ResetAt)
	h.Del("anthropic-ratelimit-unified-7d-status")
	h.Set("anthropic-ratelimit-unified-5h-utilization", "90")
	h.Set("anthropic-ratelimit-unified-7d_oi-utilization", "1")
	require.True(t, claudeQuotaHeaders(h, now).Empty())
}

func TestClaudeQuotaQuery(t *testing.T) {
	client := &http.Client{Transport: usageTransport(func(r *http.Request) (*http.Response, error) {
		require.Equal(t, "https://api.anthropic.com/api/oauth/usage", r.URL.String())
		require.Equal(t, "GET", r.Method)
		body := fmt.Sprintf(`{"five_hour":{"utilization":0.5,"resets_at":%q},"seven_day":{"utilization":null},"seven_day_sonnet":{"utilization":100}}`, time.Now().Add(time.Hour).Format(time.RFC3339))
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	p := NewSubscriptionProvider("", &stubAnthropicTokenSource{token: "example"}, client, logger.NewNopLogger(), SubscriptionOptions{})
	q, err := p.FetchQuota(t.Context())
	require.NoError(t, err)
	require.Equal(t, domain.QuotaUsage, q.FiveHour.Source)
	require.Equal(t, 0.5, q.FiveHour.UsedPercent)
	require.Nil(t, q.SevenDay)
	p.baseURL = "https://example.invalid"
	require.False(t, p.SupportsQuotaQuery())
}

func TestClaudeRateLimitScope(t *testing.T) {
	now := time.Now()
	for _, tc := range []struct {
		name, field, value   string
		aggregate, exhausted bool
	}{
		{"temporary", "", "", false, false},
		{"aggregate", "", "", true, true},
		{"model", "7d_oi-Status", "rejected", true, false},
		{"overage", "Overage-Status", "rejected", true, false},
		{"specific", "Representative-Claim", "model_specific", true, false},
		{"shared", "5h-Status", "rejected", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := make(http.Header)
			h.Set("Retry-After", "45")
			h.Set(unifiedHeader+"Reset", fmt.Sprint(now.Add(time.Hour).Unix()))
			if tc.aggregate {
				h.Set(unifiedHeader+"Status", "rejected")
			}
			if tc.field != "" {
				h.Set(unifiedHeader+tc.field, tc.value)
			}
			q := claudeRejectionQuota(h, now)
			require.Equal(t, tc.exhausted, q.State() == domain.QuotaExhausted)
			resp := &http.Response{Header: h, StatusCode: 429, Body: io.NopCloser(strings.NewReader("private"))}
			err := claudeRateLimit(resp, q)
			require.NotContains(t, err.Error(), "private")
			var up *errs.UpstreamError
			require.ErrorAs(t, err, &up)
			require.Equal(t, tc.exhausted, up.Cause == errs.ErrSubscriptionQuotaExhausted)
			require.Equal(t, tc.name == "model", up.ModelOnly)
			if !tc.exhausted {
				require.Equal(t, 45*time.Second, up.RetryAfter)
			}
		})
	}
}
