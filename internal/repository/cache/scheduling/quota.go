package scheduling

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"

	"ai-gateway/internal/domain"
)

// 每个账号的两个窗口独立过期。共享账号由服务层识别，缓存只接收不可逆的标识。
const quotaPrefix = prefix + "quota:"

type quotaCache struct {
	mu        sync.Mutex
	samples   map[string]domain.SubscriptionQuota
	nextQuery map[string]time.Time
	swept     time.Time
}

func (c *quotaCache) sweep(now time.Time) {
	if now.Sub(c.swept) < time.Minute {
		return
	}
	c.swept = now
	for key, q := range c.samples {
		if q.Current(now).Empty() {
			delete(c.samples, key)
		}
	}
	for key, until := range c.nextQuery {
		if !now.Before(until) {
			delete(c.nextQuery, key)
		}
	}
}

// 使用定长时间戳按字典序比较，避免 Lua 浮点数丢失纳秒精度。
var writeQuota = redis.NewScript(`
for i,key in ipairs(KEYS) do
    local v=ARGV[2*i-1]
    local old=redis.call('GET',key)
    if not old or string.sub(old,1,19)<string.sub(v,1,19) then
        local ttl=tonumber(ARGV[2*i])
        if old then ttl=math.max(ttl,redis.call('PTTL',key)) end
        redis.call('SET',key,v,'PX',ttl)
    end
end
return 1`)

func (s *Store) SaveQuota(ctx context.Context, key string, q domain.SubscriptionQuota) error {
	now := time.Now()
	q = q.Current(now)
	if key == "" || q.Empty() {
		return nil
	}
	c := &s.quota
	c.mu.Lock()
	c.sweep(now)
	c.samples[key] = c.samples[key].Merge(q)
	c.mu.Unlock()
	if !s.Available() {
		return nil
	}
	keys := make([]string, 0, 2)
	args := make([]any, 0, 4)
	for suffix, w := range map[string]*domain.QuotaWindow{":5h": q.FiveHour, ":7d": q.SevenDay} {
		if w == nil {
			continue
		}
		raw, err := json.Marshal(w)
		if err != nil {
			return err
		}
		keys = append(keys, quotaPrefix+key+suffix)
		args = append(args, fmt.Sprintf("%019d|%s", w.ObservedAt.UnixNano(), raw), max(1, w.ValidUntil().Sub(now).Milliseconds()))
	}
	ctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	return writeQuota.Run(ctx, s.client, keys, args...).Err()
}

func decodeQuota(value any, width time.Duration, now time.Time, cached *domain.QuotaWindow) *domain.QuotaWindow {
	data, ok := value.(string)
	if !ok {
		return nil
	}
	stamp, raw, ok := strings.Cut(data, "|")
	if !ok || len(stamp) != 19 {
		return nil
	}
	ns, err := strconv.ParseInt(stamp, 10, 64)
	if err != nil {
		return nil
	}
	// 同一实例短时间内会反复读取相同候选集合。只反序列化变化的窗口。
	if cached != nil && cached.ObservedAt.UnixNano() >= ns {
		return cached
	}
	var w domain.QuotaWindow
	if json.Unmarshal([]byte(raw), &w) != nil || w.ObservedAt.UnixNano() != ns || w.ObservedAt.After(now.Add(time.Minute)) {
		return nil
	}
	if w.Source != domain.QuotaHeaders && w.Source != domain.QuotaUsage {
		return nil
	}
	var reset time.Time
	if w.ResetAt != nil {
		reset = *w.ResetAt
	}
	return domain.NewQuotaWindow(w.UsedPercent, reset, w.ObservedAt, width, w.Source)
}

// Quotas 一次批量查询所有候选账号。Redis 故障时仍保留本实例可用的最近观测。
func (s *Store) Quotas(ctx context.Context, accounts []string) map[string]domain.SubscriptionQuota {
	if len(accounts) == 0 {
		return nil
	}
	var values []any
	if s.Available() {
		keys := make([]string, 0, 2*len(accounts))
		for _, id := range accounts {
			keys = append(keys, quotaPrefix+id+":5h", quotaPrefix+id+":7d")
		}
		ctx, cancel := context.WithTimeout(ctx, s.timeout)
		defer cancel()
		values, _ = s.client.MGet(ctx, keys...).Result()
	}
	now := time.Now()
	result := make(map[string]domain.SubscriptionQuota, len(accounts))
	c := &s.quota
	c.mu.Lock()
	c.sweep(now)
	for _, key := range accounts {
		result[key] = c.samples[key].Current(now)
	}
	c.mu.Unlock()
	// 网络读取和 JSON 解析均在锁外完成，只有新样本需要再次加锁。
	for i, key := range accounts {
		if 2*i+1 >= len(values) {
			break
		}
		cached := result[key]
		// 新观测有效期可能更短。先用时间戳淘汰旧记录，再判断新观测是否已过期。
		q := cached.Merge(domain.SubscriptionQuota{
			FiveHour: decodeQuota(values[2*i], 5*time.Hour, now, cached.FiveHour),
			SevenDay: decodeQuota(values[2*i+1], 7*24*time.Hour, now, cached.SevenDay),
		})
		if cached == q {
			continue
		}
		c.mu.Lock()
		c.samples[key] = c.samples[key].Merge(q)
		result[key] = c.samples[key].Current(now)
		c.mu.Unlock()
	}
	return result
}

// ClaimQuotaQuery 限制同一账号的主动查询频率，包括失败的查询。
func (s *Store) ClaimQuotaQuery(ctx context.Context, key string) (bool, error) {
	if s.Available() {
		ctx, cancel := context.WithTimeout(ctx, s.timeout)
		defer cancel()
		return s.client.SetNX(ctx, quotaPrefix+key+":query", 1, time.Minute).Result()
	}
	c := &s.quota
	c.mu.Lock()
	defer c.mu.Unlock()
	now := time.Now()
	c.sweep(now)
	if now.Before(c.nextQuery[key]) {
		return false, nil
	}
	c.nextQuery[key] = now.Add(time.Minute)
	return true, nil
}
