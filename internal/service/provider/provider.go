// Package provider 提供 Provider 管理相关业务逻辑服务。
package provider

import (
	"context"
	"net/url"
	"strings"

	"ai-gateway/internal/domain"
	"ai-gateway/internal/errs"
	"ai-gateway/internal/pkg/logger"
	"ai-gateway/internal/pkg/upstreamproxy"
	"ai-gateway/internal/providers"
	"ai-gateway/internal/providers/anthropic"
	"ai-gateway/internal/providers/headers"
	"ai-gateway/internal/providers/openai"
	"ai-gateway/internal/repository"
	"ai-gateway/internal/service/provideroauth"
)

// Service Provider 管理服务接口。
//
//go:generate mockgen -source=./provider.go -destination=./mocks/provider.mock.go -package=providermocks Service
type Service interface {
	FetchModels(ctx context.Context, providerType, baseURL, apiKey string, cfg domain.HeaderPolicy, proxyMode, proxyURL string) ([]string, error)
	FetchModelsByProviderID(ctx context.Context, id int64) ([]string, error)
	// List 获取所有 Provider
	List(ctx context.Context) ([]domain.Provider, error)
	// GetByID 根据ID获取 Provider
	GetByID(ctx context.Context, id int64) (*domain.Provider, error)
	// Create 创建 Provider
	Create(ctx context.Context, provider *domain.Provider) error
	// Update 更新 Provider
	Update(ctx context.Context, provider *domain.Provider) error
	// Delete 删除 Provider
	Delete(ctx context.Context, id int64) error
}

type providerTokenSource struct {
	providerID int64
	svc        provideroauth.Service
}

func (s providerTokenSource) Token(ctx context.Context) (*openai.AuthCredential, error) {
	tok, err := s.svc.GetAccessToken(ctx, s.providerID)
	if err != nil {
		return nil, err
	}
	return &openai.AuthCredential{AccessToken: tok.AccessToken, AccountID: tok.AccountID}, nil
}

func (s providerTokenSource) Refresh(ctx context.Context, failedAccessToken string) (*openai.AuthCredential, error) {
	tok, err := s.svc.ForceRefresh(ctx, s.providerID, failedAccessToken)
	if err != nil {
		return nil, err
	}
	return &openai.AuthCredential{AccessToken: tok.AccessToken, AccountID: tok.AccountID}, nil
}

type anthropicProviderTokenSource struct {
	providerID int64
	svc        provideroauth.Service
}

func (s anthropicProviderTokenSource) Token(ctx context.Context) (*anthropic.AuthCredential, error) {
	tok, err := s.svc.GetAccessToken(ctx, s.providerID)
	if err != nil {
		return nil, err
	}
	return &anthropic.AuthCredential{AccessToken: tok.AccessToken}, nil
}

func (s anthropicProviderTokenSource) Refresh(ctx context.Context, failedAccessToken string) (*anthropic.AuthCredential, error) {
	tok, err := s.svc.ForceRefresh(ctx, s.providerID, failedAccessToken)
	if err != nil {
		return nil, err
	}
	return &anthropic.AuthCredential{AccessToken: tok.AccessToken}, nil
}

// service Provider 管理服务实现。
type service struct {
	providerRepo repository.ProviderRepository
	oauthSvc     provideroauth.Service
	proxyMgr     *upstreamproxy.Manager
	logger       logger.Logger
}

// NewService 创建 Provider 管理服务实例。
func NewService(
	providerRepo repository.ProviderRepository,
	oauthSvc provideroauth.Service,
	l logger.Logger,
) Service {
	return NewServiceWithProxy(providerRepo, oauthSvc, nil, l)
}

// NewServiceWithProxy 创建注入共享代理管理器的 Provider 管理服务实例。
func NewServiceWithProxy(
	providerRepo repository.ProviderRepository,
	oauthSvc provideroauth.Service,
	proxyMgr *upstreamproxy.Manager,
	l logger.Logger,
) Service {
	if proxyMgr == nil {
		proxyMgr = upstreamproxy.NewDefaultManager()
	}
	return &service{
		providerRepo: providerRepo,
		oauthSvc:     oauthSvc,
		proxyMgr:     proxyMgr,
		logger:       l.With(logger.String("service", "provider")),
	}
}

