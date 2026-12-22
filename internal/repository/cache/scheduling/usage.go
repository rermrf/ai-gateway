package scheduling

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"

	"ai-gateway/internal/domain"
	"ai-gateway/internal/pkg/redislease"
)

const (
	snapshotKey = prefix + "usage:latest"
	jobLock     = prefix + "usage:refresh"
)

// 存储快照时校验任务租约，执行较慢的旧任务不能覆盖更晚的结果。
var publishSnapshot = redis.NewScript(`
if redis.call('GET', KEYS[1]) ~= ARGV[1] then return 0 end
redis.call('SET',KEYS[2],ARGV[2],'PX',ARGV[3])
return 1`)

func (s *Store) ClaimRefresh(ctx context.Context) (string, error) {
	if !s.Available() {
		return "", nil
	}
	ctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	id := uuid.NewString()
	ok, err := s.client.SetNX(ctx, jobLock, id, domain.UsageSnapshotInterval-time.Second).Result()
	if err != nil || !ok {
		return "", err
	}
	return id, nil
}

func (s *Store) Publish(ctx context.Context, id string, snapshot domain.UsageSnapshot) error {
	if !s.Available() {
		return redislease.ErrUnavailable
	}
	ctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	raw, err := json.Marshal(snapshot)
	if err != nil {
		return err
	}
	written, err := publishSnapshot.Run(ctx, s.client, []string{jobLock, snapshotKey}, id, raw, (3 * domain.UsageSnapshotInterval).Milliseconds()).Int()
	if err != nil {
		return err
	}
	if written != 1 {
		return errors.New("usage snapshot lease expired")
	}
	return nil
}

// RecentUsage 在进程内短暂复用只读快照，Redis 失效时上层回退到最低并发使用率。
func (s *Store) RecentUsage(ctx context.Context) *domain.UsageSnapshot {
	if !s.Available() {
		return nil
	}
	now := time.Now()
	if cached := s.recent.Load(); cached != nil && now.Sub(cached.AsOf) < domain.UsageSnapshotInterval {
		return cached
	}
	ctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	raw, err := s.client.Get(ctx, snapshotKey).Bytes()
	if err != nil {
		return nil
	}
	var snapshot domain.UsageSnapshot
	if json.Unmarshal(raw, &snapshot) != nil || now.Sub(snapshot.AsOf) > 3*domain.UsageSnapshotInterval {
		return nil
	}
	s.recent.Store(&snapshot)
	return &snapshot
}
