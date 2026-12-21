package provideroauth

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"ai-gateway/config"
	"ai-gateway/internal/domain"
	"ai-gateway/internal/errs"
	"ai-gateway/internal/pkg/logger"
)

type recordingObserver struct {
	mu          sync.Mutex
	invalidated []int64
	recovered   []int64
}

func (o *recordingObserver) OnCredentialInvalidated(providerID int64, _ string) {
	o.mu.Lock()
	o.invalidated = append(o.invalidated, providerID)
	o.mu.Unlock()
}

func (o *recordingObserver) OnCredentialRecovered(providerID int64) {
	o.mu.Lock()
	o.recovered = append(o.recovered, providerID)
	o.mu.Unlock()
}

func TestComputeRefreshBackoffScheduleAndJitter(t *testing.T) {
	noJitter := func() float64 { return 0.5 }
	require.Equal(t, 1*time.Minute, computeRefreshBackoff(1, noJitter))
	require.Equal(t, 5*time.Minute, computeRefreshBackoff(2, noJitter))
	require.Equal(t, 15*time.Minute, computeRefreshBackoff(3, noJitter))
	require.Equal(t, 30*time.Minute, computeRefreshBackoff(4, noJitter))
	require.Equal(t, 1*time.Hour, computeRefreshBackoff(5, noJitter))
	require.Equal(t, 1*time.Hour, computeRefreshBackoff(9, noJitter))

	// 验证 ±20% 抖动上下界
	require.Equal(t, 48*time.Second, computeRefreshBackoff(1, func() float64 { return 0.0 }))
	require.Equal(t, 72*time.Second, computeRefreshBackoff(1, func() float64 { return 1.0 }))
}

func TestTransientRefreshFailureBackoffAndRecovery(t *testing.T) {
	var failMode atomic.Bool
	failMode.Store(true)
	var refreshCalls atomic.Int32

	now := time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)
	freshJWT := makeTestJWT(t, map[string]any{
		"email": "retry@example.com",
		"exp":   now.Add(10 * 24 * time.Hour).Unix(),
		"https://api.openai.com/auth": map[string]any{
			"chatgpt_account_id": "acct_retry",
		},
	})

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		refreshCalls.Add(1)
		if failMode.Load() {
			w.WriteHeader(http.StatusBadGateway)
			_, _ = w.Write([]byte(`{"error":"upstream_timeout"}`))
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"access_token":  freshJWT,
			"refresh_token": "rt_recovered",
			"expires_in":    10 * 24 * 3600,
		})
	}))
	defer server.Close()

	providers := map[int64]*domain.Provider{
		40: {ID: 40, Name: "openai-backoff", Type: domain.ProtocolOpenAI, AuthType: domain.AuthTypeOpenAIOAuth, Enabled: true},
	}
	cfg := config.DefaultConfig()
	cfg.Auth.EncryptionKey = "backoff-test-key"
	cfg.Auth.OpenAIOAuth.Issuer = server.URL
	cfg.Auth.OpenAIOAuth.RefreshBefore = 6 * time.Hour

	oauthRepo := newStubOAuthRepo()
	svcRaw, err := NewService(&stubProviderRepo{providers: providers}, oauthRepo, nil, cfg, logger.NewNopLogger())
	require.NoError(t, err)
	svc := svcRaw.(*service)
	svc.nowFn = func() time.Time { return now }
	svc.randFn = func() float64 { return 0.5 } // 确定性 0% 抖动
	svc.sleepFn = func(context.Context, time.Duration) error { return nil }

	obs := &recordingObserver{}
	svc.RegisterObserver(obs)

	accEnc, err := svc.cipher.Encrypt("still_valid_token")
	require.NoError(t, err)
	rtEnc, err := svc.cipher.Encrypt("rt_v1")
	require.NoError(t, err)

	// 剩余 3h（落在 6h RefreshBefore 内，但尚未过期）
	require.NoError(t, oauthRepo.Upsert(t.Context(), &domain.ProviderOAuthCredential{
		ProviderID:      40,
		ProviderType:    domain.ProtocolOpenAI,
		AuthMethod:      domain.OAuthMethodPKCE,
		AccountID:       "acct_retry",
		AccessTokenEnc:  accEnc,
		RefreshTokenEnc: rtEnc,
		ExpiresAt:       now.Add(3 * time.Hour),
		Status:          domain.OAuthStatusActive,
	}))

	// 第 1 次临时失败：retryCount=1，退避 1 分钟，不触发永久隔离
	require.Error(t, svc.RefreshExpiring(t.Context()))
	require.Equal(t, int32(1), refreshCalls.Load())
	stored, err := oauthRepo.GetByProviderID(t.Context(), 40)
	require.NoError(t, err)
	require.Equal(t, domain.OAuthStatusActive, stored.Status)
	require.Equal(t, 1, stored.RetryCount)
	require.NotNil(t, stored.NextRefreshAfter)
	require.Equal(t, now.Add(1*time.Minute), *stored.NextRefreshAfter)
	require.Empty(t, obs.invalidated)

	// 退避期内再次执行 RefreshExpiring：必须跳过，不得请求上游
	now = now.Add(30 * time.Second)
	require.NoError(t, svc.RefreshExpiring(t.Context()))
	require.Equal(t, int32(1), refreshCalls.Load())

	// 退避期内调用 GetAccessToken：当前 access_token 仍未过期，应直接复用而不触发上游刷新
	tok, err := svc.GetAccessToken(t.Context(), 40)
	require.NoError(t, err)
	require.Equal(t, "still_valid_token", tok.AccessToken)
	require.Equal(t, int32(1), refreshCalls.Load())

	// 超过第 1 次退避后再次失败：retryCount=2，退避升级为 5 分钟
	now = now.Add(31 * time.Second)
	require.Error(t, svc.RefreshExpiring(t.Context()))
	require.Equal(t, int32(2), refreshCalls.Load())
	stored, _ = oauthRepo.GetByProviderID(t.Context(), 40)
	require.Equal(t, 2, stored.RetryCount)
	require.Equal(t, now.Add(5*time.Minute), *stored.NextRefreshAfter)

	// 上游恢复 + 时间越过第 2 次退避：刷新成功，清零退避并通知观察者恢复
	failMode.Store(false)
	now = now.Add(5*time.Minute + time.Second)
	require.NoError(t, svc.RefreshExpiring(t.Context()))
	require.Equal(t, int32(3), refreshCalls.Load())

	stored, _ = oauthRepo.GetByProviderID(t.Context(), 40)
	require.Equal(t, domain.OAuthStatusActive, stored.Status)
	require.Equal(t, 0, stored.RetryCount)
	require.Nil(t, stored.NextRefreshAfter)
	require.Empty(t, stored.LastError)
	require.Equal(t, []int64{40}, obs.recovered)
}

