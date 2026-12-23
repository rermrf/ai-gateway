package traffic

import (
	"sync"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
)

func TestStoreTracksGlobalAndUserRPMAcrossSeconds(t *testing.T) {
	r := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: r.Addr(), MaxRetries: -1})
	t.Cleanup(func() { _ = client.Close() })
	store := New(client)
	ctx := t.Context()

	for range 3 {
		require.NoError(t, store.Record(ctx, 10))
	}
	for range 2 {
		require.NoError(t, store.Record(ctx, 20))
	}
	global, err := store.GlobalRPM(ctx)
	require.NoError(t, err)
	require.EqualValues(t, 5, global)
	users, err := store.UserRPMs(ctx, []int64{10, 20, 30})
	require.NoError(t, err)
	require.EqualValues(t, map[int64]int64{10: 3, 20: 2, 30: 0}, users)

	r.SetTime(time.Now().Add(61 * time.Second))
	global, err = store.GlobalRPM(ctx)
	require.NoError(t, err)
	require.Zero(t, global)
	users, err = store.UserRPMs(ctx, []int64{10, 20})
	require.NoError(t, err)
	require.EqualValues(t, map[int64]int64{10: 0, 20: 0}, users)
}

func TestStoreRecordIsAtomicForConcurrentWriters(t *testing.T) {
	r := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: r.Addr(), MaxRetries: -1})
	t.Cleanup(func() { _ = client.Close() })
	store := New(client)
	const writers = 32
	var wg sync.WaitGroup
	for range writers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			require.NoError(t, store.Record(t.Context(), 10))
		}()
	}
	wg.Wait()
	got, err := store.GlobalRPM(t.Context())
	require.NoError(t, err)
	require.EqualValues(t, writers, got)
}