func validateBaseURL(baseURL string) (string, error) {
	baseURL = strings.TrimSpace(baseURL)
	u, err := url.Parse(baseURL)
	if err != nil || u.Hostname() == "" || (u.Scheme != "https" && u.Scheme != "http") ||
		u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return "", errs.New(errs.CodeInvalidParameter, "请填写有效的 HTTP(S) Base URL，不含账号、查询参数或片段")
	}
	return baseURL, nil
}

// FetchModels 预览上游模型，无需先保存供应商。
func (s *service) FetchModels(ctx context.Context, providerType, baseURL, apiKey string, cfg domain.HeaderPolicy, proxyMode, proxyURL string) ([]string, error) {
	baseURL, err := validateBaseURL(baseURL)
	if err != nil {
		return nil, err
	}
	apiKey = strings.TrimSpace(apiKey)
	if apiKey == "" {
		return nil, errs.New(errs.CodeInvalidParameter, "请填写 API Key")
	}
	policy, err := headers.CompileForAuth(cfg, providerType, domain.AuthTypeAPIKey)
	if err != nil {
		return nil, err
	}
	client, err := s.proxyMgr.ClientFor(proxyMode, proxyURL, 0, false)
	if err != nil {
		return nil, errs.Wrap(errs.CodeInvalidParameter, err.Error(), err)
	}
	var p providers.Provider
	switch providerType {
	case "openai":
		p = openai.NewProvider(apiKey, baseURL, client, s.logger).WithHeaderPolicy(policy)
	case "anthropic":
		p = anthropic.NewProvider(apiKey, baseURL, client, s.logger).WithHeaderPolicy(policy)
	default:
		return nil, errs.New(errs.CodeInvalidParameter, "不支持该供应商类型")
	}
	return p.ListModels(ctx)
}

// FetchModelsByProviderID 使用已保存的供应商配置（支持 API Key 与 OpenAI/Claude OAuth 订阅）探测上游模型。
func (s *service) FetchModelsByProviderID(ctx context.Context, id int64) ([]string, error) {
	p, err := s.providerRepo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if p == nil {
		return nil, errs.ErrProviderNotFound
	}
	if !p.IsOAuth() {
		return s.FetchModels(ctx, p.Type, p.BaseURL, p.APIKey, p.HeaderPolicy, p.ProxyMode, p.ProxyURL)
	}
	policy, err := headers.CompileForAuth(p.HeaderPolicy, p.Type, p.EffectiveAuthType())
	if err != nil {
		return nil, err
	}
	client, err := s.proxyMgr.ClientFor(p.ProxyMode, p.ProxyURL, 0, false)
	if err != nil {
		return nil, errs.Wrap(errs.CodeInvalidParameter, err.Error(), err)
	}
	if p.IsOpenAIOAuth() {
		if s.oauthSvc == nil {
			return nil, errs.New(errs.CodeProviderUnavailable, "OpenAI OAuth 服务未启用")
		}
		status, err := s.oauthSvc.GetStatus(ctx, p.ID)
		if err != nil {
			return nil, err
		}
		if status == nil || !status.Connected {
			return nil, errs.New(errs.CodeInvalidParameter, "请先完成 ChatGPT 订阅账号授权后再获取模型")
		}
		baseURL := strings.TrimSpace(p.BaseURL)
		if baseURL == "" {
			baseURL = s.oauthSvc.DefaultCodexBaseURL()
		}
		if _, err := validateBaseURL(baseURL); err != nil {
			return nil, err
		}
		ocfg := s.oauthSvc.OpenAIConfig()
		sub := openai.NewSubscriptionProviderWithOptions(
			baseURL,
			providerTokenSource{providerID: p.ID, svc: s.oauthSvc},
			client,
			s.logger,
			openai.SubscriptionOptions{
				ClientVersion: ocfg.ClientVersion,
				Originator:    ocfg.Originator,
				UserAgent:     ocfg.UserAgent,
			},
		)
		return sub.WithHeaderPolicy(policy).ListModels(ctx)
	}
	if p.IsAnthropicOAuth() {
		if s.oauthSvc == nil {
			return nil, errs.New(errs.CodeProviderUnavailable, "Claude OAuth 服务未启用")
		}
		status, err := s.oauthSvc.GetStatus(ctx, p.ID)
		if err != nil {
			return nil, err
		}
		if status == nil || !status.Connected {
			return nil, errs.New(errs.CodeInvalidParameter, "请先完成 Claude 订阅账号授权后再获取模型")
		}
		baseURL := strings.TrimSpace(p.BaseURL)
		if baseURL == "" {
			baseURL = s.oauthSvc.DefaultAnthropicBaseURL()
		}
		if _, err := validateBaseURL(baseURL); err != nil {
			return nil, err
		}
		acfg := s.oauthSvc.AnthropicConfig()
		sub := anthropic.NewSubscriptionProvider(
			baseURL,
			anthropicProviderTokenSource{providerID: p.ID, svc: s.oauthSvc},
			client,
			s.logger,
			anthropic.SubscriptionOptions{
				OAuthBeta:               acfg.OAuthBeta,
				UserAgent:               acfg.UserAgent,
				StainlessLang:           acfg.StainlessLang,
				StainlessPackageVersion: acfg.StainlessPackageVersion,
				StainlessRuntime:        acfg.StainlessRuntime,
				StainlessRuntimeVersion: acfg.StainlessRuntimeVersion,
				StainlessOS:             acfg.StainlessOS,
				StainlessArch:           acfg.StainlessArch,
				StainlessRetryCount:     acfg.StainlessRetryCount,
				StainlessTimeout:        acfg.StainlessTimeout,
				InjectClaudeCodeSystem:  acfg.InjectClaudeCodeSystem,
			},
		)
		return sub.WithHeaderPolicy(policy).ListModels(ctx)
	}
	return nil, errs.ErrInvalidParameter
}

