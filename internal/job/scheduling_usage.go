package job

import (
	"context"

	"ai-gateway/internal/service/usage"
)

// UsageSnapshotJob 从已结算的用量记录生成调度快照。
type UsageSnapshotJob struct {
	svc *usage.SnapshotService
}

func NewUsageSnapshotJob(svc *usage.SnapshotService) *UsageSnapshotJob {
	return &UsageSnapshotJob{svc: svc}
}

func (*UsageSnapshotJob) Name() string { return "scheduling_usage" }

func (j *UsageSnapshotJob) Run(ctx context.Context) error {
	return j.svc.RefreshUsage(ctx)
}
