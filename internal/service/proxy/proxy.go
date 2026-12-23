package proxy

import (
	"context"

	"ai-gateway/internal/pkg/logger"
	"ai-gateway/internal/pkg/upstreamproxy"
	"ai-gateway/internal/repository"
)

// Service manages the global outbound proxy and connectivity checks.
type Service interface {
	Config() upstreamproxy.Config
	Update(context.Context, upstreamproxy.Config) error
	Test(context.Context, string, string, string) (*upstreamproxy.ProbeResult, error)
}

type gatewayReloader interface {
	Reload(context.Context) error
}

type service struct {
	repo    repository.ProxySettingsRepository
	manager *upstreamproxy.Manager
	gateway gatewayReloader
	logger  logger.Logger
}

func NewService(repo repository.ProxySettingsRepository, manager *upstreamproxy.Manager, gw gatewayReloader, l logger.Logger) Service {
	return &service{
		repo:    repo,
		manager: manager,
		gateway: gw,
		logger:  l.With(logger.String("service", "proxy")),
	}
}

func (s *service) Config() upstreamproxy.Config {
	return s.manager.GlobalConfig()
}

func (s *service) Update(ctx context.Context, cfg upstreamproxy.Config) error {
	normalized, err := upstreamproxy.ValidateGlobalConfig(cfg)
	if err != nil {
		return err
	}
	if err := s.repo.Save(ctx, normalized); err != nil {
		s.logger.Error("failed to persist global proxy settings", logger.Error(err))
		return err
	}
	if err := s.manager.SetGlobalConfig(normalized); err != nil {
		return err
	}
	if s.gateway != nil {
		if err := s.gateway.Reload(ctx); err != nil {
			s.logger.Warn("failed to reload gateway after updating global proxy", logger.Error(err))
		}
	}
	s.logger.Info("updated global proxy settings",
		logger.Any("enabled", normalized.Enabled),
		logger.String("proxy", upstreamproxy.MaskURL(normalized.URL)),
		logger.String("noProxy", normalized.NoProxy),
	)
	return nil
}

func (s *service) Test(ctx context.Context, mode, proxyURL, targetURL string) (*upstreamproxy.ProbeResult, error) {
	return s.manager.TestConnectivity(ctx, mode, proxyURL, targetURL)
}
