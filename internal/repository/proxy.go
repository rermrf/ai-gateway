package repository

import (
	"context"
	"encoding/json"

	"ai-gateway/internal/pkg/upstreamproxy"
	"ai-gateway/internal/repository/dao"
)

const GlobalProxySettingKey = "global_proxy"

// ProxySettingsRepository persists the global outbound proxy configuration.
type ProxySettingsRepository interface {
	Get(context.Context) (*upstreamproxy.Config, error)
	Save(context.Context, upstreamproxy.Config) error
}

type proxySettingsRepository struct {
	settings dao.SystemSettingDAO
}

func NewProxySettingsRepository(settings dao.SystemSettingDAO) ProxySettingsRepository {
	return &proxySettingsRepository{settings: settings}
}

func (r *proxySettingsRepository) Get(ctx context.Context) (*upstreamproxy.Config, error) {
	row, err := r.settings.Get(ctx, GlobalProxySettingKey)
	if err != nil || row == nil || row.SettingValue == "" {
		return nil, err
	}
	var cfg upstreamproxy.Config
	if err := json.Unmarshal([]byte(row.SettingValue), &cfg); err != nil {
		return nil, err
	}
	return &cfg, nil
}

func (r *proxySettingsRepository) Save(ctx context.Context, cfg upstreamproxy.Config) error {
	raw, err := json.Marshal(cfg)
	if err != nil {
		return err
	}
	return r.settings.Set(ctx, GlobalProxySettingKey, string(raw))
}
