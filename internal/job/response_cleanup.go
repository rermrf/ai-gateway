package job

import "context"

// ResponseCleaner 按业务配置清理超过保留期且已结算的响应记录。
type ResponseCleaner interface {
	CleanupExpiredResponses(ctx context.Context) error
}

// ResponseCleanupJob 定期清理网关本地元数据，不会删除上游保存的响应。
type ResponseCleanupJob struct{ cleaner ResponseCleaner }

func NewResponseCleanupJob(cleaner ResponseCleaner) *ResponseCleanupJob {
	return &ResponseCleanupJob{cleaner: cleaner}
}

func (*ResponseCleanupJob) Name() string { return "response_cleanup" }

func (j *ResponseCleanupJob) Run(ctx context.Context) error {
	return j.cleaner.CleanupExpiredResponses(ctx)
}
