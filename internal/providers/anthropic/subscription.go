package anthropic

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"ai-gateway/internal/converter"
	"ai-gateway/internal/domain"
	"ai-gateway/internal/errs"
	"ai-gateway/internal/pkg/logger"
	"ai-gateway/internal/pkg/metrics"
	"ai-gateway/internal/providers/headers"
	"ai-gateway/internal/providers/native"
)

const (
	defaultAnthropicOAuthBeta      = "oauth-2025-04-20,claude-code-20250219"
	defaultAnthropicUserAgent      = "claude-cli/2.1.0 (external, cli)"
	defaultStainlessLang           = "js"
	defaultStainlessPackageVersion = "0.55.1"
	defaultStainlessRuntime        = "node"
	defaultStainlessRuntimeVersion = "v22.14.0"
	defaultStainlessOS             = "MacOS"
	defaultStainlessArch           = "arm64"
	defaultStainlessRetryCount     = "0"
	defaultStainlessTimeout        = "600"
	claudeCodeSystemIdentifier     = "You are Claude Code, Anthropic's official CLI for Claude."
)

// AuthCredential 是 Claude 订阅渠道动态获取的 OAuth 凭据。
type AuthCredential struct {
	AccessToken string
}

// TokenSource 为 Anthropic 订阅渠道提供动态 Access Token 获取与 401 刷新能力。
type TokenSource interface {
	Token(ctx context.Context) (*AuthCredential, error)
	Refresh(ctx context.Context, failedAccessToken string) (*AuthCredential, error)
}

// SubscriptionOptions 控制 Claude 订阅渠道的请求头与 system 兼容行为。
type SubscriptionOptions struct {
	ConvertedCacheTTL       string
	ObserveQuota            func(context.Context, domain.SubscriptionQuota)
	OAuthBeta               string
	UserAgent               string
	StainlessLang           string
	StainlessPackageVersion string
	StainlessRuntime        string
	StainlessRuntimeVersion string
	StainlessOS             string
	StainlessArch           string
	StainlessRetryCount     string
	StainlessTimeout        string
	InjectClaudeCodeSystem  bool
}

func defaultString(val, fallback string) string {
	if s := strings.TrimSpace(val); s != "" {
		return s
	}
	return fallback
}

func buildStainlessDefaults(opts SubscriptionOptions) []domain.HeaderValue {
	return []domain.HeaderValue{
		{Name: "X-Stainless-Lang", Value: defaultString(opts.StainlessLang, defaultStainlessLang)},
		{Name: "X-Stainless-Package-Version", Value: defaultString(opts.StainlessPackageVersion, defaultStainlessPackageVersion)},
		{Name: "X-Stainless-Runtime", Value: defaultString(opts.StainlessRuntime, defaultStainlessRuntime)},
		{Name: "X-Stainless-Runtime-Version", Value: defaultString(opts.StainlessRuntimeVersion, defaultStainlessRuntimeVersion)},
		{Name: "X-Stainless-Os", Value: defaultString(opts.StainlessOS, defaultStainlessOS)},
		{Name: "X-Stainless-Arch", Value: defaultString(opts.StainlessArch, defaultStainlessArch)},
		{Name: "X-Stainless-Retry-Count", Value: defaultString(opts.StainlessRetryCount, defaultStainlessRetryCount)},
		{Name: "X-Stainless-Timeout", Value: defaultString(opts.StainlessTimeout, defaultStainlessTimeout)},
	}
}

// NewSubscriptionProvider 创建一个使用 Claude 订阅 OAuth 认证的 Anthropic 提供商。
func NewSubscriptionProvider(
	baseURL string,
	source TokenSource,
	client *http.Client,
	l logger.Logger,
	opts SubscriptionOptions,
) *Provider {
	if strings.TrimSpace(baseURL) == "" {
		baseURL = domain.DefaultAnthropicOAuthBaseURL
	}
	if strings.TrimSpace(opts.OAuthBeta) == "" {
		opts.OAuthBeta = defaultAnthropicOAuthBeta
	}
	if strings.TrimSpace(opts.UserAgent) == "" {
		opts.UserAgent = defaultAnthropicUserAgent
	}
	if client == nil {
		client = http.DefaultClient
	}
	return &Provider{
		observeQuota:           opts.ObserveQuota,
		baseURL:                strings.TrimSuffix(strings.TrimRight(strings.TrimSpace(baseURL), "/"), "/v1"),
		client:                 client,
		logger:                 l.With(logger.String("provider", "anthropic"), logger.String("auth_type", domain.AuthTypeAnthropicOAuth)),
		subscription:           true,
		tokenSource:            source,
		oauthBeta:              strings.TrimSpace(opts.OAuthBeta),
		userAgent:              strings.TrimSpace(opts.UserAgent),
		stainlessDefaults:      buildStainlessDefaults(opts),
		injectClaudeCodeSystem: opts.InjectClaudeCodeSystem,
		convertedCacheTTL:      defaultString(opts.ConvertedCacheTTL, "5m"),
	}
}

