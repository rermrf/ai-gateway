package provideroauth

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"
	"golang.org/x/sync/singleflight"

	"ai-gateway/config"
	"ai-gateway/internal/domain"
	"ai-gateway/internal/errs"
	"ai-gateway/internal/pkg/logger"
	"ai-gateway/internal/pkg/secret"
	"ai-gateway/internal/pkg/upstreamproxy"
	"ai-gateway/internal/repository"
)

// PKCEStartResult 返回给管理后台用于打开 OpenAI 登录页的授权信息。
type PKCEStartResult struct {
	AuthorizeURL string `json:"authorizeURL"`
	State        string `json:"state"`
	RedirectURI  string `json:"redirectURI"`
	ExpiresIn    int    `json:"expiresIn"`
}

// AccessToken 表示可用于上游订阅请求的明文运行时凭据（仅存在于进程内存）。
type AccessToken struct {
	OrganizationID string
	BindingID      string
	AccessToken    string
	AccountID      string
	ExpiresAt      time.Time
}

// Service 定义供应商 OAuth 授权与凭据管理服务接口。
//
//go:generate mockgen -source=./service.go -destination=./mocks/provideroauth.mock.go -package=provideroauthmocks Service
type Service interface {
	StartSubscription(ctx context.Context, vendor string, adminUserID int64) (*PKCEStartResult, error)
	PrepareSubscription(ctx context.Context, p *domain.Provider, adminUserID int64, input SubscriptionInput) (*domain.ProviderOAuthCredential, error)
	StartOpenAIPKCE(ctx context.Context, providerID, adminUserID int64) (*PKCEStartResult, error)
	CompleteOpenAIPKCE(ctx context.Context, providerID, adminUserID int64, callbackURL, code, state string) (*domain.ProviderOAuthStatus, error)
	ImportOpenAIAuthJSON(ctx context.Context, providerID int64, rawJSON string) (*domain.ProviderOAuthStatus, error)
	StartAnthropicPKCE(ctx context.Context, providerID, adminUserID int64) (*PKCEStartResult, error)
	CompleteAnthropicPKCE(ctx context.Context, providerID, adminUserID int64, callbackInput, code, state string) (*domain.ProviderOAuthStatus, error)
	ImportAnthropicAuth(ctx context.Context, providerID int64, rawInput string) (*domain.ProviderOAuthStatus, error)
	GetStatus(ctx context.Context, providerID int64) (*domain.ProviderOAuthStatus, error)
	GetStatusMap(ctx context.Context, providerIDs []int64) (map[int64]*domain.ProviderOAuthStatus, error)
	GetAccessToken(ctx context.Context, providerID int64) (*AccessToken, error)
	ForceRefresh(ctx context.Context, providerID int64, failedAccessToken string) (*AccessToken, error)
	BatchRefresh(ctx context.Context, providerIDs []int64, mode BatchRefreshMode, expiringWithin time.Duration) (*BatchRefreshResult, error)
	RefreshExpiring(ctx context.Context) error
	RefreshJobSnapshot() RefreshJobSnapshot
	RegisterObserver(obs CredentialObserver)
	Disconnect(ctx context.Context, providerID int64) error
	DefaultCodexBaseURL() string
	ClientVersion() string
	OpenAIConfig() config.OpenAIOAuthConfig
	DefaultAnthropicBaseURL() string
	AnthropicConfig() config.AnthropicOAuthConfig
}

type tokenResponse struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	IDToken      string `json:"id_token"`
	TokenType    string `json:"token_type"`
	ExpiresIn    int64  `json:"expires_in"`
}

type service struct {
	providerRepo repository.ProviderRepository
	oauthRepo    repository.ProviderOAuthRepository
	cipher       *secret.Cipher
	store        pkceStore
	rdb          redis.Cmdable
	cfg          config.OpenAIOAuthConfig
	anthropicCfg config.AnthropicOAuthConfig
	proxyMgr     *upstreamproxy.Manager
	httpClient   *http.Client
	logger       logger.Logger

	sfGroup singleflight.Group

	jobMu   sync.RWMutex
	jobSnap RefreshJobSnapshot

	obsMu     sync.RWMutex
	observers []CredentialObserver

	// 测试可注入钩子（生产默认 nil，使用标准时钟与随机数）。
	nowFn   func() time.Time
	randFn  func() float64
	sleepFn func(ctx context.Context, d time.Duration) error
}

