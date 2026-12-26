package providerfactory

import (
	"context"
	"crypto/sha256"
	"fmt"
	"strconv"
	"strings"

	"ai-gateway/internal/domain"
	"ai-gateway/internal/errs"
	"ai-gateway/internal/pkg/logger"
	"ai-gateway/internal/pkg/upstreamproxy"
	"ai-gateway/internal/providers"
	"ai-gateway/internal/providers/anthropic"
	"ai-gateway/internal/providers/headers"
	"ai-gateway/internal/providers/openai"
	"ai-gateway/internal/service/provideroauth"
)

type QuotaObserver func(context.Context, domain.SubscriptionQuota)

type Built struct {
	Provider     providers.Provider
	Protocol     string
	BaseURL      string
	HeaderPolicy headers.Policy
	Fingerprint  string
}

// Factory creates configured upstream providers for discovery and inference.
type Factory struct {
	proxyMgr *upstreamproxy.Manager
	oauth    provideroauth.Service
	logger   logger.Logger
}

func New(proxyMgr *upstreamproxy.Manager, oauth provideroauth.Service, l logger.Logger) *Factory {
	if proxyMgr == nil {
		proxyMgr = upstreamproxy.NewDefaultManager()
	}
	return &Factory{proxyMgr: proxyMgr, oauth: oauth, logger: l.With(logger.String("component", "provider_factory"))}
}

func (f *Factory) BuildAPIKey(providerType, baseURL, apiKey string, policy domain.HeaderPolicy, proxyMode, proxyURL string) (Built, error) {
	return f.Build(domain.Provider{
		Type:         providerType,
		BaseURL:      baseURL,
		APIKey:       apiKey,
		AuthType:     domain.AuthTypeAPIKey,
		HeaderPolicy: policy,
		ProxyMode:    proxyMode,
		ProxyURL:     proxyURL,
	}, nil, nil)
}

func (f *Factory) Build(p domain.Provider, status *domain.ProviderOAuthStatus, observe QuotaObserver) (Built, error) {
	policy, err := headers.CompileForAuth(p.HeaderPolicy, p.Type, p.EffectiveAuthType())
	if err != nil {
		return Built{}, err
	}
	client, err := f.proxyMgr.ClientFor(p.ProxyMode, p.ProxyURL, 0, false)
	if err != nil {
		return Built{}, errs.Wrap(errs.CodeInvalidParameter, err.Error(), err)
	}

	protocol := p.OpenAIProtocol
	baseURL := strings.TrimRight(strings.TrimSpace(p.BaseURL), "/")
	var (
		upstream providers.Provider
		digest   [32]byte
	)
	switch p.EffectiveAuthType() {
	case domain.AuthTypeAPIKey:
		if strings.TrimSpace(p.APIKey) == "" {
			return Built{}, errs.New(errs.CodeInvalidParameter, "请填写 API Key")
		}
		switch p.Type {
		case domain.ProtocolOpenAI:
			upstream = openai.NewProvider(p.APIKey, p.BaseURL, client, f.logger).WithHeaderPolicy(policy)
		case domain.ProtocolAnthropic:
			upstream = anthropic.NewProvider(p.APIKey, p.BaseURL, client, f.logger).WithHeaderPolicy(policy)
		default:
			return Built{}, errs.New(errs.CodeInvalidParameter, "不支持该供应商类型")
		}
		digest = sha256.Sum256([]byte(p.Type + "\x00" + baseURL + "\x00" + p.APIKey))
	case domain.AuthTypeOpenAIOAuth:
		if p.Type != domain.ProtocolOpenAI || f.oauth == nil || status == nil || !status.Connected {
			return Built{}, errs.ErrProviderUnavailable
		}
		if baseURL == "" {
			baseURL = strings.TrimRight(f.oauth.DefaultCodexBaseURL(), "/")
		}
		oauthCfg := f.oauth.OpenAIConfig()
		observer := func(ctx context.Context, q domain.SubscriptionQuota) {
			if observe != nil {
				observe(ctx, q)
			}
		}
		upstream = openai.NewSubscriptionProviderWithOptions(
			baseURL,
			openAITokenSource{providerID: p.ID, accountID: status.AccountID, bindingID: status.BindingID, oauth: f.oauth},
			client,
			f.logger.With(logger.Int64("channel_id", p.ID)),
			openai.SubscriptionOptions{
				ObserveQuota:  observer,
				ClientVersion: oauthCfg.ClientVersion,
				Originator:    oauthCfg.Originator,
				UserAgent:     oauthCfg.UserAgent,
			},
		).WithHeaderPolicy(policy)
		protocol = domain.ProtocolResponses
		digest = sha256.Sum256([]byte(p.Type + "\x00" + domain.AuthTypeOpenAIOAuth + "\x00" + baseURL + "\x00" + stableIdentity(p.ID, status)))
	case domain.AuthTypeAnthropicOAuth:
		if p.Type != domain.ProtocolAnthropic || f.oauth == nil || status == nil || !status.Connected {
			return Built{}, errs.ErrProviderUnavailable
		}
		if baseURL == "" {
			baseURL = strings.TrimRight(f.oauth.DefaultAnthropicBaseURL(), "/")
		}
		oauthCfg := f.oauth.AnthropicConfig()
		observer := func(ctx context.Context, q domain.SubscriptionQuota) {
			if observe != nil {
				observe(ctx, q)
			}
		}
		upstream = anthropic.NewSubscriptionProvider(
			baseURL,
			anthropicTokenSource{
				providerID: p.ID, accountID: status.AccountID, bindingID: status.BindingID,
				organizationID: status.OrganizationID, oauth: f.oauth,
			},
			client,
			f.logger,
			anthropic.SubscriptionOptions{
				ConvertedCacheTTL:       oauthCfg.ConvertedCacheTTL,
				ObserveQuota:            observer,
				OAuthBeta:               oauthCfg.OAuthBeta,
				UserAgent:               oauthCfg.UserAgent,
				StainlessLang:           oauthCfg.StainlessLang,
				StainlessPackageVersion: oauthCfg.StainlessPackageVersion,
				StainlessRuntime:        oauthCfg.StainlessRuntime,
				StainlessRuntimeVersion: oauthCfg.StainlessRuntimeVersion,
				StainlessOS:             oauthCfg.StainlessOS,
				StainlessArch:           oauthCfg.StainlessArch,
				StainlessRetryCount:     oauthCfg.StainlessRetryCount,
				StainlessTimeout:        oauthCfg.StainlessTimeout,
				InjectClaudeCodeSystem:  oauthCfg.InjectClaudeCodeSystem,
			},
		).WithHeaderPolicy(policy)
		digest = sha256.Sum256([]byte(p.Type + "\x00" + domain.AuthTypeAnthropicOAuth + "\x00" + baseURL + "\x00" + stableIdentity(p.ID, status)))
	default:
		return Built{}, errs.New(errs.CodeInvalidParameter, "不支持的认证方式")
	}

	return Built{
		Provider:     upstream,
		Protocol:     protocol,
		BaseURL:      baseURL,
		HeaderPolicy: policy,
		Fingerprint:  fmt.Sprintf("%x", digest),
	}, nil
}

