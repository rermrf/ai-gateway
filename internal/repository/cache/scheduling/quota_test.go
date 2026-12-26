package scheduling

import (
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/stretchr/testify/require"

	"ai-gateway/config"
	"ai-gateway/internal/domain"
)

func TestQuotaSharingAndLateWrites(t *testing.T) {
	r := miniredis.RunT(t)
	first, second := testStore(t, r), testStore(t, r)
	ctx := t.Context()
	now := time.Now().UTC()
	older := now.Add(-time.Minute)
	q := domain.SubscriptionQuota{
		FiveHour: domain.NewQuotaWindow(100, now.Add(time.Hour), now, 5*time.Hour, domain.QuotaHeaders),
	}
	require.NoError(t, first.SaveQuota(ctx, "one", q))
	late := domain.SubscriptionQuota{
		FiveHour: domain.NewQuotaWindow(0, time.Time{}, older, 5*time.Hour, domain.QuotaUsage),
		SevenDay: domain.NewQuotaWindow(60, time.Time{}, older, 7*24*time.Hour, domain.QuotaUsage),
	}
	require.NoError(t, second.SaveQuota(ctx, "one", late))
	third := testStore(t, r)
	rows := third.Quotas(ctx, []string{"one", "two"})
	require.Equal(t, "exhausted", rows["one"].State())
	require.Equal(t, 60.0, rows["one"].SevenDay.UsedPercent)
	require.True(t, rows["two"].Empty())
	require.Greater(t, r.TTL(quotaPrefix+"one:5h"), 50*time.Minute)
	require.Less(t, r.TTL(quotaPrefix+"one:7d"), 15*time.Minute)
	r.SetError("ERR unavailable")
	require.Equal(t, "exhausted", third.Quotas(ctx, []string{"one"})["one"].State())
	r.SetError("")
	q.FiveHour = domain.NewQuotaWindow(10, time.Time{}, time.Now().UTC().Add(time.Millisecond), 5*time.Hour, domain.QuotaUsage)
	require.NoError(t, first.SaveQuota(ctx, "one", q))
	require.Equal(t, "normal", third.Quotas(ctx, []string{"one"})["one"].State())
	granted, err := first.ClaimQuotaQuery(ctx, "one")
	require.NoError(t, err)
	require.True(t, granted)
	granted, err = second.ClaimQuotaQuery(ctx, "one")
	require.NoError(t, err)
	require.False(t, granted)
	r.FastForward(time.Minute)
	granted, err = second.ClaimQuotaQuery(ctx, "one")
	require.NoError(t, err)
	require.True(t, granted)
}

func TestSupersededExhaustionDoesNotReturnAfterShorterSampleExpires(t *testing.T) {
	r := miniredis.RunT(t)
	writer, peer := testStore(t, r), testStore(t, r)
	ctx := t.Context()
	now := time.Now()
	old := domain.NewQuotaWindow(100, now.Add(time.Hour), now.Add(-time.Minute), 5*time.Hour, domain.QuotaHeaders)
	require.NoError(t, writer.SaveQuota(ctx, "a", domain.SubscriptionQuota{FiveHour: old}))
	require.Equal(t, domain.QuotaExhausted, peer.Quotas(ctx, []string{"a"})["a"].State())
	recovered := domain.NewQuotaWindow(0, now.Add(250*time.Millisecond), now, 5*time.Hour, domain.QuotaUsage)
	require.NoError(t, writer.SaveQuota(ctx, "a", domain.SubscriptionQuota{FiveHour: recovered}))
	require.Greater(t, r.TTL(quotaPrefix+"a:5h"), 50*time.Minute)
	require.Eventually(t, func() bool { return time.Now().After(*recovered.ResetAt) }, time.Second, 10*time.Millisecond)
	r.FastForward(time.Second)
	require.Equal(t, domain.QuotaUnknown, peer.Quotas(ctx, []string{"a"})["a"].State())
	r.SetError("ERR unavailable")
	require.Equal(t, domain.QuotaUnknown, peer.Quotas(ctx, []string{"a"})["a"].State())
}

func TestQuotaWithoutRedis(t *testing.T) {
	s := New(nil, config.DefaultScheduler())
	ctx := t.Context()
	q := domain.SubscriptionQuota{FiveHour: domain.NewQuotaWindow(90, time.Time{}, time.Now(), 5*time.Hour, domain.QuotaHeaders)}
	require.NoError(t, s.SaveQuota(ctx, "key", q))
	require.Equal(t, q, s.Quotas(ctx, []string{"key"})["key"])
	for _, ok := range []bool{true, false} {
		granted, err := s.ClaimQuotaQuery(ctx, "key")
		require.NoError(t, err)
		require.Equal(t, ok, granted)
	}
}

func TestClaudeUnifiedPauseAcrossGateways(t *testing.T) {
	r := miniredis.RunT(t)
	writer, peer := testStore(t, r), testStore(t, r)
	now := time.Now().UTC().Truncate(time.Second)
	q := domain.SubscriptionQuota{Unified: domain.NewQuotaWindow(100, now.Add(time.Hour), now, 7*24*time.Hour, domain.QuotaHeaders)}
	require.NoError(t, writer.SaveQuota(t.Context(), "one", q))
	result := peer.Quotas(t.Context(), []string{"other", "one"})
	require.True(t, result["other"].Empty())
	sample := result["one"]
	require.Equal(t, domain.QuotaExhausted, sample.State())
	require.Nil(t, sample.FiveHour)
	require.Nil(t, sample.SevenDay)
	require.Equal(t, now.Add(time.Hour), sample.ResumeAt())
	require.True(t, sample.Current(now.Add(time.Hour)).Empty())
}

func TestQuotaQueryBackoff(t *testing.T) {
	ctx := t.Context()
	r := miniredis.RunT(t)
	first, peer := testStore(t, r), testStore(t, r)
	local := New(nil, config.DefaultScheduler())
	for _, pair := range [][2]*Store{{first, peer}, {local, local}} {
		a, b := pair[0], pair[1]
		ok, err := a.ClaimQuotaQuery(ctx, "quota")
		require.NoError(t, err)
		require.True(t, ok)
		require.Empty(t, b.QuotaRetries(ctx, []string{"quota"}))
		require.NoError(t, a.RecordQuotaFailure(ctx, "quota", 2*time.Hour))
		blocked := b.QuotaRetries(ctx, []string{"quota", "another"})
		require.Len(t, blocked, 1)
		require.WithinDuration(t, time.Now().Add(2*time.Hour), blocked["quota"], 2*time.Second)
		ok, err = b.ClaimQuotaQuery(ctx, "quota")
		require.NoError(t, err)
		require.False(t, ok)
		ok, err = b.ClaimQuotaQuery(ctx, "another")
		require.NoError(t, err)
		require.True(t, ok)
	}
}
