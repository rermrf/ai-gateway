package metrics

import (
	"iter"
	"slices"
	"strconv"
	"time"

	"ai-gateway/internal/domain"
)

// 保留已分配的编号，避免反复增删渠道导致一个进程的时间序列无限增长。
func (m *Meter) DiscoverChannels(active iter.Seq[int64]) {
	m.channelMu.Lock()
	defer m.channelMu.Unlock()
	for _, id := range slices.Sorted(active) {
		if len(m.channels) >= 64 {
			break
		}
		if id > 0 && !m.channels[id] {
			m.addChannel(id)
		}
	}
}

func (m *Meter) addChannel(id int64) {
	m.channels[id] = true
	channel := strconv.FormatInt(id, 10)
	// 首次请求前即产生零基线，低流量渠道的第一次增长也能被抓取。
	for _, event := range []string{
		"attempt", "success", "initial", "first_success", "retry", "failover",
		"finished", "delivered", "failed", "switched", "recovered", "cancelled", "incomplete",
		"limited", "timeout", "auth", "server", "interrupted", "other_error",
	} {
		m.channelEvents.WithLabelValues(channel, event)
	}
	m.initChannelTokens(channel)
	m.channelFirst.WithLabelValues(channel)
	m.streamTokens.WithLabelValues(channel)
	m.streamSeconds.WithLabelValues(channel)
}

func (m *Meter) TracksChannel(id int64) bool { return m.channel(id) != "other" }

// 只归因于实际发出的请求。同渠道重发（含授权刷新）不算切换。
func (a *Attempt) recordQuality(m *Meter, reason string) {
	if !a.online || a.channel == "other" {
		return
	}
	count := func(event string) { m.channelEvents.WithLabelValues(a.channel, event).Inc() }
	count("attempt")
	switch {
	case a.number == 1:
		count("initial")
	case a.previous == a.logChannel:
		count("retry")
	default:
		count("failover")
	}
	switch {
	case reason == "completed":
		count("success")
		if a.number == 1 {
			count("first_success")
		}
	case reason == "cancelled" || reason == "upstream_cancelled":
		count("cancelled")
	case reason == "incomplete" || reason == "accepted":
		count("incomplete")
	case a.status == 429:
		count("limited")
	case a.status == 401 || a.status == 403:
		count("auth")
	case a.status == 408 || a.status == 504 || reason == "timeout" || reason == "headers_timeout" || reason == "first_output_timeout" || reason == "idle_timeout":
		count("timeout")
	case a.status >= 500:
		count("server")
	case reason == "early_eof" || reason == "lease_lost" || reason == "downstream_blocked":
		count("interrupted")
	default:
		count("other_error")
	}
}

// 一轮生成只在首次实际尝试的渠道归属一次，切换成功不会覆盖首试失败。
func (x *Execution) recordDelivery(m *Meter) {
	if x.mode != "online" || x.calls == 0 || x.firstChannel == "other" {
		return
	}
	count := func(event string) { m.channelEvents.WithLabelValues(x.firstChannel, event).Inc() }
	// 切换率分子与分母在同一时刻计数，避免长请求跨窗口时出现超过 100% 的切换率。
	count("finished")
	if x.switched {
		count("switched")
	}
	switch x.result {
	case "completed":
		count("delivered")
		if x.switched {
			count("recovered")
		}
	case "failed":
		count("failed")
	}
}

// StreamSpeed 用匹配的输出量和首末输出间隔估算生成速度，审计不依赖监控是否启用。
// 亚毫秒间隔难以区分真实生成和缓冲帧的集中到达，不计入单次或渠道样本。
func (x *Execution) StreamSpeed(tokens int, elapsed time.Duration) *float64 {
	if tokens < 2 || elapsed < time.Millisecond {
		return nil
	}
	afterFirst, seconds := float64(tokens-1), elapsed.Seconds()
	if x != nil && x.meter != nil {
		x.mu.Lock()
		defer x.mu.Unlock()
		if x.mode == "online" && x.firstSeen && x.lastChannel != "" && x.lastChannel != "other" {
			x.meter.streamTokens.WithLabelValues(x.lastChannel).Add(afterFirst)
			x.meter.streamSeconds.WithLabelValues(x.lastChannel).Add(seconds)
		}
	}
	speed := afterFirst / seconds
	return &speed
}

func (m *Meter) ObserveQuota(id int64, q domain.SubscriptionQuota) {
	if !m.TracksChannel(id) {
		return
	}
	channel := strconv.FormatInt(id, 10)
	save := func(window string, value *domain.QuotaWindow) {
		if value != nil {
			m.quota.WithLabelValues(channel, window).Set(value.UsedPercent)
			m.quotaUntil.WithLabelValues(channel, window).Set(float64(value.ValidUntil().Unix()))
		}
	}
	save("5h", q.FiveHour)
	save("7d", q.SevenDay)
}

// CodexCache 不使用请求内容、缓存键、会话 ID 或其摘要作为指标标签。
func (m *Meter) CodexCache(id int64, prefix string, reused, supplied bool) {
	if m == nil {
		return
	}
	turn := "absent"
	if reused {
		turn = "reused"
	} else if supplied {
		turn = "dropped"
	}
	m.codexCache.WithLabelValues(m.channel(id), prefix, turn).Inc()
}
