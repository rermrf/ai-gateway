package provideroauth

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"ai-gateway/config"
	"ai-gateway/internal/domain"
	"ai-gateway/internal/errs"
	"ai-gateway/internal/pkg/logger"
)

const (
	defaultAnthropicSetupTokenTTL = 365 * 24 * time.Hour
	defaultAnthropicOAuthTTL      = 8 * time.Hour
)

type anthropicTokenResponse struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	TokenType    string `json:"token_type"`
	ExpiresIn    int64  `json:"expires_in"`
	Account      *struct {
		UUID         string `json:"uuid"`
		EmailAddress string `json:"email_address"`
	} `json:"account"`
	Organization *struct {
		UUID string `json:"uuid"`
		Name string `json:"name"`
	} `json:"organization"`
}

func normalizeAnthropicConfig(c config.AnthropicOAuthConfig) config.AnthropicOAuthConfig {
	if strings.TrimSpace(c.AuthorizeURL) == "" {
		c.AuthorizeURL = "https://claude.ai/oauth/authorize"
	}
	c.AuthorizeURL = strings.TrimSpace(c.AuthorizeURL)
	if strings.TrimSpace(c.TokenURL) == "" {
		c.TokenURL = "https://console.anthropic.com/v1/oauth/token"
	}
	c.TokenURL = strings.TrimSpace(c.TokenURL)
	if strings.TrimSpace(c.ClientID) == "" {
		c.ClientID = "9d1c250a-e61b-44d9-88ed-5944d1962f5e"
	}
	if strings.TrimSpace(c.RedirectURI) == "" {
		c.RedirectURI = "https://console.anthropic.com/oauth/code/callback"
	}
	if strings.TrimSpace(c.Scopes) == "" {
		c.Scopes = "org:create_api_key user:profile user:inference"
	}
	if strings.TrimSpace(c.APIBaseURL) == "" {
		c.APIBaseURL = domain.DefaultAnthropicOAuthBaseURL
	}
	c.APIBaseURL = strings.TrimRight(strings.TrimSpace(c.APIBaseURL), "/")
	if strings.TrimSpace(c.OAuthBeta) == "" {
		c.OAuthBeta = "oauth-2025-04-20,claude-code-20250219"
	}
	if strings.TrimSpace(c.UserAgent) == "" {
		c.UserAgent = "claude-cli/2.1.0 (external, cli)"
	}
	if strings.TrimSpace(c.StainlessLang) == "" {
		c.StainlessLang = "js"
	}
	if strings.TrimSpace(c.StainlessPackageVersion) == "" {
		c.StainlessPackageVersion = "0.55.1"
	}
	if strings.TrimSpace(c.StainlessRuntime) == "" {
		c.StainlessRuntime = "node"
	}
	if strings.TrimSpace(c.StainlessRuntimeVersion) == "" {
		c.StainlessRuntimeVersion = "v22.14.0"
	}
	if strings.TrimSpace(c.StainlessOS) == "" {
		c.StainlessOS = "MacOS"
	}
	if strings.TrimSpace(c.StainlessArch) == "" {
		c.StainlessArch = "arm64"
	}
	if strings.TrimSpace(c.StainlessRetryCount) == "" {
		c.StainlessRetryCount = "0"
	}
	if strings.TrimSpace(c.StainlessTimeout) == "" {
		c.StainlessTimeout = "600"
	}
	if c.RefreshBefore <= 0 {
		c.RefreshBefore = DefaultAnthropicRefreshBefore
	}
	if c.SessionTTL <= 0 {
		c.SessionTTL = 10 * time.Minute
	}
	return c
}

func (s *service) DefaultAnthropicBaseURL() string { return s.anthropicCfg.APIBaseURL }

func (s *service) AnthropicConfig() config.AnthropicOAuthConfig { return s.anthropicCfg }

func (s *service) requireAnthropicOAuthProvider(ctx context.Context, providerID int64) (*domain.Provider, error) {
	p, err := s.providerRepo.GetByID(ctx, providerID)
	if err != nil {
		return nil, err
	}
	if p == nil {
		return nil, errs.ErrProviderNotFound
	}
	if !p.IsAnthropicOAuth() {
		return nil, errs.New(errs.CodeInvalidParameter, "该供应商未启用 Claude 订阅 OAuth 认证")
	}
	return p, nil
}

