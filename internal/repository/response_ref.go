package repository

import (
	"context"
	"time"

	"ai-gateway/internal/domain"
	"ai-gateway/internal/repository/dao"
)

type ResponseRefRepository interface {
	Create(ctx context.Context, r *domain.ResponseRef) error
	Get(ctx context.Context, id string, userID, keyID int64) (*domain.ResponseRef, error)
	Finish(ctx context.Context, id string, record func(context.Context) error) error
	Delete(ctx context.Context, id string) error
	Lease(ctx context.Context, now time.Time, limit int, lease time.Duration) ([]domain.ResponseRef, error)
	Prune(ctx context.Context, before time.Time) error
}

type responseRefRepository struct{ *dao.ResponseRefDAO }

func NewResponseRefRepository(d *dao.ResponseRefDAO) ResponseRefRepository {
	return &responseRefRepository{d}
}

func (r *responseRefRepository) Create(ctx context.Context, ref *domain.ResponseRef) error {
	return r.ResponseRefDAO.Create(ctx, (*dao.ResponseRef)(ref))
}
func (r *responseRefRepository) Get(ctx context.Context, id string, userID, keyID int64) (*domain.ResponseRef, error) {
	row, err := r.ResponseRefDAO.Get(ctx, id, userID, keyID)
	return (*domain.ResponseRef)(row), err
}
func (r *responseRefRepository) Lease(ctx context.Context, now time.Time, limit int, lease time.Duration) ([]domain.ResponseRef, error) {
	rows, err := r.ResponseRefDAO.Lease(ctx, now, limit, lease)
	if err != nil {
		return nil, err
	}
	out := make([]domain.ResponseRef, len(rows))
	for i, row := range rows {
		out[i] = domain.ResponseRef(row)
	}
	return out, nil
}
