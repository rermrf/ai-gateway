package job

import "context"

type QuotaRefresher interface {
	RefreshQuotas(context.Context) error
}

type subscriptionQuotaJob struct {
	svc QuotaRefresher
}

func NewSubscriptionQuotaJob(svc QuotaRefresher) Job {
	return &subscriptionQuotaJob{svc: svc}
}

func (*subscriptionQuotaJob) Name() string { return "subscription_quota" }

func (j *subscriptionQuotaJob) Run(ctx context.Context) error {
	return j.svc.RefreshQuotas(ctx)
}
