// Package usage 提供使用统计相关业务逻辑服务。
package usage

import (
	"context"
	"math"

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
	// GetDailyUsage 获取全局每日使用统计（管理员）
	GetGlobalDailyUsage(ctx context.Context, days int) ([]domain.DailyUsage, error)
	// LogRequest 记录请求使用情况
	LogRequest(ctx context.Context, log *domain.UsageLog) error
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

// GetGlobalDailyUsage 获取全局每日使用统计。
func (s *service) GetGlobalDailyUsage(ctx context.Context, days int) ([]domain.DailyUsage, error) {
	s.logger.Debug("getting global daily usage", logger.Int("days", days))

	// TODO: 需要在 repository 层添加 GetGlobalDailyUsage 方法
	// 目前可以返回空切片或实现一个聚合逻辑
	return []domain.DailyUsage{}, nil
}

// LogRequest 记录请求使用情况。
func (s *service) LogRequest(ctx context.Context, log *domain.UsageLog) error {
	if log.UserID > 0 && (log.InputTokens > 0 || log.OutputTokens > 0 || len(log.ToolCalls) > 0) {
		if err := s.bill(ctx, log); err != nil && log.Background {
			return err
		}
	}
	if err := s.usageLogRepo.Create(ctx, log); err != nil {
		s.logger.Error("failed to log request usage", logger.Error(err))
		return err
	}
	return nil
}

// 每次调用只取一次价格，钱包、密钥和日志使用同一金额。
func (s *service) bill(ctx context.Context, log *domain.UsageLog) error {
	rate, err := s.rates.Resolve(ctx, log.Model)
	if err != nil {
		s.logger.Error("failed to resolve usage rate", logger.Error(err))
		return err
	}
	price := rate.PriceFor(contextLength(log))
	cost := charge(price, log.InputTokens, log.OutputTokens)
	if len(log.ToolCalls) > 0 {
		var units float64
		for kind, count := range log.ToolCalls {
			units += math.Round(s.toolPrices[kind]*1e8) * float64(count)
		}
		toolCost := units / 1e8
		log.ToolCost = &toolCost
		cost = (math.Round(cost*1e8) + units) / 1e8
	}
	log.Cost = &cost
	log.TierAboveTokens = &price.AboveTokens
	if cost <= 0 {
		return nil
	}
	if err := s.walletSvc.Deduct(ctx, log, cost); err != nil {
		s.logger.Error("failed to deduct wallet balance", logger.Int64("userID", log.UserID), logger.Error(err))
		if log.Background {
			return err
		}
	}
	if log.APIKeyID != nil {
		if err := s.keys.IncrementUsage(ctx, *log.APIKeyID, cost); err != nil {
			s.logger.Error("failed to increment api key usage", logger.Int64("keyID", *log.APIKeyID), logger.Error(err))
			return err
		}
	}
	return nil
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

func charge(price domain.RateTier, input, output int) float64 {
	// 与钱包的 DECIMAL(20,8) 一致，对整次请求的合计费用取整。
	return math.Round((float64(input)*price.PromptPrice+float64(output)*price.CompletionPrice)*100) / 1e8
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
