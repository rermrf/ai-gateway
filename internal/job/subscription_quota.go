package job

import (
	"context"

	"ai-gateway/internal/service/gateway"
)

type SubscriptionQuotaJob struct {
	svc gateway.QuotaManager
}

func NewSubscriptionQuotaJob(svc gateway.QuotaManager) *SubscriptionQuotaJob {
	return &SubscriptionQuotaJob{svc: svc}
}

func (*SubscriptionQuotaJob) Name() string { return "subscription_quota" }

func (j *SubscriptionQuotaJob) Run(ctx context.Context) error {
	return j.svc.RefreshQuotas(ctx)
}
