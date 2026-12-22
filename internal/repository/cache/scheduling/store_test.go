package scheduling

import (
	"errors"
	"sync"
	"testing"

	"github.com/alicebob/miniredis/v2"
	"github.com/stretchr/testify/require"

	"ai-gateway/internal/pkg/redislease"
)

func TestConcurrentUserAndKeyAdmission(t *testing.T) {
	r := miniredis.RunT(t)
	stores := []*Store{testStore(t, r), testStore(t, r)}
	ctx := t.Context()
	accepted := make(chan *redislease.Lease, 100)
	var wg sync.WaitGroup
	for i := range 100 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			buckets := []redislease.Bucket{
				{Key: User(11), Limit: 5},
				{Key: APIKey(int64(i%4 + 1)), Limit: 2},
				{Key: ProviderGroup(int64(i%3 + 1)), Limit: 10},
				{Key: Channel(int64(i + 1)), Limit: 1},
				{Key: "group:1", Limit: 10},
			}
			_, lease, err := stores[i%2].Acquire(ctx, buckets, redislease.Affinity{})
			if err == nil {
				accepted <- lease
			} else if !errors.Is(err, redislease.ErrLimit) {
				t.Errorf("unexpected error: %v", err)
			}
		}()
	}
	wg.Wait()
	close(accepted)
	require.Len(t, accepted, 5)
	counts, err := stores[0].Counts(ctx, []string{User(11), APIKey(1), APIKey(2), APIKey(3), APIKey(4), "group:1"})
	require.NoError(t, err)
	require.Equal(t, 5, counts[User(11)])
	require.Equal(t, 5, counts["group:1"])
	sum := 0
	for id := int64(1); id <= 4; id++ {
		require.LessOrEqual(t, counts[APIKey(id)], 2)
		sum += counts[APIKey(id)]
	}
	require.Equal(t, 5, sum)
	for lease := range accepted {
		require.NoError(t, lease.Release())
	}
	require.Empty(t, r.Keys())
}
