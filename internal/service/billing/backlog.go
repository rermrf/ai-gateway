package billing

import (
	"context"
	"errors"
	"fmt"
	"time"

	"ai-gateway/internal/domain"
	"ai-gateway/internal/pkg/metrics"
	"ai-gateway/internal/repository"
)

type BacklogService struct{ repo *repository.BacklogRepository }

func NewBacklogService(repo *repository.BacklogRepository) *BacklogService {
	return &BacklogService{repo}
}

func (s *BacklogService) Refresh(ctx context.Context) error {
	m := metrics.From(ctx)
	if m == nil {
		return nil
	}
	now := time.Now()
	var failures []error
	for _, source := range []struct {
		name   string
		states []string
		read   func(context.Context, time.Time) (map[string]domain.Backlog, error)
	}{
		{"spool", []string{"spool"}, s.repo.Spool},
		{"billing", []string{"new", "retry_due", "backoff", "manual", "due"}, s.repo.Billing},
		{"responses", []string{"pending", "overdue"}, s.repo.Responses},
	} {
		sample, cancel := context.WithTimeout(ctx, 3*time.Second)
		rows, err := source.read(sample, now)
		cancel()
		if err != nil {
			failures = append(failures, fmt.Errorf("%s snapshot: %w", source.name, err))
		}
		for _, state := range source.states {
			row := rows[state]
			var age time.Duration
			if row.Oldest != nil {
				age = now.Sub(*row.Oldest)
			}
			m.Backlog(source.name == "responses", state, row.Count, age, err == nil)
		}
		m.Snapshot(source.name, err == nil)
	}
	return errors.Join(failures...)
}
