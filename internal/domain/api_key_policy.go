package domain

import (
	"net/netip"
	"strings"
	"time"

	"ai-gateway/internal/errs"
)

// APIKeySettings 仅包括密钥所有者可以设置的字段。
type APIKeySettings struct {
	ClearQuota      bool       `json:"-"`
	ClearExpiresAt  bool       `json:"-"`
	MaxConcurrency  *int       `json:"maxConcurrency" binding:"omitempty,min=0,max=1000000"`
	ProviderGroupID *int64     `json:"providerGroupId" binding:"omitempty,gt=0"`
	Name            string     `json:"name"`
	Enabled         *bool      `json:"enabled"`
	Quota           *float64   `json:"quota"`
	ExpiresAt       *time.Time `json:"expiresAt"`
	AllowedIPs      []string   `json:"allowedIps"`
	AllowedModels   []string   `json:"allowedModels"`
}

func (k *APIKey) ApplySettings(settings APIKeySettings) error {
	name := strings.TrimSpace(settings.Name)
	if name == "" || len([]rune(name)) > 64 {
		return errs.New(errs.CodeInvalidParameter, "密钥名称应为 1 至 64 个字符")
	}
	if settings.Quota != nil && *settings.Quota < 0 {
		return errs.New(errs.CodeInvalidParameter, "额度不能为负数")
	}
	ips := make([]string, 0, len(settings.AllowedIPs))
	seenIPs := make(map[string]bool)
	for _, raw := range settings.AllowedIPs {
		value := strings.TrimSpace(raw)
		if addr, err := netip.ParseAddr(value); err == nil && addr.Zone() == "" {
			value = addr.Unmap().String()
		} else if prefix, err := netip.ParsePrefix(value); err == nil && !prefix.Addr().Is4In6() {
			value = prefix.Masked().String()
		} else {
			return errs.New(errs.CodeInvalidParameter, "请填写有效的 IPv4、IPv6 地址或 CIDR 网段")
		}
		if !seenIPs[value] {
			seenIPs[value] = true
			ips = append(ips, value)
		}
	}
	models, err := NormalizeAllowedModels(settings.AllowedModels)
	if err != nil {
		return err
	}
	if !ValidConcurrency(settings.MaxConcurrency) {
		return errs.New(errs.CodeInvalidParameter, "并发上限必须在 0 至 1000000 之间")
	}
	if settings.MaxConcurrency != nil {
		k.MaxConcurrency = *settings.MaxConcurrency
	}
	k.Name = name
	if settings.Quota != nil || settings.ClearQuota {
		k.Quota = settings.Quota
	}
	if settings.ExpiresAt != nil || settings.ClearExpiresAt {
		k.ExpiresAt = settings.ExpiresAt
	}
	// 未提供名单时保留原限制，显式提交空数组时才清除。
	if settings.AllowedIPs != nil {
		k.AllowedIPs = ips
	}
	if settings.AllowedModels != nil {
		k.AllowedModels = models
	}
	if settings.Enabled != nil {
		k.Enabled = *settings.Enabled
	}
	return nil
}

// AllowsIP 空名单表示不限来源，配置后必须匹配其中一个地址或网段。
func (k *APIKey) AllowsIP(ip string) bool {
	if len(k.AllowedIPs) == 0 {
		return true
	}
	client, err := netip.ParseAddr(ip)
	if err != nil {
		return false
	}
	client = client.Unmap()
	for _, rule := range k.AllowedIPs {
		if addr, err := netip.ParseAddr(rule); err == nil && addr.Unmap() == client {
			return true
		}
		if prefix, err := netip.ParsePrefix(rule); err == nil && prefix.Contains(client) {
			return true
		}
	}
	return false
}

// NormalizeAllowedModels 统一密钥与分组的模型白名单，区分省略和显式清空。
func NormalizeAllowedModels(rawModels []string) ([]string, error) {
	if rawModels == nil {
		return nil, nil
	}
	models := make([]string, 0, len(rawModels))
	seen := make(map[string]bool)
	for _, raw := range rawModels {
		model := strings.TrimSpace(raw)
		if model == "" || strings.ContainsAny(model, "*\r\n") {
			return nil, errs.New(errs.CodeInvalidParameter, "请填写完整的模型 ID，不支持空值或通配符")
		}
		if !seen[model] {
			models = append(models, model)
			seen[model] = true
		}
	}

	return models, nil
}
