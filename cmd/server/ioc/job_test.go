package ioc

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"ai-gateway/config"
	"ai-gateway/internal/job"
	"ai-gateway/internal/pkg/logger"
	"ai-gateway/internal/service/chat"
)

type maintenanceStub struct {
	chat.Service
	poll    chan struct{}
	cleanup chan struct{}
}

func (s maintenanceStub) PollPendingResponses(context.Context) error    { close(s.poll); return nil }
func (s maintenanceStub) CleanupExpiredResponses(context.Context) error { close(s.cleanup); return nil }

func TestRegisteredJobs(t *testing.T) {
	cfg := config.DefaultConfig()
	cfg.Jobs.ResponsePoll.Interval = time.Hour
	cfg.Jobs.ResponseCleanup.Enabled = false
	cfg.Jobs.ResponseCleanup.RunOnStart = true
	svc := maintenanceStub{poll: make(chan struct{}), cleanup: make(chan struct{})}
	entries := provideJobs(svc, cfg)
	require.Len(t, entries, 2)
	require.Equal(t, "response_poll", entries[0].Job.Name())
	require.Equal(t, "response_cleanup", entries[1].Job.Name())
	s := job.NewScheduler(entries, logger.NewNopLogger())
	require.NoError(t, s.Start(t.Context()))
	select {
	case <-svc.poll:
	case <-time.After(time.Second):
		t.Fatal("missing startup poll")
	}
	require.NoError(t, s.Shutdown(t.Context()))
	select {
	case <-svc.cleanup:
		t.Fatal("disabled cleanup job was run")
	default:
	}
	require.NoError(t, entries[1].Job.Run(t.Context()))
	select {
	case <-svc.cleanup:
	default:
		t.Fatal("cleanup did not reach service")
	}
}
