package domain

import "time"

// OpenAIProtocol 选择 OpenAI 渠道实际调用的接口。空值与 auto 均保留客户端原协议。
const (
	// 入口及审计使用历史名称 openai，区别于渠道配置值 chat_completions。
	ProtocolOpenAI    = "openai"
	ProtocolAnthropic = "anthropic"
	ProtocolAuto      = "auto"
	ProtocolChat      = "chat_completions"
	ProtocolResponses = "responses"

	// Provider 认证方式。
	AuthTypeAPIKey         = "api_key"
	AuthTypeOpenAIOAuth    = "openai_oauth"
	AuthTypeAnthropicOAuth = "anthropic_oauth"

	// Provider 代理模式。
	ProxyModeGlobal = "global"
	ProxyModeDirect = "direct"
	ProxyModeCustom = "custom"

	// DefaultOpenAIOAuthBaseURL 是 ChatGPT 订阅 Codex Responses 后端默认地址。
	DefaultOpenAIOAuthBaseURL = "https://chatgpt.com/backend-api/codex"
	// DefaultAnthropicOAuthBaseURL 是 Claude 订阅 OAuth 后端默认地址。
	DefaultAnthropicOAuthBaseURL = "https://api.anthropic.com"
)

// Provider 提供商领域实体。
type Provider struct {
	CostMultiplier     *float64             `json:"costMultiplier,omitempty"`
	ProviderGroupIDs   []int64              `json:"providerGroupIds,omitempty"`
	MaxConcurrency     int                  `json:"maxConcurrency"`
	ConcurrencyGroupID int64                `json:"concurrencyGroupId"`
	ID                 int64                `json:"id"`
	Name               string               `json:"name"`
	Type               string               `json:"type"` // openai, anthropic
	AuthType           string               `json:"authType"`
	OpenAIProtocol     string               `json:"openaiProtocol,omitempty"`
	HeaderPolicy       HeaderPolicy         `json:"headerPolicy"`
	APIKey             string               `json:"apiKey"`
	BaseURL            string               `json:"baseURL"`
	ProxyMode          string               `json:"proxyMode,omitempty"` // global, direct, custom
	ProxyURL           string               `json:"proxyURL,omitempty"`
	Models             []string             `json:"models"` // 支持的模型列表
	TimeoutMs          int                  `json:"timeoutMs"`
	IsDefault          bool                 `json:"isDefault"`
	Enabled            bool                 `json:"enabled"`
	OAuth              *ProviderOAuthStatus `json:"oauth,omitempty"`
	CreatedAt          time.Time            `json:"createdAt"`
	UpdatedAt          time.Time            `json:"updatedAt"`
}

// EffectiveAuthType 返回规范化后的认证方式（兼容历史空值）。
func (p Provider) EffectiveAuthType() string {
	if p.AuthType == "" {
		return AuthTypeAPIKey
	}
	return p.AuthType
}

// EffectiveProxyMode 返回规范化后的渠道代理模式（兼容历史空值）。
func (p Provider) EffectiveProxyMode() string {
	if p.ProxyMode == "" {
		return ProxyModeGlobal
	}
	return p.ProxyMode
}

// IsOpenAIOAuth 判断该提供商是否使用 OpenAI ChatGPT 订阅 OAuth 认证。
func (p Provider) IsOpenAIOAuth() bool {
	return p.Type == ProtocolOpenAI && p.EffectiveAuthType() == AuthTypeOpenAIOAuth
}

// IsAnthropicOAuth 判断该提供商是否使用 Anthropic Claude 订阅 OAuth 认证。
func (p Provider) IsAnthropicOAuth() bool {
	return p.Type == ProtocolAnthropic && p.EffectiveAuthType() == AuthTypeAnthropicOAuth
}

// IsOAuth 判断该提供商是否使用任意订阅 OAuth 认证。
func (p Provider) IsOAuth() bool {
	return p.IsOpenAIOAuth() || p.IsAnthropicOAuth()
}
