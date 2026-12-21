package provideroauth

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"ai-gateway/config"
	"ai-gateway/internal/domain"
	"ai-gateway/internal/pkg/logger"
)

func TestBatchRefreshExpiringAndForceModes(t *testing.T) {
	var openAIRefreshes atomic.Int32
	var claudeRefreshes atomic.Int32

	freshOpenAIJWT := makeTestJWT(t, map[string]any{
		"email": "fresh@example.com",
		"exp":   time.Now().Add(72 * time.Hour).Unix(),
		"https://api.openai.com/auth": map[string]any{
			"chatgpt_account_id": "acct_fresh",
			"chatgpt_plan_type":  "plus",
		},
	})

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/oauth/token":
			openAIRefreshes.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token":  freshOpenAIJWT,
				"refresh_token": "rt_openai_new",
				"expires_in":    72 * 3600,
			})
		case "/v1/oauth/token":
			claudeRefreshes.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token":  "sk-ant-oat01-batch-new",
				"refresh_token": "sk-ant-ort01-batch-new",
				"expires_in":    28800,
				"account":       map[string]any{"email_address": "claude@example.com"},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	cfg := config.DefaultConfig()
	cfg.Auth.EncryptionKey = "batch-test-key"
	cfg.Auth.OpenAIOAuth.Issuer = server.URL
	cfg.Auth.AnthropicOAuth.TokenURL = server.URL + "/v1/oauth/token"
	cfg.Auth.OpenAIOAuth.RefreshBefore = 10 * time.Minute
	cfg.Auth.AnthropicOAuth.RefreshBefore = 10 * time.Minute

	providers := map[int64]*domain.Provider{
		1: {ID: 1, Name: "openai-fresh", Type: domain.ProtocolOpenAI, AuthType: domain.AuthTypeOpenAIOAuth, Enabled: true},
		2: {ID: 2, Name: "openai-expiring", Type: domain.ProtocolOpenAI, AuthType: domain.AuthTypeOpenAIOAuth, Enabled: true},
		3: {ID: 3, Name: "claude-errored", Type: domain.ProtocolAnthropic, AuthType: domain.AuthTypeAnthropicOAuth, Enabled: true},
		4: {ID: 4, Name: "claude-setup", Type: domain.ProtocolAnthropic, AuthType: domain.AuthTypeAnthropicOAuth, Enabled: true},
		5: {ID: 5, Name: "openai-unbound", Type: domain.ProtocolOpenAI, AuthType: domain.AuthTypeOpenAIOAuth, Enabled: true},
		6: {ID: 6, Name: "regular-apikey", Type: domain.ProtocolOpenAI, AuthType: domain.AuthTypeAPIKey, APIKey: "sk-1", Enabled: true},
	}

	oauthRepo := newStubOAuthRepo()
	svcRaw, err := NewService(&stubProviderRepo{providers: providers}, oauthRepo, nil, cfg, logger.NewNopLogger())
	require.NoError(t, err)
	svc := svcRaw.(*service)

	enc := func(s string) string {
		v, e := svc.cipher.Encrypt(s)
		require.NoError(t, e)
		return v
	}

	// 1: 充足 (>24h)
	require.NoError(t, oauthRepo.Upsert(t.Context(), &domain.ProviderOAuthCredential{
		ProviderID: 1, ProviderType: domain.ProtocolOpenAI, AuthMethod: domain.OAuthMethodPKCE,
		AccessTokenEnc: enc("tok1"), RefreshTokenEnc: enc("rt1"),
		ExpiresAt: time.Now().Add(48 * time.Hour), Status: domain.OAuthStatusActive,
	}))
	// 2: 临期 (<24h)
	require.NoError(t, oauthRepo.Upsert(t.Context(), &domain.ProviderOAuthCredential{
		ProviderID: 2, ProviderType: domain.ProtocolOpenAI, AuthMethod: domain.OAuthMethodPKCE,
		AccessTokenEnc: enc("tok2"), RefreshTokenEnc: enc("rt2"),
		ExpiresAt: time.Now().Add(2 * time.Hour), Status: domain.OAuthStatusActive,
	}))
	// 3: 异常状态
	require.NoError(t, oauthRepo.Upsert(t.Context(), &domain.ProviderOAuthCredential{
		ProviderID: 3, ProviderType: domain.ProtocolAnthropic, AuthMethod: domain.OAuthMethodPKCE,
		AccessTokenEnc: enc("tok3"), RefreshTokenEnc: enc("rt3"),
		ExpiresAt: time.Now().Add(48 * time.Hour), Status: domain.OAuthStatusError, LastError: "old error",
	}))
	// 4: setup-token (无 refresh_token)
	require.NoError(t, oauthRepo.Upsert(t.Context(), &domain.ProviderOAuthCredential{
		ProviderID: 4, ProviderType: domain.ProtocolAnthropic, AuthMethod: domain.OAuthMethodSetupToken,
		AccessTokenEnc: enc("sk-ant-oat01-static"), RefreshTokenEnc: "",
		ExpiresAt: time.Now().Add(365 * 24 * time.Hour), Status: domain.OAuthStatusActive,
	}))

	// 1) expiring 模式：应只刷新 id=2（临期）和 id=3（异常），跳过 id=1（充足）、id=4（setup-token）、id=5（未绑定），不包含 id=6（api_key）
	res, err := svc.BatchRefresh(t.Context(), nil, BatchRefreshExpiring, 24*time.Hour)
	require.NoError(t, err)
	require.Equal(t, 5, res.Total)
	require.Equal(t, 2, res.Refreshed)
	require.Equal(t, 3, res.Skipped)
	require.Equal(t, 0, res.Failed)
	require.Equal(t, int32(1), openAIRefreshes.Load())
	require.Equal(t, int32(1), claudeRefreshes.Load())

	// 2) force 模式指定 id=1：尽管有效期 > 24h，也应强制真实发起一次上游刷新
	res, err = svc.BatchRefresh(t.Context(), []int64{1}, BatchRefreshForce, 24*time.Hour)
	require.NoError(t, err)
	require.Equal(t, 1, res.Total)
	require.Equal(t, 1, res.Refreshed)
	require.Equal(t, int32(2), openAIRefreshes.Load())

	// 3) RefreshExpiring 应记录任务运行快照
	stored, _ := oauthRepo.GetByProviderID(t.Context(), 2)
	stored.ExpiresAt = time.Now().Add(15 * time.Minute) // 落在 (refreshBefore=10m, 2*refreshBefore=20m] 内
	require.NoError(t, oauthRepo.Upsert(t.Context(), stored))
	require.NoError(t, svc.RefreshExpiring(t.Context()))

	snap := svc.RefreshJobSnapshot()
	require.NotNil(t, snap.LastRunAt)
	require.Equal(t, 1, snap.LastChecked)
	require.Equal(t, 1, snap.LastRefreshed)
	require.Equal(t, 0, snap.LastFailed)
	require.Equal(t, int32(3), openAIRefreshes.Load())
}