func stableIdentity(id int64, status *domain.ProviderOAuthStatus) string {
	if status.AccountID != "" {
		return status.AccountID
	}
	return strconv.FormatInt(id, 10) + ":" + status.BindingID
}

func SubscriptionKey(p domain.Provider, status *domain.ProviderOAuthStatus) string {
	if !p.IsOAuth() || status == nil || !status.Connected {
		return ""
	}
	identity := "account:" + status.AccountID
	if status.AccountID == "" {
		identity = fmt.Sprintf("binding:%d:%s", p.ID, status.BindingID)
	} else if p.IsAnthropicOAuth() {
		identity += "\x00" + status.OrganizationID
	}
	return fmt.Sprintf("%x", sha256.Sum256([]byte(p.Type+"\x00"+identity)))
}

type openAITokenSource struct {
	providerID int64
	accountID  string
	bindingID  string
	oauth      provideroauth.Service
}

func (s openAITokenSource) Token(ctx context.Context) (*openai.AuthCredential, error) {
	tok, err := s.oauth.GetAccessToken(ctx, s.providerID)
	if err != nil {
		return nil, err
	}
	if tok.AccountID != s.accountID || tok.BindingID != s.bindingID {
		return nil, errs.ErrProviderUnavailable
	}
	return &openai.AuthCredential{AccessToken: tok.AccessToken, AccountID: tok.AccountID}, nil
}

func (s openAITokenSource) Refresh(ctx context.Context, failedAccessToken string) (*openai.AuthCredential, error) {
	tok, err := s.oauth.ForceRefresh(ctx, s.providerID, failedAccessToken)
	if err != nil {
		return nil, err
	}
	if tok.AccountID != s.accountID || tok.BindingID != s.bindingID {
		return nil, errs.ErrProviderUnavailable
	}
	return &openai.AuthCredential{AccessToken: tok.AccessToken, AccountID: tok.AccountID}, nil
}

type anthropicTokenSource struct {
	providerID     int64
	accountID      string
	bindingID      string
	organizationID string
	oauth          provideroauth.Service
}

func (s anthropicTokenSource) Token(ctx context.Context) (*anthropic.AuthCredential, error) {
	tok, err := s.oauth.GetAccessToken(ctx, s.providerID)
	if err != nil {
		return nil, err
	}
	if tok.AccountID != s.accountID || tok.BindingID != s.bindingID || tok.OrganizationID != s.organizationID {
		return nil, errs.ErrProviderUnavailable
	}
	return &anthropic.AuthCredential{AccessToken: tok.AccessToken}, nil
}

func (s anthropicTokenSource) Refresh(ctx context.Context, failedAccessToken string) (*anthropic.AuthCredential, error) {
	tok, err := s.oauth.ForceRefresh(ctx, s.providerID, failedAccessToken)
	if err != nil {
		return nil, err
	}
	if tok.AccountID != s.accountID || tok.BindingID != s.bindingID || tok.OrganizationID != s.organizationID {
		return nil, errs.ErrProviderUnavailable
	}
	return &anthropic.AuthCredential{AccessToken: tok.AccessToken}, nil
}
