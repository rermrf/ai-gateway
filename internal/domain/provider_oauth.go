package domain

import "time"

const (
	OAuthMethodPKCE       = "pkce"
	OAuthMethodImport     = "import"
	OAuthMethodSetupToken = "setup_token"

	OAuthStatusActive  = "active"
	OAuthStatusExpired = "expired"
	OAuthStatusError   = "error"
)

// ProviderOAuthStatus 是对外安全展示的供应商 OAuth 绑定状态（不含任何 Token）。
type ProviderOAuthStatus struct {
	BindingID        string     `json:"-"`
	OrganizationID   string     `json:"organizationId,omitempty"`
	Connected        bool       `json:"connected"`
	HasRefreshToken  bool       `json:"hasRefreshToken"`
	AuthMethod       string     `json:"authMethod,omitempty"`
	AccountID        string     `json:"accountId,omitempty"`
	Email            string     `json:"email,omitempty"`
	PlanType         string     `json:"planType,omitempty"`
	ExpiresAt        *time.Time `json:"expiresAt,omitempty"`
	LastRefreshedAt  *time.Time `json:"lastRefreshedAt,omitempty"`
	Status           string     `json:"status,omitempty"`
	LastError        string     `json:"lastError,omitempty"`
	RetryCount       int        `json:"retryCount,omitempty"`
	NextRefreshAfter *time.Time `json:"nextRefreshAfter,omitempty"`
	// 以下为网关内存中的实时调度状态（不落库，按需注入管理后台视图）。
	Isolated       bool       `json:"isolated,omitempty"`
	IsolatedReason string     `json:"isolatedReason,omitempty"`
	CooldownUntil  *time.Time `json:"cooldownUntil,omitempty"`
	CooldownReason string     `json:"cooldownReason,omitempty"`
}

// ProviderOAuthCredential 是数据库持久化的加密 OAuth 凭据实体。
// 密文字段显式禁止 JSON 序列化，避免误透传到响应或缓存。
type ProviderOAuthCredential struct {
	BindingID      string `json:"-"`
	OrganizationID string `json:"organizationId"`
	// 每次写入生成新版本，解绑后重新授权也不能复用旧版本。
	Revision         string     `json:"-"`
	ProviderID       int64      `json:"providerId"`
	ProviderType     string     `json:"providerType"`
	AuthMethod       string     `json:"authMethod"`
	AccountID        string     `json:"accountId"`
	Email            string     `json:"email"`
	PlanType         string     `json:"planType"`
	AccessTokenEnc   string     `json:"-"`
	RefreshTokenEnc  string     `json:"-"`
	ExpiresAt        time.Time  `json:"expiresAt"`
	LastRefreshedAt  *time.Time `json:"lastRefreshedAt,omitempty"`
	Status           string     `json:"status"`
	LastError        string     `json:"lastError"`
	RetryCount       int        `json:"retryCount"`
	NextRefreshAfter *time.Time `json:"nextRefreshAfter,omitempty"`
	CreatedAt        time.Time  `json:"createdAt"`
	UpdatedAt        time.Time  `json:"updatedAt"`
}

// ToStatus 将凭据实体投影为安全的非敏感状态视图。
func (c *ProviderOAuthCredential) ToStatus() *ProviderOAuthStatus {
	if c == nil {
		return &ProviderOAuthStatus{Connected: false}
	}
	exp := c.ExpiresAt
	status := c.Status
	if status == "" {
		status = OAuthStatusActive
	}
	if status == OAuthStatusActive && !exp.IsZero() && time.Now().After(exp) && c.RefreshTokenEnc == "" {
		status = OAuthStatusExpired
	}
	var nextRefresh *time.Time
	if c.NextRefreshAfter != nil && !c.NextRefreshAfter.IsZero() {
		t := *c.NextRefreshAfter
		nextRefresh = &t
	}
	return &ProviderOAuthStatus{
		Connected:        c.AccessTokenEnc != "" || c.RefreshTokenEnc != "",
		HasRefreshToken:  c.RefreshTokenEnc != "",
		AuthMethod:       c.AuthMethod,
		AccountID:        c.AccountID,
		OrganizationID:   c.OrganizationID,
		BindingID:        c.BindingID,
		Email:            c.Email,
		PlanType:         c.PlanType,
		ExpiresAt:        &exp,
		LastRefreshedAt:  c.LastRefreshedAt,
		Status:           status,
		LastError:        c.LastError,
		RetryCount:       c.RetryCount,
		NextRefreshAfter: nextRefresh,
	}
}
