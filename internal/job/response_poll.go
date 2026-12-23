package job

import (
	"context"

	"ai-gateway/internal/service/chat"
)

// ResponsePollJob 每次触发只处理一批，剩余记录留给下一轮或其他实例。
type ResponsePollJob struct {
	svc chat.PersistentService
}

func NewResponsePollJob(svc chat.PersistentService) *ResponsePollJob {
	return &ResponsePollJob{svc: svc}
}

func (*ResponsePollJob) Name() string { return "response_poll" }

func (j *ResponsePollJob) Run(ctx context.Context) error {
	return j.svc.PollPendingResponses(ctx)
}
