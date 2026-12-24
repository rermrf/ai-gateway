package metrics

import (
	"context"
	"errors"
	"net"
	"time"

	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/redis/go-redis/v9"
	semconv "go.opentelemetry.io/otel/semconv/v1.39.0"
	"go.opentelemetry.io/otel/trace"
	"gorm.io/gorm"

	"ai-gateway/internal/pkg/tracing"
)

type operation struct {
	meter        *Meter
	system, name string
	start        time.Time
	span         trace.Span
}

func begin(ctx context.Context, m *Meter, system, name string) (context.Context, operation) {
	start := time.Now()
	ctx, span := tracing.Start(ctx, system+"."+name, trace.WithSpanKind(trace.SpanKindClient),
		trace.WithAttributes(semconv.DBSystemNameKey.String(system), semconv.DBOperationName(name)))
	return ctx, operation{m, system, name, start, span}
}

func (op operation) end(err error) {
	result := "success"
	var timeout net.Error
	switch {
	case err == nil:
	case errors.Is(err, redis.Nil), errors.Is(err, gorm.ErrRecordNotFound):
		result = "miss"
	case op.name == "evalsha" && redis.HasErrorPrefix(err, "NOSCRIPT"):
		// Lua 脚本尚未缓存，go-redis 的 Script.Run 会继续执行 EVAL。
		result = "miss"
	case errors.Is(err, context.Canceled):
		result = "cancelled"
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &timeout) && timeout.Timeout():
		result = "timeout"
	default:
		result = "error"
	}
	if op.meter != nil {
		op.meter.dependencyDuration.WithLabelValues(op.system, op.name).Observe(time.Since(op.start).Seconds())
		op.meter.dependencies.WithLabelValues(op.system, op.name, result).Inc()
	}
	tracing.End(op.span, result, result == "error" || result == "timeout")
}

type RedisHook struct{ Meter *Meter }

// 未知命令也可能是调用方传入的业务数据。标签和 span 都只使用白名单。
func redisOperation(cmd redis.Cmder) string {
	name := cmd.Name()
	switch name {
	case "get", "mget", "set", "setex", "setnx", "del", "unlink", "exists", "expire", "pexpire", "ttl", "pttl",
		"incr", "incrby", "decr", "decrby", "eval", "evalsha", "script", "ping", "scan", "hget", "hset", "hmget", "hgetall",
		"hdel", "hincrby", "zadd", "zcard", "zrange", "zrem", "zremrangebyscore", "zcount", "sadd", "smembers", "srem", "publish":
		return name
	}
	return "other"
}

func (h RedisHook) DialHook(next redis.DialHook) redis.DialHook {
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		ctx, op := begin(ctx, h.Meter, "redis", "dial")
		conn, err := next(ctx, network, addr)
		op.end(err)
		return conn, err
	}
}

func (h RedisHook) ProcessHook(next redis.ProcessHook) redis.ProcessHook {
	return func(ctx context.Context, cmd redis.Cmder) error {
		// 协议协商和可选的 CLIENT 能力探测失败时，驱动可正常回退。
		if cmd.Name() == "hello" || cmd.Name() == "client" {
			return next(ctx, cmd)
		}
		ctx, op := begin(ctx, h.Meter, "redis", redisOperation(cmd))
		err := next(ctx, cmd)
		op.end(err)
		return err
	}
}

func (h RedisHook) ProcessPipelineHook(next redis.ProcessPipelineHook) redis.ProcessPipelineHook {
	return func(ctx context.Context, cmds []redis.Cmder) error {
		// 驱动在每次连接初始化时批量发送 CLIENT SETINFO。
		onlyClient := true
		for _, cmd := range cmds {
			if cmd.Name() != "client" {
				onlyClient = false
				break
			}
		}
		if onlyClient {
			return next(ctx, cmds)
		}
		ctx, op := begin(ctx, h.Meter, "redis", "pipeline")
		err := next(ctx, cmds)
		// go-redis 返回首项错误。第一项 miss 不能掩盖后续命令真正的失败。
		outcome := err
		if err == nil || errors.Is(err, redis.Nil) {
			for _, cmd := range cmds {
				if e := cmd.Err(); e != nil && !errors.Is(e, redis.Nil) {
					outcome = e
					break
				}
			}
		}
		op.end(outcome)
		return err
	}
}

type GORMPlugin struct{ Meter *Meter }

func (GORMPlugin) Name() string { return "ai_gateway_metrics" }

type statementKey struct{}
type statementState struct {
	parent context.Context
	op     operation
}

// 在当前 Statement 上压入调用上下文，嵌套加载关联记录时按调用顺序恢复。
// 不解析 SQL，不使用表名、参数、行值或底层错误文本。
func (p GORMPlugin) Initialize(db *gorm.DB) error {
	cb := db.Callback()
	type register func(string, func(*gorm.DB)) error
	for _, hook := range []struct {
		name          string
		before, after register
	}{
		{"create", cb.Create().Before("*").Register, cb.Create().After("*").Register},
		{"query", cb.Query().Before("*").Register, cb.Query().After("*").Register},
		{"update", cb.Update().Before("*").Register, cb.Update().After("*").Register},
		{"delete", cb.Delete().Before("*").Register, cb.Delete().After("*").Register},
		{"row", cb.Row().Before("*").Register, cb.Row().After("*").Register},
		{"raw", cb.Raw().Before("*").Register, cb.Raw().After("*").Register},
	} {
		if err := hook.before("aigw:before", func(tx *gorm.DB) {
			if tx.DryRun {
				return
			}
			parent := tx.Statement.Context
			ctx, op := begin(parent, p.Meter, "mysql", hook.name)
			tx.Statement.Context = context.WithValue(ctx, statementKey{}, statementState{parent, op})
		}); err != nil {
			return err
		}
		if err := hook.after("aigw:after", func(tx *gorm.DB) {
			if tx.DryRun {
				return
			}
			state, ok := tx.Statement.Context.Value(statementKey{}).(statementState)
			if !ok {
				return
			}
			tx.Statement.Context = state.parent
			state.op.end(tx.Error)
		}); err != nil {
			return err
		}
	}
	if p.Meter == nil {
		return nil
	}
	pool, err := db.DB()
	if err != nil {
		return err
	}
	return p.Meter.registry.Register(collectors.NewDBStatsCollector(pool, "mysql"))
}
