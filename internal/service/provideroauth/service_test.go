package provideroauth

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"ai-gateway/config"
	"ai-gateway/internal/domain"
	"ai-gateway/internal/errs"
	"ai-gateway/internal/pkg/logger"
	"ai-gateway/internal/repository"
	"ai-gateway/internal/repository/repositorytest"
)

type stubProviderRepo struct {
	repository.ProviderRepository
	mu        sync.RWMutex
	providers map[int64]*domain.Provider
}

func (r *stubProviderRepo) Create(_ context.Context, p *domain.Provider) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	cp := *p
	r.providers[p.ID] = &cp
	return nil
}
func (r *stubProviderRepo) Update(_ context.Context, p *domain.Provider) error {
	return r.Create(context.Background(), p)
}
func (r *stubProviderRepo) Delete(_ context.Context, id int64) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.providers, id)
	return nil
}
func (r *stubProviderRepo) GetByID(_ context.Context, id int64) (*domain.Provider, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	p := r.providers[id]
	if p == nil {
		return nil, nil
	}
	cp := *p
	return &cp, nil
}
func (r *stubProviderRepo) GetByName(_ context.Context, name string) (*domain.Provider, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	for _, p := range r.providers {
		if p.Name == name {
			cp := *p
			return &cp, nil
		}
	}
	return nil, nil
}
func (r *stubProviderRepo) List(_ context.Context) ([]domain.Provider, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]domain.Provider, 0, len(r.providers))
	for _, p := range r.providers {
		out = append(out, *p)
	}
	return out, nil
}
func (r *stubProviderRepo) GetDefaultByType(_ context.Context, _ string) (*domain.Provider, error) {
	return nil, nil
}

func newStubOAuthRepo() *repositorytest.OAuthRepository {
	return repositorytest.NewOAuthRepository()
}