// NewService 创建供应商 OAuth 服务实例。
func NewService(
	providerRepo repository.ProviderRepository,
	oauthRepo repository.ProviderOAuthRepository,
	rdb redis.Cmdable,
	cfg *config.Config,
	l logger.Logger,
) (Service, error) {
	proxyMgr, err := upstreamproxy.NewManager(upstreamproxy.Config{
		Enabled: cfg.Proxy.Enabled,
		URL:     cfg.Proxy.URL,
		NoProxy: cfg.Proxy.NoProxy,
	})
	if err != nil {
		proxyMgr = upstreamproxy.NewDefaultManager()
	}
	return NewServiceWithProxy(providerRepo, oauthRepo, rdb, cfg, proxyMgr, l)
}

// NewServiceWithProxy 创建注入共享代理管理器的供应商 OAuth 服务实例。
func NewServiceWithProxy(
	providerRepo repository.ProviderRepository,
	oauthRepo repository.ProviderOAuthRepository,
	rdb redis.Cmdable,
	cfg *config.Config,
	proxyMgr *upstreamproxy.Manager,
	l logger.Logger,
) (Service, error) {
	if proxyMgr == nil {
		proxyMgr = upstreamproxy.NewDefaultManager()
	}
	keyMaterial := strings.TrimSpace(cfg.Auth.EncryptionKey)
	if keyMaterial == "" {
		keyMaterial = strings.TrimSpace(cfg.Auth.JWTSecret)
	}
	if keyMaterial == "" {
		keyMaterial = "ai-gateway-default-secret-change-in-production"
	}
	c, err := secret.NewCipher(keyMaterial)
	if err != nil {
		return nil, fmt.Errorf("init provider oauth cipher: %w", err)
	}

	oauthCfg := normalizeConfig(cfg.Auth.OpenAIOAuth)
	anthropicCfg := normalizeAnthropicConfig(cfg.Auth.AnthropicOAuth)
	var store pkceStore
	if rdb != nil {
		store = newRedisPKCEStore(rdb)
	} else {
		store = newMemoryPKCEStore()
	}

	return &service{
		providerRepo: providerRepo,
		oauthRepo:    oauthRepo,
		cipher:       c,
		store:        store,
		rdb:          rdb,
		cfg:          oauthCfg,
		anthropicCfg: anthropicCfg,
		proxyMgr:     proxyMgr,
		httpClient:   proxyMgr.GlobalClient(30*time.Second, true),
		logger:       l.With(logger.String("service", "provider.oauth")),
		jobSnap: RefreshJobSnapshot{
			Enabled:         cfg.Jobs.ProviderOAuthRefresh.Enabled,
			IntervalSeconds: int(cfg.Jobs.ProviderOAuthRefresh.Interval.Seconds()),
		},
	}, nil
}

func (s *service) httpClientForProvider(p *domain.Provider) (*http.Client, string, error) {
	if s.proxyMgr == nil {
		return s.httpClient, "default", nil
	}
	if p == nil {
		return s.proxyMgr.GlobalClient(30*time.Second, true), s.proxyMgr.EffectiveProxyLabel(domain.ProxyModeGlobal, ""), nil
	}
	client, err := s.proxyMgr.ClientFor(p.ProxyMode, p.ProxyURL, 30*time.Second, true)
	if err != nil {
		return nil, "", errs.Wrap(errs.CodeInvalidParameter, err.Error(), err)
	}
	return client, s.proxyMgr.EffectiveProxyLabel(p.ProxyMode, p.ProxyURL), nil
}

