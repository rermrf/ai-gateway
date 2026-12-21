package job

import "context"

// ResponsePoller 负责领取一批待处理的响应、查询上游并结算已结束的任务。
type ResponsePoller interface {
	PollPendingResponses(ctx context.Context) error
}

// ResponsePollJob 每次触发只处理一批，剩余记录留给下一轮或其他实例。
type ResponsePollJob struct{ poller ResponsePoller }

func NewResponsePollJob(poller ResponsePoller) *ResponsePollJob {
	return &ResponsePollJob{poller: poller}
}

func (*ResponsePollJob) Name() string { return "response_poll" }

func (j *ResponsePollJob) Run(ctx context.Context) error {
	return j.poller.PollPendingResponses(ctx)
}