func (s *service) StartAnthropicPKCE(ctx context.Context, providerID, adminUserID int64) (*PKCEStartResult, error) {
	if _, err := s.requireAnthropicOAuthProvider(ctx, providerID); err != nil {
		return nil, err
	}
	return s.startAnthropicPKCE(ctx, providerID, adminUserID)
}

func (s *service) startAnthropicPKCE(ctx context.Context, providerID, adminUserID int64) (*PKCEStartResult, error) {
	verifier, challenge, state, err := generatePKCE()
	if err != nil {
		s.logger.Error("failed to generate Anthropic PKCE challenge", logger.Error(err))
		return nil, errs.New(errs.CodeInternalError, "生成 OAuth 授权参数失败")
	}
	sess := pkceSession{
		Vendor:       domain.ProtocolAnthropic,
		ProviderID:   providerID,
		AdminUserID:  adminUserID,
		CodeVerifier: verifier,
		RedirectURI:  s.anthropicCfg.RedirectURI,
		ExpiresAt:    time.Now().Add(s.anthropicCfg.SessionTTL),
	}
	if err := s.store.Save(ctx, state, sess, s.anthropicCfg.SessionTTL); err != nil {
		s.logger.Error("failed to store Anthropic PKCE session", logger.Error(err))
		return nil, errs.New(errs.CodeInternalError, "保存 OAuth 会话失败")
	}

	params := url.Values{}
	params.Set("code", "true")
	params.Set("client_id", s.anthropicCfg.ClientID)
	params.Set("response_type", "code")
	params.Set("redirect_uri", s.anthropicCfg.RedirectURI)
	params.Set("scope", s.anthropicCfg.Scopes)
	params.Set("code_challenge", challenge)
	params.Set("code_challenge_method", "S256")
	params.Set("state", state)

	authorizeURL := s.anthropicCfg.AuthorizeURL + "?" + params.Encode()
	return &PKCEStartResult{
		AuthorizeURL: authorizeURL,
		State:        state,
		RedirectURI:  s.anthropicCfg.RedirectURI,
		ExpiresIn:    int(s.anthropicCfg.SessionTTL.Seconds()),
	}, nil
}

// parseAnthropicCallbackInput 同时兼容 Anthropic 控制台展示的 "code#state"、完整回调 URL 以及显式 code/state。
func parseAnthropicCallbackInput(callbackInput, code, state string) (string, string, error) {
	callbackInput = strings.TrimSpace(callbackInput)
	code = strings.TrimSpace(code)
	state = strings.TrimSpace(state)

	if callbackInput != "" && !strings.Contains(callbackInput, "://") && !strings.Contains(callbackInput, "code=") {
		if left, right, ok := strings.Cut(callbackInput, "#"); ok {
			left = strings.TrimSpace(left)
			right = strings.TrimSpace(right)
			if left != "" {
				code = left
			}
			if right != "" {
				state = right
			}
			if code == "" || state == "" {
				return "", "", errs.New(errs.CodeInvalidParameter, "授权码格式无效，请完整复制形如 code#state 的内容")
			}
			return code, state, nil
		}
		// 仅粘贴了 code，允许配合前端传入的 state 字段。
		if code == "" {
			code = callbackInput
		}
		if state == "" {
			return "", "", errs.New(errs.CodeInvalidParameter, "请粘贴完整的 code#state 或回调 URL")
		}
		return code, state, nil
	}

	return parseCallbackInput(callbackInput, code, state)
}

func (s *service) CompleteAnthropicPKCE(ctx context.Context, providerID, adminUserID int64, callbackInput, code, state string) (*domain.ProviderOAuthStatus, error) {
	prov, err := s.requireAnthropicOAuthProvider(ctx, providerID)
	if err != nil {
		return nil, err
	}
	cred, err := s.completeAnthropic(ctx, prov, adminUserID, callbackInput, code, state)
	if err != nil {
		return nil, err
	}
	return s.saveCredential(ctx, cred, nil)
}