func normalizeConfig(c config.OpenAIOAuthConfig) config.OpenAIOAuthConfig {
	if strings.TrimSpace(c.Issuer) == "" {
		c.Issuer = "https://auth.openai.com"
	}
	c.Issuer = strings.TrimRight(strings.TrimSpace(c.Issuer), "/")
	if strings.TrimSpace(c.ClientID) == "" {
		c.ClientID = "app_EMoamEEZ73f0CkXaXp7hrann"
	}
	if strings.TrimSpace(c.RedirectURI) == "" {
		c.RedirectURI = "http://localhost:1455/auth/callback"
	}
	if strings.TrimSpace(c.Scopes) == "" {
		c.Scopes = "openid profile email offline_access"
	}
	if strings.TrimSpace(c.CodexBaseURL) == "" {
		c.CodexBaseURL = domain.DefaultOpenAIOAuthBaseURL
	}
	c.CodexBaseURL = strings.TrimRight(strings.TrimSpace(c.CodexBaseURL), "/")
	if strings.TrimSpace(c.ClientVersion) == "" {
		c.ClientVersion = config.DefaultCodexClientVersion
	}
	c.ClientVersion = strings.TrimSpace(c.ClientVersion)
	if strings.TrimSpace(c.Originator) == "" {
		c.Originator = "codex_cli_rs"
	}
	c.Originator = strings.TrimSpace(c.Originator)
	if strings.TrimSpace(c.UserAgent) == "" {
		c.UserAgent = fmt.Sprintf("%s/%s (Mac OS 15.3.0; arm64) xterm-256color", c.Originator, c.ClientVersion)
	}
	c.UserAgent = strings.TrimSpace(c.UserAgent)
	if c.RefreshBefore <= 0 {
		c.RefreshBefore = DefaultOpenAIRefreshBefore
	}
	if c.SessionTTL <= 0 {
		c.SessionTTL = 10 * time.Minute
	}
	return c
}

func (s *service) DefaultCodexBaseURL() string            { return s.cfg.CodexBaseURL }
func (s *service) ClientVersion() string                  { return s.cfg.ClientVersion }
func (s *service) OpenAIConfig() config.OpenAIOAuthConfig { return s.cfg }

func (s *service) requireOpenAIOAuthProvider(ctx context.Context, providerID int64) (*domain.Provider, error) {
	p, err := s.providerRepo.GetByID(ctx, providerID)
	if err != nil {
		return nil, err
	}
	if p == nil {
		return nil, errs.ErrProviderNotFound
	}
	if !p.IsOpenAIOAuth() {
		return nil, errs.New(errs.CodeInvalidParameter, "该供应商未启用 OpenAI ChatGPT 订阅 OAuth 认证")
	}
	return p, nil
}

func (s *service) StartOpenAIPKCE(ctx context.Context, providerID, adminUserID int64) (*PKCEStartResult, error) {
	if _, err := s.requireOpenAIOAuthProvider(ctx, providerID); err != nil {
		return nil, err
	}
	return s.startOpenAIPKCE(ctx, providerID, adminUserID)
}

func (s *service) startOpenAIPKCE(ctx context.Context, providerID, adminUserID int64) (*PKCEStartResult, error) {
	verifier, challenge, state, err := generatePKCE()
	if err != nil {
		s.logger.Error("failed to generate PKCE challenge", logger.Error(err))
		return nil, errs.New(errs.CodeInternalError, "生成 OAuth 授权参数失败")
	}
	sess := pkceSession{
		Vendor:       domain.ProtocolOpenAI,
		ProviderID:   providerID,
		AdminUserID:  adminUserID,
		CodeVerifier: verifier,
		RedirectURI:  s.cfg.RedirectURI,
		ExpiresAt:    time.Now().Add(s.cfg.SessionTTL),
	}
	if err := s.store.Save(ctx, state, sess, s.cfg.SessionTTL); err != nil {
		s.logger.Error("failed to store PKCE session", logger.Error(err))
		return nil, errs.New(errs.CodeInternalError, "保存 OAuth 会话失败")
	}

	params := url.Values{}
	params.Set("response_type", "code")
	params.Set("client_id", s.cfg.ClientID)
	params.Set("redirect_uri", s.cfg.RedirectURI)
	params.Set("scope", s.cfg.Scopes)
	params.Set("code_challenge", challenge)
	params.Set("code_challenge_method", "S256")
	params.Set("state", state)
	params.Set("id_token_add_organizations", "true")
	params.Set("codex_cli_simplified_flow", "true")

	authorizeURL := s.cfg.Issuer + "/oauth/authorize?" + params.Encode()
	return &PKCEStartResult{
		AuthorizeURL: authorizeURL,
		State:        state,
		RedirectURI:  s.cfg.RedirectURI,
		ExpiresIn:    int(s.cfg.SessionTTL.Seconds()),
	}, nil
}

