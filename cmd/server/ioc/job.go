package ioc

import (
	"time"

	"ai-gateway/config"
	"ai-gateway/internal/domain"
	"ai-gateway/internal/job"
	"ai-gateway/internal/pkg/metrics"
	"ai-gateway/internal/service/chat"
)

func provideMeter(cfg *config.Config) *metrics.Meter {
	if cfg.MetricsAddr == "" {
		return nil
	}
	return metrics.New(cfg.MetricsModels, cfg.MetricsChannels...)
}

// HTTP 和周期任务共用同一个服务实例，各自只依赖所需的接口。
func provideChatService(svc chat.PersistentService) chat.Service { return svc }

func provideResponsesConfig(cfg *config.Config) config.ResponsesConfig { return cfg.Responses }

// provideJobs 集中注册任务。新增任务无需改动 main 或 Scheduler。
func provideJobs(
	poll *job.ResponsePollJob,
	cleanup *job.ResponseCleanupJob,
	oauth *job.ProviderOAuthRefreshJob,
	usage *job.UsageSnapshotJob,
	quota *job.SubscriptionQuotaJob,
	billing *job.BillingJob,
	backlog *job.BacklogJob,
	cfg *config.Config,
) []job.Entry {
	entries := []job.Entry{
		{Job: poll, Options: job.Options(cfg.Jobs.ResponsePoll)},
		{Job: cleanup, Options: job.Options(cfg.Jobs.ResponseCleanup)},
		{Job: oauth, Options: job.Options(cfg.Jobs.ProviderOAuthRefresh)},
		{Job: usage, Options: job.Options{Enabled: true, Interval: domain.UsageSnapshotInterval, Timeout: 12 * time.Second, RunOnStart: true}},
		{Job: quota, Options: job.Options{Enabled: true, Interval: 5 * time.Minute, Timeout: 2 * time.Minute, RunOnStart: true}},
		{Job: billing, Options: job.Options{Enabled: true, Interval: 5 * time.Second, Timeout: 30 * time.Second, RunOnStart: true}},
	}
	if cfg.MetricsAddr != "" {
		entries = append(entries, job.Entry{Job: backlog, Options: job.Options{Enabled: true, Interval: 15 * time.Second, Timeout: 10 * time.Second, RunOnStart: true}})
	}
	return entries
}
