package native

import (
	"encoding/json"
	"io"
	"net/http"

	"ai-gateway/internal/errs"
)

// ReadQuota 只读取有界 JSON。额度接口失败不触发凭据刷新、推理重试或渠道隔离。
func ReadQuota(client *http.Client, req *http.Request, result any) error {
	c := *client
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	req.Header.Set("Accept", "application/json")
	resp, err := c.Do(req)
	if err != nil {
		return errs.ErrProviderError
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode == http.StatusTooManyRequests {
		return errs.ErrRateLimited
	}
	if resp.StatusCode != http.StatusOK {
		return errs.ErrProviderError
	}
	const limit = 256 << 10
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil || len(data) > limit || json.Unmarshal(data, result) != nil {
		return errs.ErrProviderError
	}
	return nil
}
