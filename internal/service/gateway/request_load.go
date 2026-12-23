package gateway

import (
	"context"
	"maps"
	"slices"

	"ai-gateway/internal/domain"
	"ai-gateway/internal/errs"
	"ai-gateway/internal/repository/cache/scheduling"
)

type RequestLoad struct {
	Limit    int  `json:"limit"`
	InFlight *int `json:"inFlight"`
	*domain.RequestRate
}

type RequestLoads struct {
	Enabled   bool                  `json:"enabled"`
	Available bool                  `json:"available"`
	Users     map[int64]RequestLoad `json:"users"`
	Keys      map[int64]RequestLoad `json:"keys"`
}

type RequestLoadReporter interface {
	RequestLoads(ctx context.Context, ownerID int64, keys bool) (*RequestLoads, error)
}

// 管理员按页面查询用户或密钥。个人页强制限定所有者，同时返回该用户总并发。
func (g *gatewayService) RequestLoads(ctx context.Context, ownerID int64, keys bool) (*RequestLoads, error) {
	if g.scheduleRepo == nil {
		return nil, errs.ErrSchedulerUnavailable
	}
	users, apiKeys, err := g.scheduleRepo.ConcurrencyLimits(ctx, ownerID, keys)
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(users)+len(apiKeys))
	for id := range users {
		names = append(names, scheduling.User(id))
	}
	for id := range apiKeys {
		names = append(names, scheduling.APIKey(id))
	}
	counts := make(map[string]int, len(names))
	available := g.store.Available()
	// 限制单次 Lua 查询规模。Redis 不可用时保留配置值，避免把未知占用显示为 0。
	if available {
		for chunk := range slices.Chunk(names, 256) {
			values, readErr := g.store.Counts(ctx, chunk)
			if readErr != nil {
				if ctx.Err() != nil {
					return nil, ctx.Err()
				}
				available = false
				break
			}
			for k, v := range values {
				counts[k] = v
			}
		}
	}
	project := func(limits map[int64]int, bucket func(int64) string) map[int64]RequestLoad {
		rows := make(map[int64]RequestLoad, len(limits))
		for id, limit := range limits {
			row := RequestLoad{Limit: limit}
			if available {
				n := counts[bucket(id)]
				row.InFlight = &n
			}
			rows[id] = row
		}
		return rows
	}
	userLoads := project(users, scheduling.User)
	// 仅用户管理列表需要每个用户的 RPM，密钥列表沿用原响应。
	if !keys {
		rpms := g.BatchUserRPM(ctx, slices.Collect(maps.Keys(users)))
		for id, row := range userLoads {
			row.RequestRate = &domain.RequestRate{}
			if n, ok := rpms[id]; ok {
				row.RPM = &n
			}
			userLoads[id] = row
		}
	}
	return &RequestLoads{
		Enabled: g.scheduler.Concurrency.Enabled, Available: available,
		Users: userLoads, Keys: project(apiKeys, scheduling.APIKey),
	}, nil
}
