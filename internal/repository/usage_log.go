// Package repository 定义数据访问的存储库接口。
package repository

import (
	"context"
	"time"

	"ai-gateway/internal/domain"
	"ai-gateway/internal/repository/dao"
)

// UsageLogRepository 定义使用记录的存储库接口。
type UsageLogRepository interface {
	Transaction(ctx context.Context, fn func(context.Context) error) error
	Create(ctx context.Context, log *domain.UsageLog) error
	GetStatsByUserID(ctx context.Context, userID int64) (*domain.UsageStats, error)
	GetDailyUsageByUserID(ctx context.Context, userID int64, days int) ([]domain.DailyUsage, error)
	GetGlobalStats(ctx context.Context) (*domain.UsageStats, error)
	GetGlobalTrend(ctx context.Context, from, to time.Time, step time.Duration) ([]domain.UsageTrendPoint, error)
	GetFilteredStats(ctx context.Context, filters map[string]any) (*domain.UsageStats, error)
	List(ctx context.Context, page, pageSize int, filters map[string]interface{}) ([]*domain.UsageLog, int64, error)
	GetTopUsers(ctx context.Context, limit, days int) ([]domain.UsageLeaderboardEntry, error)
	GetTopAPIKeys(ctx context.Context, limit, days int) ([]domain.UsageLeaderboardEntry, error)
	GetTopClientIPs(ctx context.Context, limit, days int) ([]domain.UsageLeaderboardEntry, error)
}

// usageLogRepository 是 UsageLogRepository 的默认实现。
type usageLogRepository struct {
	dao dao.UsageLogDAO
}

// NewUsageLogRepository 创建一个新的 UsageLogRepository。
func NewUsageLogRepository(usageLogDAO dao.UsageLogDAO) UsageLogRepository {
	return &usageLogRepository{dao: usageLogDAO}
}

func (r *usageLogRepository) Transaction(ctx context.Context, fn func(context.Context) error) error {
	return r.dao.Transaction(ctx, fn)
}

// toDAO 将 domain.UsageLog 转换为 dao.UsageLog。
func (r *usageLogRepository) toDAO(log *domain.UsageLog) *dao.UsageLog {
	return &dao.UsageLog{
		SettlementID:      log.SettlementID,
		ID:                log.ID,
		UserID:            log.UserID,
		APIKeyID:          log.APIKeyID,
		APIKeyName:        log.APIKeyName,
		APIKeyMasked:      log.APIKeyMasked,
		SharedKey:         log.SharedKey,
		ProviderGroupID:   log.ProviderGroupID,
		ProviderGroupName: log.ProviderGroupName,
		StickyHit:         log.StickyHit,
		CapacitySkips:     log.CapacitySkips,
		Failovers:         log.Failovers,
		ScheduleMs:        log.ScheduleMs,
		ChannelID:         log.ChannelID,
		ChannelName:       log.ChannelName,
		ReasoningEffort:   log.ReasoningEffort,
		ThinkingMode:      log.ThinkingMode,
		ThinkingBudget:    log.ThinkingBudget,
		CachedTokens:      log.CachedTokens,
		CacheWriteTokens:  log.CacheWriteTokens,
		FirstTokenMs:      log.FirstTokenMs,
		IsStream:          log.IsStream,
		ErrorMessage:      log.ErrorMessage,
		Model:             log.Model,
		PriceMultiplier:   log.PriceMultiplier,
		InputUnitPrice:    log.InputUnitPrice,
		OutputUnitPrice:   log.OutputUnitPrice,
		BaseCost:          log.BaseCost,
		InputCost:         log.InputCost,
		OutputCost:        log.OutputCost,
		Cost:              log.Cost,
		ToolCost:          log.ToolCost,
		ToolCalls:         log.ToolCalls,
		TierAboveTokens:   log.TierAboveTokens,
		ClientProtocol:    log.ClientProtocol,
		Provider:          log.Provider,
		InputTokens:       log.InputTokens,
		OutputTokens:      log.OutputTokens,
		LatencyMs:         log.LatencyMs,
		StatusCode:        log.StatusCode,
		ClientIP:          log.ClientIP,
		UserAgent:         log.UserAgent,
		ExecutionID:       log.ExecutionID,
		UpstreamRequestID: log.UpstreamRequestID,
		RequestID:         log.RequestID,
		CreatedAt:         log.CreatedAt,
	}
}

