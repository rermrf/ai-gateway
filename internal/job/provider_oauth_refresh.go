package job

import "context"

// OAuthRefresher 定义后台定时预刷新供应商 OAuth 令牌的能力。
type OAuthRefresher interface {
	RefreshExpiring(ctx context.Context) error
}

type providerOAuthRefreshJob struct {
	svc OAuthRefresher
}

// NewProviderOAuthRefreshJob 创建供应商 OAuth 凭据定时预刷新任务。
func NewProviderOAuthRefreshJob(svc OAuthRefresher) Job {
	return &providerOAuthRefreshJob{svc: svc}
}

func (j *providerOAuthRefreshJob) Name() string { return "provider_oauth_refresh" }

func (j *providerOAuthRefreshJob) Run(ctx context.Context) error {
	if j.svc == nil {
		return nil
	}
	return j.svc.RefreshExpiring(ctx)
}
