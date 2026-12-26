package provider

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/mail"
	"strings"

	"ai-gateway/internal/domain"
	"ai-gateway/internal/errs"
	"ai-gateway/internal/pkg/logger"
	"ai-gateway/internal/providers/headers"
	"ai-gateway/internal/service/provideroauth"
)

type SubscriptionOptions struct {
	Vendor              string
	ProviderGroupIDs    []int64
	ProxyMode, ProxyURL string
	MaxConcurrency      int
	CostMultiplier      *float64
	Enabled             bool
	Input               provideroauth.SubscriptionInput
}

// CreateSubscription 先授权，成功后才提交渠道、分组和加密凭据。新订阅不替换默认渠道。
func (s *service) CreateSubscription(ctx context.Context, adminUserID int64, opts SubscriptionOptions) (*domain.Provider, error) {
	if s.oauthSvc == nil {
		return nil, errs.ErrProviderUnavailable
	}
	p := &domain.Provider{
		Type: opts.Vendor, ProviderGroupIDs: opts.ProviderGroupIDs, ProxyMode: opts.ProxyMode, ProxyURL: opts.ProxyURL,
		Enabled: opts.Enabled, MaxConcurrency: opts.MaxConcurrency, TimeoutMs: 60000, HeaderPolicy: domain.HeaderPolicy{Mode: headers.Auto},
		Models: []string{}, CostMultiplier: opts.CostMultiplier,
	}
	switch opts.Vendor {
	case domain.ProtocolOpenAI:
		p.AuthType = domain.AuthTypeOpenAIOAuth
	case domain.ProtocolAnthropic:
		p.AuthType = domain.AuthTypeAnthropicOAuth
	default:
		return nil, errs.ErrInvalidParameter
	}
	if err := s.normalizeProvider(p); err != nil {
		return nil, err
	}
	cred, err := s.oauthSvc.PrepareSubscription(ctx, p, adminUserID, opts.Input)
	if err != nil {
		return nil, err
	}
	base := subscriptionName(cred)
	for i := 1; i <= 100; i++ {
		p.Name = base
		if i > 1 {
			suffix := fmt.Sprintf("-%d", i)
			p.Name = fitSubscriptionName(base, suffix)
		}
		err = s.providerRepo.CreateSubscription(ctx, p, cred)
		if errors.Is(err, errs.ErrProviderNameTaken) {
			continue
		}
		if err != nil {
			s.logger.Error("failed to create subscription", logger.String("vendor", opts.Vendor), logger.Error(err))
			return nil, err
		}
		p.OAuth = cred.ToStatus()
		return p, nil
	}
	return nil, errs.ErrProviderNameTaken
}

// 渠道名称和引用它的路由、用量记录都使用 VARCHAR(64)，按字符为后缀预留空间。
func fitSubscriptionName(name, suffix string) string {
	runes := []rune(name)
	return string(runes[:min(len(runes), 64-len(suffix))]) + suffix
}

func subscriptionName(cred *domain.ProviderOAuthCredential) string {
	kind, identity := "codex", strings.TrimSpace(cred.AccountID)
	if cred.ProviderType == domain.ProtocolAnthropic {
		kind = "claude"
		if org := strings.TrimSpace(cred.OrganizationID); org != "" {
			identity = org
		}
	}
	email := strings.TrimSpace(cred.Email)
	if identity == "" {
		identity = strings.ToLower(email)
	}
	if identity == "" {
		identity = cred.BindingID
	}
	digest := sha256.Sum256([]byte(identity))
	name := fmt.Sprintf("%s-%x", kind, digest[:4])
	if addr, err := mail.ParseAddress(email); err == nil && addr.Address == email {
		name += "-" + email
	}
	if kind == "codex" {
		plan := strings.Join(strings.FieldsFunc(strings.ToLower(cred.PlanType), func(r rune) bool { return !asciiAlnum(r) }), "-")
		if plan != "" && len(plan) <= 20 {
			return fitSubscriptionName(name, "-"+plan)
		}
	}
	return fitSubscriptionName(name, "")
}

func asciiAlnum(r rune) bool {
	return (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9')
}
