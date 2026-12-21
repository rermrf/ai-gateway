package job

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"ai-gateway/internal/pkg/logger"
)

type testJob struct {
	name string
	run  func(context.Context) error
}

func (j testJob) Name() string                  { return j.name }
func (j testJob) Run(ctx context.Context) error { return j.run(ctx) }

func testEntry(name string, run func(context.Context) error) Entry {
	return Entry{Job: testJob{name: name, run: run}, Options: Options{Enabled: true, Interval: 10 * time.Millisecond, Timeout: 2 * time.Second, RunOnStart: true}}
}

func awaitSignal(t *testing.T, ch <-chan struct{}) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(2 * time.Second):
		t.Fatal("job did not run")
	}
}

func startScheduler(t *testing.T, entries ...Entry) *Scheduler {
	t.Helper()
	s := NewScheduler(entries, logger.NewNopLogger())
	require.NoError(t, s.Start(t.Context()))
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		require.NoError(t, s.Shutdown(ctx))
	})
	return s
}

func TestSchedulerValidationBeforeStartup(t *testing.T) {
	var count atomic.Int32
	valid := testEntry("poll", func(context.Context) error { count.Add(1); return nil })
	badInterval, badTimeout := valid, valid
	badInterval.Job = testJob{name: "bad_interval"}
	badInterval.Options.Interval = 0
	badTimeout.Job = testJob{name: "bad_timeout"}
	badTimeout.Options.Timeout = -time.Second
	for _, invalid := range []Entry{{}, testEntry("  ", nil), testEntry(" poll ", nil), badInterval, badTimeout} {
		s := NewScheduler([]Entry{valid, invalid}, logger.NewNopLogger())
		require.Error(t, s.Start(t.Context()))
		require.NoError(t, s.Shutdown(t.Context()))
	}
	require.Zero(t, count.Load())
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	require.ErrorIs(t, NewScheduler(nil, logger.NewNopLogger()).Start(ctx), context.Canceled)
}

func TestSchedulerIndependentLoopsAndNoOverlap(t *testing.T) {
	started, finished := make(chan struct{}), make(chan struct{})
	var slowCalls, fastCalls atomic.Int32
	slow := testEntry("slow", func(ctx context.Context) error {
		if slowCalls.Add(1) == 1 {
			close(started)
		}
		<-ctx.Done()
		return ctx.Err()
	})
	fast := testEntry("fast", func(context.Context) error {
		if fastCalls.Add(1) == 5 {
			close(finished)
		}
		return nil
	})
	fast.Options.RunOnStart = false
	s := startScheduler(t, slow, fast)
	require.Error(t, s.Start(t.Context()))
	awaitSignal(t, started)
	awaitSignal(t, finished)
	require.NoError(t, s.Shutdown(t.Context()))
	require.Equal(t, int32(1), slowCalls.Load())
	require.Error(t, s.Start(t.Context()))
}

func TestSchedulerStartupAndDisabledJobs(t *testing.T) {
	started := make(chan struct{})
	enabled := testEntry("immediate", func(ctx context.Context) error { close(started); return nil })
	enabled.Options.Interval = time.Hour
	var unexpected atomic.Int32
	disabled := testEntry("disabled", func(context.Context) error { unexpected.Add(1); return nil })
	disabled.Options.Enabled = false
	delayed := testEntry("delayed", func(context.Context) error { unexpected.Add(1); return nil })
	delayed.Options.RunOnStart = false
	delayed.Options.Interval = time.Hour
	s := startScheduler(t, enabled, disabled, delayed)
	awaitSignal(t, started)
	require.NoError(t, s.Shutdown(t.Context()))
	require.Zero(t, unexpected.Load())
}

func TestSchedulerContinuesAfterPanicFailureAndDeadline(t *testing.T) {
	var calls atomic.Int32
	result := make(chan error, 1)
	recovered := make(chan struct{})
	entry := testEntry("unstable", func(ctx context.Context) error {
		switch calls.Add(1) {
		case 1:
			panic("broken job")
		case 2:
			return errors.New("transient failure")
		case 3:
			<-ctx.Done()
			result <- ctx.Err()
			return ctx.Err()
		case 4:
			close(recovered)
		}
		return nil
	})
	entry.Options.Timeout = 35 * time.Millisecond
	startScheduler(t, entry)
	awaitSignal(t, recovered)
	require.ErrorIs(t, <-result, context.DeadlineExceeded)
}

func TestSchedulerShutdownDeadline(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	s := startScheduler(t, testEntry("slow shutdown", func(ctx context.Context) error {
		close(started)
		<-ctx.Done()
		<-release
		return nil
	}))
	awaitSignal(t, started)
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Millisecond)
	defer cancel()
	err := s.Shutdown(ctx)
	close(release)
	require.ErrorIs(t, err, context.DeadlineExceeded)
	require.NoError(t, s.Shutdown(t.Context()))
}

func TestSchedulerParentCancellation(t *testing.T) {
	started, exited := make(chan struct{}), make(chan struct{})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	s := NewScheduler([]Entry{testEntry("wait", func(ctx context.Context) error {
		close(started)
		<-ctx.Done()
		close(exited)
		return ctx.Err()
	})}, logger.NewNopLogger())
	require.NoError(t, s.Start(ctx))
	awaitSignal(t, started)
	cancel()
	awaitSignal(t, exited)
	require.NoError(t, s.Shutdown(t.Context()))
}
