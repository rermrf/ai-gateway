// Package repositorytest 提供服务层与 HTTP 集成测试共用的内存仓库。
package repositorytest

import (
	"context"
	"sync"
	"time"

	"ai-gateway/internal/domain"
)

type OAuthRepository struct {
	mu     sync.RWMutex
	creds  map[int64]*domain.ProviderOAuthCredential
	leases map[int64]time.Time
}

func NewOAuthRepository() *OAuthRepository {
	return &OAuthRepository{creds: make(map[int64]*domain.ProviderOAuthCredential), leases: make(map[int64]time.Time)}
}

func (r *OAuthRepository) Upsert(_ context.Context, cred *domain.ProviderOAuthCredential) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	cp := *cred
	r.creds[cred.ProviderID] = &cp
	delete(r.leases, cred.ProviderID)
	return nil
}

func (r *OAuthRepository) GetByProviderID(_ context.Context, providerID int64) (*domain.ProviderOAuthCredential, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	c := r.creds[providerID]
	if c == nil {
		return nil, nil
	}
	cp := *c
	return &cp, nil
}

func (r *OAuthRepository) ListByProviderIDs(_ context.Context, ids []int64) (map[int64]*domain.ProviderOAuthCredential, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make(map[int64]*domain.ProviderOAuthCredential)
	for _, id := range ids {
		if c := r.creds[id]; c != nil {
			cp := *c
			out[id] = &cp
		}
	}
	return out, nil
}

func (r *OAuthRepository) ListExpiring(_ context.Context, before, now time.Time) ([]domain.ProviderOAuthCredential, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var out []domain.ProviderOAuthCredential
	for _, c := range r.creds {
		if (c.Status == domain.OAuthStatusActive || c.Status == domain.OAuthStatusExpired) &&
			!c.ExpiresAt.After(before) && c.RefreshTokenEnc != "" &&
			(c.NextRefreshAfter == nil || !c.NextRefreshAfter.After(now)) {
			out = append(out, *c)
		}
	}
	return out, nil
}

func (r *OAuthRepository) TryLeaseRefresh(_ context.Context, id int64, revision string, ttl time.Duration) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := time.Now()
	if c := r.creds[id]; c == nil || c.Revision != revision || r.leases[id].After(now) {
		return false, nil
	}
	r.leases[id] = now.Add(ttl)
	return true, nil
}

func (r *OAuthRepository) UpdateIfCurrent(_ context.Context, cred *domain.ProviderOAuthCredential, revision string) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if current := r.creds[cred.ProviderID]; current == nil || current.Revision != revision {
		return false, nil
	}
	cp := *cred
	r.creds[cred.ProviderID] = &cp
	delete(r.leases, cred.ProviderID)
	return true, nil
}

func (r *OAuthRepository) DeleteByProviderID(_ context.Context, providerID int64) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.creds, providerID)
	delete(r.leases, providerID)
	return nil
}