// List 获取所有 Provider（OAuth 渠道附带安全状态视图）。
func (s *service) List(ctx context.Context) ([]domain.Provider, error) {
	s.logger.Debug("listing all providers")
	list, err := s.providerRepo.List(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.enrichOAuthStatuses(ctx, list); err != nil {
		s.logger.Warn("failed to enrich provider oauth statuses", logger.Error(err))
	}
	return list, nil
}

// GetByID 根据ID获取 Provider。
func (s *service) GetByID(ctx context.Context, id int64) (*domain.Provider, error) {
	s.logger.Debug("getting provider by id", logger.Int64("id", id))
	p, err := s.providerRepo.GetByID(ctx, id)
	if err != nil || p == nil {
		return p, err
	}
	if p.IsOAuth() {
		p.APIKey = ""
		if s.oauthSvc != nil {
			if status, err := s.oauthSvc.GetStatus(ctx, p.ID); err == nil {
				p.OAuth = status
			} else {
				s.logger.Warn("failed to load provider oauth status", logger.Int64("id", id), logger.Error(err))
			}
		}
	}
	return p, nil
}

func (s *service) normalizeProvider(p *domain.Provider) error {
	p.AuthType = p.EffectiveAuthType()
	if p.HeaderPolicy.Mode == headers.Codex && p.OpenAIProtocol == domain.ProtocolChat && !p.IsOAuth() {
		return errs.New(errs.CodeInvalidParameter, "仅 Chat Completions 渠道无法使用 Codex 透传策略")
	}
	if _, err := headers.CompileForAuth(p.HeaderPolicy, p.Type, p.AuthType); err != nil {
		return err
	}
	proxyMode, proxyURL, err := upstreamproxy.NormalizeChannelProxy(p.ProxyMode, p.ProxyURL)
	if err != nil {
		return errs.Wrap(errs.CodeInvalidParameter, err.Error(), err)
	}
	p.ProxyMode = proxyMode
	p.ProxyURL = proxyURL
	switch p.AuthType {
	case domain.AuthTypeAPIKey:
		if strings.TrimSpace(p.APIKey) == "" {
			return errs.New(errs.CodeInvalidParameter, "请填写 API Key")
		}
		baseURL, err := validateBaseURL(p.BaseURL)
		if err != nil {
			return err
		}
		p.BaseURL = baseURL
	case domain.AuthTypeOpenAIOAuth:
		if p.Type != domain.ProtocolOpenAI {
			return errs.New(errs.CodeInvalidParameter, "仅 OpenAI 渠道支持 ChatGPT 订阅 OAuth 登录")
		}
		p.APIKey = ""
		p.OpenAIProtocol = domain.ProtocolResponses
		if strings.TrimSpace(p.BaseURL) == "" {
			if s.oauthSvc != nil {
				p.BaseURL = s.oauthSvc.DefaultCodexBaseURL()
			} else {
				p.BaseURL = domain.DefaultOpenAIOAuthBaseURL
			}
		} else {
			baseURL, err := validateBaseURL(p.BaseURL)
			if err != nil {
				return err
			}
			p.BaseURL = baseURL
		}
	case domain.AuthTypeAnthropicOAuth:
		if p.Type != domain.ProtocolAnthropic {
			return errs.New(errs.CodeInvalidParameter, "仅 Anthropic 渠道支持 Claude 订阅 OAuth 登录")
		}
		p.APIKey = ""
		p.OpenAIProtocol = ""
		if strings.TrimSpace(p.BaseURL) == "" {
			if s.oauthSvc != nil {
				p.BaseURL = s.oauthSvc.DefaultAnthropicBaseURL()
			} else {
				p.BaseURL = domain.DefaultAnthropicOAuthBaseURL
			}
		} else {
			baseURL, err := validateBaseURL(p.BaseURL)
			if err != nil {
				return err
			}
			p.BaseURL = baseURL
		}
	default:
		return errs.New(errs.CodeInvalidParameter, "不支持的认证方式")
	}
	return nil
}

// Create 创建 Provider。
func (s *service) Create(ctx context.Context, provider *domain.Provider) error {
	if provider.HeaderPolicy.Mode == "" {
		provider.HeaderPolicy.Mode = headers.Auto
	}
	if err := s.normalizeProvider(provider); err != nil {
		return err
	}
	s.logger.Info("creating provider",
		logger.String("name", provider.Name),
		logger.String("authType", provider.AuthType),
	)
	if err := s.providerRepo.Create(ctx, provider); err != nil {
		return err
	}
	if provider.IsOAuth() {
		provider.OAuth = &domain.ProviderOAuthStatus{Connected: false}
	}
	return nil
}

// Update 更新 Provider。
func (s *service) Update(ctx context.Context, provider *domain.Provider) error {
	if err := s.normalizeProvider(provider); err != nil {
		return err
	}
	s.logger.Info("updating provider",
		logger.Int64("id", provider.ID),
		logger.String("authType", provider.AuthType),
	)
	previous, err := s.providerRepo.GetByID(ctx, provider.ID)
	if err != nil {
		return err
	}
	if previous == nil {
		return errs.ErrProviderNotFound
	}
	if err := s.providerRepo.Update(ctx, provider); err != nil {
		return err
	}

	// 解绑会通知网关隔离原渠道。编辑普通 API Key 渠道时不能触发该通知。
	provider.OAuth = nil
	if s.oauthSvc != nil && previous.IsOAuth() && previous.EffectiveAuthType() != provider.AuthType {
		if err := s.oauthSvc.Disconnect(ctx, provider.ID); err != nil {
			return err
		}
	}
	if provider.IsOAuth() && s.oauthSvc != nil {
		if status, err := s.oauthSvc.GetStatus(ctx, provider.ID); err == nil {
			provider.OAuth = status
		}
	}
	return nil
}

// Delete 删除 Provider。
func (s *service) Delete(ctx context.Context, id int64) error {
	s.logger.Info("deleting provider", logger.Int64("id", id))
	if err := s.providerRepo.Delete(ctx, id); err != nil {
		return err
	}
	if s.oauthSvc != nil {
		if err := s.oauthSvc.Disconnect(ctx, id); err != nil {
			s.logger.Warn("failed to delete provider oauth credential", logger.Int64("id", id), logger.Error(err))
		}
	}
	return nil
}

func (s *service) enrichOAuthStatuses(ctx context.Context, list []domain.Provider) error {
	var oauthIDs []int64
	for i := range list {
		if list[i].IsOAuth() {
			list[i].APIKey = ""
			oauthIDs = append(oauthIDs, list[i].ID)
		}
	}
	if len(oauthIDs) == 0 || s.oauthSvc == nil {
		return nil
	}
	statuses, err := s.oauthSvc.GetStatusMap(ctx, oauthIDs)
	if err != nil {
		return err
	}
	for i := range list {
		if list[i].IsOAuth() {
			if status, ok := statuses[list[i].ID]; ok {
				list[i].OAuth = status
			} else {
				list[i].OAuth = &domain.ProviderOAuthStatus{Connected: false}
			}
		}
	}
	return nil
}
