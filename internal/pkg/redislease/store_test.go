package redislease

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
)

const prefix = "test:{lease}:"

func resource(id int64) string { return fmt.Sprintf("worker:%d", id) }
func sessions(id int64) string { return fmt.Sprintf("sessions:%d", id) }

func testStore(t *testing.T, r *miniredis.Miniredis) *Store {
	t.Helper()
	client := redis.NewClient(&redis.Options{Addr: r.Addr(), MaxRetries: -1})
	t.Cleanup(func() { _ = client.Close() })
	return New(client, Options{
		Prefix: prefix, LeaseTTL: time.Minute, RenewInterval: 20 * time.Second, OperationTimeout: time.Second,
		IndexKey: func(target string) string { id, _, _ := strings.Cut(target, ":"); return "sessions:" + id },
	})
}

func TestSharedLimitAtomicAcrossInstances(t *testing.T) {
	r := miniredis.RunT(t)
	stores := []*Store{testStore(t, r), testStore(t, r)}
	ctx := t.Context()
	var wg sync.WaitGroup
	leases := make(chan *Lease, 40)
	for i := range 40 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			buckets := []Bucket{{resource(int64(i%2 + 1)), 3}, {"group:1", 4}}
			_, l, err := stores[i%2].Acquire(ctx, buckets, Affinity{})
			switch {
			case err == nil:
				leases <- l
			case !errors.Is(err, ErrLimit):
				t.Errorf("unexpected error: %v", err)
			}
		}()
	}
	wg.Wait()
	close(leases)
	require.Len(t, leases, 4)
	keys := []string{"group:1", resource(1), resource(2)}
	load, err := stores[0].Counts(ctx, keys)
	require.NoError(t, err)
	require.Equal(t, 4, load["group:1"])
	require.Equal(t, 4, load[resource(1)]+load[resource(2)])
	require.LessOrEqual(t, load[resource(1)], 3)
	require.LessOrEqual(t, load[resource(2)], 3)
	for l := range leases {
		require.NoError(t, l.Release())
		require.NoError(t, l.Release())
	}
	load, err = stores[0].Counts(ctx, keys)
	require.NoError(t, err)
	for _, n := range load {
		require.Zero(t, n)
	}
}

func TestSessionRaceAndConfirmation(t *testing.T) {
	r := miniredis.RunT(t)
	s := testStore(t, r)
	ctx := t.Context()
	b := []Bucket{{resource(1), 3}}
	a := Affinity{Key: "session", Target: "1:a", TTL: 30 * time.Minute}
	_, first, err := s.Acquire(ctx, b, a)
	require.NoError(t, err)
	_, _, err = s.Acquire(ctx, b, a)
	require.ErrorIs(t, err, ErrBindingChanged)
	a.Expected, err = s.Lookup(ctx, a.Key)
	require.NoError(t, err)
	require.True(t, strings.HasPrefix(a.Expected, "?1:a|"))
	_, second, err := s.Acquire(ctx, b, a)
	require.NoError(t, err)
	require.NoError(t, first.Release())
	require.NoError(t, second.Confirm(ctx))
	require.NoError(t, second.Release())
	value, err := s.Lookup(ctx, a.Key)
	require.NoError(t, err)
	require.Equal(t, "1:a", BindingTarget(value))
	load, err := s.Counts(ctx, []string{sessions(1)})
	require.NoError(t, err)
	require.Equal(t, 1, load[sessions(1)])
	r.FastForward(20 * time.Minute)
	a.Expected = value
	_, third, err := s.Acquire(ctx, b, a)
	require.NoError(t, err)
	require.NoError(t, third.Confirm(ctx))
	require.NoError(t, third.Release())
	r.FastForward(20 * time.Minute)
	value, err = s.Lookup(ctx, a.Key)
	require.NoError(t, err)
	require.Equal(t, "1:a", BindingTarget(value))
	r.FastForward(11 * time.Minute)
	value, err = s.Lookup(ctx, a.Key)
	require.NoError(t, err)
	require.Empty(t, value)
}

func TestLeaseLostOrAbandoned(t *testing.T) {
	r := miniredis.RunT(t)
	s := testStore(t, r)
	s.interval = 20 * time.Millisecond
	s.timeout = 100 * time.Millisecond
	keys := []Bucket{{resource(2), 1}, {"group:2", 1}}
	ctx, l, err := s.Acquire(t.Context(), keys, Affinity{})
	require.NoError(t, err)
	defer l.Release()
	r.Del(prefix + "group:2")
	select {
	case <-ctx.Done():
		require.ErrorIs(t, context.Cause(ctx), ErrLost)
	case <-time.After(time.Second):
		t.Fatal("lost lease did not cancel upstream")
	}
	r.FastForward(2 * time.Minute)
	for _, b := range keys {
		require.False(t, r.Exists(prefix+b.Key))
	}
}