func (s *service) CompleteOpenAIPKCE(ctx context.Context, providerID, adminUserID int64, callbackURL, code, state string) (*domain.ProviderOAuthStatus, error) {
	prov, err := s.requireOpenAIOAuthProvider(ctx, providerID)
	if err != nil {
		return nil, err
	}
	cred, err := s.completeOpenAI(ctx, prov, adminUserID, callbackURL, code, state)
	if err != nil {
		return nil, err
	}
	return s.saveCredential(ctx, cred, nil)
}

func (s *service) completeOpenAI(ctx context.Context, prov *domain.Provider, adminUserID int64, callbackURL, code, state string) (*domain.ProviderOAuthCredential, error) {
	providerID := prov.ID
	expectedState := state
	if providerID == 0 {
		// 新订阅必须从实际回调校验 state，不能由前端保存的值补全。
		state = ""
	}
	parsedCode, parsedState, err := parseCallbackInput(callbackURL, code, state)
	if err != nil {
		return nil, err
	}
	if providerID == 0 && expectedState != "" && parsedState != expectedState {
		return nil, errs.New(errs.CodeInvalidParameter, "回调与当前登录链接不匹配，请复制本次登录的回调")
	}
	sess, err := s.store.Consume(ctx, parsedState)
	if err != nil {
		s.logger.Error("failed to consume PKCE session", logger.Error(err))
		return nil, errs.New(errs.CodeInternalError, "校验 OAuth 状态失败")
	}
	if sess == nil {
		return nil, errs.New(errs.CodeInvalidParameter, "授权会话已过期或无效，请重新生成登录链接")
	}
	if !sess.matches(providerID, adminUserID, prov.Type) {
		return nil, errs.New(errs.CodeInvalidParameter, "授权状态与当前供应商或管理员不匹配，请重新发起授权")
	}

	client, proxyLabel, err := s.httpClientForProvider(prov)
	if err != nil {
		return nil, err
	}

	form := url.Values{}
	form.Set("grant_type", "authorization_code")
	form.Set("code", parsedCode)
	form.Set("redirect_uri", sess.RedirectURI)
	form.Set("client_id", s.cfg.ClientID)
	form.Set("code_verifier", sess.CodeVerifier)

	tok, _, err := s.exchangeToken(ctx, client, proxyLabel, form)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(tok.AccessToken) == "" {
		return nil, errs.New(errs.CodeProviderError, "OpenAI 未返回有效的 access_token")
	}

	return s.buildOpenAICredential(providerID, domain.OAuthMethodPKCE, tok, jwtClaims{})
}

type importedAuthPayload struct {
	Email       string `json:"email"`
	PlanType    string `json:"plan_type"`
	PlanTypeAlt string `json:"planType"`
	Tokens      *struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
		IDToken      string `json:"id_token"`
		AccountID    string `json:"account_id"`
	} `json:"tokens"`
	AccessToken     string `json:"access_token"`
	RefreshToken    string `json:"refresh_token"`
	IDToken         string `json:"id_token"`
	AccountID       string `json:"account_id"`
	AccessTokenAlt  string `json:"accessToken"`
	RefreshTokenAlt string `json:"refreshToken"`
	IDTokenAlt      string `json:"idToken"`
	AccountIDAlt    string `json:"accountId"`
}

