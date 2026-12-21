package job

import "context"

type ResponseCleaner interface {
	CleanupExpiredResponses(ctx context.Context) error
}

type ResponseCleanupJob struct{ cleaner ResponseCleaner }

func NewResponseCleanupJob(cleaner ResponseCleaner) *ResponseCleanupJob {
	return &ResponseCleanupJob{cleaner: cleaner}
}

func (*ResponseCleanupJob) Name() string { return "response_cleanup" }

func (j *ResponseCleanupJob) Run(ctx context.Context) error {
	return j.cleaner.CleanupExpiredResponses(ctx)
}