func TestLeaseHeartbeat(t *testing.T) {
	r := miniredis.RunT(t)
	s := testStore(t, r)
	s.interval = 40 * time.Millisecond
	s.timeout = 100 * time.Millisecond
	s.ttl = time.Second
	ctx := t.Context()
	b := []Bucket{{resource(1), 1}}
	_, l, err := s.Acquire(ctx, b, Affinity{})
	require.NoError(t, err)
	defer l.Release()
	for i := range 2 {
		r.FastForward(700 * time.Millisecond)
		require.Eventually(t, func() bool { return r.TTL(prefix+resource(1)) > 500*time.Millisecond }, time.Second, 10*time.Millisecond, fmt.Sprint(i))
		_, _, err := s.Acquire(ctx, b, Affinity{})
		require.ErrorIs(t, err, ErrLimit)
	}
}

func TestAbsoluteLifetimeAndLateConfirmation(t *testing.T) {
	r := miniredis.RunT(t)
	s := testStore(t, r)
	ctx := t.Context()
	start := time.Now().Truncate(time.Second)
	r.SetTime(start)
	a := Affinity{Key: "life", Target: "7:abc", TTL: 30 * time.Minute, MaxLifetime: 2 * time.Hour}
	buckets := []Bucket{{resource(7), 3}}
	bind := func() *Lease {
		var err error
		a.Expected, err = s.Lookup(ctx, a.Key)
		require.NoError(t, err)
		_, l, err := s.Acquire(ctx, buckets, a)
		require.NoError(t, err)
		return l
	}
	key := prefix + "sticky:" + a.Key
	for i := range 6 {
		r.SetTime(start.Add(time.Duration(i) * 20 * time.Minute))
		if i > 0 {
			r.FastForward(20 * time.Minute)
		}
		l := bind()
		if i > 0 {
			require.Equal(t, a.Target, BindingTarget(a.Expected))
		}
		require.NoError(t, l.Confirm(ctx))
		require.NoError(t, l.Release())
	}
	require.Equal(t, 20*time.Minute, r.TTL(key))
	late := bind()
	defer late.Release()
	r.SetTime(start.Add(2 * time.Hour))
	r.FastForward(20 * time.Minute)
	fresh := bind()
	defer fresh.Release()
	require.Empty(t, a.Expected)
	require.NoError(t, fresh.Confirm(ctx))
	current, err := s.Lookup(ctx, a.Key)
	require.NoError(t, err)
	r.SetTime(start.Add(2*time.Hour + time.Minute))
	r.FastForward(time.Minute)
	require.NoError(t, late.Confirm(ctx))
	require.Equal(t, 29*time.Minute, r.TTL(key))
	after, err := s.Lookup(ctx, a.Key)
	require.NoError(t, err)
	require.Equal(t, current, after)
}

func TestReducedMaxLifetimeAppliesBeforeAdmission(t *testing.T) {
	r := miniredis.RunT(t)
	store := testStore(t, r)
	start := time.Now()
	r.SetTime(start)
	ctx := t.Context()
	a := Affinity{Key: "reduced", Target: "11:test", TTL: time.Hour}
	buckets := []Bucket{{resource(11), 1}}
	_, l, err := store.Acquire(ctx, buckets, a)
	require.NoError(t, err)
	require.NoError(t, l.Confirm(ctx))
	require.NoError(t, l.Release())
	r.SetTime(start.Add(30 * time.Minute))
	a.Expected, err = store.Lookup(ctx, a.Key)
	require.NoError(t, err)
	a.MaxLifetime = 15 * time.Minute
	_, _, err = store.Acquire(ctx, buckets, a)
	require.ErrorIs(t, err, ErrBindingChanged)
	load, err := store.Counts(ctx, []string{sessions(11), resource(11)})
	require.NoError(t, err)
	require.Zero(t, load[sessions(11)])
	require.Zero(t, load[resource(11)])
}

func TestGenericLeaseContract(t *testing.T) {
	r := miniredis.RunT(t)
	s := testStore(t, r)
	ctx := t.Context()
	_, _, err := s.Acquire(ctx, nil, Affinity{})
	require.ErrorIs(t, err, ErrInvalid)
	_, _, err = s.Acquire(ctx, []Bucket{{"pool", 1}}, Affinity{Key: "test", Target: "bad|id", TTL: time.Minute})
	require.ErrorIs(t, err, ErrInvalid)
	_, l, err := s.Acquire(ctx, []Bucket{{"pool", 1}}, Affinity{})
	require.NoError(t, err)
	defer l.Release()
	_, _, err = s.Acquire(ctx, []Bucket{{"worker", 1}, {"pool", 1}}, Affinity{})
	var full *LimitError
	require.ErrorAs(t, err, &full)
	require.Equal(t, "pool", full.Key)
	require.False(t, r.Exists(prefix+"worker"))
}
