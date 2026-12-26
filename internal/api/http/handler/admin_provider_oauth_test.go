package handler

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"ai-gateway/config"
	"ai-gateway/internal/domain"
	"ai-gateway/internal/pkg/logger"
	"ai-gateway/internal/repository"
	"ai-gateway/internal/repository/repositorytest"
	"ai-gateway/internal/service/auth"
	"ai-gateway/internal/service/catalog"
	"ai-gateway/internal/service/gateway"
	"ai-gateway/internal/service/provider"
	"ai-gateway/internal/service/providergroup"
	"ai-gateway/internal/service/provideroauth"
)

type memProviderRepo struct {
	repository.ProviderRepository
	mu    sync.RWMutex
	seq   int64
	items map[int64]*domain.Provider
}

func newMemProviderRepo() *memProviderRepo {
	return &memProviderRepo{items: make(map[int64]*domain.Provider)}
}

func (r *memProviderRepo) Create(_ context.Context, p *domain.Provider) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.seq++
	p.ID = r.seq
	cp := *p
	r.items[p.ID] = &cp
	return nil
}
func (r *memProviderRepo) Update(_ context.Context, p *domain.Provider) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	cp := *p
	r.items[p.ID] = &cp
	return nil
}
func (r *memProviderRepo) UpdateSubscriptionModels(_ context.Context, p *domain.Provider) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.items[p.ID].Models = p.Models
	return nil
}
func (r *memProviderRepo) Delete(_ context.Context, id int64) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.items, id)
	return nil
}
func (r *memProviderRepo) GetByID(_ context.Context, id int64) (*domain.Provider, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	p := r.items[id]
	if p == nil {
		return nil, nil
	}
	cp := *p
	return &cp, nil
}
func (r *memProviderRepo) GetByName(_ context.Context, name string) (*domain.Provider, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	for _, p := range r.items {
		if p.Name == name {
			cp := *p
			return &cp, nil
		}
	}
	return nil, nil
}
func (r *memProviderRepo) List(_ context.Context) ([]domain.Provider, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]domain.Provider, 0, len(r.items))
	for _, p := range r.items {
		out = append(out, *p)
	}
	return out, nil
}
func (r *memProviderRepo) GetDefaultByType(context.Context, string) (*domain.Provider, error) {
	return nil, nil
}

func newMemOAuthRepo() *repositorytest.OAuthRepository {
	return repositorytest.NewOAuthRepository()
}

