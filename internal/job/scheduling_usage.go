package job

import "context"

// UsageRefresher 负责从已结算的用量记录生成调度快照。
type UsageRefresher interface {
	RefreshUsage(ctx context.Context) error
}

type UsageSnapshotJob struct{ refresher UsageRefresher }

func NewUsageSnapshotJob(refresher UsageRefresher) *UsageSnapshotJob {
	return &UsageSnapshotJob{refresher: refresher}
}

func (*UsageSnapshotJob) Name() string { return "scheduling_usage" }

func (j *UsageSnapshotJob) Run(ctx context.Context) error {
	return j.refresher.RefreshUsage(ctx)
}