func TestPermanentRefreshFailureIsolatesAndStopsAutoRetry(t *testing.T) {
	var refreshCalls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		refreshCalls.Add(1)
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":"invalid_grant"}`))
	}))
	defer server.Close()

	providers := map[int64]*domain.Provider{
		41: {ID: 41, Name: "openai-revoked", Type: domain.ProtocolOpenAI, AuthType: domain.AuthTypeOpenAIOAuth, Enabled: true},
	}
	svcRaw, oauthRepo := newTestService(t, server.URL, providers)
	svc := svcRaw.(*service)
	svc.sleepFn = func(context.Context, time.Duration) error { return nil }

	obs := &recordingObserver{}
	svc.RegisterObserver(obs)

	accEnc, _ := svc.cipher.Encrypt("revoked_access")
	rtEnc, _ := svc.cipher.Encrypt("revoked_refresh")
	require.NoError(t, oauthRepo.Upsert(t.Context(), &domain.ProviderOAuthCredential{
		ProviderID:      41,
		ProviderType:    domain.ProtocolOpenAI,
		AuthMethod:      domain.OAuthMethodPKCE,
		AccessTokenEnc:  accEnc,
		RefreshTokenEnc: rtEnc,
		ExpiresAt:       time.Now().Add(time.Minute),
		Status:          domain.OAuthStatusActive,
	}))

	// 触发永久失效：置为 error、清空 next_refresh_after、通知隔离
	require.Error(t, svc.RefreshExpiring(t.Context()))
	require.Equal(t, int32(1), refreshCalls.Load())
	stored, _ := oauthRepo.GetByProviderID(t.Context(), 41)
	require.Equal(t, domain.OAuthStatusError, stored.Status)
	require.Equal(t, 1, stored.RetryCount)
	require.Nil(t, stored.NextRefreshAfter)
	require.Equal(t, []int64{41}, obs.invalidated)

	// 后续定时任务不再扫描 error 状态的凭据
	require.NoError(t, svc.RefreshExpiring(t.Context()))
	require.Equal(t, int32(1), refreshCalls.Load())

	// 请求路径 GetAccessToken 直接快速失败，不再请求上游
	_, err := svc.GetAccessToken(t.Context(), 41)
	require.Error(t, err)
	require.Equal(t, errs.CodeProviderUnavailable, errs.GetCode(err))
	require.Equal(t, int32(1), refreshCalls.Load())
}

