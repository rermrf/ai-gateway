package domain

// ConcurrencyLimits 只来源于已认证的网关账号及密钥。每轮推理独立读取。
type ConcurrencyLimits struct {
	User   int
	APIKey int
}

func ValidConcurrency(n *int) bool {
	return n == nil || (*n >= 0 && *n <= 1000000)
}

// 密钥所有者可以主动收紧限制，但不能提高管理员设置的上限。
func (k *APIKey) ConcurrencyLimits() ConcurrencyLimits {
	key := k.MaxConcurrency
	if admin := k.AdminMaxConcurrency; admin > 0 && (key == 0 || admin < key) {
		key = admin
	}
	return ConcurrencyLimits{User: k.UserMaxConcurrency, APIKey: key}
}
