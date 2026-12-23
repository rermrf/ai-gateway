package job

import (
	"context"

	"ai-gateway/internal/service/chat"
)

// ResponseCleanupJob 定期清理网关本地元数据，不会删除上游保存的响应。
type ResponseCleanupJob struct {
	svc chat.PersistentService
}

func NewResponseCleanupJob(svc chat.PersistentService) *ResponseCleanupJob {
	return &ResponseCleanupJob{svc: svc}
}

func (*ResponseCleanupJob) Name() string { return "response_cleanup" }

func (j *ResponseCleanupJob) Run(ctx context.Context) error {
	return j.svc.CleanupExpiredResponses(ctx)
}
