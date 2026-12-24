package monitoring

import (
	"context"
	"fmt"
	"time"
)

// 按实例计算计数器增量。升级前只有细分的生成指标，同一实例不重复统计。
// 词元只包含上游报告的输入、输出，缓存分类可能与输入重叠。
func (s *Store) Online(ctx context.Context, w Window, trend bool) ([]Sample, error) {
	fn, size, scale := "increase", w.Duration, ""
	if trend {
		fn, size, scale = "rate", w.Step+15*time.Second, fmt.Sprintf(" * %d", int(w.Step.Seconds()))
	}
	expr := fmt.Sprintf(`sum by(result) (
		%[1]s(aigw_online_requests_total{job="ai-gateway"}[%[2]ds])
		or on(job,instance) %[1]s(aigw_generations_total{job="ai-gateway",mode="online"}[%[2]ds])
	)%[3]s`, fn, int(size.Seconds()), scale)
	// 单独按 token_type 聚合，旧实例未提供标准化指标时不补零。
	expr += fmt.Sprintf(` or sum by(token_type) (%s(aigw_channel_tokens_total{job="ai-gateway"}[%ds]))%s`, fn, int(size.Seconds()), scale)
	return s.samples(ctx, w, expr, trend, false)
}

func (s *Store) MinuteTokens(ctx context.Context, now time.Time) ([]Sample, error) {
	return s.samples(ctx, Window{End: now}, `sum by(token_type) (increase(aigw_tokens_total{job="ai-gateway",token_type=~"input|output"}[1m]))`, false, false)
}
