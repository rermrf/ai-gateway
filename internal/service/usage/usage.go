// Package usage 提供使用统计相关业务逻辑服务。
package usage

import (
	"context"
	"time"

	"ai-gateway/config"
	"ai-gateway/internal/domain"
	"ai-gateway/internal/errs"
	"ai-gateway/internal/pkg/logger"
	"ai-gateway/internal/repository"
	"ai-gateway/internal/service/apikey"
	"ai-gateway/internal/service/modelrate"
	"ai-gateway/internal/service/wallet"
)

// Service 使用统计服务接口。
//
//go:generate mockgen -source=./usage.go -destination=./mocks/usage.mock.go -package=usagemocks Service
type Service interface {
	// GetGlobalStats 获取全局使用统计（管理员）
	GetGlobalStats(ctx context.Context) (*domain.UsageStats, error)
	// GetGlobalTrend 获取平台已入库请求的分时用量（管理员）。
	GetGlobalTrend(ctx context.Context, period string) (*domain.UsageTrend, error)
	// LogRequest 记录请求使用情况
	LogRequest(ctx context.Context, log *domain.UsageLog) error
	// GetFilteredStats 按日志列表的完整筛选范围汇总用量。
	GetFilteredStats(ctx context.Context, filters map[string]any) (*domain.UsageStats, error)
	// ListLogs 获取日志列表
	ListLogs(ctx context.Context, page, pageSize int, filters map[string]interface{}) ([]*domain.UsageLog, int64, error)
	// GetLeaderboard 获取使用量排行榜
	GetLeaderboard(ctx context.Context, dimension string, limit, days int) ([]domain.UsageLeaderboardEntry, error)
}

// service 使用统计服务实现。
type service struct {
	toolPrices   map[string]float64
	rates        modelrate.Service
	keys         apikey.Service
	usageLogRepo repository.UsageLogRepository
	walletSvc    wallet.Service
	logger       logger.Logger
}

// NewService 创建使用统计服务实例。
func NewService(
	usageLogRepo repository.UsageLogRepository,
	walletSvc wallet.Service,
	rates modelrate.Service,
	keys apikey.Service,
	l logger.Logger,
) Service {
	return NewPricedService(usageLogRepo, walletSvc, rates, keys, l, &config.Config{})
}

func NewPricedService(usageLogRepo repository.UsageLogRepository, walletSvc wallet.Service, rates modelrate.Service, keys apikey.Service, l logger.Logger, cfg *config.Config) Service {
	return &service{
		toolPrices:   cfg.ResponsesToolPrices,
		rates:        rates,
		keys:         keys,
		usageLogRepo: usageLogRepo,
		walletSvc:    walletSvc,
		logger:       l.With(logger.String("service", "usage")),
	}
}

// GetGlobalStats 获取全局使用统计。
func (s *service) GetGlobalStats(ctx context.Context) (*domain.UsageStats, error) {
	s.logger.Debug("getting global usage stats")

	stats, err := s.usageLogRepo.GetGlobalStats(ctx)
	if err != nil {
		s.logger.Error("failed to get global stats", logger.Error(err))
		return nil, err
	}

	return stats, nil
}

func (s *service) GetGlobalTrend(ctx context.Context, period string) (*domain.UsageTrend, error) {
	var span, step time.Duration
	switch period {
	case "1h":
		span, step = time.Hour, 3*time.Minute
	case "24h":
		span, step = 24*time.Hour, time.Hour
	case "7d":
		span, step = 7*24*time.Hour, 6*time.Hour
	default:
		return nil, errs.ErrInvalidParameter
	}
	to := time.Now().Truncate(time.Second)
	from := to.Add(-span)
	points, err := s.usageLogRepo.GetGlobalTrend(ctx, from, to, step)
	if err != nil {
		s.logger.Error("failed to get global usage trend", logger.Error(err))
		return nil, err
	}
	return &domain.UsageTrend{From: from, To: to, StepSeconds: int(step / time.Second), Points: points}, nil
}

// LogRequest 在同一事务中扣减钱包、记录流水、增加密钥用量并写入审计。
func (s *service) LogRequest(ctx context.Context, log *domain.UsageLog) error {
	if !log.Billable() {
		return s.usageLogRepo.Create(ctx, log)
	}
	pricing := log.Pricing
	if pricing == nil {
		// 升级前已发出的后台任务没有快照，沿用原有费率查找方式和 1 倍价格。
		rate, err := s.rates.Resolve(ctx, log.Model)
		if err != nil {
			return err
		}
		multiplier := 1.0
		if log.PriceMultiplier != nil {
			multiplier = *log.PriceMultiplier
		}
		pricing = domain.NewPriceSnapshot(rate, multiplier, s.toolPrices)
	}
	if err := pricing.Apply(log, contextLength(log)); err != nil {
		return err
	}
	cost := *log.Cost
	if cost == 0 {
		return s.usageLogRepo.Create(ctx, log)
	}
	return s.usageLogRepo.Transaction(ctx, func(tx context.Context) error {
		if err := s.walletSvc.Deduct(tx, log, cost); err != nil {
			return err
		}
		if log.APIKeyID != nil {
			if err := s.keys.IncrementUsage(tx, *log.APIKeyID, cost); err != nil {
				return err
			}
		}
		return s.usageLogRepo.Create(tx, log)
	})
}

// 上游为 Anthropic 时，缓存读写与普通输入分开上报。它们只参与选档，沿用原有输入计费口径。
func contextLength(log *domain.UsageLog) int {
	n := log.InputTokens
	if log.Provider == "anthropic" {
		if log.CachedTokens != nil {
			n += *log.CachedTokens
		}
		if log.CacheWriteTokens != nil {
			n += *log.CacheWriteTokens
		}
	}
	return n
}

func (s *service) GetFilteredStats(ctx context.Context, filters map[string]any) (*domain.UsageStats, error) {
	return s.usageLogRepo.GetFilteredStats(ctx, filters)
}

// ListLogs 获取日志列表。
func (s *service) ListLogs(ctx context.Context, page, pageSize int, filters map[string]interface{}) ([]*domain.UsageLog, int64, error) {
	return s.usageLogRepo.List(ctx, page, pageSize, filters)
}

// GetLeaderboard 获取使用量排行榜。
func (s *service) GetLeaderboard(ctx context.Context, dimension string, limit, days int) ([]domain.UsageLeaderboardEntry, error) {
	switch dimension {
	case "user_id":
		return s.usageLogRepo.GetTopUsers(ctx, limit, days)
	case "api_key_id":
		return s.usageLogRepo.GetTopAPIKeys(ctx, limit, days)
	case "client_ip":
		return s.usageLogRepo.GetTopClientIPs(ctx, limit, days)
	default:
		return nil, errs.ErrInvalidParameter
	}
}
