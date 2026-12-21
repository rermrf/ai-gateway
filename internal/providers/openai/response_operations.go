package openai

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strconv"

	"ai-gateway/internal/domain"
	"ai-gateway/internal/errs"
	"ai-gateway/internal/providers/native"
)

// 压缩结果不具有生成响应的 status 字段。output 包含历史工具记录，不按本次工具调用重复收费。
func parseResponseOperation(body io.ReadCloser, op domain.ResponseOperation) (*domain.ChatResponse, error) {
	defer func() { _ = body.Close() }()
	raw, err := io.ReadAll(body)
	if err != nil {
		return nil, errs.ErrProviderError
	}
	var obj struct {
		ID     string            `json:"id"`
		Object string            `json:"object"`
		Output []json.RawMessage `json:"output"`
		Usage  *responsesUsage   `json:"usage"`
		Count  *int              `json:"input_tokens"`
	}
	if json.Unmarshal(raw, &obj) != nil {
		return nil, errs.ErrProviderError
	}
	resp := &domain.ChatResponse{NativeBody: raw}
	switch op {
	case domain.CompactResponse:
		if obj.Object != "response.compaction" || obj.ID == "" || obj.Output == nil {
			return nil, errs.ErrProviderError
		}
		resp.ID = obj.ID
		resp.Usage = obj.Usage.tokens()
	case domain.CountResponseTokens:
		if obj.Object != "response.input_tokens" || obj.Count == nil || *obj.Count < 0 {
			return nil, errs.ErrProviderError
		}
	default:
		return nil, errs.ErrInvalidRequest
	}
	return resp, nil
}

func (p *Provider) ListResponseInputs(ctx context.Context, id string, q domain.InputItemQuery) ([]byte, error) {
	if p.subscription {
		return nil, errs.New(errs.CodeInvalidRequest, "ChatGPT subscription channels do not support stored responses")
	}
	if !domain.ValidResponseID(id) {
		return nil, errs.ErrNotFound
	}
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, p.baseURL+"/responses/"+id+"/input_items", nil)
	if err != nil {
		return nil, errs.ErrProviderError
	}
	values := r.URL.Query()
	if q.Limit > 0 {
		values.Set("limit", strconv.Itoa(q.Limit))
	}
	if q.After != "" {
		values.Set("after", q.After)
	}
	if q.Order != "" {
		values.Set("order", q.Order)
	}
	for _, include := range q.Include {
		values.Add("include[]", include)
	}
	r.URL.RawQuery = values.Encode()
	p.setHeaders(r)
	body, err := native.Do(p.client, r, p.logger)
	if err != nil {
		return nil, err
	}
	defer func() { _ = body.Close() }()
	raw, err := io.ReadAll(body)
	var list struct {
		Object string            `json:"object"`
		Data   []json.RawMessage `json:"data"`
	}
	if err != nil || json.Unmarshal(raw, &list) != nil || list.Object != "list" || list.Data == nil {
		return nil, errs.ErrProviderError
	}
	return raw, nil
}