// IsSubscription 返回该实例是否为 Claude 订阅 OAuth 渠道。
func (p *Provider) IsSubscription() bool {
	return p.subscription
}

func (p *Provider) sendSubscriptionMessages(ctx context.Context, req *domain.ChatRequest) (io.ReadCloser, error) {
	var (
		body []byte
		err  error
	)
	if req.IsNative() {
		body, err = converter.NativeMessageBody(req)
	} else {
		converted := p.toClaudeRequest(req)
		converted.Stream = req.Stream
		body, err = encodeConvertedMessages(converted, p.convertedCacheTTL)
	}
	if err != nil {
		return nil, err
	}
	// 原生 Claude Code 及已显式布局缓存的 Messages 保留其系统前缀。
	preserve := req.IsNative() && (headers.IsOfficialClaudeCode(req) || bytes.Contains(body, []byte(`"cache_control"`)))
	if p.injectClaudeCodeSystem && !preserve {
		body, err = ensureClaudeCodeSystem(body)
		if err != nil {
			return nil, err
		}
	}
	req.ClaudePrefix, err = inspectCache(body)
	if err != nil {
		return nil, err
	}
	return p.doSubscriptionRequest(ctx, http.MethodPost, p.baseURL+"/v1/messages", body, req, req.Stream)
}

// ensureClaudeCodeSystem 确保请求体中的 system 为 block 数组，已有 Claude Code 标识时原样保留。
func ensureClaudeCodeSystem(raw []byte) ([]byte, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil || fields == nil {
		return nil, errs.ErrInvalidRequest
	}

	identBlock, err := json.Marshal(map[string]string{
		"type": "text",
		"text": claudeCodeSystemIdentifier,
	})
	if err != nil {
		return nil, err
	}

	rawSys, hasSys := fields["system"]
	trimmed := bytes.TrimSpace(rawSys)
	if !hasSys || len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		encoded, err := json.Marshal([]json.RawMessage{identBlock})
		if err != nil {
			return nil, err
		}
		fields["system"] = encoded
		return json.Marshal(fields)
	}

	if trimmed[0] == '"' {
		var text string
		if err := json.Unmarshal(trimmed, &text); err != nil {
			return nil, errs.ErrInvalidRequest
		}
		text = strings.TrimSpace(text)
		var blocks []json.RawMessage
		if text == "" {
			blocks = []json.RawMessage{identBlock}
		} else if strings.HasPrefix(text, "You are Claude Code") {
			b, _ := json.Marshal(map[string]string{"type": "text", "text": text})
			blocks = []json.RawMessage{b}
		} else {
			b, _ := json.Marshal(map[string]string{"type": "text", "text": text})
			blocks = []json.RawMessage{identBlock, b}
		}
		encoded, err := json.Marshal(blocks)
		if err != nil {
			return nil, err
		}
		fields["system"] = encoded
		return json.Marshal(fields)
	}

	if trimmed[0] == '[' {
		var blocks []json.RawMessage
		if err := json.Unmarshal(trimmed, &blocks); err != nil {
			return nil, errs.ErrInvalidRequest
		}
		for _, block := range blocks {
			var existing struct {
				Text string `json:"text"`
			}
			if json.Unmarshal(block, &existing) == nil &&
				strings.HasPrefix(strings.TrimSpace(existing.Text), "You are Claude Code") {
				return raw, nil
			}
		}
		updated := make([]json.RawMessage, 0, len(blocks)+1)
		updated = append(updated, identBlock)
		updated = append(updated, blocks...)
		encoded, err := json.Marshal(updated)
		if err != nil {
			return nil, err
		}
		fields["system"] = encoded
		return json.Marshal(fields)
	}

	return raw, nil
}

// mergeBetaHeaders 按逗号拆分并合并去重 anthropic-beta，避免同协议透传覆盖 OAuth beta 标识。
func mergeBetaHeaders(required, inbound string) string {
	seen := make(map[string]bool)
	var out []string
	appendList := func(s string) {
		for _, part := range strings.Split(s, ",") {
			token := strings.TrimSpace(part)
			if token == "" || seen[token] {
				continue
			}
			seen[token] = true
			out = append(out, token)
		}
	}
	appendList(required)
	appendList(inbound)
	return strings.Join(out, ",")
}

