package native

import (
	"encoding/json"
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
	modelRejected := false
	if status == http.StatusBadRequest || status == http.StatusForbidden || status == http.StatusUnprocessableEntity || status == http.StatusNotFound {
		data := ReadErrorBody(resp)
		var envelope struct {
			Error struct {
				Code    string `json:"code"`
				Type    string `json:"type"`
				Message string `json:"message"`
			} `json:"error"`
		}
		if json.Unmarshal(data, &envelope) == nil {
			e := envelope.Error
			modelRejected = e.Code == "model_not_found" || e.Code == "model_not_available" || e.Code == "model_access_denied" ||
				e.Type == "model_not_found" || (status == http.StatusNotFound && e.Type == "not_found_error" && strings.HasPrefix(strings.ToLower(strings.TrimSpace(e.Message)), "model:"))
		}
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
		retryAfter = ParseRetryAfterHeaders(resp.Header, time.Now())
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
	return &errs.UpstreamError{ModelRejected: modelRejected, Status: status, Reason: reason, Cause: cause, RetryAfter: retryAfter}
}

// ReadErrorBody 限制错误页的大小和等待时间。调用方负责关闭响应体，不记录原文。
func ReadErrorBody(resp *http.Response) []byte {
	timer := time.AfterFunc(250*time.Millisecond, func() { _ = resp.Body.Close() })
	defer timer.Stop()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	return data
}

// ParseRetryAfterHeaders 解析上游的秒、HTTP 日期或毫秒重试提示。
func ParseRetryAfterHeaders(h http.Header, now time.Time) time.Duration {
	return retryDelay(h, now, maxParsedRetryAfter)
}

// 推理沿用短冷却上限。主动额度查询可按厂商给出的更长间隔退避。
func retryDelay(h http.Header, now time.Time, limit time.Duration) time.Duration {
	delay := retryAfter(h.Get("Retry-After"), now, limit)
	if delay == 0 {
		if ms, err := strconv.ParseInt(strings.TrimSpace(h.Get("retry-after-ms")), 10, 64); err == nil && ms > 0 {
			delay = time.Duration(min(ms, limit.Milliseconds())) * time.Millisecond
		}
	}
	if delay <= 0 {
		return 0
	}
	return max(minParsedRetryAfter, delay)
}

func parseRetryAfter(raw string, now time.Time) time.Duration {
	return retryAfter(raw, now, maxParsedRetryAfter)
}

// 支持 RFC 9110 定义的秒数（delta-seconds）与 HTTP-date 两种格式。
func retryAfter(raw string, now time.Time, limit time.Duration) time.Duration {
	v := strings.TrimSpace(raw)
	if secs, err := strconv.ParseInt(v, 10, 64); err == nil {
		return time.Duration(min(max(secs, 0), int64(limit/time.Second))) * time.Second
	}
	if t, err := http.ParseTime(v); err == nil && t.After(now) {
		return min(limit, max(minParsedRetryAfter, t.Sub(now)))
	}
	return 0
}
