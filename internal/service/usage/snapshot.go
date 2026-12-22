package usage

import (
	"context"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"

	"ai-gateway/config"
	"ai-gateway/internal/domain"
	"ai-gateway/internal/repository"
	"ai-gateway/internal/repository/cache/scheduling"
)

// SnapshotService 仅从已提交的审计记录生成调度快照。重复读取同一时间桶会覆盖原值，
// 无需在计费事务内双写 Redis。进程重启或长时间未获得任务租约时自动从 MySQL 重建。
type SnapshotService struct {
	mu                sync.Mutex
	repo              repository.SchedulingRepository
	store             *scheduling.Store
	buckets           map[int64][]domain.UsageBucket
	lastFull, lastRun time.Time
}

func NewSnapshotService(repo repository.SchedulingRepository, client redis.Cmdable, cfg *config.Config) *SnapshotService {
	return &SnapshotService{repo: repo, store: scheduling.New(client, cfg.Scheduler)}
}

func (j *SnapshotService) RefreshUsage(ctx context.Context) error {
	// 上一次查询可能比 Redis 任务租约更长，单实例不能并发修改同一批缓存桶。
	if !j.mu.TryLock() {
		return nil
	}
	defer j.mu.Unlock()
	id, err := j.store.ClaimRefresh(ctx)
	if err != nil || id == "" {
		return err
	}
	now := time.Now()
	start := now.Truncate(domain.UsageBucketWidth)
	oldest := start.Add(domain.UsageBucketWidth - 24*time.Hour)
	// 每轮覆盖当前和前一个时间桶，小时级校准较晚提交的记录。
	from := start.Add(-domain.UsageBucketWidth)
	full := j.buckets == nil || now.Sub(j.lastFull) >= time.Hour || now.Sub(j.lastRun) > domain.UsageBucketWidth
	if full {
		from = oldest
	}
	rows, err := j.repo.UsageBuckets(ctx, from, now)
	if err != nil {
		return err
	}
	if full {
		j.buckets = make(map[int64][]domain.UsageBucket)
		j.lastFull = now
	}
	for ts := range j.buckets {
		if ts < oldest.Unix() || ts >= from.Unix() {
			delete(j.buckets, ts)
		}
	}
	for _, row := range rows {
		j.buckets[row.Start] = append(j.buckets[row.Start], row)
	}
	j.lastRun = now
	return j.store.Publish(ctx, id, aggregate(now, j.buckets))
}

func aggregate(now time.Time, buckets map[int64][]domain.UsageBucket) domain.UsageSnapshot {
	snapshot := domain.UsageSnapshot{AsOf: now, Usage: make(map[string]domain.RecentUsage)}
	end := now.Truncate(domain.UsageBucketWidth).Add(domain.UsageBucketWidth)
	for ts, rows := range buckets {
		age := end.Sub(time.Unix(ts, 0))
		if age <= 0 || age > 24*time.Hour {
			continue
		}
		for _, row := range rows {
			keys := []string{scheduling.Channel(row.ChannelID), row.SharedKey}
			if row.ProviderGroupID > 0 {
				keys = append(keys, scheduling.ProviderGroup(row.ProviderGroupID))
			}
			for _, key := range keys {
				if key == "" {
					continue
				}
				u := snapshot.Usage[key]
				u.Day.Add(row)
				if age <= 5*time.Hour {
					u.FiveHours.Add(row)
				}
				if age <= time.Hour {
					u.Hour.Add(row)
				}
				snapshot.Usage[key] = u
			}
		}
	}
	return snapshot
}
