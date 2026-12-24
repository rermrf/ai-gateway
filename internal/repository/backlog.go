package repository

import (
	"context"
	"errors"
	"io"
	"os"
	"strings"
	"time"

	"github.com/google/uuid"

	"ai-gateway/config"
	"ai-gateway/internal/domain"
	"ai-gateway/internal/repository/dao"
)

type BacklogRepository struct {
	*dao.BacklogDAO
	dir string
}

func NewBacklogRepository(d *dao.BacklogDAO, cfg *config.Config) *BacklogRepository {
	return &BacklogRepository{d, billingDirectory(cfg)}
}

func (r *BacklogRepository) Spool(ctx context.Context, _ time.Time) (map[string]domain.Backlog, error) {
	var result domain.Backlog
	dir, err := os.Open(r.dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer func() { _ = dir.Close() }()
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		entries, err := dir.ReadDir(128)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
		for _, e := range entries {
			id, ok := strings.CutSuffix(e.Name(), ".json")
			if !ok || len(id) != 36 || uuid.Validate(id) != nil || !e.Type().IsRegular() {
				continue
			}
			info, err := e.Info()
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			if err != nil {
				return nil, err
			}
			result.Count++
			t := info.ModTime()
			if result.Oldest == nil || t.Before(*result.Oldest) {
				result.Oldest = &t
			}
		}
	}
	return map[string]domain.Backlog{"spool": result}, nil
}
