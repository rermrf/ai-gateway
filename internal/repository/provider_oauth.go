package repository

import (
	"context"
	"time"

	"ai-gateway/internal/domain"
	"ai-gateway/internal/repository/dao"
)

// ProviderOAuthRepository 定义供应商 OAuth 凭据的存储库接口。
type ProviderOAuthRepository interface {
	Upsert(ctx context.Context, cred *domain.ProviderOAuthCredential) error
	GetByProviderID(ctx context.Context, providerID int64) (*domain.ProviderOAuthCredential, error)
	ListByProviderIDs(ctx context.Context, providerIDs []int64) (map[int64]*domain.ProviderOAuthCredential, error)
	ListExpiring(ctx context.Context, before, now time.Time) ([]domain.ProviderOAuthCredential, error)
	TryLeaseRefresh(ctx context.Context, providerID int64, revision string, ttl time.Duration) (bool, error)
	UpdateIfCurrent(ctx context.Context, cred *domain.ProviderOAuthCredential, revision string) (bool, error)
	DeleteByProviderID(ctx context.Context, providerID int64) error
}

type providerOAuthRepository struct {
	dao dao.ProviderOAuthDAO
}

// NewProviderOAuthRepository 创建 ProviderOAuthRepository。
func NewProviderOAuthRepository(d dao.ProviderOAuthDAO) ProviderOAuthRepository {
	return &providerOAuthRepository{dao: d}
}

func oauthCredentialRow(c *domain.ProviderOAuthCredential) *dao.ProviderOAuthCredential {
	return &dao.ProviderOAuthCredential{
		Revision:         c.Revision,
		ProviderID:       c.ProviderID,
		ProviderType:     c.ProviderType,
		AuthMethod:       c.AuthMethod,
		OrganizationID:   c.OrganizationID,
		BindingID:        c.BindingID,
		AccountID:        c.AccountID,
		Email:            c.Email,
		PlanType:         c.PlanType,
		AccessTokenEnc:   c.AccessTokenEnc,
		RefreshTokenEnc:  c.RefreshTokenEnc,
		ExpiresAt:        c.ExpiresAt,
		LastRefreshedAt:  c.LastRefreshedAt,
		Status:           c.Status,
		LastError:        c.LastError,
		RetryCount:       c.RetryCount,
		NextRefreshAfter: c.NextRefreshAfter,
		CreatedAt:        c.CreatedAt,
		UpdatedAt:        c.UpdatedAt,
	}
}

func (r *providerOAuthRepository) toDomain(c *dao.ProviderOAuthCredential) *domain.ProviderOAuthCredential {
	if c == nil {
		return nil
	}
	return &domain.ProviderOAuthCredential{
		Revision:         c.Revision,
		ProviderID:       c.ProviderID,
		ProviderType:     c.ProviderType,
		AuthMethod:       c.AuthMethod,
		OrganizationID:   c.OrganizationID,
		BindingID:        c.BindingID,
		AccountID:        c.AccountID,
		Email:            c.Email,
		PlanType:         c.PlanType,
		AccessTokenEnc:   c.AccessTokenEnc,
		RefreshTokenEnc:  c.RefreshTokenEnc,
		ExpiresAt:        c.ExpiresAt,
		LastRefreshedAt:  c.LastRefreshedAt,
		Status:           c.Status,
		LastError:        c.LastError,
		RetryCount:       c.RetryCount,
		NextRefreshAfter: c.NextRefreshAfter,
		CreatedAt:        c.CreatedAt,
		UpdatedAt:        c.UpdatedAt,
	}
}

func (r *providerOAuthRepository) Upsert(ctx context.Context, cred *domain.ProviderOAuthCredential) error {
	row := oauthCredentialRow(cred)
	if err := r.dao.Upsert(ctx, row); err != nil {
		return err
	}
	cred.CreatedAt = row.CreatedAt
	cred.UpdatedAt = row.UpdatedAt
	return nil
}

func (r *providerOAuthRepository) GetByProviderID(ctx context.Context, providerID int64) (*domain.ProviderOAuthCredential, error) {
	row, err := r.dao.GetByProviderID(ctx, providerID)
	if err != nil {
		return nil, err
	}
	return r.toDomain(row), nil
}

func (r *providerOAuthRepository) ListByProviderIDs(ctx context.Context, providerIDs []int64) (map[int64]*domain.ProviderOAuthCredential, error) {
	rows, err := r.dao.ListByProviderIDs(ctx, providerIDs)
	if err != nil {
		return nil, err
	}
	result := make(map[int64]*domain.ProviderOAuthCredential, len(rows))
	for i := range rows {
		c := r.toDomain(&rows[i])
		result[c.ProviderID] = c
	}
	return result, nil
}

func (r *providerOAuthRepository) ListExpiring(ctx context.Context, before, now time.Time) ([]domain.ProviderOAuthCredential, error) {
	rows, err := r.dao.ListExpiring(ctx, before, now)
	if err != nil {
		return nil, err
	}
	out := make([]domain.ProviderOAuthCredential, len(rows))
	for i := range rows {
		out[i] = *r.toDomain(&rows[i])
	}
	return out, nil
}

func (r *providerOAuthRepository) TryLeaseRefresh(ctx context.Context, providerID int64, revision string, ttl time.Duration) (bool, error) {
	return r.dao.TryLeaseRefresh(ctx, providerID, revision, ttl)
}

func (r *providerOAuthRepository) UpdateIfCurrent(ctx context.Context, cred *domain.ProviderOAuthCredential, revision string) (bool, error) {
	return r.dao.UpdateIfCurrent(ctx, oauthCredentialRow(cred), revision)
}

func (r *providerOAuthRepository) DeleteByProviderID(ctx context.Context, providerID int64) error {
	return r.dao.DeleteByProviderID(ctx, providerID)
}
