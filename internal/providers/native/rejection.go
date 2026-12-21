package native

import (
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"ai-gateway/internal/errs"
	"ai-gateway/internal/pkg/logger"
)

const (
	minParsedRetryAfter = time.Second
	maxParsedRetryAfter = time.Hour
	statusAnthropicOver = 529
)

// Rejection 只保留状态与固定原因分类。上游可能在错误正文中回显凭据或提示词。
func Rejection(resp *http.Response, l logger.Logger) error {
	defer func() { _ = resp.Body.Close() }()
	status := resp.StatusCode
	cause, reason := errs.ErrProviderError, "供应商请求失败"
	switch status {
	case http.StatusBadRequest, http.StatusUnprocessableEntity:
		cause, reason = errs.New(errs.CodeInvalidRequest, "Upstream rejected the request"), "上游拒绝请求参数"
	case http.StatusUnauthorized:
		cause, reason = errs.New(errs.CodeProviderError, "Upstream authentication failed (HTTP 401)"), "上游认证失败，请检查渠道凭据"
	case http.StatusForbidden:
		cause, reason = errs.New(errs.CodeProviderError, "Upstream access denied (HTTP 403)"), "上游拒绝访问，请检查渠道权限和客户端限制"
	case http.StatusNotFound:
		cause, reason = errs.ErrNotFound, "上游接口或资源不存在"
	case http.StatusTooManyRequests:
		cause, reason = errs.ErrRateLimited, "上游限流或配额不足"
	case http.StatusServiceUnavailable, statusAnthropicOver:
		cause, reason = errs.ErrProviderOverloaded, "上游服务过载，请稍后重试"
	case http.StatusRequestTimeout, http.StatusGatewayTimeout:
		cause, reason = errs.ErrProviderTimeout, "上游请求超时"
	}
	if status == http.StatusBadRequest || status == http.StatusForbidden || status == http.StatusUnprocessableEntity {
		// 限制错误页读取时间与字节数，防止上游一直不结束响应。
		timer := time.AfterFunc(250*time.Millisecond, func() { _ = resp.Body.Close() })
		data, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		timer.Stop()
		message := strings.ToLower(string(data))
		switch {
		case strings.Contains(message, "only codex"), strings.Contains(message, "codex_cli_only"),
			strings.Contains(message, "only claude code"), strings.Contains(message, "仅允许官方客户端"):
			reason = "上游限制客户端类型，请检查渠道和请求头策略"
		case strings.Contains(message, "missing header"), strings.Contains(message, "required header"),
			strings.Contains(message, "invalid header"), strings.Contains(message, "header is required"):
			reason = "上游要求的请求头缺失或无效"
		}
	}

	var retryAfter time.Duration
	if status == http.StatusTooManyRequests || status == http.StatusServiceUnavailable || status == statusAnthropicOver {
		retryAfter = parseRetryAfterHeaders(resp.Header, time.Now())
	}

	if retryAfter > 0 {
		l.Warn("upstream returned error",
			logger.Int("status", status),
			logger.String("reason", reason),
			logger.String("retryAfter", retryAfter.Round(time.Second).String()),
		)
	} else {
		l.Warn("upstream returned error", logger.Int("status", status), logger.String("reason", reason))
	}
	return &errs.UpstreamError{Status: status, Reason: reason, Cause: cause, RetryAfter: retryAfter}
}

func parseRetryAfterHeaders(h http.Header, now time.Time) time.Duration {
	if h == nil {
		return 0
	}
	if d := parseRetryAfter(h.Get("Retry-After"), now); d > 0 {
		return d
	}
	if rawMs := strings.TrimSpace(h.Get("retry-after-ms")); rawMs != "" {
		if ms, err := strconv.ParseInt(rawMs, 10, 64); err == nil && ms > 0 {
			return clampRetryAfter(time.Duration(ms) * time.Millisecond)
		}
	}
	return 0
}

// parseRetryAfter 支持 RFC 9110 定义的秒数（delta-seconds）与 HTTP-date 两种格式。
func parseRetryAfter(raw string, now time.Time) time.Duration {
	v := strings.TrimSpace(raw)
	if v == "" {
		return 0
	}
	if secs, err := strconv.ParseInt(v, 10, 64); err == nil {
		if secs <= 0 {
			return 0
		}
		return clampRetryAfter(time.Duration(secs) * time.Second)
	}
	if t, err := http.ParseTime(v); err == nil {
		d := t.Sub(now)
		if d <= 0 {
			return 0
		}
		return clampRetryAfter(d)
	}
	return 0
}

func clampRetryAfter(d time.Duration) time.Duration {
	if d < minParsedRetryAfter {
		return minParsedRetryAfter
	}
	if d > maxParsedRetryAfter {
		return maxParsedRetryAfter
	}
	return d
}
