package provideroauth

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"ai-gateway/config"
	"ai-gateway/internal/domain"
	"ai-gateway/internal/errs"
	"ai-gateway/internal/pkg/logger"
	"ai-gateway/internal/repository/repositorytest"
)

func newTestAnthropicService(t *testing.T, tokenURL string, providers map[int64]*domain.Provider) (Service, *repositorytest.OAuthRepository) {
	t.Helper()
	cfg := config.DefaultConfig()
	cfg.Auth.EncryptionKey = "anthropic-test-secret"
	cfg.Auth.AnthropicOAuth.AuthorizeURL = "https://claude.ai/oauth/authorize"
	cfg.Auth.AnthropicOAuth.TokenURL = tokenURL
	cfg.Auth.AnthropicOAuth.ClientID = "test-claude-client"
	cfg.Auth.AnthropicOAuth.RedirectURI = "https://console.anthropic.com/oauth/code/callback"
	cfg.Auth.AnthropicOAuth.RefreshBefore = 5 * time.Minute

	oauthRepo := newStubOAuthRepo()
	svc, err := NewService(&stubProviderRepo{providers: providers}, oauthRepo, nil, cfg, logger.NewNopLogger())
	require.NoError(t, err)
	return svc, oauthRepo
}

func TestAnthropicPKCEFlowAndHashCallback(t *testing.T) {
	var capturedChallenge string
	authServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, http.MethodPost, r.Method)
		require.Equal(t, "application/json", r.Header.Get("Content-Type"))
		var body map[string]string
		require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
		require.Equal(t, "authorization_code", body["grant_type"])
		require.Equal(t, "claude_code_123", body["code"])
		require.Equal(t, "test-claude-client", body["client_id"])
		require.Equal(t, "https://console.anthropic.com/oauth/code/callback", body["redirect_uri"])

		sum := sha256.Sum256([]byte(body["code_verifier"]))
		require.Equal(t, capturedChallenge, base64.RawURLEncoding.EncodeToString(sum[:]))

		_ = json.NewEncoder(w).Encode(map[string]any{
			"access_token":  "sk-ant-oat01-pkce-token",
			"refresh_token": "sk-ant-ort01-pkce-refresh",
			"token_type":    "Bearer",
			"expires_in":    28800,
			"account": map[string]any{
				"uuid":          "acc_uuid_1",
				"email_address": "claude@example.com",
			},
			"organization": map[string]any{
				"uuid": "org_uuid_1",
				"name": "My Org",
			},
		})
	}))
	defer authServer.Close()

	providers := map[int64]*domain.Provider{
		30: {ID: 30, Name: "claude-max", Type: domain.ProtocolAnthropic, AuthType: domain.AuthTypeAnthropicOAuth},
	}
	svc, oauthRepo := newTestAnthropicService(t, authServer.URL, providers)

	startRes, err := svc.StartAnthropicPKCE(t.Context(), 30, 7)
	require.NoError(t, err)
	u, err := url.Parse(startRes.AuthorizeURL)
	require.NoError(t, err)
	require.Equal(t, "true", u.Query().Get("code"))
	require.Equal(t, "S256", u.Query().Get("code_challenge_method"))
	capturedChallenge = u.Query().Get("code_challenge")
	require.NotEmpty(t, capturedChallenge)

	// Anthropic 控制台返回的 code#state 格式
	hashInput := "claude_code_123#" + startRes.State
	status, err := svc.CompleteAnthropicPKCE(t.Context(), 30, 7, hashInput, "", "")
	require.NoError(t, err)
	require.True(t, status.Connected)
	require.Equal(t, "claude@example.com", status.Email)
	require.Equal(t, "acc_uuid_1", status.AccountID)
	require.Equal(t, "org_uuid_1", status.OrganizationID)
	require.Equal(t, domain.OAuthMethodPKCE, status.AuthMethod)

	// 确认密文落库
	stored, err := oauthRepo.GetByProviderID(t.Context(), 30)
	require.NoError(t, err)
	require.Equal(t, domain.ProtocolAnthropic, stored.ProviderType)
	require.NotContains(t, stored.AccessTokenEnc, "sk-ant-oat01-pkce-token")
	require.NotContains(t, stored.RefreshTokenEnc, "sk-ant-ort01-pkce-refresh")

	// 重放应被拒绝
	_, err = svc.CompleteAnthropicPKCE(t.Context(), 30, 7, hashInput, "", "")
	require.Error(t, err)
	require.Equal(t, errs.CodeInvalidParameter, errs.GetCode(err))

	tok, err := svc.GetAccessToken(t.Context(), 30)
	require.NoError(t, err)
	require.Equal(t, "sk-ant-oat01-pkce-token", tok.AccessToken)
}

