package native

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"ai-gateway/internal/errs"
	"ai-gateway/internal/pkg/logger"
)

func TestParseRetryAfter(t *testing.T) {
	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)

	require.Equal(t, 120*time.Second, parseRetryAfter("120", now))
	require.Equal(t, time.Hour, parseRetryAfter("99999", now))
	require.Equal(t, time.Duration(0), parseRetryAfter("0", now))
	require.Equal(t, time.Duration(0), parseRetryAfter("-5", now))
	require.Equal(t, time.Duration(0), parseRetryAfter("invalid", now))

	future := now.Add(90 * time.Second).Format(http.TimeFormat)
	require.Equal(t, 90*time.Second, parseRetryAfter(future, now))

	past := now.Add(-10 * time.Second).Format(http.TimeFormat)
	require.Equal(t, time.Duration(0), parseRetryAfter(past, now))

	h := http.Header{}
	h.Set("retry-after-ms", "45000")
	require.Equal(t, 45*time.Second, ParseRetryAfterHeaders(h, now))

	h.Set("retry-after-ms", "150")
	require.Equal(t, time.Second, ParseRetryAfterHeaders(h, now))
}

func TestRejectionPopulatesRetryAfterAndOverloadCause(t *testing.T) {
	t.Run("429 with Retry-After seconds", func(t *testing.T) {
		resp := &http.Response{
			StatusCode: http.StatusTooManyRequests,
			Header:     http.Header{"Retry-After": []string{"75"}},
			Body:       io.NopCloser(strings.NewReader(`{"error":"rate_limit"}`)),
		}
		err := Rejection(resp, logger.NewNopLogger())
		var up *errs.UpstreamError
		require.True(t, errors.As(err, &up))
		require.Equal(t, http.StatusTooManyRequests, up.Status)
		require.Equal(t, 75*time.Second, up.RetryAfter)
		require.True(t, errors.Is(err, errs.ErrRateLimited))
	})

	t.Run("529 overloaded with retry-after-ms", func(t *testing.T) {
		resp := &http.Response{
			StatusCode: 529,
			Header:     http.Header{"Retry-After-Ms": []string{"30000"}},
			Body:       io.NopCloser(strings.NewReader(`{"error":"overloaded"}`)),
		}
		err := Rejection(resp, logger.NewNopLogger())
		var up *errs.UpstreamError
		require.True(t, errors.As(err, &up))
		require.Equal(t, 529, up.Status)
		require.Equal(t, 30*time.Second, up.RetryAfter)
		require.True(t, errors.Is(err, errs.ErrProviderOverloaded))
	})
}