func (s *service) ImportOpenAIAuthJSON(ctx context.Context, providerID int64, rawJSON string) (*domain.ProviderOAuthStatus, error) {
	prov, err := s.requireOpenAIOAuthProvider(ctx, providerID)
	if err != nil {
		return nil, err
	}
	cred, err := s.importOpenAI(ctx, prov, rawJSON)
	if err != nil {
		return nil, err
	}
	return s.saveCredential(ctx, cred, nil)
}

func (s *service) importOpenAI(ctx context.Context, prov *domain.Provider, rawJSON string) (*domain.ProviderOAuthCredential, error) {
	providerID := prov.ID
	rawJSON = strings.TrimSpace(rawJSON)
	if rawJSON == "" {
		return nil, errs.New(errs.CodeInvalidParameter, "请提供 auth.json 凭据内容")
	}
	var payload importedAuthPayload
	if err := json.Unmarshal([]byte(rawJSON), &payload); err != nil {
		return nil, errs.New(errs.CodeInvalidParameter, "auth.json 格式无效，请确认粘贴的是合法 JSON")
	}

	accessToken := firstNonEmpty(payload.AccessToken, payload.AccessTokenAlt)
	refreshToken := firstNonEmpty(payload.RefreshToken, payload.RefreshTokenAlt)
	idToken := firstNonEmpty(payload.IDToken, payload.IDTokenAlt)
	accountID := firstNonEmpty(payload.AccountID, payload.AccountIDAlt)
	if payload.Tokens != nil {
		accessToken = firstNonEmpty(payload.Tokens.AccessToken, accessToken)
		refreshToken = firstNonEmpty(payload.Tokens.RefreshToken, refreshToken)
		idToken = firstNonEmpty(payload.Tokens.IDToken, idToken)
		accountID = firstNonEmpty(payload.Tokens.AccountID, accountID)
	}

	if accessToken == "" && refreshToken == "" {
		return nil, errs.New(errs.CodeInvalidParameter, "未在 JSON 中找到 access_token 或 refresh_token")
	}

	claims := mergeClaims(decodeJWTClaims(idToken), decodeJWTClaims(accessToken))
	claims.Email = firstNonEmpty(claims.Email, payload.Email)
	claims.PlanType = firstNonEmpty(claims.PlanType, payload.PlanType, payload.PlanTypeAlt)
	if accountID == "" {
		accountID = claims.AccountID
	}

	needsRefresh := accessToken == "" || (!claims.ExpiresAt.IsZero() && time.Until(claims.ExpiresAt) <= s.cfg.RefreshBefore)
	if needsRefresh {
		if refreshToken == "" {
			return nil, errs.New(errs.CodeInvalidParameter, "导入的 access_token 已过期且缺少 refresh_token，请重新登录获取")
		}
		client, proxyLabel, err := s.httpClientForProvider(prov)
		if err != nil {
			return nil, err
		}
		tok, _, err := s.requestRefreshToken(ctx, client, proxyLabel, refreshToken)
		if err != nil {
			return nil, err
		}
		if tok.RefreshToken == "" {
			tok.RefreshToken = refreshToken
		}
		claims.AccountID = accountID
		return s.buildOpenAICredential(providerID, domain.OAuthMethodImport, tok, claims)
	}

	tok := &tokenResponse{
		AccessToken:  accessToken,
		RefreshToken: refreshToken,
		IDToken:      idToken,
	}
	return s.buildOpenAICredential(providerID, domain.OAuthMethodImport, tok, jwtClaims{AccountID: accountID, Email: claims.Email, PlanType: claims.PlanType})
}