func TestPerVendorRefreshWindowsNoCrossVendorOverRefresh(t *testing.T) {
	var openAICalls atomic.Int32
	var claudeCalls atomic.Int32
	var sleepCalls atomic.Int32

	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	freshOpenAI := makeTestJWT(t, map[string]any{
		"exp": now.Add(10 * 24 * time.Hour).Unix(),
	})

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/oauth/token":
			openAICalls.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token":  freshOpenAI,
				"refresh_token": "rt_o_new",
				"expires_in":    10 * 24 * 3600,
			})
		case "/v1/oauth/token":
			claudeCalls.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token":  "sk-ant-oat01-new",
				"refresh_token": "sk-ant-ort01-new",
				"expires_in":    28800,
			})
		}
	}))
	defer server.Close()

	// 使用生产默认的分厂商窗口：OpenAI 6h（后台 12h） / Anthropic 45m（后台 90m）
	cfg := config.DefaultConfig()
	require.Equal(t, 6*time.Hour, cfg.Auth.OpenAIOAuth.RefreshBefore)
	require.Equal(t, 45*time.Minute, cfg.Auth.AnthropicOAuth.RefreshBefore)
	cfg.Auth.EncryptionKey = "vendor-window-key"
	cfg.Auth.OpenAIOAuth.Issuer = server.URL
	cfg.Auth.AnthropicOAuth.TokenURL = server.URL + "/v1/oauth/token"

	providers := map[int64]*domain.Provider{
		101: {ID: 101, Name: "openai-due", Type: domain.ProtocolOpenAI, AuthType: domain.AuthTypeOpenAIOAuth},
		102: {ID: 102, Name: "openai-fresh", Type: domain.ProtocolOpenAI, AuthType: domain.AuthTypeOpenAIOAuth},
		103: {ID: 103, Name: "claude-fresh-6h", Type: domain.ProtocolAnthropic, AuthType: domain.AuthTypeAnthropicOAuth},
		104: {ID: 104, Name: "claude-due-60m", Type: domain.ProtocolAnthropic, AuthType: domain.AuthTypeAnthropicOAuth},
	}

	oauthRepo := newStubOAuthRepo()
	svcRaw, err := NewService(&stubProviderRepo{providers: providers}, oauthRepo, nil, cfg, logger.NewNopLogger())
	require.NoError(t, err)
	svc := svcRaw.(*service)
	svc.nowFn = func() time.Time { return now }
	svc.sleepFn = func(_ context.Context, d time.Duration) error {
		if d > 0 {
			sleepCalls.Add(1)
		}
		return nil
	}

	enc := func(v string) string {
		s, e := svc.cipher.Encrypt(v)
		require.NoError(t, e)
		return s
	}

	// OpenAI 剩余 10h（<= 12h 后台窗口 -> 应刷新）
	require.NoError(t, oauthRepo.Upsert(t.Context(), &domain.ProviderOAuthCredential{
		ProviderID: 101, ProviderType: domain.ProtocolOpenAI, AuthMethod: domain.OAuthMethodPKCE,
		AccessTokenEnc: enc("o1"), RefreshTokenEnc: enc("r1"),
		ExpiresAt: now.Add(10 * time.Hour), Status: domain.OAuthStatusActive,
	}))
	// OpenAI 剩余 20h（> 12h -> 不应刷新）
	require.NoError(t, oauthRepo.Upsert(t.Context(), &domain.ProviderOAuthCredential{
		ProviderID: 102, ProviderType: domain.ProtocolOpenAI, AuthMethod: domain.OAuthMethodPKCE,
		AccessTokenEnc: enc("o2"), RefreshTokenEnc: enc("r2"),
		ExpiresAt: now.Add(20 * time.Hour), Status: domain.OAuthStatusActive,
	}))
	// Claude 剩余 6h（虽然 < OpenAI 的 12h，但远大于 Claude 自身的 90m 后台窗口 -> 绝不能误刷！）
	require.NoError(t, oauthRepo.Upsert(t.Context(), &domain.ProviderOAuthCredential{
		ProviderID: 103, ProviderType: domain.ProtocolAnthropic, AuthMethod: domain.OAuthMethodPKCE,
		AccessTokenEnc: enc("c1"), RefreshTokenEnc: enc("cr1"),
		ExpiresAt: now.Add(6 * time.Hour), Status: domain.OAuthStatusActive,
	}))
	// Claude 剩余 60m（<= 90m 后台窗口 -> 应刷新）
	require.NoError(t, oauthRepo.Upsert(t.Context(), &domain.ProviderOAuthCredential{
		ProviderID: 104, ProviderType: domain.ProtocolAnthropic, AuthMethod: domain.OAuthMethodPKCE,
		AccessTokenEnc: enc("c2"), RefreshTokenEnc: enc("cr2"),
		ExpiresAt: now.Add(60 * time.Minute), Status: domain.OAuthStatusActive,
	}))

	require.NoError(t, svc.RefreshExpiring(t.Context()))
	require.Equal(t, int32(1), openAICalls.Load())
	require.Equal(t, int32(1), claudeCalls.Load())
	require.Equal(t, int32(1), sleepCalls.Load(), "多账号刷新之间应有随机错峰等待")

	snap := svc.RefreshJobSnapshot()
	require.Equal(t, 2, snap.LastChecked)
	require.Equal(t, 2, snap.LastRefreshed)
	require.Equal(t, 0, snap.LastFailed)
}