func (p *Provider) doSubscriptionRequest(
	ctx context.Context,
	method, endpoint string,
	body []byte,
	req *domain.ChatRequest,
	streamAccept bool,
) (io.ReadCloser, error) {
	if p.tokenSource == nil {
		return nil, errs.ErrProviderUnavailable
	}
	cred, err := p.tokenSource.Token(ctx)
	if err != nil {
		return nil, err
	}

	c := *p.client
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

	for attempt := range 2 {
		var bodyReader io.Reader
		if body != nil {
			bodyReader = bytes.NewReader(body)
		}
		httpReq, err := http.NewRequestWithContext(ctx, method, endpoint, bodyReader)
		if err != nil {
			return nil, errs.ErrProviderError
		}
		p.setSubscriptionHeaders(httpReq, cred, req, body != nil, streamAccept)

		quotaStarted := time.Now()
		resp, err := metrics.Do(&c, httpReq)
		if err != nil {
			if errors.Is(err, context.Canceled) {
				return nil, context.Canceled
			}
			if errors.Is(err, context.DeadlineExceeded) {
				return nil, errs.ErrProviderTimeout
			}
			p.logger.Warn("anthropic subscription upstream request failed", logger.Error(err))
			return nil, errs.ErrProviderError
		}
		if resp.StatusCode == http.StatusTooManyRequests {
			q := claudeRejectionQuota(resp.Header, quotaStarted)
			if p.observeQuota != nil && !q.Empty() {
				p.observeQuota(ctx, q)
			}
			return nil, claudeRateLimit(resp, q)
		}
		if resp.StatusCode == http.StatusOK && p.observeQuota != nil {
			if q := claudeQuotaHeaders(resp.Header, quotaStarted); !q.Empty() {
				p.observeQuota(ctx, q)
			}
		}
		if resp.StatusCode == http.StatusOK {
			return resp.Body, nil
		}
		if resp.StatusCode == http.StatusUnauthorized && attempt == 0 {
			_ = resp.Body.Close()
			p.logger.Info("anthropic subscription upstream returned 401, refreshing oauth token and retrying")
			refreshed, refreshErr := p.tokenSource.Refresh(ctx, cred.AccessToken)
			if refreshErr == nil && refreshed != nil && refreshed.AccessToken != "" {
				cred = refreshed
				continue
			}
			return nil, errs.ErrProviderError
		}

		return nil, native.Rejection(resp, p.logger)
	}
	return nil, errs.ErrProviderError
}

func (p *Provider) defaultSubscriptionHeaders() []domain.HeaderValue {
	ua := p.userAgent
	if ua == "" {
		ua = defaultAnthropicUserAgent
	}
	defaults := make([]domain.HeaderValue, 0, 3+len(p.stainlessDefaults))
	defaults = append(defaults,
		domain.HeaderValue{Name: "User-Agent", Value: ua},
		domain.HeaderValue{Name: "X-App", Value: "cli"},
		domain.HeaderValue{Name: "Anthropic-Version", Value: "2023-06-01"},
	)
	if len(p.stainlessDefaults) > 0 {
		defaults = append(defaults, p.stainlessDefaults...)
	} else {
		defaults = append(defaults, buildStainlessDefaults(SubscriptionOptions{})...)
	}
	return defaults
}

func (p *Provider) setSubscriptionHeaders(
	r *http.Request,
	cred *AuthCredential,
	req *domain.ChatRequest,
	hasBody bool,
	streamAccept bool,
) {
	if hasBody {
		r.Header.Set("Content-Type", "application/json")
	}
	if streamAccept {
		r.Header.Set("Accept", "text/event-stream")
	} else {
		r.Header.Set("Accept", "application/json")
	}
	// OAuth 订阅模式使用 Bearer 令牌，禁止同时发送 x-api-key。
	r.Header.Del("x-api-key")
	p.headerPolicy.ApplyOAuth(r.Header, req, domain.ProtocolAnthropic, p.defaultSubscriptionHeaders())
	if beta := mergeBetaHeaders(p.oauthBeta, r.Header.Get("anthropic-beta")); beta != "" {
		r.Header.Set("anthropic-beta", beta)
	}
	r.Header.Del("x-api-key")
	r.Header.Set("Authorization", "Bearer "+cred.AccessToken)
}