func makeAdminTestJWT(t *testing.T, claims map[string]any) string {
	t.Helper()
	h := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"RS256"}`))
	p, err := json.Marshal(claims)
	require.NoError(t, err)
	return h + "." + base64.RawURLEncoding.EncodeToString(p) + ".sig"
}

func TestAdminProviderOAuthLifecycleAndTokenRedaction(t *testing.T) {
	gin.SetMode(gin.TestMode)

	accessSecret := makeAdminTestJWT(t, map[string]any{
		"email": "admin-sub@example.com",
		"exp":   time.Now().Add(time.Hour).Unix(),
		"https://api.openai.com/auth": map[string]any{
			"chatgpt_account_id": "acct_admin_1",
			"chatgpt_plan_type":  "team",
		},
	})
	refreshSecret := "rt_super_secret_value"

	var hiddenOnly atomic.Bool
	mockUpstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/oauth/token":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token":  accessSecret,
				"refresh_token": refreshSecret,
				"expires_in":    3600,
			})
		case "/codex/models":
			require.Equal(t, "Bearer "+accessSecret, r.Header.Get("Authorization"))
			require.Equal(t, "acct_admin_1", r.Header.Get("ChatGPT-Account-Id"))
			require.Equal(t, config.DefaultCodexClientVersion, r.URL.Query().Get("client_version"))
			require.Contains(t, r.UserAgent(), "/"+config.DefaultCodexClientVersion)
			if hiddenOnly.Load() {
				_, _ = w.Write([]byte(`{"models":[{"slug":"internal-hidden","visibility":"hide"}]}`))
				return
			}
			_, _ = w.Write([]byte(`{"models":[{"slug":"gpt-5.3-codex","visibility":"list","priority":1}]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer mockUpstream.Close()

	cfg := config.DefaultConfig()
	cfg.Auth.EncryptionKey = "admin-test-secret"
	cfg.Auth.OpenAIOAuth.Issuer = mockUpstream.URL
	cfg.Auth.OpenAIOAuth.CodexBaseURL = mockUpstream.URL + "/codex"

	l := logger.NewNopLogger()
	providerRepo := newMemProviderRepo()
	oauthRepo := newMemOAuthRepo()
	oauthSvc, err := provideroauth.NewService(providerRepo, oauthRepo, nil, cfg, l)
	require.NoError(t, err)
	providerSvc := provider.NewService(providerRepo, oauthSvc, l)
	gwSvc := gateway.NewConfiguredGateway(providerRepo, responseRules{}, responseGroups{}, oauthSvc, l, cfg)
	authSvc := auth.NewAuthService("jwt-test-secret", time.Hour)
	adminToken, err := authSvc.GenerateToken(1, "admin", "admin")
	require.NoError(t, err)

	h := NewAdminHandler(providerSvc, oauthSvc, nil, nil, nil, nil, nil, gwSvc, nil, nil, authSvc, l)
	engine := gin.New()
	h.RegisterRoutes(engine)

	doReq := func(method, path string, body any) *httptest.ResponseRecorder {
		var buf bytes.Buffer
		if body != nil {
			require.NoError(t, json.NewEncoder(&buf).Encode(body))
		}
		req := httptest.NewRequest(method, path, &buf)
		req.Header.Set("Authorization", "Bearer "+adminToken)
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		rec := httptest.NewRecorder()
		engine.ServeHTTP(rec, req)
		return rec
	}

	// 1. 创建 OpenAI OAuth 供应商（无需 apiKey，自动填默认 baseURL 和 responses 协议）
	rec := doReq(http.MethodPost, "/api/admin/providers", map[string]any{
		"name":     "my-chatgpt-plus",
		"type":     "openai",
		"authType": "openai_oauth",
		"enabled":  true,
	})
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())

	// 2. 发起 PKCE 登录
	rec = doReq(http.MethodPost, "/api/admin/providers/1/oauth/openai/start", nil)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var startResp struct {
		Data struct {
			AuthorizeURL string `json:"authorizeURL"`
			State        string `json:"state"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &startResp))
	require.NotEmpty(t, startResp.Data.State)

	// 3. 提交回调 URL 完成授权
	rec = doReq(http.MethodPost, "/api/admin/providers/1/oauth/openai/complete", map[string]any{
		"callbackURL": "http://localhost:1455/auth/callback?code=test_code&state=" + startResp.Data.State,
	})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.NotContains(t, rec.Body.String(), accessSecret)
	require.NotContains(t, rec.Body.String(), refreshSecret)
	require.Contains(t, rec.Body.String(), "admin-sub@example.com")

	// 4. 列出供应商：确认包含安全 OAuth 状态且绝不泄露任何 Token
	rec = doReq(http.MethodGet, "/api/admin/providers", nil)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.NotContains(t, rec.Body.String(), accessSecret)
	require.NotContains(t, rec.Body.String(), refreshSecret)
	require.Contains(t, rec.Body.String(), `"connected":true`)
	require.Contains(t, rec.Body.String(), `"planType":"team"`)

	// 5. 通过 providerID 探测订阅模型
	const directoryPath = "/api/admin/oauth-providers/1/models"
	manual := []string{"fixed-a", "fixed-b", "fixed-c"}
	require.Equal(t, http.StatusOK, doReq(http.MethodPut, directoryPath, gin.H{"models": manual}).Code)
	loadDirectory := func(action string) gateway.ModelDirectory {
		t.Helper()
		res := doReq(http.MethodPost, directoryPath, gin.H{"action": action})
		require.Equal(t, http.StatusOK, res.Code, res.Body.String())
		require.NotContains(t, res.Body.String(), "internal-hidden")
		var out struct{ Data gateway.ModelDirectory }
		require.NoError(t, json.Unmarshal(res.Body.Bytes(), &out))
		require.Equal(t, manual, out.Data.Fixed)
		require.Equal(t, manual, out.Data.Effective)
		return out.Data
	}
	// 空目录是可展示的探测结果，不应变成代理错误或自动开放预设。
	hiddenOnly.Store(true)
	row := loadDirectory("load")
	require.Equal(t, "empty", row.Failure)
	require.Empty(t, row.Models)
	require.NotEmpty(t, row.Candidates)
	hiddenOnly.Store(false)
	row = loadDirectory("refresh")
	require.Empty(t, row.Failure)
	require.Equal(t, []string{"gpt-5.3-codex"}, domain.SubscriptionModelIDs(row.Models))
	hiddenOnly.Store(true)
	row = loadDirectory("refresh")
	require.Equal(t, "empty", row.Failure)
	require.Equal(t, []string{"gpt-5.3-codex"}, domain.SubscriptionModelIDs(row.Models))
	hiddenOnly.Store(false)
	rec = doReq(http.MethodPost, "/api/admin/providers/1/fetch-models", map[string]any{})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Contains(t, rec.Body.String(), "gpt-5.3-codex")

	// 6. 禁用该供应商后，管理端列表仍应能查出并显示 enabled=false
	rec = doReq(http.MethodPut, "/api/admin/providers/1", map[string]any{
		"name":     "my-chatgpt-plus",
		"type":     "openai",
		"authType": "openai_oauth",
		"enabled":  false,
	})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())

	rec = doReq(http.MethodGet, "/api/admin/providers", nil)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Contains(t, rec.Body.String(), `"my-chatgpt-plus"`)
	require.Contains(t, rec.Body.String(), `"enabled":false`)

	// 7. 解绑后列表显示 connected=false
	rec = doReq(http.MethodDelete, "/api/admin/providers/1/oauth/openai", nil)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())

	rec = doReq(http.MethodGet, "/api/admin/providers/1", nil)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Contains(t, rec.Body.String(), `"connected":false`)
}

func TestAdminAnthropicProviderOAuthLifecycleAndRedaction(t *testing.T) {
	gin.SetMode(gin.TestMode)

	const (
		claudeAccess  = "sk-ant-oat01-admin-access-secret"
		claudeRefresh = "sk-ant-ort01-admin-refresh-secret"
		setupTok      = "sk-ant-oat01-setup-secret-year"
	)

	mockUpstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/oauth/token":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token":  claudeAccess,
				"refresh_token": claudeRefresh,
				"expires_in":    28800,
				"account":       map[string]any{"uuid": "acc_c1", "email_address": "claude-admin@example.com"},
				"organization":  map[string]any{"uuid": "org_c1"},
			})
		case "/v1/models":
			require.Empty(t, r.Header.Get("x-api-key"))
			require.Equal(t, "Bearer "+setupTok, r.Header.Get("Authorization"))
			_, _ = w.Write([]byte(`{"data":[{"id":"claude-sonnet-4-5"}],"has_more":false}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer mockUpstream.Close()

	cfg := config.DefaultConfig()
	cfg.Auth.EncryptionKey = "admin-anthropic-test-secret"
	cfg.Auth.AnthropicOAuth.TokenURL = mockUpstream.URL + "/v1/oauth/token"
	cfg.Auth.AnthropicOAuth.APIBaseURL = mockUpstream.URL

	l := logger.NewNopLogger()
	providerRepo := newMemProviderRepo()
	oauthRepo := newMemOAuthRepo()
	oauthSvc, err := provideroauth.NewService(providerRepo, oauthRepo, nil, cfg, l)
	require.NoError(t, err)
	providerSvc := provider.NewService(providerRepo, oauthSvc, l)
	gwSvc := gateway.NewConfiguredGateway(providerRepo, responseRules{}, responseGroups{}, oauthSvc, l, cfg)
	authSvc := auth.NewAuthService("jwt-test-secret", time.Hour)
	adminToken, err := authSvc.GenerateToken(1, "admin", "admin")
	require.NoError(t, err)

	h := NewAdminHandler(providerSvc, oauthSvc, nil, nil, nil, nil, nil, gwSvc, nil, nil, authSvc, l)
	engine := gin.New()
	h.RegisterRoutes(engine)

	doReq := func(method, path string, body any) *httptest.ResponseRecorder {
		var buf bytes.Buffer
		if body != nil {
			require.NoError(t, json.NewEncoder(&buf).Encode(body))
		}
		req := httptest.NewRequest(method, path, &buf)
		req.Header.Set("Authorization", "Bearer "+adminToken)
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		rec := httptest.NewRecorder()
		engine.ServeHTTP(rec, req)
		return rec
	}

	// 1. 创建 Claude OAuth 供应商（无需 apiKey）
	rec := doReq(http.MethodPost, "/api/admin/providers", map[string]any{
		"name":     "my-claude-max",
		"type":     "anthropic",
		"authType": "anthropic_oauth",
		"enabled":  true,
	})
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())

	// 2. PKCE start + code#state complete
	rec = doReq(http.MethodPost, "/api/admin/providers/1/oauth/anthropic/start", nil)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var startResp struct {
		Data struct {
			State string `json:"state"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &startResp))
	require.NotEmpty(t, startResp.Data.State)

	rec = doReq(http.MethodPost, "/api/admin/providers/1/oauth/anthropic/complete", map[string]any{
		"callbackURL": "auth_code_claude#" + startResp.Data.State,
	})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.NotContains(t, rec.Body.String(), claudeAccess)
	require.NotContains(t, rec.Body.String(), claudeRefresh)
	require.Contains(t, rec.Body.String(), "claude-admin@example.com")

	// 3. 导入 setup-token 覆盖并验证模型探测 + 列表脱敏
	rec = doReq(http.MethodPost, "/api/admin/providers/1/oauth/anthropic/import", map[string]any{
		"authInput": setupTok,
	})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.NotContains(t, rec.Body.String(), setupTok)
	require.Contains(t, rec.Body.String(), `"authMethod":"setup_token"`)

	rec = doReq(http.MethodGet, "/api/admin/providers", nil)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.NotContains(t, rec.Body.String(), setupTok)
	require.NotContains(t, rec.Body.String(), claudeAccess)
	require.Contains(t, rec.Body.String(), `"authType":"anthropic_oauth"`)
	require.Contains(t, rec.Body.String(), `"connected":true`)

	rec = doReq(http.MethodPost, "/api/admin/providers/1/fetch-models", map[string]any{})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Contains(t, rec.Body.String(), "claude-sonnet-4-5")

	// 目录、提供商设置和推理路由必须共享变更，目录不得泄露凭据和内部身份。
	const modelsPath = "/api/admin/oauth-providers/1/models"
	rec = doReq(http.MethodPost, modelsPath, gin.H{"action": "load"})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Contains(t, rec.Body.String(), `"source":"upstream"`)
	require.NotContains(t, rec.Body.String(), setupTok)
	require.NotContains(t, rec.Body.String(), "bindingId")
	rec = doReq(http.MethodPut, modelsPath, gin.H{"models": []string{"*"}})
	require.Equal(t, http.StatusBadRequest, rec.Code)
	rec = doReq(http.MethodPut, modelsPath, gin.H{"models": []string{"claude-manual"}})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	ids, err := gwSvc.ListModels(t.Context())
	require.NoError(t, err)
	require.Equal(t, []string{"claude-manual"}, ids)
	rec = doReq(http.MethodPut, modelsPath, gin.H{"models": []string{}})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	ids, err = gwSvc.ListModels(t.Context())
	require.NoError(t, err)
	require.Equal(t, []string{"claude-sonnet-4-5"}, ids)

	// 4. 解绑
	rec = doReq(http.MethodDelete, "/api/admin/providers/1/oauth/anthropic", nil)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
}

func TestAdminOAuthCenterOverviewBatchRefreshProbeAndToggle(t *testing.T) {
	gin.SetMode(gin.TestMode)

	openAIToken := makeAdminTestJWT(t, map[string]any{
		"email": "center-openai@example.com",
		"exp":   time.Now().Add(48 * time.Hour).Unix(),
		"https://api.openai.com/auth": map[string]any{
			"chatgpt_account_id": "acct_center_1",
			"chatgpt_plan_type":  "plus",
		},
	})
	const claudeSetup = "sk-ant-oat01-center-setup-token"

	mockUpstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/oauth/token":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token":  openAIToken,
				"refresh_token": "rt_center_openai",
				"expires_in":    48 * 3600,
			})
		case "/codex/models":
			_, _ = w.Write([]byte(`{"models":[{"slug":"gpt-6-luna","visibility":"list","priority":1}]}`))
		case "/v1/models":
			_, _ = w.Write([]byte(`{"data":[{"id":"claude-sonnet-4-5"}],"has_more":false}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer mockUpstream.Close()

	cfg := config.DefaultConfig()
	cfg.Auth.EncryptionKey = "center-test-secret"
	cfg.Auth.OpenAIOAuth.Issuer = mockUpstream.URL
	cfg.Auth.OpenAIOAuth.CodexBaseURL = mockUpstream.URL + "/codex"
	cfg.Auth.AnthropicOAuth.APIBaseURL = mockUpstream.URL

	l := logger.NewNopLogger()
	providerRepo := newMemProviderRepo()
	oauthRepo := newMemOAuthRepo()
	oauthSvc, err := provideroauth.NewService(providerRepo, oauthRepo, nil, cfg, l)
	require.NoError(t, err)
	providerSvc := provider.NewService(providerRepo, oauthSvc, l)
	gwSvc := gateway.NewConfiguredGateway(providerRepo, responseRules{}, responseGroups{}, oauthSvc, l, cfg)
	authSvc := auth.NewAuthService("jwt-center-secret", time.Hour)
	adminToken, err := authSvc.GenerateToken(1, "admin", "admin")
	require.NoError(t, err)

	h := NewAdminHandler(providerSvc, oauthSvc, nil, nil, nil, nil, nil, gwSvc, nil, nil, authSvc, l)
	engine := gin.New()
	h.RegisterRoutes(engine)

	doReq := func(method, path string, body any) *httptest.ResponseRecorder {
		var buf bytes.Buffer
		if body != nil {
			require.NoError(t, json.NewEncoder(&buf).Encode(body))
		}
		req := httptest.NewRequest(method, path, &buf)
		req.Header.Set("Authorization", "Bearer "+adminToken)
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		rec := httptest.NewRecorder()
		engine.ServeHTTP(rec, req)
		return rec
	}

	// id=1: 普通 API Key 渠道（不应出现在 OAuth 凭据管理列表）
	require.Equal(t, http.StatusCreated, doReq(http.MethodPost, "/api/admin/providers", map[string]any{
		"name": "plain-api", "type": "openai", "authType": "api_key",
		"apiKey": "sk-plain", "baseURL": mockUpstream.URL, "enabled": true,
	}).Code)
	// id=2: OpenAI OAuth（已绑定）
	require.Equal(t, http.StatusCreated, doReq(http.MethodPost, "/api/admin/providers", map[string]any{
		"name": "sub-openai", "type": "openai", "authType": "openai_oauth", "enabled": true,
	}).Code)
	require.Equal(t, http.StatusOK, doReq(http.MethodPost, "/api/admin/providers/2/oauth/openai/import", map[string]any{
		"authJson": `{"access_token":"` + openAIToken + `","refresh_token":"rt_center_openai"}`,
	}).Code)
	// id=3: Claude OAuth（setup-token 已绑定）
	require.Equal(t, http.StatusCreated, doReq(http.MethodPost, "/api/admin/providers", map[string]any{
		"name": "sub-claude", "type": "anthropic", "authType": "anthropic_oauth", "enabled": true,
	}).Code)
	require.Equal(t, http.StatusOK, doReq(http.MethodPost, "/api/admin/providers/3/oauth/anthropic/import", map[string]any{
		"authInput": claudeSetup,
	}).Code)
	// id=4: Claude OAuth（未绑定）
	require.Equal(t, http.StatusCreated, doReq(http.MethodPost, "/api/admin/providers", map[string]any{
		"name": "sub-claude-unbound", "type": "anthropic", "authType": "anthropic_oauth", "enabled": true,
	}).Code)

	const quotaPath = "/api/admin/oauth-providers/quota"
	quotaResponse := doReq(http.MethodGet, quotaPath, nil)
	require.Equal(t, http.StatusOK, quotaResponse.Code)
	var quotas struct {
		Data gateway.QuotaReport `json:"data"`
	}
	require.NoError(t, json.Unmarshal(quotaResponse.Body.Bytes(), &quotas))
	require.Len(t, quotas.Data.Accounts, 2)
	require.Equal(t, []int64{2}, quotas.Data.Accounts[0].Channels)
	require.Equal(t, []int64{3}, quotas.Data.Accounts[1].Channels)
	require.NotContains(t, quotaResponse.Body.String(), openAIToken)
	require.NotContains(t, quotaResponse.Body.String(), claudeSetup)
	const queryPath = "/api/admin/oauth-providers/2/quota"
	require.Equal(t, http.StatusBadRequest, doReq(http.MethodPost, queryPath, nil).Code)
	require.Equal(t, http.StatusBadRequest, doReq(http.MethodPost, "/api/admin/oauth-providers/0/quota", nil).Code)
	userToken, err := authSvc.GenerateToken(3, "member", "user")
	require.NoError(t, err)
	for method, path := range map[string]string{http.MethodGet: quotaPath, http.MethodPost: queryPath} {
		req := httptest.NewRequest(method, path, nil)
		req.Header.Set("Authorization", "Bearer "+userToken)
		rec := httptest.NewRecorder()
		engine.ServeHTTP(rec, req)
		require.Equal(t, http.StatusForbidden, rec.Code)
	}

	// 1. 概览接口
	rec := doReq(http.MethodGet, "/api/admin/oauth-providers", nil)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.NotContains(t, rec.Body.String(), "plain-api")
	require.NotContains(t, rec.Body.String(), openAIToken)
	require.NotContains(t, rec.Body.String(), claudeSetup)
	var overview struct {
		Data struct {
			Items   []domain.Provider `json:"items"`
			Summary struct {
				Total     int `json:"total"`
				Connected int `json:"connected"`
				Active    int `json:"active"`
				Unbound   int `json:"unbound"`
			} `json:"summary"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &overview))
	require.Len(t, overview.Data.Items, 3)
	require.Equal(t, 3, overview.Data.Summary.Total)
	require.Equal(t, 2, overview.Data.Summary.Connected)
	require.Equal(t, 2, overview.Data.Summary.Active)
	require.Equal(t, 1, overview.Data.Summary.Unbound)

	// 2. 批量强制刷新
	rec = doReq(http.MethodPost, "/api/admin/oauth-providers/batch-refresh", map[string]any{
		"mode": "force",
	})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var refreshRes struct {
		Data provideroauth.BatchRefreshResult `json:"data"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &refreshRes))
	require.Equal(t, 3, refreshRes.Data.Total)
	require.Equal(t, 1, refreshRes.Data.Refreshed)
	require.Equal(t, 2, refreshRes.Data.Skipped)
	require.Equal(t, 0, refreshRes.Data.Failed)

	// 3. 批量连通性探测
	rec = doReq(http.MethodPost, "/api/admin/oauth-providers/batch-probe", map[string]any{})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var probeRes struct {
		Data batchProbeResult `json:"data"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &probeRes))
	require.Equal(t, 3, probeRes.Data.Total)
	require.Equal(t, 2, probeRes.Data.OK)
	require.Equal(t, 1, probeRes.Data.Skipped)
	require.Equal(t, 0, probeRes.Data.Failed)

	// 4. 批量禁用（含普通 api_key id=1 时也只影响 OAuth 渠道）
	rec = doReq(http.MethodPost, "/api/admin/oauth-providers/batch-enabled", map[string]any{
		"providerIds": []int64{1, 2, 4},
		"enabled":     false,
	})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Contains(t, rec.Body.String(), `"updated":2`)

	p1, _ := providerRepo.GetByID(t.Context(), 1)
	p2, _ := providerRepo.GetByID(t.Context(), 2)
	p4, _ := providerRepo.GetByID(t.Context(), 4)
	require.True(t, p1.Enabled, "non-OAuth provider should not be modified by OAuth batch endpoint")
	require.False(t, p2.Enabled)
	require.False(t, p4.Enabled)
}

type emptyGroups struct{ providergroup.Service }

func (emptyGroups) Available(context.Context, int64) ([]domain.ProviderGroup, error) { return nil, nil }

func TestAvailableModelsWithoutProvidersReturnsArray(t *testing.T) {
	gw := gateway.NewGatewayService(newMemProviderRepo(), responseRules{}, responseGroups{}, logger.NewNopLogger())
	h := UserHandler{catalog: catalog.NewService(emptyGroups{}, gw, nil, logger.NewNopLogger())}
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodGet, "/api/user/models", nil)
	h.ListAvailableModels(c)
	require.Equal(t, http.StatusOK, rec.Code)
	require.JSONEq(t, `{"code":0,"msg":"ok","data":[]}`, rec.Body.String())
}

func TestProviderSwitchToAPIKeyRemovesOldBinding(t *testing.T) {
	ctx := t.Context()
	cfg := config.DefaultConfig()
	l := logger.NewNopLogger()
	repo := newMemProviderRepo()
	oauth, err := provideroauth.NewService(repo, newMemOAuthRepo(), nil, cfg, l)
	require.NoError(t, err)
	svc := provider.NewService(repo, oauth, l)
	p := &domain.Provider{Models: []string{"claude-sonnet"}, Name: "one", Type: domain.ProtocolAnthropic, AuthType: domain.AuthTypeAnthropicOAuth, Enabled: true}
	require.NoError(t, svc.Create(ctx, p))
	_, err = oauth.ImportAnthropicAuth(ctx, p.ID, "sk-ant-oat-test")
	require.NoError(t, err)
	gw := gateway.NewConfiguredGateway(repo, responseRules{}, responseGroups{}, oauth, l, cfg)
	p.AuthType = domain.AuthTypeAPIKey
	p.APIKey = "test"
	require.NoError(t, svc.Update(ctx, p))
	require.NoError(t, gw.Reload(ctx))
	status, err := oauth.GetStatus(ctx, p.ID)
	require.NoError(t, err)
	require.False(t, status.Connected)
	_, _, err = gw.GetProvider("claude-sonnet")
	require.NoError(t, err)
}
