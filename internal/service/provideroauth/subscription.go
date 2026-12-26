package provideroauth

import (
	"context"
	"strings"

	"github.com/google/uuid"

	"ai-gateway/internal/domain"
	"ai-gateway/internal/errs"
)

// SubscriptionInput 只在本次授权中使用，禁止将原始回调或导入内容置入渠道配置。
type SubscriptionInput struct {
	CallbackURL string `json:"callbackURL"`
	State       string `json:"state"`
	AuthInput   string `json:"authInput"`
}

// 新订阅使用独立的 PKCE 会话，不提前分配渠道 ID。
func (s *service) StartSubscription(ctx context.Context, vendor string, adminUserID int64) (*PKCEStartResult, error) {
	if adminUserID <= 0 {
		return nil, errs.ErrForbidden
	}
	switch vendor {
	case domain.ProtocolOpenAI:
		return s.startOpenAIPKCE(ctx, 0, adminUserID)
	case domain.ProtocolAnthropic:
		return s.startAnthropicPKCE(ctx, 0, adminUserID)
	default:
		return nil, errs.ErrInvalidParameter
	}
}

// PrepareSubscription 在开启数据库事务前完成授权、解析及加密，不写入临时供应商。
func (s *service) PrepareSubscription(ctx context.Context, p *domain.Provider, adminUserID int64, input SubscriptionInput) (*domain.ProviderOAuthCredential, error) {
	if adminUserID <= 0 {
		return nil, errs.ErrForbidden
	}
	if p == nil || p.ID != 0 || !p.IsOAuth() {
		return nil, errs.ErrInvalidParameter
	}
	callback, raw := strings.TrimSpace(input.CallbackURL), strings.TrimSpace(input.AuthInput)
	if (callback == "") == (raw == "") {
		return nil, errs.New(errs.CodeInvalidParameter, "请提交授权回调或导入一种凭据")
	}
	var cred *domain.ProviderOAuthCredential
	var err error
	switch {
	case p.IsOpenAIOAuth() && raw != "":
		cred, err = s.importOpenAI(ctx, p, raw)
	case p.IsAnthropicOAuth() && raw != "":
		cred, err = s.importAnthropic(ctx, p, raw)
	case p.IsOpenAIOAuth():
		cred, err = s.completeOpenAI(ctx, p, adminUserID, callback, "", input.State)
	default:
		cred, err = s.completeAnthropic(ctx, p, adminUserID, callback, "", input.State)
	}
	if err != nil {
		return nil, err
	}
	cred.BindingID, cred.Revision = uuid.NewString(), uuid.NewString()
	return cred, nil
}