func (s *service) completeAnthropic(ctx context.Context, prov *domain.Provider, adminUserID int64, callbackInput, code, state string) (*domain.ProviderOAuthCredential, error) {
	providerID := prov.ID
	parsedCode, parsedState, err := parseAnthropicCallbackInput(callbackInput, code, state)
	if err != nil {
		return nil, err
	}
	if providerID == 0 && state != "" && parsedState != state {
		return nil, errs.New(errs.CodeInvalidParameter, "回调与当前登录链接不匹配，请复制本次登录的回调")
	}
	sess, err := s.store.Consume(ctx, parsedState)
	if err != nil {
		s.logger.Error("failed to consume Anthropic PKCE session", logger.Error(err))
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

	payload := map[string]string{
		"grant_type":    "authorization_code",
		"code":          parsedCode,
		"state":         parsedState,
		"client_id":     s.anthropicCfg.ClientID,
		"redirect_uri":  sess.RedirectURI,
		"code_verifier": sess.CodeVerifier,
	}
	tok, _, err := s.exchangeAnthropicToken(ctx, client, proxyLabel, payload)
	if err != nil {
		return nil, err
	}
	return s.buildAnthropicCredential(providerID, domain.OAuthMethodPKCE, tok, "", "", "", "", time.Time{})
}

type importedAnthropicCreds struct {
	OrganizationID   string `json:"organization_id"`
	OrganizationUUID string `json:"organization_uuid"`
	AccountUUID      string `json:"account_uuid"`
	ClaudeAiOAuth    *struct {
		OrganizationID   string          `json:"organizationId"`
		AccessToken      string          `json:"accessToken"`
		RefreshToken     string          `json:"refreshToken"`
		ExpiresAt        json.RawMessage `json:"expiresAt"`
		SubscriptionType string          `json:"subscriptionType"`
		RateLimitTier    string          `json:"rateLimitTier"`
		AccountID        string          `json:"accountId"`
		Email            string          `json:"email"`
	} `json:"claudeAiOauth"`
	AccessToken      string          `json:"access_token"`
	RefreshToken     string          `json:"refresh_token"`
	ExpiresAt        json.RawMessage `json:"expires_at"`
	SubscriptionType string          `json:"subscription_type"`
	PlanType         string          `json:"plan_type"`
	AccountID        string          `json:"account_id"`
	Email            string          `json:"email"`
	AccessTokenAlt   string          `json:"accessToken"`
	RefreshTokenAlt  string          `json:"refreshToken"`
	ExpiresAtAlt     json.RawMessage `json:"expiresAt"`
	SubTypeAlt       string          `json:"subscriptionType"`
	AccountIDAlt     string          `json:"accountId"`
}

func parseFlexibleExpiry(raw json.RawMessage) time.Time {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return time.Time{}
	}
	var num float64
	if json.Unmarshal(trimmed, &num) == nil && num > 0 {
		if num > 1e12 {
			return time.UnixMilli(int64(num))
		}
		return time.Unix(int64(num), 0)
	}
	var str string
	if json.Unmarshal(trimmed, &str) == nil {
		str = strings.TrimSpace(str)
		if t, err := time.Parse(time.RFC3339, str); err == nil {
			return t
		}
		if t, err := time.Parse(time.RFC3339Nano, str); err == nil {
			return t
		}
	}
	return time.Time{}
}

func (s *service) ImportAnthropicAuth(ctx context.Context, providerID int64, rawInput string) (*domain.ProviderOAuthStatus, error) {
	prov, err := s.requireAnthropicOAuthProvider(ctx, providerID)
	if err != nil {
		return nil, err
	}
	cred, err := s.importAnthropic(ctx, prov, rawInput)
	if err != nil {
		return nil, err
	}
	return s.saveCredential(ctx, cred, nil)
}

