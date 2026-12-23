// Package traffic 存储跨网关实例的秒级请求计数。
package traffic

import (
	"context"
	_ "embed"
	"slices"
	"strconv"
	"time"

	"github.com/redis/go-redis/v9"

	"ai-gateway/internal/domain"
)

const (
	prefix    = "gateway:{rpm}:v1:"
	globalKey = prefix + "global"
	batchSize = 64
)

var (
	//go:embed increment.lua
	incrementLua string
	//go:embed query.lua
	queryLua string

	increment = redis.NewScript(incrementLua)
	query     = redis.NewScript(queryLua)
)

type Store struct {
	client redis.Cmdable
}

func New(client redis.Cmdable) *Store {
	return &Store{client: client}
}

func userKey(id int64) string {
	return prefix + "user:" + strconv.FormatInt(id, 10)
}

func (s *Store) Record(ctx context.Context, userID int64) error {
	// 指标写入只占用很短的请求时间，不沿用 Redis 客户端的长超时。
	ctx, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
	defer cancel()
	keys := []string{globalKey}
	if userID > 0 {
		keys = append(keys, userKey(userID))
	}
	return increment.Run(ctx, s.client, keys, domain.RPMWindowSeconds).Err()
}

func (s *Store) counts(ctx context.Context, keys []string) ([]int64, error) {
	ctx, cancel := context.WithTimeout(ctx, 100*time.Millisecond)
	defer cancel()
	return query.Run(ctx, s.client, keys, domain.RPMWindowSeconds).Int64Slice()
}

func (s *Store) GlobalRPM(ctx context.Context) (int64, error) {
	counts, err := s.counts(ctx, []string{globalKey})
	if err != nil {
		return 0, err
	}
	return counts[0], nil
}

func (s *Store) UserRPMs(ctx context.Context, ids []int64) (map[int64]int64, error) {
	result := make(map[int64]int64, len(ids))
	// 限制每次脚本扫描的桶数，避免用户列表查询长时间占用 Redis。
	for chunk := range slices.Chunk(ids, batchSize) {
		keys := make([]string, len(chunk))
		for i, id := range chunk {
			keys[i] = userKey(id)
		}
		counts, err := s.counts(ctx, keys)
		if err != nil {
			return nil, err
		}
		for i, id := range chunk {
			result[id] = counts[i]
		}
	}
	return result, nil
}
