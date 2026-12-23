package ioc

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"ai-gateway/config"
	"ai-gateway/internal/job"
	"ai-gateway/internal/pkg/logger"
	"ai-gateway/internal/service/billing"
	"ai-gateway/internal/service/chat"
	"ai-gateway/internal/service/gateway"
	"ai-gateway/internal/service/provideroauth"
	"ai-gateway/internal/service/usage"
)

type maintenanceStub struct {
	chat.Service
	poll    chan struct{}
	cleanup chan struct{}
}

func (s maintenanceStub) PollPendingResponses(context.Context) error    { close(s.poll); return nil }
func (s maintenanceStub) CleanupExpiredResponses(context.Context) error { close(s.cleanup); return nil }

type oauthRefreshStub struct {
	provideroauth.Service
	refreshed chan struct{}
}

func (s oauthRefreshStub) RefreshExpiring(context.Context) error { close(s.refreshed); return nil }

type quotaStub struct {
	gateway.QuotaManager
	refreshed chan struct{}
}

func (s quotaStub) RefreshQuotas(context.Context) error { close(s.refreshed); return nil }

type billingStub struct {
	billing.Service
	recovered chan struct{}
}

func (s billingStub) Recover(context.Context) error { close(s.recovered); return nil }

func TestRegisteredJobs(t *testing.T) {
	cfg := config.DefaultConfig()
	cfg.Jobs.ResponsePoll.Interval = time.Hour
	cfg.Jobs.ResponseCleanup.Enabled = false
	cfg.Jobs.ResponseCleanup.RunOnStart = true
	cfg.Jobs.ProviderOAuthRefresh.Interval = time.Hour
	svc := maintenanceStub{poll: make(chan struct{}), cleanup: make(chan struct{})}
	oauthSvc := oauthRefreshStub{refreshed: make(chan struct{})}
	quotaSvc := quotaStub{refreshed: make(chan struct{})}
	billingSvc := billingStub{recovered: make(chan struct{})}
	entries := provideJobs(
		job.NewResponsePollJob(svc),
		job.NewResponseCleanupJob(svc),
		job.NewProviderOAuthRefreshJob(oauthSvc),
		job.NewUsageSnapshotJob(usage.NewSnapshotService(nil, nil, cfg)),
		job.NewSubscriptionQuotaJob(quotaSvc),
		job.NewBillingJob(billingSvc),
		cfg,
	)
	require.Len(t, entries, 6)
	require.Equal(t, "response_poll", entries[0].Job.Name())
	require.Equal(t, "response_cleanup", entries[1].Job.Name())
	require.Equal(t, "provider_oauth_refresh", entries[2].Job.Name())
	require.Equal(t, "scheduling_usage", entries[3].Job.Name())
	require.Equal(t, "subscription_quota", entries[4].Job.Name())
	require.Equal(t, "billing_recovery", entries[5].Job.Name())
	s := job.NewScheduler(entries, logger.NewNopLogger())
	require.NoError(t, s.Start(t.Context()))
	for name, called := range map[string]<-chan struct{}{
		"response_poll":          svc.poll,
		"provider_oauth_refresh": oauthSvc.refreshed,
		"subscription_quota":     quotaSvc.refreshed,
		"billing_recovery":       billingSvc.recovered,
	} {
		select {
		case <-called:
		case <-time.After(time.Second):
			t.Fatalf("missing startup call for %s", name)
		}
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
