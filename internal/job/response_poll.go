package job

import "context"

type ResponsePoller interface {
	PollPendingResponses(ctx context.Context) error
}

type ResponsePollJob struct{ poller ResponsePoller }

func NewResponsePollJob(poller ResponsePoller) *ResponsePollJob {
	return &ResponsePollJob{poller: poller}
}

func (*ResponsePollJob) Name() string { return "response_poll" }

func (j *ResponsePollJob) Run(ctx context.Context) error {
	return j.poller.PollPendingResponses(ctx)
}
