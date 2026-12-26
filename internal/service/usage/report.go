package usage

import (
	"context"
	"strconv"
	"time"

	"ai-gateway/internal/domain"
	"ai-gateway/internal/errs"
	"ai-gateway/internal/service/providerfactory"
)

// AccountScope 只接受管理员已选渠道当前的已绑定账号。没有摘要的历史记录不猜测归属。
func AccountScope(p *domain.Provider) (string, error) {
	if p == nil {
		return "", errs.ErrProviderNotFound
	}
	key := providerfactory.SubscriptionKey(*p, p.OAuth)
	if key == "" {
		return "", errs.New(errs.CodeInvalidParameter, "该渠道没有已绑定的订阅账号")
	}
	return key, nil
}

func (s *service) GetLeaderboard(ctx context.Context, dimension string, limit, days int, sort string) ([]domain.UsageLeaderboardEntry, error) {
	switch dimension {
	case "user_id", "api_key_id", "client_ip", "channel_id", "provider_group_id":
	default:
		return nil, errs.ErrInvalidParameter
	}
	if limit < 1 || limit > 100 || days < 1 || days > 365 {
		return nil, errs.ErrInvalidParameter
	}
	to := time.Now()
	report, err := s.UsageReport(ctx, domain.UsageQuery{Dimension: dimension, From: to.Add(-time.Duration(days) * 24 * time.Hour), To: to, Sort: sort, Limit: limit})
	if err != nil {
		return nil, err
	}
	return report.Rows, nil
}

func (s *service) UsageReport(ctx context.Context, q domain.UsageQuery) (*domain.UsageReport, error) {
	span := q.To.Sub(q.From)
	if q.From.IsZero() || span <= 0 || span > 366*24*time.Hour || q.ChannelID < 0 || q.Limit < 0 || q.Limit > 100 {
		return nil, errs.ErrInvalidParameter
	}
	switch q.Sort {
	case "", "requests", "tokens", "cost", "errors", "uncached", "cache":
	default:
		return nil, errs.ErrInvalidParameter
	}
	switch q.Dimension {
	case "trend":
		switch {
		case span <= time.Hour:
			q.StepSeconds = 180
		case span <= 48*time.Hour:
			q.StepSeconds = 3600
		case span <= 8*24*time.Hour:
			q.StepSeconds = 21600
		default:
			q.StepSeconds = 86400
		}
		q.Limit = 0
	case "summary", "channel_id", "provider_group_id", "user_id", "api_key_id", "client_ip", "model":
		q.StepSeconds = 0
	default:
		return nil, errs.ErrInvalidParameter
	}
	rows, err := s.usageLogRepo.UsageReport(ctx, q)
	if err != nil {
		return nil, err
	}
	if q.Dimension == "trend" {
		step := time.Second * time.Duration(q.StepSeconds)
		points := make([]domain.UsageLeaderboardEntry, (span+step-1)/step)
		for i := range points {
			points[i].Value = strconv.Itoa(i)
			points[i].Dimension = "trend"
		}
		for _, row := range rows {
			if i, e := strconv.Atoi(row.Value); e == nil && i >= 0 && i < len(points) {
				points[i] = row
			}
		}
		rows = points
	}
	return &domain.UsageReport{From: q.From, To: q.To, StepSeconds: q.StepSeconds, Rows: rows}, nil
}
