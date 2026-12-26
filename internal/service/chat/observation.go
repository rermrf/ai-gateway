package chat

import (
	"context"
	"errors"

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
