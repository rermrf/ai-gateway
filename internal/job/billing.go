package job

import (
	"context"

	"ai-gateway/internal/service/billing"
)

type BillingJob struct {
	svc billing.Service
}

func NewBillingJob(svc billing.Service) *BillingJob {
	return &BillingJob{svc: svc}
}

func (*BillingJob) Name() string { return "billing_recovery" }

func (j *BillingJob) Run(ctx context.Context) error {
	return j.svc.Recover(ctx)
}
