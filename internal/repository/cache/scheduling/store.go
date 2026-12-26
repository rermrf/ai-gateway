// Package scheduling 管理网关调度使用的 Redis 键、配置版本和用量快照。
package scheduling

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"

	"ai-gateway/config"
	"ai-gateway/internal/domain"
	"ai-gateway/internal/pkg/redislease"
)

// 保持既有键名和 Cluster 哈希槽，滚动升级时仍共享名额。
const prefix = "gateway:{scheduler}:v1:"

type Store struct {
	*redislease.Store
	client          redis.Cmdable
	timeout         time.Duration
	recent          atomic.Pointer[domain.UsageSnapshot]
	quota           quotaCache
	codex, prefixes digestCache
}

func New(client redis.Cmdable, cfg config.SchedulerConfig) *Store {
	return &Store{
		client:  client,
		quota:   quotaCache{samples: make(map[string]domain.SubscriptionQuota), nextQuery: make(map[string]time.Time)},
		timeout: cfg.Redis.OperationTimeout,
		Store: redislease.New(client, redislease.Options{
			Prefix:           prefix,
			LeaseTTL:         cfg.Concurrency.LeaseTTL,
			RenewInterval:    cfg.Concurrency.RenewInterval,
			OperationTimeout: cfg.Redis.OperationTimeout,
			IndexKey: func(target string) string {
				id, _, _ := strings.Cut(target, ":")
				return "sessions:" + id
			},
		}),
	}
}

func Channel(id int64) string  { return "channel:" + strconv.FormatInt(id, 10) }
func Sessions(id int64) string { return "sessions:" + strconv.FormatInt(id, 10) }

// Version 在管理端更新路由后通知其他实例，下次推理前按需加载新配置。
func (s *Store) Version(ctx context.Context, change bool) (string, error) {
	if !s.Available() {
		return "", nil
	}
	ctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	const key = prefix + "config-version"
	if change {
		version := uuid.NewString()
		return version, s.client.Set(ctx, key, version, 0).Err()
	}
	value, err := s.client.Get(ctx, key).Result()
	if errors.Is(err, redis.Nil) {
		return "", nil
	}
	return value, err
}

const (
	providerGroupPrefix = "provider-group:"
	userPrefix          = "user:"
	apiKeyPrefix        = "api-key:"
)

func User(id int64) string   { return userPrefix + strconv.FormatInt(id, 10) }
func APIKey(id int64) string { return apiKeyPrefix + strconv.FormatInt(id, 10) }

func ProviderGroup(id int64) string { return providerGroupPrefix + strconv.FormatInt(id, 10) }