func (s *service) buildOpenAICredential(
	providerID int64,
	authMethod string,
	tok *tokenResponse,
	fallback jwtClaims,
) (*domain.ProviderOAuthCredential, error) {
	accessClaims := decodeJWTClaims(tok.AccessToken)
	idClaims := decodeJWTClaims(tok.IDToken)
	meta := mergeClaims(idClaims, accessClaims)

	accountID := firstNonEmpty(fallback.AccountID, meta.AccountID)
	email := firstNonEmpty(meta.Email, fallback.Email)
	planType := firstNonEmpty(meta.PlanType, fallback.PlanType)

	expiresAt := accessClaims.ExpiresAt
	if expiresAt.IsZero() && tok.ExpiresIn > 0 {
		expiresAt = time.Now().Add(time.Duration(tok.ExpiresIn) * time.Second)
	}
	if expiresAt.IsZero() {
		expiresAt = time.Now().Add(time.Hour)
	}

	accessEnc, err := s.cipher.Encrypt(tok.AccessToken)
	if err != nil {
		return nil, errs.Wrap(errs.CodeInternalError, "加密 access_token 失败", err)
	}
	refreshEnc, err := s.cipher.Encrypt(tok.RefreshToken)
	if err != nil {
		return nil, errs.Wrap(errs.CodeInternalError, "加密 refresh_token 失败", err)
	}

	now := s.now()
	cred := &domain.ProviderOAuthCredential{
		ProviderID:       providerID,
		ProviderType:     domain.ProtocolOpenAI,
		AuthMethod:       authMethod,
		AccountID:        accountID,
		Email:            email,
		PlanType:         planType,
		AccessTokenEnc:   accessEnc,
		RefreshTokenEnc:  refreshEnc,
		ExpiresAt:        expiresAt,
		LastRefreshedAt:  &now,
		Status:           domain.OAuthStatusActive,
		LastError:        "",
		RetryCount:       0,
		NextRefreshAfter: nil,
	}
	return cred, nil
}

func (s *service) refreshBeforeFor(providerType string) time.Duration {
	if providerType == domain.ProtocolAnthropic {
		return s.anthropicCfg.RefreshBefore
	}
	return s.cfg.RefreshBefore
}

func (s *service) GetStatus(ctx context.Context, providerID int64) (*domain.ProviderOAuthStatus, error) {
	cred, err := s.oauthRepo.GetByProviderID(ctx, providerID)
	if err != nil {
		return nil, err
	}
	return cred.ToStatus(), nil
}

func (s *service) GetStatusMap(ctx context.Context, providerIDs []int64) (map[int64]*domain.ProviderOAuthStatus, error) {
	creds, err := s.oauthRepo.ListByProviderIDs(ctx, providerIDs)
	if err != nil {
		return nil, err
	}
	out := make(map[int64]*domain.ProviderOAuthStatus, len(providerIDs))
	for _, id := range providerIDs {
		out[id] = creds[id].ToStatus()
	}
	return out, nil
}

func (s *service) RefreshExpiring(ctx context.Context) error {
	now := s.now()
	maxWindow := max(
		s.backgroundRefreshWindowFor(domain.ProtocolOpenAI),
		s.backgroundRefreshWindowFor(domain.ProtocolAnthropic),
	)
	candidates, err := s.oauthRepo.ListExpiring(ctx, now.Add(maxWindow), now)
	if err != nil {
		s.recordRefreshRun(0, 0, 1, err.Error())
		return err
	}

	// 按各厂商独立的预刷新窗口过滤（例如 OpenAI 12h vs Claude 90m），避免长窗口厂商误触发短窗口厂商高频刷新。
	due := make([]domain.ProviderOAuthCredential, 0, len(candidates))
	for _, cred := range candidates {
		if cred.NextRefreshAfter != nil && cred.NextRefreshAfter.After(now) {
			continue
		}
		window := s.backgroundRefreshWindowFor(cred.ProviderType)
		if !cred.ExpiresAt.After(now.Add(window)) {
			due = append(due, cred)
		}
	}

	var (
		refreshed int
		failed    int
		firstErr  error
	)
	for i, cred := range due {
		if i > 0 {
			if err := s.sleepWithContext(ctx, s.staggerDelay(backgroundStaggerMin, backgroundStaggerMax)); err != nil {
				s.recordRefreshRun(len(due), refreshed, failed, err.Error())
				return err
			}
		}
		if ctx.Err() != nil {
			s.recordRefreshRun(len(due), refreshed, failed, ctx.Err().Error())
			return ctx.Err()
		}
		if _, err := s.refreshSingleflight(ctx, &cred); err != nil {
			failed++
			s.logger.Warn("background provider oauth refresh failed",
				logger.Int64("providerId", cred.ProviderID),
				logger.Error(err),
			)
			if firstErr == nil {
				firstErr = err
			}
		} else {
			refreshed++
		}
	}
	lastErr := ""
	if firstErr != nil {
		lastErr = firstErr.Error()
	}
	s.recordRefreshRun(len(due), refreshed, failed, lastErr)
	return firstErr
}

