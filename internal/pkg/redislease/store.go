// Package redislease 用 Redis 租约统一协调多实例的并发名额和会话归属。
package redislease

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

// Options 由调用方指定独立键前缀。集群模式下，Prefix 需包含统一的 Redis 哈希标签。
// 可选的 IndexKey 将绑定目标映射为会话统计键，同一资源可使用多个版本标识。
type Options struct {
	Prefix           string
	LeaseTTL         time.Duration
	RenewInterval    time.Duration
	OperationTimeout time.Duration
	IndexKey         func(target string) string
}

// LimitError 指出第一个已满的资源，调用方决定是否切换到其他资源。
type LimitError struct{ Key string }

func (e *LimitError) Error() string { return "lease limit reached: " + e.Key }
func (e *LimitError) Unwrap() error { return ErrLimit }

//go:embed lease.lua
var leaseScript string

var (
	ErrLimit          = errors.New("lease limit reached")
	ErrLost           = errors.New("lease lost")
	ErrUnavailable    = errors.New("lease store unavailable")
	ErrInvalid        = errors.New("invalid lease parameters")
	leases            = redis.NewScript(leaseScript)
	ErrBindingChanged = errors.New("sticky binding changed")
	counts            = redis.NewScript(`
local clock = redis.call('TIME')
local now = tonumber(clock[1])*1000 + math.floor(tonumber(clock[2])/1000)
local result = {}
for i,key in ipairs(KEYS) do
    result[i] = redis.call('ZCOUNT', key, now+1, '+inf')
end
return result`)
)

type Store struct {
	client                 redis.Cmdable
	prefix                 string
	indexKey               func(string) string
	ttl, interval, timeout time.Duration
}

// New 创建一个租约存储。时间参数在申请时校验，缺少 Redis 客户端时可用 Available 判断。
func New(client redis.Cmdable, opts Options) *Store {
	index := opts.IndexKey
	if index == nil {
		index = func(target string) string { return "sessions:" + target }
	}
	return &Store{client: client, prefix: opts.Prefix, indexKey: index, ttl: opts.LeaseTTL, interval: opts.RenewInterval, timeout: opts.OperationTimeout}
}

func (s *Store) Available() bool { return s != nil && s.client != nil }

type Bucket struct {
	Key   string
	Limit int
}

// Affinity 是可选绑定。Expected 为 Lookup 的原值，Target 为业务侧提供的稳定资源标识。
// Target 不可包含 "|"，不能以 "?" 开头。
type Affinity struct {
	Key, Expected, Target string
	TTL, MaxLifetime      time.Duration
}

// BindingTarget 隐藏每一代绑定的 UUID 和首次确认时间。旧格式只有绑定目标。
func BindingTarget(value string) string {
	target, _, _ := strings.Cut(strings.TrimPrefix(value, "?"), "|")
	return target
}

func (s *Store) Lookup(ctx context.Context, key string) (string, error) {
	if !s.Available() {
		return "", ErrUnavailable
	}
	ctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	value, err := s.client.Get(ctx, s.prefix+"sticky:"+key).Result()
	if errors.Is(err, redis.Nil) {
		return "", nil
	}
	return value, err
}

// Counts 只统计仍有效的租约和已确认的会话。批量读取，不扫描 Redis 键空间。
func (s *Store) Counts(ctx context.Context, names []string) (map[string]int, error) {
	if !s.Available() {
		return nil, ErrUnavailable
	}
	out := make(map[string]int, len(names))
	if len(names) == 0 {
		return out, nil
	}
	keys := make([]string, len(names))
	for i, k := range names {
		keys[i] = s.prefix + k
	}
	ctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	values, err := counts.Run(ctx, s.client, keys).Int64Slice()
	if err != nil {
		return nil, err
	}
	for i, v := range values {
		out[names[i]] = int(v)
	}
	return out, nil
}

// Lease 表示一次成功的原子申请，必须在使用结束时释放。
type Lease struct {
	store      *Store
	keys       []string
	args       []any
	sticky     bool
	restricted bool
	cancel     context.CancelCauseFunc
	done       chan struct{}
	once       sync.Once
}

