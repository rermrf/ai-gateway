package chat

import (
	"context"
	"errors"
	"time"

	"ai-gateway/internal/domain"
	"ai-gateway/internal/errs"
	"ai-gateway/internal/pkg/metrics"
)

func observeStart(ctx context.Context, req *domain.ChatRequest, meta RequestMeta, stream bool) (context.Context, *metrics.Execution) {
	if req.ResponseOperation == domain.CountResponseTokens {
		return ctx, nil
	}
	x := metrics.Current(ctx)
	return x.Begin(ctx, meta.ClientProtocol, req.Model, stream, req.Background), x
}

func observeFailure(ctx context.Context, err error) {
	x := metrics.Current(ctx)
	var upstream *errs.UpstreamError
	switch {
	case errors.Is(err, context.Canceled):
		x.Outcome("cancelled", "client_cancelled")
	case errors.Is(err, errs.ErrSubscriptionQuotaExhausted):
		x.Outcome("failed", "quota")
	case errors.As(err, &upstream):
		switch upstream.Status {
		case 400, 404, 422:
			x.Outcome("rejected", "invalid_request")
		case 429:
			x.Outcome("failed", "upstream_limited")
		case 401, 403:
			x.Outcome("failed", "upstream_auth")
		default:
			x.Outcome("failed", "upstream_error")
		}
	default:
		switch errs.GetCode(err) {
		case errs.CodeInsufficientBalance:
			x.Outcome("rejected", "balance")
		case errs.CodeInvalidRequest, errs.CodeInvalidParameter, errs.CodeInvalidModel, errs.CodeUnsupportedFeature, errs.CodeForbidden, errs.CodeNotFound:
			x.Outcome("rejected", "invalid_request")
		case errs.CodeKeyConcurrencyLimit, errs.CodeUserConcurrencyLimit, errs.CodeGroupConcurrencyLimit:
			x.Outcome("rejected", "client_limit")
		case errs.CodeConcurrencyLimit:
			x.Outcome("failed", "capacity")
		case errs.CodeSchedulerUnavailable:
			x.Outcome("failed", "scheduler")
		case errs.CodeProviderTimeout:
			x.Outcome("failed", "upstream_timeout")
		case errs.CodeProviderUnavailable, errs.CodeProviderNotFound, errs.CodeModelNotFound:
			x.Outcome("failed", "unavailable")
		case errs.CodeProviderOverloaded, errs.CodeRateLimited:
			x.Outcome("failed", "upstream_limited")
		case errs.CodeProviderError:
			x.Outcome("failed", "upstream_error")
		default:
			x.Outcome("failed", "internal")
		}
	}
}

func responseResult(status string) (string, string) {
	switch status {
	case "failed":
		return "failed", "upstream_error"
	case "cancelled":
		return "cancelled", "upstream_cancelled"
	case "incomplete":
		return "incomplete", "incomplete"
	case "queued", "in_progress":
		return "accepted", "accepted"
	default:
		return "completed", "completed"
	}
}

func observeUsage(ctx context.Context, log *domain.UsageLog, reported bool) {
	source := "missing"
	if reported {
		source = "reported"
	} else if log.OutputTokens > 0 {
		source = "estimated"
	}
	metrics.From(ctx).Usage(log, source)
}

type outputWindow struct{ first, last time.Time }

func (w *outputWindow) add(at time.Time) {
	if w.first.IsZero() {
		w.first = at
	}
	w.last = at
}

// 上游通常在流末才报告推理明细，因此先保留两组时间边界，不缓存输出内容。
type streamOutput struct{ all, nonReasoning outputWindow }

func (o *streamOutput) observe(d *domain.StreamDelta) bool {
	visible := (d.HasOutput && !d.ReasoningOnly) || (d.Content != nil && d.Content.Text != "")
	thinking := (d.HasOutput && d.ReasoningOnly) || (d.Content != nil && d.Content.Thinking != "")
	for _, call := range d.ToolCalls {
		if call.ID != "" || call.Name != "" || call.Arguments != "" {
			visible = true
			break
		}
	}
	if !visible && !thinking {
		return false
	}
	at := d.ObservedAt
	if at.IsZero() {
		at = time.Now()
	}
	o.all.add(at)
	if visible {
		o.nonReasoning.add(at)
	}
	return true
}

func (o *streamOutput) speed(x *metrics.Execution, u *domain.TokenUsage) *float64 {
	tokens, window := u.CompletionTokens, o.all
	if n := u.ReasoningTokens; n != nil {
		if *n < 0 || *n > tokens {
			return nil
		}
		tokens -= *n
		window = o.nonReasoning
	}
	return x.StreamSpeed(tokens, window.last.Sub(window.first))
}