// toDomain 将 dao.UsageLog 转换为 domain.UsageLog。
func (r *usageLogRepository) toDomain(log *dao.UsageLog) *domain.UsageLog {
	return &domain.UsageLog{
		SettlementID:      log.SettlementID,
		ID:                log.ID,
		UserID:            log.UserID,
		APIKeyID:          log.APIKeyID,
		APIKeyName:        log.APIKeyName,
		APIKeyMasked:      log.APIKeyMasked,
		SharedKey:         log.SharedKey,
		ProviderGroupID:   log.ProviderGroupID,
		ProviderGroupName: log.ProviderGroupName,
		StickyHit:         log.StickyHit,
		CapacitySkips:     log.CapacitySkips,
		Failovers:         log.Failovers,
		ScheduleMs:        log.ScheduleMs,
		ChannelID:         log.ChannelID,
		ChannelName:       log.ChannelName,
		ReasoningEffort:   log.ReasoningEffort,
		ThinkingMode:      log.ThinkingMode,
		ThinkingBudget:    log.ThinkingBudget,
		CachedTokens:      log.CachedTokens,
		CacheWriteTokens:  log.CacheWriteTokens,
		FirstTokenMs:      log.FirstTokenMs,
		IsStream:          log.IsStream,
		ErrorMessage:      log.ErrorMessage,
		Model:             log.Model,
		PriceMultiplier:   log.PriceMultiplier,
		InputUnitPrice:    log.InputUnitPrice,
		OutputUnitPrice:   log.OutputUnitPrice,
		BaseCost:          log.BaseCost,
		InputCost:         log.InputCost,
		OutputCost:        log.OutputCost,
		Cost:              log.Cost,
		ToolCost:          log.ToolCost,
		ToolCalls:         log.ToolCalls,
		TierAboveTokens:   log.TierAboveTokens,
		ClientProtocol:    log.ClientProtocol,
		Provider:          log.Provider,
		InputTokens:       log.InputTokens,
		OutputTokens:      log.OutputTokens,
		LatencyMs:         log.LatencyMs,
		StatusCode:        log.StatusCode,
		ClientIP:          log.ClientIP,
		UserAgent:         log.UserAgent,
		ExecutionID:       log.ExecutionID,
		UpstreamRequestID: log.UpstreamRequestID,
		RequestID:         log.RequestID,
		CreatedAt:         log.CreatedAt,
	}
}

func (r *usageLogRepository) Create(ctx context.Context, log *domain.UsageLog) error {
	daoLog := r.toDAO(log)
	if err := r.dao.Create(ctx, daoLog); err != nil {
		return err
	}
	log.ID = daoLog.ID
	log.CreatedAt = daoLog.CreatedAt
	return nil
}

func (r *usageLogRepository) GetStatsByUserID(ctx context.Context, userID int64) (*domain.UsageStats, error) {
	return usageStats(r.dao.GetStatsByUserID(ctx, userID))
}

func usageStats(daoStats *dao.UsageStats, err error) (*domain.UsageStats, error) {
	if err != nil {
		return nil, err
	}
	return &domain.UsageStats{
		CacheStats:       daoStats.CacheStats,
		CacheHitFirstMs:  daoStats.CacheHitFirstMs,
		CacheMissFirstMs: daoStats.CacheMissFirstMs,
		TotalRequests:    daoStats.TotalRequests,
		TotalInputs:      daoStats.TotalInputs,
		TotalOutputs:     daoStats.TotalOutputs,
		AvgLatencyMs:     daoStats.AvgLatencyMs,
		SuccessCount:     daoStats.SuccessCount,
		ErrorCount:       daoStats.ErrorCount,
	}, nil
}

