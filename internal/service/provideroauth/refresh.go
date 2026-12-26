package provideroauth

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/google/uuid"

	"ai-gateway/internal/domain"
	"ai-gateway/internal/errs"
	"ai-gateway/internal/pkg/logger"
)

const (
	refreshTimeout  = 30 * time.Second
	refreshLockWait = 2 * time.Second
	refreshLockTTL  = refreshTimeout + 5*time.Second
	unlockScript    = `if redis.call("GET", KEYS[1]) == ARGV[1] then return redis.call("DEL", KEYS[1]) else return 0 end`
)

// 同一版本的调用共享结果。重新授权后，新请求不能加入旧账号的刷新。
func (s *service) refreshSingleflight(ctx context.Context, initial *domain.ProviderOAuthCredential) (*AccessToken, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	key := fmt.Sprintf("%d:%s", initial.ProviderID, initial.Revision)
	result := s.sfGroup.DoChan(key, func() (any, error) {
		// 上游可能已轮换一次性刷新令牌。调用方取消等待时，仍需完成写回。
		refreshCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), refreshTimeout)
		defer cancel()
		return s.refreshLocked(refreshCtx, initial)
	})
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case r := <-result:
		if r.Err != nil {
			return nil, r.Err
		}
		return r.Val.(*AccessToken), nil
	}
}

func (s *service) acquireRefreshLock(ctx context.Context, providerID int64) (func(), error) {
	if s.rdb == nil {
		return func() {}, nil
	}
	lockKey := fmt.Sprintf("lock:provider:oauth:refresh:%d", providerID)
	lockVal := uuid.NewString()
	waitCtx, cancel := context.WithTimeout(ctx, refreshLockWait)
	defer cancel()
	for {
		ok, err := s.rdb.SetNX(waitCtx, lockKey, lockVal, refreshLockTTL).Result()
		if err != nil {
			s.logger.Warn("failed to acquire oauth refresh lock", logger.Int64("providerId", providerID), logger.Error(err))
			return nil, errs.New(errs.CodeProviderUnavailable, "获取 OAuth 刷新锁失败，请稍后重试")
		}
		if ok {
			return func() {
				unlockCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
				defer cancel()
				if err := s.rdb.Eval(unlockCtx, unlockScript, []string{lockKey}, lockVal).Err(); err != nil {
					s.logger.Warn("failed to release oauth refresh lock", logger.Int64("providerId", providerID), logger.Error(err))
				}
			}, nil
		}
		if err := s.sleepWithContext(waitCtx, 100*time.Millisecond); err != nil {
			return nil, errs.New(errs.CodeProviderUnavailable, "其他实例正在刷新 OAuth 凭据，请稍后重试")
		}
	}
}