func (p *Provider) SubscriptionModels(ctx context.Context) ([]domain.SubscriptionModel, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	if p.tokenSource == nil {
		return nil, errs.ErrProviderUnavailable
	}
	cred, err := p.tokenSource.Token(ctx)
	if err != nil {
		return nil, err
	}

	c := *p.client
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

	models := make([]domain.SubscriptionModel, 0)
	seen := make(map[string]bool)
	cursor := ""
	refreshedOnce := false

	for range 50 {
		endpoint := p.baseURL + "/v1/models"
		if cursor != "" {
			endpoint += "?after_id=" + url.QueryEscape(cursor)
		}
		httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
		if err != nil {
			return nil, errs.New(errs.CodeInvalidParameter, "供应商地址无效")
		}
		p.setSubscriptionHeaders(httpReq, cred, nil, false, false)

		resp, err := c.Do(httpReq)
		if err != nil {
			if ctx.Err() != nil {
				return nil, errs.New(errs.CodeProviderTimeout, "获取模型超时，请重试")
			}
			return nil, errs.New(errs.CodeProviderUnavailable, "无法连接 Anthropic，请检查网络或代理配置")
		}

		if resp.StatusCode == http.StatusUnauthorized && !refreshedOnce {
			_ = resp.Body.Close()
			refreshed, refreshErr := p.tokenSource.Refresh(ctx, cred.AccessToken)
			if refreshErr != nil || refreshed == nil || refreshed.AccessToken == "" {
				return nil, &errs.UpstreamError{Status: http.StatusUnauthorized, Reason: "Claude 订阅令牌无效或已过期", Cause: errs.New(errs.CodeProviderError, "Claude 订阅令牌无效或已过期，请重新授权")}
			}
			cred = refreshed
			refreshedOnce = true
			continue
		}

		if resp.StatusCode != http.StatusOK {
			status := resp.StatusCode
			_ = resp.Body.Close()
			switch status {
			case http.StatusNotFound:
				return nil, &errs.UpstreamError{Status: status, Reason: "无模型目录", Cause: errs.New(errs.CodeProviderError, "当前 Claude 上游未提供模型目录")}
			case http.StatusForbidden:
				return nil, &errs.UpstreamError{Status: status, Reason: "无权拉取模型列表", Cause: errs.New(errs.CodeProviderError, "当前 Claude 订阅无权拉取模型列表，请在模型管理中选择候选或手动填写模型 ID")}
			case http.StatusUnauthorized:
				return nil, &errs.UpstreamError{Status: status, Reason: "Claude 订阅令牌被拒绝", Cause: errs.New(errs.CodeProviderError, "Claude 订阅令牌被拒绝，请重新授权")}
			case http.StatusTooManyRequests:
				return nil, &errs.UpstreamError{Status: status, Reason: "模型目录查询限流", Cause: errs.New(errs.CodeRateLimited, "Anthropic 请求过于频繁，请稍后重试"), RetryAfter: native.ParseRetryAfterHeaders(resp.Header, time.Now())}
			default:
				return nil, errs.New(errs.CodeProviderError, "获取模型失败，供应商返回 "+http.StatusText(status))
			}
		}

		const maxBytes = 4 << 20
		raw, readErr := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
		_ = resp.Body.Close()

		var page struct {
			Data []struct {
				ID           string `json:"id"`
				Name         string `json:"display_name"`
				Input        int    `json:"max_input_tokens"`
				Output       int    `json:"max_tokens"`
				Capabilities struct {
					Effort map[string]json.RawMessage `json:"effort"`
				} `json:"capabilities"`
			} `json:"data"`
			HasMore bool   `json:"has_more"`
			LastID  string `json:"last_id"`
		}
		if readErr != nil || len(raw) > maxBytes || json.Unmarshal(raw, &page) != nil || page.Data == nil {
			return nil, errs.New(errs.CodeProviderError, "Anthropic 返回的模型列表格式无效")
		}

		before := len(models)
		for _, m := range page.Data {
			id := strings.TrimSpace(m.ID)
			if domain.ValidSubscriptionModelID(id) && !seen[id] {
				seen[id] = true
				item := domain.SubscriptionModel{ID: id, DisplayName: m.Name, ContextWindow: m.Input, MaxOutputTokens: m.Output}
				for _, level := range []string{"low", "medium", "high", "xhigh", "max"} {
					var support struct {
						Supported bool `json:"supported"`
					}
					if raw := m.Capabilities.Effort[level]; len(raw) > 0 && json.Unmarshal(raw, &support) == nil && support.Supported {
						item.ReasoningLevels = append(item.ReasoningLevels, level)
					}
				}
				models = append(models, item.Normalized())
				if len(models) > 2048 {
					return nil, errs.ErrProviderError
				}
			}
		}
		if !page.HasMore {
			sort.Slice(models, func(i, j int) bool { return models[i].ID < models[j].ID })
			return models, nil
		}
		if page.LastID == "" || page.LastID == cursor || before == len(models) {
			return nil, errs.New(errs.CodeProviderError, "Anthropic 返回的模型分页信息无效")
		}
		cursor = page.LastID
	}
	return nil, errs.New(errs.CodeProviderError, "供应商模型列表页数超出限制")
}
