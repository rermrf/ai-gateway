// Package modellist 读取 OpenAI 和 Anthropic 共用的 data[].id 模型列表。
package modellist

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"ai-gateway/internal/errs"
)

type page struct {
	Data []struct {
		ID string `json:"id"`
	} `json:"data"`
	HasMore bool   `json:"has_more"`
	LastID  string `json:"last_id"`
}

func Fetch(ctx context.Context, client *http.Client, endpoint string, headers func(*http.Request)) ([]string, error) {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	// 禁止将上游密钥跟随重定向发送到其他地址。
	c := *client
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	models := make([]string, 0)
	seen := make(map[string]bool)
	cursor := ""
	for range 50 {
		address := endpoint
		if cursor != "" {
			address += "?after_id=" + url.QueryEscape(cursor)
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
		if err != nil {
			return nil, errs.New(errs.CodeInvalidParameter, "供应商地址无效")
		}
		headers(req)
		p, err := readPage(&c, req)
		if err != nil {
			return nil, err
		}
		before := len(models)
		for _, m := range p.Data {
			id := strings.TrimSpace(m.ID)
			if id != "" && !seen[id] {
				seen[id] = true
				models = append(models, id)
			}
		}
		if !p.HasMore {
			sort.Strings(models)
			return models, nil
		}
		if p.LastID == "" || p.LastID == cursor || before == len(models) {
			return nil, errs.New(errs.CodeProviderError, "供应商返回的模型分页信息无效")
		}
		cursor = p.LastID
	}
	return nil, errs.New(errs.CodeProviderError, "供应商模型列表页数超出限制")
}

func readPage(client *http.Client, req *http.Request) (*page, error) {
	resp, err := client.Do(req)
	if err != nil {
		if req.Context().Err() != nil {
			return nil, errs.New(errs.CodeProviderTimeout, "获取模型超时，请重试")
		}
		return nil, errs.New(errs.CodeProviderUnavailable, "无法连接供应商，请检查 Base URL")
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusUnauthorized:
		return nil, errs.New(errs.CodeProviderError, "上游认证失败（HTTP 401），请检查 API Key")
	case http.StatusForbidden:
		return nil, errs.New(errs.CodeProviderError, "上游拒绝访问（HTTP 403），请检查模型列表权限和固定请求头")
	case http.StatusNotFound:
		return nil, errs.New(errs.CodeProviderError, "找不到模型列表接口，请检查 Base URL 或手动添加模型")
	case http.StatusTooManyRequests:
		return nil, errs.New(errs.CodeRateLimited, "供应商请求过于频繁，请稍后重试")
	default:
		return nil, errs.New(errs.CodeProviderError, "获取模型失败，供应商返回 "+http.StatusText(resp.StatusCode))
	}
	const maxBytes = 4 << 20
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	var p page
	if err != nil || len(body) > maxBytes || json.Unmarshal(body, &p) != nil || p.Data == nil {
		return nil, errs.New(errs.CodeProviderError, "供应商返回的模型列表格式无效")
	}
	return &p, nil
}
