package job

import (
	"context"

	"ai-gateway/internal/service/billing"
)

type BacklogJob struct{ service *billing.BacklogService }

func NewBacklogJob(s *billing.BacklogService) *BacklogJob { return &BacklogJob{s} }
func (*BacklogJob) Name() string                          { return "backlog_snapshot" }
func (j *BacklogJob) Run(ctx context.Context) error       { return j.service.Refresh(ctx) }