func (s *service) refreshLocked(ctx context.Context, initial *domain.ProviderOAuthCredential) (access *AccessToken, refreshErr error) {
	providerID := initial.ProviderID
	unlock, err := s.acquireRefreshLock(ctx, providerID)
	if err != nil {
		return nil, err
	}
	defer unlock()

	// 扫描临期凭据和获得锁之间，其他实例可能已经刷新、解绑或更换账号。
	cred, err := s.loadCredential(ctx, providerID)
	if err != nil {
		return nil, err
	}
	if cred.Revision != initial.Revision {
		if cred.ProviderType == initial.ProviderType && cred.AccountID == initial.AccountID && cred.BindingID == initial.BindingID &&
			cred.OrganizationID == initial.OrganizationID &&
			cred.Status == domain.OAuthStatusActive && cred.NextRefreshAfter == nil && s.now().Before(cred.ExpiresAt) {
			return s.accessToken(cred)
		}
		return nil, errs.New(errs.CodeProviderUnavailable, "OAuth 凭据状态已变更，请重试")
	}

	if cred.RefreshTokenEnc == "" {
		if cred.AuthMethod == domain.OAuthMethodSetupToken {
			return nil, errs.New(errs.CodeInvalidParameter, "setup-token 属于长期令牌，不支持刷新；如已失效请重新导入")
		}
		s.recordFailure(ctx, cred, domain.OAuthStatusExpired, "缺少 refresh_token，无法自动刷新", nil)
		return nil, errs.New(errs.CodeProviderUnavailable, "缺少 refresh_token，请重新登录授权")
	}
	refreshToken, err := s.cipher.Decrypt(cred.RefreshTokenEnc)
	if err != nil || refreshToken == "" {
		return nil, errs.New(errs.CodeProviderUnavailable, "解密 refresh_token 失败，请重新授权")
	}

	// 读取该渠道最新的代理配置（独立代理 / 强制直连 / 全局代理），确保刷新链路与推理链路走一致出口。
	prov, err := s.providerRepo.GetByID(ctx, providerID)
	if err != nil {
		return nil, errs.Wrap(errs.CodeProviderUnavailable, "读取供应商配置失败", err)
	}
	if prov == nil || !prov.IsOAuth() || prov.Type != cred.ProviderType {
		return nil, errs.New(errs.CodeProviderUnavailable, "供应商配置已变更，请重新授权")
	}
	client, proxyLabel, err := s.httpClientForProvider(prov)
	if err != nil {
		s.handleRefreshFailure(ctx, cred, false, err)
		return nil, err
	}

	// 即使某个实例未启用 Redis，同一份刷新令牌也只允许一个实例提交给上游。
	leased, err := s.oauthRepo.TryLeaseRefresh(ctx, providerID, cred.Revision, refreshLockTTL)
	if err != nil {
		return nil, errs.Wrap(errs.CodeProviderUnavailable, "领取 OAuth 刷新租约失败", err)
	}
	if !leased {
		return nil, errs.New(errs.CodeProviderUnavailable, "OAuth 凭据已变更或正在刷新，请稍后重试")
	}

	started := time.Now()
	defer func() {
		result := "failed"
		if refreshErr == nil && access != nil {
			result = "success"
		}
		s.logger.Info("oauth refresh finished", logger.String("channel_id", strconv.FormatInt(providerID, 10)),
			logger.String("result", result), logger.Duration("duration", time.Since(started)))
	}()
	if cred.ProviderType == domain.ProtocolAnthropic {
		tok, permanent, err := s.requestAnthropicRefreshToken(ctx, client, proxyLabel, refreshToken)
		if err != nil {
			s.handleRefreshFailure(ctx, cred, permanent, err)
			return nil, err
		}
		if tok.RefreshToken == "" {
			tok.RefreshToken = refreshToken
		}
		next, err := s.buildAnthropicCredential(providerID, cred.AuthMethod, tok, cred.AccountID, cred.OrganizationID, cred.Email, cred.PlanType, time.Time{})
		if err != nil {
			return nil, err
		}
		status, err := s.saveCredential(ctx, next, cred)
		if err != nil {
			return nil, err
		}
		exp := s.now().Add(defaultAnthropicOAuthTTL)
		if status.ExpiresAt != nil {
			exp = *status.ExpiresAt
		}
		return &AccessToken{
			AccessToken:    tok.AccessToken,
			AccountID:      status.AccountID,
			BindingID:      status.BindingID,
			OrganizationID: status.OrganizationID,
			ExpiresAt:      exp,
		}, nil
	}

	tok, permanent, err := s.requestRefreshToken(ctx, client, proxyLabel, refreshToken)
	if err != nil {
		s.handleRefreshFailure(ctx, cred, permanent, err)
		return nil, err
	}
	if tok.RefreshToken == "" {
		tok.RefreshToken = refreshToken
	}

	next, err := s.buildOpenAICredential(providerID, cred.AuthMethod, tok, jwtClaims{
		AccountID: cred.AccountID, Email: cred.Email, PlanType: cred.PlanType,
	})
	if err != nil {
		return nil, err
	}
	status, err := s.saveCredential(ctx, next, cred)
	if err != nil {
		return nil, err
	}
	exp := time.Now().Add(time.Hour)
	if status.ExpiresAt != nil {
		exp = *status.ExpiresAt
	}
	return &AccessToken{
		AccessToken: tok.AccessToken,
		AccountID:   status.AccountID,
		BindingID:   status.BindingID,
		ExpiresAt:   exp,
	}, nil
}
