package domain

import (
	"math"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestSubscriptionQuotaWindows(t *testing.T) {
	now := time.Now().UTC()
	reset := now.Add(2 * time.Hour)
	const width = 5 * time.Hour
	for _, v := range []float64{-1, 101, math.NaN(), math.Inf(1)} {
		require.Nil(t, NewQuotaWindow(v, reset, now, width, QuotaHeaders))
	}
	require.Nil(t, NewQuotaWindow(100, now, now, width, QuotaUsage))
	require.Nil(t, NewQuotaWindow(100, now.Add(48*time.Hour), now, width, QuotaUsage))
	q := SubscriptionQuota{
		FiveHour: NewQuotaWindow(100, reset, now, width, QuotaHeaders),
		SevenDay: NewQuotaWindow(90, time.Time{}, now, 7*24*time.Hour, QuotaUsage),
	}
	require.Equal(t, "exhausted", q.State())
	require.Equal(t, "exhausted", q.Current(reset.Add(-time.Second)).State())
	require.Equal(t, "unknown", q.Current(reset).State())
	q.FiveHour = NewQuotaWindow(100, time.Time{}, now, width, QuotaHeaders)
	require.Equal(t, "warning", q.Current(now.Add(5*time.Minute)).State())
	require.True(t, q.Current(now.Add(QuotaFreshness)).Empty())
	q = SubscriptionQuota{FiveHour: NewQuotaWindow(0, reset, now, width, QuotaHeaders)}
	require.Equal(t, "normal", q.State())
}