func (r *usageLogRepository) GetDailyUsageByUserID(ctx context.Context, userID int64, days int) ([]domain.DailyUsage, error) {
	daoUsage, err := r.dao.GetDailyUsageByUserID(ctx, userID, days)
	if err != nil {
		return nil, err
	}
	usage := make([]domain.DailyUsage, len(daoUsage))
	for i, u := range daoUsage {
		usage[i] = domain.DailyUsage{
			CacheStats:   u.CacheStats,
			Date:         u.Date,
			Requests:     u.Requests,
			InputTokens:  u.InputTokens,
			OutputTokens: u.OutputTokens,
		}
	}
	return usage, nil
}

func (r *usageLogRepository) GetGlobalStats(ctx context.Context) (*domain.UsageStats, error) {
	return usageStats(r.dao.GetGlobalStats(ctx))
}

func (r *usageLogRepository) GetGlobalTrend(ctx context.Context, from, to time.Time, step time.Duration) ([]domain.UsageTrendPoint, error) {
	rows, err := r.dao.GetGlobalTrend(ctx, from, to, step)
	if err != nil {
		return nil, err
	}
	points := make([]domain.UsageTrendPoint, to.Sub(from)/step)
	for _, row := range rows {
		if row.Bucket >= 0 && row.Bucket < len(points) {
			points[row.Bucket] = row.UsageTrendPoint
		}
	}
	return points, nil
}

func (r *usageLogRepository) GetFilteredStats(ctx context.Context, filters map[string]any) (*domain.UsageStats, error) {
	return usageStats(r.dao.GetFilteredStats(ctx, filters))
}

func (r *usageLogRepository) List(ctx context.Context, page, pageSize int, filters map[string]interface{}) ([]*domain.UsageLog, int64, error) {
	daoLogs, total, err := r.dao.List(ctx, page, pageSize, filters)
	if err != nil {
		return nil, 0, err
	}

	logs := make([]*domain.UsageLog, len(daoLogs))
	for i, l := range daoLogs {
		logs[i] = r.toDomain(l)
	}

	return logs, total, nil
}

func (r *usageLogRepository) GetTopUsers(ctx context.Context, limit, days int) ([]domain.UsageLeaderboardEntry, error) {
	daoEntries, err := r.dao.GetTopUsers(ctx, limit, days)
	if err != nil {
		return nil, err
	}
	return r.toDomainLeaderboard(daoEntries, "user_id"), nil
}

func (r *usageLogRepository) GetTopAPIKeys(ctx context.Context, limit, days int) ([]domain.UsageLeaderboardEntry, error) {
	daoEntries, err := r.dao.GetTopAPIKeys(ctx, limit, days)
	if err != nil {
		return nil, err
	}
	return r.toDomainLeaderboard(daoEntries, "api_key_id"), nil
}

func (r *usageLogRepository) GetTopClientIPs(ctx context.Context, limit, days int) ([]domain.UsageLeaderboardEntry, error) {
	daoEntries, err := r.dao.GetTopClientIPs(ctx, limit, days)
	if err != nil {
		return nil, err
	}
	return r.toDomainLeaderboard(daoEntries, "client_ip"), nil
}

func (r *usageLogRepository) toDomainLeaderboard(daoEntries []dao.LeaderboardEntry, dimension string) []domain.UsageLeaderboardEntry {
	entries := make([]domain.UsageLeaderboardEntry, len(daoEntries))
	for i, e := range daoEntries {
		entries[i] = domain.UsageLeaderboardEntry{
			Dimension:    dimension,
			Value:        e.Value,
			RequestCount: e.RequestCount,
			InputTokens:  e.InputTokens,
			OutputTokens: e.OutputTokens,
			TotalTokens:  e.InputTokens + e.OutputTokens,
		}
	}
	return entries
}