func makeTestJWT(t *testing.T, claims map[string]any) string {
	t.Helper()
	header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"RS256","typ":"JWT"}`))
	payloadBytes, err := json.Marshal(claims)
	require.NoError(t, err)
	payload := base64.RawURLEncoding.EncodeToString(payloadBytes)
	return header + "." + payload + ".sig"
}

func newTestService(t *testing.T, issuer string, providers map[int64]*domain.Provider) (Service, *repositorytest.OAuthRepository) {
	t.Helper()
	cfg := config.DefaultConfig()
	cfg.Auth.EncryptionKey = "unit-test-encryption-key"
	cfg.Auth.OpenAIOAuth.Issuer = issuer
	cfg.Auth.OpenAIOAuth.ClientID = "test-client-id"
	cfg.Auth.OpenAIOAuth.RedirectURI = "http://localhost:1455/auth/callback"
	cfg.Auth.OpenAIOAuth.RefreshBefore = 5 * time.Minute

	oauthRepo := newStubOAuthRepo()
	svc, err := NewService(&stubProviderRepo{providers: providers}, oauthRepo, nil, cfg, logger.NewNopLogger())
	require.NoError(t, err)
	return svc, oauthRepo
}

func TestOpenAIPKCEFlowAndReplayProtection(t *testing.T) {
	var capturedChallenge string
	accessExp := time.Now().Add(time.Hour).Truncate(time.Second)
	accessJWT := makeTestJWT(t, map[string]any{
		"exp": accessExp.Unix(),
		"https://api.openai.com/auth": map[string]any{
			"chatgpt_account_id": "acct_12345",
			"chatgpt_plan_type":  "plus",
		},
	})
	idJWT := makeTestJWT(t, map[string]any{
		"email": "alice@example.com",
		"https://api.openai.com/auth": map[string]any{
			"chatgpt_account_id": "acct_12345",
			"chatgpt_plan_type":  "plus",
		},
	})

	authServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/oauth/token", r.URL.Path)
		require.Equal(t, "codex_cli_rs", r.Header.Get("originator"))
		require.Contains(t, r.Header.Get("User-Agent"), "codex_cli_rs/")
		require.NoError(t, r.ParseForm())
		require.Equal(t, "authorization_code", r.Form.Get("grant_type"))
		require.Equal(t, "auth_code_xyz", r.Form.Get("code"))
		require.Equal(t, "test-client-id", r.Form.Get("client_id"))
		require.Equal(t, "http://localhost:1455/auth/callback", r.Form.Get("redirect_uri"))

		verifier := r.Form.Get("code_verifier")
		sum := sha256.Sum256([]byte(verifier))
		require.Equal(t, capturedChallenge, base64.RawURLEncoding.EncodeToString(sum[:]))

		_ = json.NewEncoder(w).Encode(map[string]any{
			"access_token":  accessJWT,
			"refresh_token": "rt_secret_1",
			"id_token":      idJWT,
			"expires_in":    3600,
		})
	}))
	defer authServer.Close()

	providers := map[int64]*domain.Provider{
		10: {ID: 10, Name: "sub-openai", Type: domain.ProtocolOpenAI, AuthType: domain.AuthTypeOpenAIOAuth},
		11: {ID: 11, Name: "other-sub", Type: domain.ProtocolOpenAI, AuthType: domain.AuthTypeOpenAIOAuth},
	}
	svc, oauthRepo := newTestService(t, authServer.URL, providers)

	startRes, err := svc.StartOpenAIPKCE(t.Context(), 10, 1)
	require.NoError(t, err)
	u, err := url.Parse(startRes.AuthorizeURL)
	require.NoError(t, err)
	require.Equal(t, "/oauth/authorize", u.Path)
	require.Equal(t, "S256", u.Query().Get("code_challenge_method"))
	require.Equal(t, startRes.State, u.Query().Get("state"))
	capturedChallenge = u.Query().Get("code_challenge")
	require.NotEmpty(t, capturedChallenge)

	// 跨 provider 提交 state 应被拒绝（并且消耗掉该 state）
	_, err = svc.CompleteOpenAIPKCE(t.Context(), 11, 1, "http://localhost:1455/auth/callback?code=auth_code_xyz&state="+startRes.State, "", "")
	require.Error(t, err)
	require.Equal(t, errs.CodeInvalidParameter, errs.GetCode(err))

	// 重新发起正常授权
	startRes, err = svc.StartOpenAIPKCE(t.Context(), 10, 1)
	require.NoError(t, err)
	u, _ = url.Parse(startRes.AuthorizeURL)
	capturedChallenge = u.Query().Get("code_challenge")

	callback := "http://localhost:1455/auth/callback?code=auth_code_xyz&state=" + startRes.State
	status, err := svc.CompleteOpenAIPKCE(t.Context(), 10, 1, callback, "", "")
	require.NoError(t, err)
	require.True(t, status.Connected)
	require.Equal(t, "alice@example.com", status.Email)
	require.Equal(t, "acct_12345", status.AccountID)
	require.Equal(t, "plus", status.PlanType)
	require.Equal(t, domain.OAuthMethodPKCE, status.AuthMethod)

	// 验证落库为密文
	stored, err := oauthRepo.GetByProviderID(t.Context(), 10)
	require.NoError(t, err)
	require.NotContains(t, stored.AccessTokenEnc, accessJWT)
	require.NotContains(t, stored.RefreshTokenEnc, "rt_secret_1")

	// 重放同一 state 应失败
	_, err = svc.CompleteOpenAIPKCE(t.Context(), 10, 1, callback, "", "")
	require.Error(t, err)
	require.Equal(t, errs.CodeInvalidParameter, errs.GetCode(err))

	// 验证能够解密取到明文 AccessToken
	tok, err := svc.GetAccessToken(t.Context(), 10)
	require.NoError(t, err)
	require.Equal(t, accessJWT, tok.AccessToken)
	require.Equal(t, "acct_12345", tok.AccountID)
}

func TestImportAuthJSONAndSingleflightRefresh(t *testing.T) {
	var refreshCalls atomic.Int32
	freshExp := time.Now().Add(2 * time.Hour).Truncate(time.Second)
	freshJWT := makeTestJWT(t, map[string]any{
		"email": "bob@example.com",
		"exp":   freshExp.Unix(),
		"https://api.openai.com/auth": map[string]any{
			"chatgpt_account_id": "acct_bob",
			"chatgpt_plan_type":  "pro",
		},
	})
	expiredJWT := makeTestJWT(t, map[string]any{
		"email": "bob@example.com",
		"exp":   time.Now().Add(-time.Hour).Unix(),
	})

	authServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		refreshCalls.Add(1)
		time.Sleep(40 * time.Millisecond)
		require.NoError(t, r.ParseForm())
		require.Equal(t, "refresh_token", r.Form.Get("grant_type"))
		_ = json.NewEncoder(w).Encode(map[string]any{
			"access_token":  freshJWT,
			"refresh_token": "rt_rotated",
			"expires_in":    7200,
		})
	}))
	defer authServer.Close()

	providers := map[int64]*domain.Provider{
		20: {ID: 20, Name: "import-sub", Type: domain.ProtocolOpenAI, AuthType: domain.AuthTypeOpenAIOAuth},
	}
	svc, oauthRepo := newTestService(t, authServer.URL, providers)

	// 1) 过期 access_token + 无 refresh_token 必须报错
	_, err := svc.ImportOpenAIAuthJSON(t.Context(), 20, `{"access_token":"`+expiredJWT+`"}`)
	require.Error(t, err)
	require.Equal(t, errs.CodeInvalidParameter, errs.GetCode(err))

	// 2) 导入 Codex auth.json（access_token 已过期，带 refresh_token -> 立即触发刷新验证）
	codexJSON := `{"tokens":{"access_token":"` + expiredJWT + `","refresh_token":"rt_initial","account_id":"acct_bob"}}`
	status, err := svc.ImportOpenAIAuthJSON(t.Context(), 20, codexJSON)
	require.NoError(t, err)
	require.True(t, status.Connected)
	require.Equal(t, "bob@example.com", status.Email)
	require.Equal(t, "acct_bob", status.AccountID)
	require.Equal(t, "pro", status.PlanType)
	require.Equal(t, int32(1), refreshCalls.Load())

	// 3) 模拟令牌即将过期，并发调用 GetAccessToken 应通过 singleflight 只刷新一次
	stored, err := oauthRepo.GetByProviderID(t.Context(), 20)
	require.NoError(t, err)
	stored.ExpiresAt = time.Now().Add(time.Minute)
	require.NoError(t, oauthRepo.Upsert(t.Context(), stored))

	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			tok, gErr := svc.GetAccessToken(t.Context(), 20)
			require.NoError(t, gErr)
			require.Equal(t, freshJWT, tok.AccessToken)
		}()
	}
	wg.Wait()
	require.Equal(t, int32(2), refreshCalls.Load())

	// 4) 使用已过期的 failedToken 调用 ForceRefresh 时应直接复用新 token 不再请求上游
	tok, err := svc.ForceRefresh(t.Context(), 20, "stale_previous_token")
	require.NoError(t, err)
	require.Equal(t, freshJWT, tok.AccessToken)
	require.Equal(t, int32(2), refreshCalls.Load())

	// 5) RefreshExpiring 扫描临期记录并刷新
	stored, _ = oauthRepo.GetByProviderID(t.Context(), 20)
	stored.ExpiresAt = time.Now().Add(2 * time.Minute)
	require.NoError(t, oauthRepo.Upsert(t.Context(), stored))
	require.NoError(t, svc.RefreshExpiring(t.Context()))
	require.Equal(t, int32(3), refreshCalls.Load())
}
