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
	"ai-gateway/internal/pkg/metrics"
)

// Post 由渠道设置认证信息，并按实际出口应用请求头策略。
func Post(ctx context.Context, client *http.Client, endpoint string, req *domain.ChatRequest, body []byte, headers func(*http.Request, *domain.ChatRequest), l logger.Logger) (io.ReadCloser, error) {
	r, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, errs.ErrProviderError
	}
	headers(r, req)
	if req.Stream {
		r.Header.Set("Accept", "text/event-stream")
	}
	return Do(client, r, l)
}

// Do 不记录或直传上游错误正文，避免其中的密钥和请求内容泄露。
func Do(client *http.Client, r *http.Request, l logger.Logger) (io.ReadCloser, error) {
	c := *client
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := metrics.Do(&c, r)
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
	return nil, Rejection(resp, l)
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
