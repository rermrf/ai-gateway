package gateway

import (
	"context"
	"errors"
	"math"
	"strings"
	"time"

	"ai-gateway/internal/domain"
	"ai-gateway/internal/errs"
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
	in, err := node.ChatStream(upstream, req)
	if !connectTimer.Stop() || !time.Now().Before(deadline) {
		cancel()
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errs.ErrProviderTimeout
	}
	if err != nil {
		cancel()
		return nil, upstreamError(ctx, err)
	}
	out := make(chan domain.StreamDelta, 1)
	go func() {
		defer close(out)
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
		timedOut := func() {
			terminal(domain.StreamDelta{Type: "error", TimedOut: true, FinishReason: domain.FinishReasonError})
		}
		for {
			select {
			case <-ctx.Done():
				return
			case <-timer.C:
				timedOut()
				return
			case d, ok := <-in:
				if !ok {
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
					timedOut()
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
