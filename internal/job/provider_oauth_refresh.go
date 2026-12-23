package job

import (
	"context"

	"ai-gateway/internal/service/provideroauth"
)

// ProviderOAuthRefreshJob 定期预刷新供应商 OAuth 凭据。
type ProviderOAuthRefreshJob struct {
	svc provideroauth.Service
}

func NewProviderOAuthRefreshJob(svc provideroauth.Service) *ProviderOAuthRefreshJob {
	return &ProviderOAuthRefreshJob{svc: svc}
}

func (*ProviderOAuthRefreshJob) Name() string { return "provider_oauth_refresh" }

func (j *ProviderOAuthRefreshJob) Run(ctx context.Context) error {
	if j.svc == nil {
		return nil
	}
	return j.svc.RefreshExpiring(ctx)
}
