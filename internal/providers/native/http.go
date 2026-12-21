// Package native 处理同协议 HTTP 转发。业务元数据与原始 JSON 分开传递。
package native

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"ai-gateway/internal/domain"
	"ai-gateway/internal/errs"
	"ai-gateway/internal/pkg/logger"
)

// Post 由渠道设置认证信息，仅在同协议时透传版本和实验特性。
func Post(ctx context.Context, client *http.Client, endpoint string, req *domain.ChatRequest, body []byte, headers func(*http.Request), l logger.Logger) (io.ReadCloser, error) {
	r, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, errs.ErrProviderError
	}
	headers(r)
	if req.Stream {
		r.Header.Set("Accept", "text/event-stream")
	}
	if req.IsNative() {
		raw := req.Inbound
		if raw.Protocol == domain.ProtocolAnthropic {
			if raw.AnthropicVersion != "" {
				r.Header.Set("anthropic-version", raw.AnthropicVersion)
			}
			if raw.Beta != "" {
				r.Header.Set("anthropic-beta", raw.Beta)
			}
		} else if raw.Beta != "" {
			r.Header.Set("OpenAI-Beta", raw.Beta)
		}
	}
	return Do(client, r, l)
}

// Do 不记录或直传上游错误正文，避免其中的密钥和请求内容泄露。
func Do(client *http.Client, r *http.Request, l logger.Logger) (io.ReadCloser, error) {
	c := *client
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := c.Do(r)
	if err != nil {
		if errors.Is(err, context.Canceled) {
			return nil, context.Canceled
		}
		if errors.Is(err, context.DeadlineExceeded) {
			return nil, errs.ErrProviderTimeout
		}
		l.Warn("upstream request failed", logger.Error(err))
		return nil, errs.ErrProviderError
	}
	if resp.StatusCode == http.StatusOK {
		return resp.Body, nil
	}
	_ = resp.Body.Close()
	l.Warn("upstream returned error", logger.Int("status", resp.StatusCode))
	switch resp.StatusCode {
	case http.StatusBadRequest, http.StatusUnprocessableEntity:
		return nil, errs.New(errs.CodeInvalidRequest, "Upstream rejected the request")
	case http.StatusNotFound:
		return nil, errs.ErrNotFound
	case http.StatusTooManyRequests:
		return nil, errs.ErrRateLimited
	case http.StatusRequestTimeout, http.StatusGatewayTimeout:
		return nil, errs.ErrProviderTimeout
	default:
		return nil, errs.ErrProviderError
	}
}

// Response 保留成功响应原文。只解码计费字段，不展开消息、候选项或工具参数。
func Response[U any](body io.ReadCloser, tokens func(*U) *domain.TokenUsage) (*domain.ChatResponse, error) {
	defer func() { _ = body.Close() }()
	data, err := io.ReadAll(body)
	var envelope struct {
		ID    string          `json:"id"`
		Model string          `json:"model"`
		Type  string          `json:"type"`
		Error json.RawMessage `json:"error"`
		Usage *U              `json:"usage"`
	}
	if err != nil || len(data) == 0 || json.Unmarshal(data, &envelope) != nil || bytes.Equal(bytes.TrimSpace(data), []byte("null")) || envelope.Type == "error" || hasError(envelope.Error) {
		return nil, errs.ErrProviderError
	}
	result := &domain.ChatResponse{ID: envelope.ID, Model: envelope.Model, NativeBody: data}
	if envelope.Usage != nil {
		result.Usage = tokens(envelope.Usage)
	}
	return result, nil
}

func hasError(raw json.RawMessage) bool { return len(raw) > 0 && string(raw) != "null" }