func (s *service) importAnthropic(ctx context.Context, prov *domain.Provider, rawInput string) (*domain.ProviderOAuthCredential, error) {
	providerID := prov.ID
	rawInput = strings.TrimSpace(rawInput)
	if rawInput == "" {
		return nil, errs.New(errs.CodeInvalidParameter, "请提供 setup-token 或 .credentials.json 凭据内容")
	}

	// 1. 直接粘贴 `claude setup-token` 生成的长期令牌（sk-ant-oat01-...）
	if !strings.HasPrefix(rawInput, "{") {
		if !strings.HasPrefix(rawInput, "sk-ant-oat") {
			return nil, errs.New(errs.CodeInvalidParameter, "无效的 Claude setup-token（应以 sk-ant-oat 开头），若为 JSON 请粘贴完整对象")
		}
		tok := &anthropicTokenResponse{AccessToken: rawInput}
		return s.buildAnthropicCredential(
			providerID, domain.OAuthMethodSetupToken, tok,
			"", "", "", "", time.Now().Add(defaultAnthropicSetupTokenTTL),
		)
	}

	// 2. JSON 格式（兼容 ~/.claude/.credentials.json 与平铺 JSON）
	var payload importedAnthropicCreds
	if err := json.Unmarshal([]byte(rawInput), &payload); err != nil {
		return nil, errs.New(errs.CodeInvalidParameter, "凭据 JSON 格式无效，请确认粘贴的是合法 JSON")
	}

	accessToken := firstNonEmpty(payload.AccessToken, payload.AccessTokenAlt)
	refreshToken := firstNonEmpty(payload.RefreshToken, payload.RefreshTokenAlt)
	planType := firstNonEmpty(payload.SubscriptionType, payload.SubTypeAlt, payload.PlanType)
	accountID := firstNonEmpty(payload.AccountID, payload.AccountIDAlt, payload.AccountUUID)
	organizationID := firstNonEmpty(payload.OrganizationID, payload.OrganizationUUID)
	email := strings.TrimSpace(payload.Email)
	expiresAt := parseFlexibleExpiry(payload.ExpiresAt)
	if expiresAt.IsZero() {
		expiresAt = parseFlexibleExpiry(payload.ExpiresAtAlt)
	}

	if payload.ClaudeAiOAuth != nil {
		accessToken = firstNonEmpty(payload.ClaudeAiOAuth.AccessToken, accessToken)
		refreshToken = firstNonEmpty(payload.ClaudeAiOAuth.RefreshToken, refreshToken)
		planType = firstNonEmpty(payload.ClaudeAiOAuth.SubscriptionType, planType)
		accountID = firstNonEmpty(payload.ClaudeAiOAuth.AccountID, accountID)
		email = firstNonEmpty(payload.ClaudeAiOAuth.Email, email)
		organizationID = firstNonEmpty(payload.ClaudeAiOAuth.OrganizationID, organizationID)
		if t := parseFlexibleExpiry(payload.ClaudeAiOAuth.ExpiresAt); !t.IsZero() {
			expiresAt = t
		}
	}

	if accessToken == "" && refreshToken == "" {
		return nil, errs.New(errs.CodeInvalidParameter, "未在 JSON 中找到 accessToken / refreshToken")
	}

	needsRefresh := accessToken == "" || (!expiresAt.IsZero() && time.Until(expiresAt) <= s.anthropicCfg.RefreshBefore)
	if needsRefresh {
		if refreshToken == "" {
			return nil, errs.New(errs.CodeInvalidParameter, "导入的 access_token 已过期且缺少 refresh_token，请重新登录或重新执行 claude setup-token")
		}
		client, proxyLabel, err := s.httpClientForProvider(prov)
		if err != nil {
			return nil, err
		}
		tok, _, err := s.requestAnthropicRefreshToken(ctx, client, proxyLabel, refreshToken)
		if err != nil {
			return nil, err
		}
		if tok.RefreshToken == "" {
			tok.RefreshToken = refreshToken
		}
		return s.buildAnthropicCredential(providerID, domain.OAuthMethodImport, tok, accountID, organizationID, email, planType, time.Time{})
	}

	if expiresAt.IsZero() {
		if refreshToken == "" && strings.HasPrefix(accessToken, "sk-ant-oat") {
			expiresAt = time.Now().Add(defaultAnthropicSetupTokenTTL)
		} else {
			expiresAt = time.Now().Add(defaultAnthropicOAuthTTL)
		}
	}
	method := domain.OAuthMethodImport
	if refreshToken == "" && strings.HasPrefix(accessToken, "sk-ant-oat") {
		method = domain.OAuthMethodSetupToken
	}
	tok := &anthropicTokenResponse{
		AccessToken:  accessToken,
		RefreshToken: refreshToken,
	}
	return s.buildAnthropicCredential(providerID, method, tok, accountID, organizationID, email, planType, expiresAt)
}

