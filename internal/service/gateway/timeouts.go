package gateway

import (
	"context"
	"errors"
	"math"
	"strings"
	"time"

	"ai-gateway/internal/domain"
	"ai-gateway/internal/errs"
	"ai-gateway/internal/pkg/metrics"
	"ai-gateway/internal/pkg/redislease"
)

func providerTimeout(ms int) time.Duration {
	if ms <= 0 || int64(ms) > math.MaxInt64/int64(time.Millisecond) {
		return 120 * time.Second
	}
	return time.Duration(ms) * time.Millisecond
}

func upstreamError(ctx context.Context, err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) || errors.Is(err, context.DeadlineExceeded) {
		return errs.ErrProviderTimeout
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return err
}

// 计时从发出请求前开始，包括 DNS、连接和等待响应头。收到响应头后仅按输出进度计时，
// 不给持续输出的请求设置固定的总时长。
func (g *gatewayService) timedStream(parent context.Context, slot admission, req *domain.ChatRequest) (<-chan domain.StreamDelta, error) {
	ctx, node, lease := slot.ctx, slot.node, slot.lease
	first, idle := g.httpConfig.FirstTokenTimeout, g.httpConfig.StreamIdleTimeout
	if first <= 0 {
		first = node.timeout
	}
	if idle <= 0 {
		idle = node.timeout
	}
	upstream, cancel := context.WithCancel(ctx)
	deadline := time.Now().Add(first)
	connectTimer := time.AfterFunc(first, cancel)
	upstream, attempt := metrics.NewAttempt(upstream, node.Name(), node.channelID, req.Scheduling.Failovers > 0, false)
	in, err := node.ChatStream(upstream, req)
	if !connectTimer.Stop() || !time.Now().Before(deadline) {
		attempt.Finish("headers_timeout")
		cancel()
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errs.ErrProviderTimeout
	}
	if err != nil {
		cancel()
		attempt.Finish("provider_error")
		return nil, upstreamError(ctx, err)
	}
	out := make(chan domain.StreamDelta, 1)
	go func() {
		defer close(out)
		defer func() {
			reason := "early_eof"
			if errors.Is(context.Cause(ctx), redislease.ErrLost) {
				reason = "lease_lost"
			} else if parent.Err() != nil {
				reason = "cancelled"
			}
			attempt.Finish(reason)
		}()
		defer g.release(lease)
		defer cancel()
		confirmed := false
		timer := time.NewTimer(time.Until(deadline))
		defer timer.Stop()
		// 先释放再交付终态，连续的 WebSocket 轮次不与上一轮争抢最后一个名额。
		delivered := false
		terminal := func(d domain.StreamDelta) {
			delivered = true
			if d.Type == "error" && errors.Is(context.Cause(ctx), redislease.ErrLost) {
				d = domain.StreamDelta{Type: "error", LeaseLost: true, Usage: d.Usage, FinishReason: domain.FinishReasonError}
			}
			reason := d.FailureReason
			if d.LeaseLost {
				reason = "lease_lost"
			} else if d.EventType == "response.cancelled" {
				reason = "upstream_cancelled"
			} else if d.EventType == "response.incomplete" {
				reason = "incomplete"
			} else if reason == "" && d.Type == "error" {
				reason = "upstream_error"
			} else if reason == "" {
				reason = "completed"
			}
			attempt.Finish(reason)
			cancel()
			g.release(lease)
			timer.Reset(idle)
			select {
			case out <- d:
			case <-parent.Done():
			case <-timer.C:
			}
		}
		defer func() {
			if !delivered && errors.Is(context.Cause(ctx), redislease.ErrLost) {
				terminal(domain.StreamDelta{Type: "error", LeaseLost: true, FinishReason: domain.FinishReasonError})
			}
		}()
		timedOut := func(reason string) {
			terminal(domain.StreamDelta{Type: "error", TimedOut: true, FailureReason: reason, FinishReason: domain.FinishReasonError})
		}
		for {
			select {
			case <-ctx.Done():
				return
			case <-timer.C:
				if confirmed {
					timedOut("idle_timeout")
				} else {
					timedOut("first_output_timeout")
				}
				return
			case d, ok := <-in:
				if !ok {
					if ctx.Err() == nil {
						terminal(domain.StreamDelta{Type: "error", FailureReason: "early_eof", FinishReason: domain.FinishReasonError})
					}
					return
				}
				if !confirmed && d.Type != "error" && (streamProgress(d) || d.Type == "done") {
					g.confirm(ctx, lease)
					confirmed = true
				}
				if d.Type == "done" || d.Type == "error" {
					terminal(d)
					return
				}
				if streamProgress(d) {
					timer.Reset(idle)
				}
				select {
				case out <- d:
				case <-ctx.Done():
					return
				case <-timer.C:
					timedOut("downstream_blocked")
					return
				}
			}
		}
	}()
	return out, nil
}

// 心跳和响应元数据不算模型输出。原生 Responses 还包含音频、图片和托管工具进度事件。
func streamProgress(d domain.StreamDelta) bool {
	if d.HasOutput {
		return true
	}
	if d.Content != nil {
		return d.Content.Text != "" || d.Content.Thinking != ""
	}
	for _, call := range d.ToolCalls {
		if call.Arguments != "" || call.ID != "" || call.Name != "" {
			return true
		}
	}
	return strings.HasSuffix(d.EventType, ".delta") || strings.HasSuffix(d.EventType, ".partial_image") ||
		strings.HasSuffix(d.EventType, ".searching") || strings.HasSuffix(d.EventType, ".interpreting") ||
		d.EventType == "response.output_item.done"
}
