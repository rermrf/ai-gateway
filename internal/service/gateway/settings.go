package gateway

import (
	"context"
	"time"

	"ai-gateway/internal/domain"
	"ai-gateway/internal/errs"
	"ai-gateway/internal/pkg/logger"
)

type SettingsManager interface {
	SchedulingSettings(ctx context.Context) (domain.SchedulingSettings, error)
	SaveSchedulingSettings(ctx context.Context, settings domain.SchedulingSettings) error
}

func (g *gatewayService) settings() domain.SchedulingSettings {
	g.mu.RLock()
	defer g.mu.RUnlock()
	if g.preferences != nil {
		return *g.preferences
	}
	cfg := g.scheduler.Sticky
	return domain.SchedulingSettings{
		Enabled:        cfg.Enabled,
		TTL:            int(cfg.TTL / time.Second),
		MaxLifetime:    int(cfg.MaxLifetime / time.Second),
		Scope:          cfg.Scope,
		Mode:           cfg.Mode,
		Prefix:         cfg.Prefix,
		PromptCacheKey: cfg.PromptCacheKey,
		APIKeyFallback: cfg.APIKeyFallback,
		InputWeight:    1, CachedWeight: 0.1, OutputWeight: 4,
	}
}

func (g *gatewayService) SchedulingSettings(ctx context.Context) (domain.SchedulingSettings, error) {
	if err := g.syncVersion(ctx); err != nil {
		return domain.SchedulingSettings{}, err
	}
	return g.settings(), nil
}

func (g *gatewayService) SaveSchedulingSettings(ctx context.Context, s domain.SchedulingSettings) error {
	if !s.Valid() {
		return errs.New(errs.CodeInvalidParameter, "请检查会话时长、粒度、满载策略和用量权重")
	}
	if g.scheduleRepo == nil {
		return errs.ErrSchedulerUnavailable
	}
	if err := g.scheduleRepo.SaveSettings(ctx, s); err != nil {
		g.logger.Error("failed to save scheduling settings", logger.Error(err))
		return errs.New(errs.CodeInternalError, "保存调度设置失败")
	}
	if err := g.Reload(ctx); err != nil {
		g.logger.Error("failed to reload scheduling settings", logger.Error(err))
		return errs.New(errs.CodeSchedulerUnavailable, "设置已保存，网关重载失败")
	}
	return nil
}