func TestAnthropicImportSetupTokenAndCredentialsJSON(t *testing.T) {
	var refreshCalls atomic.Int32
	authServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		refreshCalls.Add(1)
		require.Equal(t, "application/json", r.Header.Get("Content-Type"))
		var body map[string]string
		require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
		require.Equal(t, "refresh_token", body["grant_type"])
		require.Equal(t, "test-claude-client", body["client_id"])
		_ = json.NewEncoder(w).Encode(map[string]any{
			"access_token":  "sk-ant-oat01-refreshed",
			"refresh_token": "sk-ant-ort01-rotated",
			"expires_in":    28800,
			"account":       map[string]any{"email_address": "max@example.com"},
		})
	}))
	defer authServer.Close()

	providers := map[int64]*domain.Provider{
		31: {ID: 31, Name: "claude-setup", Type: domain.ProtocolAnthropic, AuthType: domain.AuthTypeAnthropicOAuth},
		32: {ID: 32, Name: "claude-creds", Type: domain.ProtocolAnthropic, AuthType: domain.AuthTypeAnthropicOAuth},
	}
	svc, oauthRepo := newTestAnthropicService(t, authServer.URL, providers)

	// 1. 错误前缀的 API Key 必须拒绝
	_, err := svc.ImportAnthropicAuth(t.Context(), 31, "sk-ant-api03-not-oauth")
	require.Error(t, err)
	require.Equal(t, errs.CodeInvalidParameter, errs.GetCode(err))

	// 2. 导入 setup-token（长期令牌，无 refresh_token）
	status, err := svc.ImportAnthropicAuth(t.Context(), 31, "sk-ant-oat01-long-lived-token")
	require.NoError(t, err)
	require.True(t, status.Connected)
	require.Equal(t, domain.OAuthMethodSetupToken, status.AuthMethod)
	tok, err := svc.GetAccessToken(t.Context(), 31)
	require.NoError(t, err)
	require.Equal(t, "sk-ant-oat01-long-lived-token", tok.AccessToken)

	// setup-token 不支持强制刷新（传相同 failedToken 模拟 401）
	_, err = svc.ForceRefresh(t.Context(), 31, "sk-ant-oat01-long-lived-token")
	require.Error(t, err)
	require.Equal(t, errs.CodeInvalidParameter, errs.GetCode(err))

	// 3. 导入 ~/.claude/.credentials.json（过期毫秒时间戳 + refreshToken -> 自动刷新校验）
	expiredMs := time.Now().Add(-time.Hour).UnixMilli()
	credsJSON := `{"claudeAiOauth":{"accessToken":"sk-ant-oat01-old","refreshToken":"sk-ant-ort01-init","expiresAt":` +
		jsonNumber(expiredMs) + `,"subscriptionType":"max"}}`
	status, err = svc.ImportAnthropicAuth(t.Context(), 32, credsJSON)
	require.NoError(t, err)
	require.True(t, status.Connected)
	require.Equal(t, "max", status.PlanType)
	require.Equal(t, "max@example.com", status.Email)
	require.Equal(t, int32(1), refreshCalls.Load())

	// 4. RefreshExpiring 仅刷新带 refresh_token 且临期的记录，跳过 setup-token
	stored, err := oauthRepo.GetByProviderID(t.Context(), 32)
	require.NoError(t, err)
	stored.ExpiresAt = time.Now().Add(2 * time.Minute)
	require.NoError(t, oauthRepo.Upsert(t.Context(), stored))
	require.NoError(t, svc.RefreshExpiring(t.Context()))
	require.Equal(t, int32(2), refreshCalls.Load())
}

func jsonNumber(v int64) string {
	b, _ := json.Marshal(v)
	return string(b)
}
