package ioc

import (
	"time"

	"ai-gateway/config"
	"ai-gateway/internal/domain"
	"ai-gateway/internal/job"
	"ai-gateway/internal/service/chat"
	"ai-gateway/internal/service/provideroauth"
)

// HTTP 和周期任务共用同一个服务实例，各自只依赖所需的接口。
func provideChatService(svc chat.PersistentService) chat.Service { return svc }

func provideResponsesConfig(cfg *config.Config) config.ResponsesConfig { return cfg.Responses }

// provideJobs 集中注册任务。新增任务无需改动 main 或 Scheduler。
func provideJobs(
	svc chat.PersistentService,
	oauthSvc provideroauth.Service,
	usage *job.UsageSnapshotJob,
	quotas job.QuotaRefresher,
	cfg *config.Config,
) []job.Entry {
	return []job.Entry{
		{Job: job.NewResponsePollJob(svc), Options: job.Options(cfg.Jobs.ResponsePoll)},
		{Job: job.NewResponseCleanupJob(svc), Options: job.Options(cfg.Jobs.ResponseCleanup)},
		{Job: job.NewProviderOAuthRefreshJob(oauthSvc), Options: job.Options(cfg.Jobs.ProviderOAuthRefresh)},
		{Job: usage, Options: job.Options{Enabled: true, Interval: domain.UsageSnapshotInterval, Timeout: 12 * time.Second, RunOnStart: true}},
		{Job: job.NewSubscriptionQuotaJob(quotas), Options: job.Options{Enabled: true, Interval: 5 * time.Minute, Timeout: 2 * time.Minute, RunOnStart: true}},
	}
}
