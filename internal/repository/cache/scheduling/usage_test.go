package scheduling

import (
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"

	"ai-gateway/config"
	"ai-gateway/internal/domain"
)

func TestSnapshotLease(t *testing.T) {
	snapshot := domain.UsageSnapshot{Usage: map[string]domain.RecentUsage{"channel:1": {Hour: domain.UsageTotals{Input: 100}}}}
	r := miniredis.RunT(t)
	a, b := testStore(t, r), testStore(t, r)
	ctx := t.Context()
	first, err := a.ClaimRefresh(ctx)
	require.NoError(t, err)
	require.NotEmpty(t, first)
	held, err := b.ClaimRefresh(ctx)
	require.NoError(t, err)
	require.Empty(t, held)
	r.FastForward(domain.UsageSnapshotInterval)
	second, err := b.ClaimRefresh(ctx)
	require.NoError(t, err)
	snapshot.AsOf = time.Now()
	require.NoError(t, b.Publish(ctx, second, snapshot))
	require.Error(t, a.Publish(ctx, first, domain.UsageSnapshot{}))
	require.Equal(t, snapshot.Usage, a.RecentUsage(ctx).Usage)
	r.FastForward(time.Minute)
	require.Nil(t, testStore(t, r).RecentUsage(ctx))
}

func testStore(t *testing.T, r *miniredis.Miniredis) *Store {
	client := redis.NewClient(&redis.Options{Addr: r.Addr(), MaxRetries: -1})
	t.Cleanup(func() { _ = client.Close() })
	cfg := config.DefaultScheduler()
	cfg.Redis.OperationTimeout = time.Second
	return New(client, cfg)
}
