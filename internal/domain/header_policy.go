package domain

// HeaderPolicy 的零值保留旧渠道仅转发协议版本与 beta 的行为。
type HeaderPolicy struct {
	Mode string        `json:"mode"`
	Pass []string      `json:"pass,omitempty"`
	Set  []HeaderValue `json:"set,omitempty"`
}

// HeaderValue 只存放非敏感的上游配置。认证信息由渠道提供。
type HeaderValue struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}