func (s *service) Disconnect(ctx context.Context, providerID int64) error {
	err := s.oauthRepo.DeleteByProviderID(ctx, providerID)
	if err == nil {
		s.notifyInvalidated(providerID, "OAuth 授权已解绑")
	}
	return err
}

func (s *service) requestRefreshToken(ctx context.Context, client *http.Client, proxyLabel, refreshToken string) (*tokenResponse, bool, error) {
	form := url.Values{}
	form.Set("grant_type", "refresh_token")
	form.Set("refresh_token", refreshToken)
	form.Set("client_id", s.cfg.ClientID)
	return s.exchangeToken(ctx, client, proxyLabel, form)
}

func (s *service) exchangeToken(ctx context.Context, client *http.Client, proxyLabel string, form url.Values) (*tokenResponse, bool, error) {
	if client == nil {
		client = s.httpClient
	}
	endpoint := s.cfg.Issuer + "/oauth/token"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, false, errs.Wrap(errs.CodeInternalError, "创建 OAuth 请求失败", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	if s.cfg.UserAgent != "" {
		req.Header.Set("User-Agent", s.cfg.UserAgent)
	}
	if s.cfg.Originator != "" {
		req.Header.Set("originator", s.cfg.Originator)
	}

	resp, err := client.Do(req)
	if err != nil {
		s.logger.Warn("openai oauth token request failed",
			logger.String("proxy", proxyLabel),
			logger.Error(err),
		)
		return nil, false, errs.New(errs.CodeProviderUnavailable, "无法连接 OpenAI 认证服务器，请检查网络或代理配置")
	}
	defer func() { _ = resp.Body.Close() }()

	const maxBody = 1 << 20
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBody))
	if err != nil {
		return nil, false, errs.New(errs.CodeProviderError, "读取 OpenAI OAuth 响应失败")
	}
	if resp.StatusCode != http.StatusOK {
		var errPayload struct {
			Error            string `json:"error"`
			ErrorDescription string `json:"error_description"`
		}
		_ = json.Unmarshal(body, &errPayload)
		s.logger.Warn("openai oauth token endpoint returned error",
			logger.Int("status", resp.StatusCode),
			logger.String("oauth_error", errPayload.Error),
		)
		permanent := resp.StatusCode == http.StatusBadRequest || resp.StatusCode == http.StatusUnauthorized || errPayload.Error == "invalid_grant"
		msg := "OpenAI 令牌换取或刷新失败"
		if errPayload.Error != "" {
			msg = fmt.Sprintf("OpenAI OAuth 错误 (%s)，请重新授权", errPayload.Error)
		}
		return nil, permanent, errs.New(errs.CodeProviderError, msg)
	}

	var tok tokenResponse
	if err := json.Unmarshal(body, &tok); err != nil || strings.TrimSpace(tok.AccessToken) == "" {
		return nil, false, errs.New(errs.CodeProviderError, "OpenAI 返回的令牌格式无效")
	}
	return &tok, false, nil
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if trimmed := strings.TrimSpace(v); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

func truncateError(msg string, limit int) string {
	if len(msg) <= limit {
		return msg
	}
	return msg[:limit]
}

var _ Service = (*service)(nil)