// Acquire 在一个脚本中检查并申请所有名额。任意受限资源的租约丢失时，返回的上下文以 ErrLost 取消。
func (s *Store) Acquire(ctx context.Context, buckets []Bucket, a Affinity) (context.Context, *Lease, error) {
	if !s.Available() {
		return ctx, nil, ErrUnavailable
	}
	if len(buckets) == 0 || s.timeout < time.Millisecond || s.interval <= 0 || s.interval+s.timeout >= s.ttl {
		return ctx, nil, ErrInvalid
	}
	if a.Key != "" && (a.TTL < time.Millisecond || a.MaxLifetime < 0 || a.Target == "" || strings.Contains(a.Target, "|") || strings.HasPrefix(a.Target, "?")) {
		return ctx, nil, ErrInvalid
	}
	l := &Lease{store: s, done: make(chan struct{}), sticky: a.Key != ""}
	id := uuid.NewString()
	generation := id
	if BindingTarget(a.Expected) == a.Target {
		_, rest, _ := strings.Cut(a.Expected, "|")
		if existing, _, _ := strings.Cut(rest, "|"); existing != "" {
			generation = existing
		}
	}
	l.args = []any{id, s.ttl.Milliseconds(), len(buckets), a.Expected, a.Target, a.TTL.Milliseconds(), generation, a.MaxLifetime.Milliseconds()}
	for _, b := range buckets {
		if b.Key == "" || b.Limit < 0 {
			return ctx, nil, ErrInvalid
		}
		l.keys = append(l.keys, s.prefix+b.Key)
		l.args = append(l.args, b.Limit)
		l.restricted = l.restricted || b.Limit > 0
	}
	if a.Key != "" {
		key := s.prefix + "sticky:" + a.Key
		l.keys = append(l.keys, key, key+":pending", s.prefix+s.indexKey(a.Target))
		if previous := BindingTarget(a.Expected); previous != "" {
			l.keys = append(l.keys, s.prefix+s.indexKey(previous))
		}
	}
	start := time.Now()
	status, err := l.run(ctx, "acquire")
	if err != nil {
		// 超时并不代表脚本未执行。按本次唯一 ID 尝试清理，失败仍由租约兜底。
		_, _ = l.run(context.Background(), "release")
		return ctx, nil, err
	}
	if status == -1 {
		return ctx, nil, ErrBindingChanged
	}
	if status != 1 {
		index := -status - 2
		if index >= 0 && index < len(buckets) {
			return ctx, nil, &LimitError{Key: buckets[index].Key}
		}
		return ctx, nil, ErrUnavailable
	}
	callCtx, cancel := context.WithCancelCause(ctx)
	l.cancel = cancel
	go l.heartbeat(callCtx, start)
	return callCtx, l, nil
}

func (l *Lease) run(ctx context.Context, op string) (int, error) {
	ctx, cancel := context.WithTimeout(ctx, l.store.timeout)
	defer cancel()
	return leases.Run(ctx, l.store.client, l.keys, append([]any{op}, l.args...)...).Int()
}

// 丢失受限租约时主动取消上下文。独立定时器避免网络阻塞越过安全期限。
func (l *Lease) heartbeat(ctx context.Context, start time.Time) {
	defer close(l.done)
	s := l.store
	expiry := time.AfterFunc(time.Until(start.Add(s.ttl-s.timeout)), func() {
		if l.restricted {
			l.cancel(ErrLost)
		}
	})
	defer func() { expiry.Stop() }()
	timer := time.NewTimer(s.interval)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			start = time.Now()
			ok, err := l.run(ctx, "renew")
			if err != nil {
				timer.Reset(min(s.interval, time.Second))
				continue
			}
			if ok != 1 {
				if l.restricted {
					l.cancel(ErrLost)
				}
				return
			}
			expiry.Reset(time.Until(start.Add(s.ttl - s.timeout)))
			timer.Reset(s.interval)
		}
	}
}

func (l *Lease) Confirm(ctx context.Context) error {
	if l == nil || !l.sticky {
		return nil
	}
	_, err := l.run(ctx, "confirm")
	return err
}

func (l *Lease) Release() error {
	if l == nil {
		return nil
	}
	var err error
	l.once.Do(func() {
		l.cancel(context.Canceled)
		<-l.done
		if _, e := l.run(context.Background(), "release"); e != nil {
			err = fmt.Errorf("release lease: %w", e)
		}
	})
	return err
}
