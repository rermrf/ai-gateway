package gateway

import (
	"context"
	"sync"
	"time"

	"ai-gateway/internal/domain"
	"ai-gateway/internal/pkg/logger"
)

// 响应头在推理路径上采集。同一账号在落库前按窗口合并，不等待 MySQL，也不为每个请求创建协程。
type quotaBuffer struct {
	mu      sync.Mutex
	pending map[string]domain.SubscriptionQuota
	timer   *time.Timer
	writing sync.Mutex
	closed  bool
}

func (g *gatewayService) enqueueQuota(key string, sample domain.SubscriptionQuota) {
	if g.scheduleRepo == nil || key == "" || (sample.FiveHour == nil && sample.SevenDay == nil) {
		return
	}
	b := &g.quotaWrites
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		return
	}
	if b.pending == nil {
		b.pending = make(map[string]domain.SubscriptionQuota)
	}
	b.pending[key] = b.pending[key].Merge(sample)
	g.scheduleQuotaWriteLocked(2 * time.Second)
}

func (g *gatewayService) scheduleQuotaWriteLocked(delay time.Duration) {
	b := &g.quotaWrites
	if b.timer == nil && !b.closed {
		b.timer = time.AfterFunc(delay, func() {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			if err := g.flushQuotaSnapshots(ctx, false); err != nil {
				g.logger.Warn("cannot persist quota observations, will retry", logger.Error(err))
			}
		})
	}
}

// DrainQuotaSnapshots 在 HTTP 和定时任务退出后提交最后一批观测。
func (g *gatewayService) DrainQuotaSnapshots(ctx context.Context) error {
	return g.flushQuotaSnapshots(ctx, true)
}

func (g *gatewayService) flushQuotaSnapshots(ctx context.Context, closeBuffer bool) error {
	b := &g.quotaWrites
	b.writing.Lock()
	defer b.writing.Unlock()
	b.mu.Lock()
	if closeBuffer {
		b.closed = true
		if b.timer != nil {
			b.timer.Stop()
		}
	}
	rows := b.pending
	b.pending = nil
	b.mu.Unlock()

	var err error
	if len(rows) != 0 {
		err = g.scheduleRepo.SaveQuotaSnapshots(ctx, rows)
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.timer = nil
	if err != nil {
		for key, sample := range b.pending {
			rows[key] = rows[key].Merge(sample)
		}
		b.pending = rows
		g.scheduleQuotaWriteLocked(30 * time.Second)
	} else if len(b.pending) > 0 {
		g.scheduleQuotaWriteLocked(2 * time.Second)
	}
	return err
}

// 仅管理端读取历史快照。先合并最新观测，再区分有效、过期和已重置的窗口。
func (g *gatewayService) quotaHistory(ctx context.Context, live map[string]domain.SubscriptionQuota) (map[string]domain.SubscriptionQuota, error) {
	if g.scheduleRepo == nil {
		return nil, nil
	}
	keys := make([]string, 0, len(live))
	for key, q := range live {
		if q.FiveHour == nil || q.SevenDay == nil {
			keys = append(keys, key)
		}
	}
	if len(keys) == 0 {
		return nil, nil
	}
	return g.scheduleRepo.QuotaSnapshots(ctx, keys)
}