func (s *service) buildAnthropicCredential(
	providerID int64,
	authMethod string,
	tok *anthropicTokenResponse,
	explicitAccountID, organizationID, explicitEmail, explicitPlanType string,
	explicitExpiresAt time.Time,
) (*domain.ProviderOAuthCredential, error) {
	var respAccountID, respEmail string
	if tok.Organization != nil {
		organizationID = firstNonEmpty(tok.Organization.UUID, organizationID)
	}
	if tok.Account != nil {
		respAccountID = strings.TrimSpace(tok.Account.UUID)
		respEmail = strings.TrimSpace(tok.Account.EmailAddress)
	}

	accountID := firstNonEmpty(respAccountID, explicitAccountID)
	email := firstNonEmpty(respEmail, explicitEmail)
	planType := strings.TrimSpace(explicitPlanType)

	expiresAt := explicitExpiresAt
	if expiresAt.IsZero() && tok.ExpiresIn > 0 {
		expiresAt = time.Now().Add(time.Duration(tok.ExpiresIn) * time.Second)
	}
	if expiresAt.IsZero() {
		expiresAt = time.Now().Add(defaultAnthropicOAuthTTL)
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
		ProviderType:     domain.ProtocolAnthropic,
		AuthMethod:       authMethod,
		AccountID:        accountID,
		OrganizationID:   organizationID,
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

func (s *service) requestAnthropicRefreshToken(ctx context.Context, client *http.Client, proxyLabel, refreshToken string) (*anthropicTokenResponse, bool, error) {
	payload := map[string]string{
		"grant_type":    "refresh_token",
		"refresh_token": refreshToken,
		"client_id":     s.anthropicCfg.ClientID,
	}
	return s.exchangeAnthropicToken(ctx, client, proxyLabel, payload)
}

func (s *service) exchangeAnthropicToken(ctx context.Context, client *http.Client, proxyLabel string, payload map[string]string) (*anthropicTokenResponse, bool, error) {
	if client == nil {
		client = s.httpClient
	}
	rawReq, err := json.Marshal(payload)
	if err != nil {
		return nil, false, errs.Wrap(errs.CodeInternalError, "序列化 Anthropic OAuth 请求失败", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.anthropicCfg.TokenURL, bytes.NewReader(rawReq))
	if err != nil {
		return nil, false, errs.Wrap(errs.CodeInternalError, "创建 Anthropic OAuth 请求失败", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", s.anthropicCfg.UserAgent)

	resp, err := client.Do(req)
	if err != nil {
		s.logger.Warn("anthropic oauth token request failed",
			logger.String("proxy", proxyLabel),
			logger.Error(err),
		)
		return nil, false, errs.New(errs.CodeProviderUnavailable, "无法连接 Anthropic 认证服务器，请检查网络或代理配置")
	}
	defer func() { _ = resp.Body.Close() }()

	const maxBody = 1 << 20
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBody))
	if err != nil {
		return nil, false, errs.New(errs.CodeProviderError, "读取 Anthropic OAuth 响应失败")
	}
	if resp.StatusCode != http.StatusOK {
		var errPayload struct {
			Error            string `json:"error"`
			ErrorDescription string `json:"error_description"`
			ErrorObj         *struct {
				Type    string `json:"type"`
				Message string `json:"message"`
			} `json:"error_detail"`
		}
		_ = json.Unmarshal(body, &errPayload)
		code := errPayload.Error
		if code == "" && errPayload.ErrorObj != nil {
			code = errPayload.ErrorObj.Type
		}
		s.logger.Warn("anthropic oauth token endpoint returned error",
			logger.Int("status", resp.StatusCode),
			logger.String("oauth_error", code),
		)
		permanent := resp.StatusCode == http.StatusBadRequest || resp.StatusCode == http.StatusUnauthorized || code == "invalid_grant"
		msg := "Anthropic 令牌换取或刷新失败"
		if code != "" {
			msg = fmt.Sprintf("Anthropic OAuth 错误 (%s)，请重新授权", code)
		}
		return nil, permanent, errs.New(errs.CodeProviderError, msg)
	}

	var tok anthropicTokenResponse
	if err := json.Unmarshal(body, &tok); err != nil || strings.TrimSpace(tok.AccessToken) == "" {
		return nil, false, errs.New(errs.CodeProviderError, "Anthropic 返回的令牌格式无效")
	}
	return &tok, false, nil
}
