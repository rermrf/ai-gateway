package provideroauth

import (
	"context"
	"time"

	"github.com/google/uuid"

	"ai-gateway/internal/domain"
	"ai-gateway/internal/errs"
	"ai-gateway/internal/pkg/logger"
)

// 只有授权和导入能新增记录。刷新成功、失败都必须匹配读取时的版本，
// 避免旧请求恢复已解绑的账号或覆盖管理员新导入的凭据。
func (s *service) saveCredential(ctx context.Context, cred *domain.ProviderOAuthCredential, expected *domain.ProviderOAuthCredential) (*domain.ProviderOAuthStatus, error) {
	var err error
	if expected == nil {
		cred.BindingID = uuid.NewString()
		cred.Revision = uuid.NewString()
		err = s.oauthRepo.Upsert(ctx, cred)
	} else {
		cred.BindingID = expected.BindingID
		err = s.updateCredential(ctx, cred, expected.Revision)
	}
	if err != nil {
		if errs.GetCode(err) == errs.CodeProviderUnavailable {
			return nil, err
		}
		s.logger.Error("failed to persist provider oauth credential", logger.Int64("providerId", cred.ProviderID), logger.Error(err))
		return nil, errs.Wrap(errs.CodeInternalError, "保存 OAuth 凭据失败", err)
	}
	s.notifyRecovered(cred.ProviderID)
	return cred.ToStatus(), nil
}

func (s *service) updateCredential(ctx context.Context, cred *domain.ProviderOAuthCredential, revision string) error {
	cred.Revision = uuid.NewString()
	updated, err := s.oauthRepo.UpdateIfCurrent(ctx, cred, revision)
	if err != nil {
		return err
	}
	if !updated {
		return errs.New(errs.CodeProviderUnavailable, "OAuth 凭据已变更或解绑，本次刷新结果已丢弃")
	}
	return nil
}

func (s *service) recordFailure(ctx context.Context, cred *domain.ProviderOAuthCredential, status, message string, retryAt *time.Time) bool {
	next := *cred
	next.Status = status
	next.LastError = message
	next.RetryCount++
	next.NextRefreshAfter = retryAt
	if err := s.updateCredential(ctx, &next, cred.Revision); err != nil {
		s.logger.Warn("failed to record oauth refresh failure", logger.Int64("providerId", cred.ProviderID), logger.Error(err))
		return false
	}
	if retryAt == nil {
		s.notifyInvalidated(cred.ProviderID, message)
	}
	return true
}

// 每次从共享存储读取当前绑定，其他实例的解绑和重新授权对下一次取令牌立即生效。
func (s *service) loadCredential(ctx context.Context, providerID int64) (*domain.ProviderOAuthCredential, error) {
	cred, err := s.oauthRepo.GetByProviderID(ctx, providerID)
	if err != nil {
		return nil, errs.Wrap(errs.CodeProviderUnavailable, "读取供应商 OAuth 凭据失败", err)
	}
	if cred == nil {
		return nil, errs.New(errs.CodeProviderUnavailable, "供应商尚未完成订阅 OAuth 授权")
	}
	return cred, nil
}

func (s *service) accessToken(cred *domain.ProviderOAuthCredential) (*AccessToken, error) {
	token, err := s.cipher.Decrypt(cred.AccessTokenEnc)
	if err != nil || token == "" {
		s.logger.Error("failed to decrypt provider access token", logger.Int64("providerId", cred.ProviderID), logger.Error(err))
		return nil, errs.New(errs.CodeProviderUnavailable, "无法解密供应商 OAuth 凭据，请重新授权")
	}
	return &AccessToken{
		BindingID:      cred.BindingID,
		AccountID:      cred.AccountID,
		OrganizationID: cred.OrganizationID,
		AccessToken:    token,
		ExpiresAt:      cred.ExpiresAt,
	}, nil
}

func (s *service) GetAccessToken(ctx context.Context, providerID int64) (*AccessToken, error) {
	cred, err := s.loadCredential(ctx, providerID)
	if err != nil {
		return nil, err
	}
	if cred.Status == domain.OAuthStatusError {
		return nil, errs.New(errs.CodeProviderUnavailable, "供应商 OAuth 授权已失效，请重新登录授权")
	}
	now := s.now()
	backoff := cred.NextRefreshAfter != nil && cred.NextRefreshAfter.After(now)
	hasRefresh := cred.RefreshTokenEnc != ""
	if cred.AccessTokenEnc != "" && now.Before(cred.ExpiresAt) &&
		(!hasRefresh || backoff || cred.ExpiresAt.Sub(now) > s.refreshBeforeFor(cred.ProviderType)) {
		return s.accessToken(cred)
	}
	if !hasRefresh {
		s.recordFailure(ctx, cred, domain.OAuthStatusExpired, "access_token 已过期且无 refresh_token", nil)
		return nil, errs.New(errs.CodeProviderUnavailable, "供应商 OAuth 令牌已过期，请重新登录")
	}
	if backoff {
		return nil, errs.New(errs.CodeProviderUnavailable, "供应商 OAuth 令牌刷新退避中，请稍后重试或手动刷新")
	}
	return s.refreshSingleflight(ctx, cred)
}

func (s *service) ForceRefresh(ctx context.Context, providerID int64, failedAccessToken string) (*AccessToken, error) {
	cred, err := s.loadCredential(ctx, providerID)
	if err != nil {
		return nil, err
	}
	// 401 到达前可能已有并发请求完成轮换。管理员主动刷新时不传失败令牌。
	if failedAccessToken != "" && cred.Status == domain.OAuthStatusActive && s.now().Before(cred.ExpiresAt) {
		current, err := s.accessToken(cred)
		if err != nil {
			return nil, err
		}
		if current.AccessToken != failedAccessToken {
			return current, nil
		}
	}
	return s.refreshSingleflight(ctx, cred)
}
