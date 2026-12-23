// Package traffic 统计进入网关调度的推理请求。
package traffic

import (
	"context"
	"sync/atomic"

	"github.com/redis/go-redis/v9"

	"ai-gateway/internal/domain"
	"ai-gateway/internal/pkg/logger"
	trafficcache "ai-gateway/internal/repository/cache/traffic"
)

// Reporter 只向仪表盘提供实时指标查询。
type Reporter interface {
	GlobalRPM(ctx context.Context) domain.Traffic
	UserRPM(ctx context.Context, userID int64) domain.Traffic
}

type Meter struct {
	store       *trafficcache.Store
	logger      logger.Logger
	writeFailed atomic.Bool
}

func NewMeter(client redis.Cmdable, l logger.Logger) *Meter {
	m := &Meter{logger: l.With(logger.String("service", "traffic"))}
	if client != nil {
		m.store = trafficcache.New(client)
	}
	return m
}

// RecordRequest 统计失败不影响请求准入。连续写入失败只记录一次告警。
func (m *Meter) RecordRequest(ctx context.Context, userID int64) {
	if m.store == nil {
		return
	}
	if err := m.store.Record(ctx, userID); err != nil {
		if ctx.Err() == nil && !m.writeFailed.Swap(true) {
			m.logger.Warn("failed to record gateway RPM", logger.Error(err))
		}
		return
	}
	m.writeFailed.Store(false)
}

func (m *Meter) GlobalRPM(ctx context.Context) domain.Traffic {
	report := domain.Traffic{WindowSeconds: domain.RPMWindowSeconds}
	if m.store == nil {
		return report
	}
	n, err := m.store.GlobalRPM(ctx)
	if err != nil {
		if ctx.Err() == nil {
			m.logger.Warn("failed to read gateway RPM", logger.Error(err))
		}
		return report
	}
	report.RPM, report.Available = &n, true
	return report
}

func (m *Meter) UserRPM(ctx context.Context, userID int64) domain.Traffic {
	report := domain.Traffic{WindowSeconds: domain.RPMWindowSeconds}
	if n, ok := m.BatchUserRPM(ctx, []int64{userID})[userID]; ok {
		report.RPM, report.Available = &n, true
	}
	return report
}

// BatchUserRPM 返回 nil 表示统计不可用，用户没有请求时返回显式的 0。
func (m *Meter) BatchUserRPM(ctx context.Context, ids []int64) map[int64]int64 {
	if m.store == nil {
		return nil
	}
	counts, err := m.store.UserRPMs(ctx, ids)
	if err != nil && ctx.Err() == nil {
		m.logger.Warn("failed to read user RPM", logger.Error(err))
	}
	return counts
}
