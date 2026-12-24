package openai

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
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
	"ai-gateway/internal/providers/native"
)

const (
	defaultCodexClientVersion = "0.104.0"
	defaultCodexInstructions  = "You are a helpful assistant."
	codexOriginator           = "codex_cli_rs"
	maxSubscriptionSSEBytes   = 16 << 20
)

// SubscriptionOptions 控制 ChatGPT 订阅 OAuth 渠道的 Codex 客户端画像参数。
type SubscriptionOptions struct {
	ObserveQuota  func(context.Context, domain.SubscriptionQuota)
	ClientVersion string
	Originator    string
	UserAgent     string
}

func defaultCodexUserAgent(originator, clientVersion string) string {
	return fmt.Sprintf("%s/%s (Mac OS 15.3.0; arm64) xterm-256color", originator, clientVersion)
}

// AuthCredential 是订阅渠道动态获取的 OAuth 凭据。
type AuthCredential struct {
	AccessToken string
	AccountID   string
}

// TokenSource 为 OpenAI 订阅渠道提供动态 Access Token 获取与 401 刷新能力。
type TokenSource interface {
	Token(ctx context.Context) (*AuthCredential, error)
	Refresh(ctx context.Context, failedAccessToken string) (*AuthCredential, error)
}

// NewSubscriptionProvider 创建一个使用 ChatGPT 订阅 OAuth 认证的 OpenAI 提供商。
func NewSubscriptionProvider(
	baseURL string,
	source TokenSource,
	client *http.Client,
	l logger.Logger,
	clientVersion string,
) *Provider {
	return NewSubscriptionProviderWithOptions(baseURL, source, client, l, SubscriptionOptions{
		ClientVersion: clientVersion,
	})
}

// NewSubscriptionProviderWithOptions 创建带完整 Codex 客户端画像配置的 OpenAI 订阅提供商。
func NewSubscriptionProviderWithOptions(
	baseURL string,
	source TokenSource,
	client *http.Client,
	l logger.Logger,
	opts SubscriptionOptions,
) *Provider {
	if strings.TrimSpace(baseURL) == "" {
		baseURL = domain.DefaultOpenAIOAuthBaseURL
	}
	clientVersion := strings.TrimSpace(opts.ClientVersion)
	if clientVersion == "" {
		clientVersion = defaultCodexClientVersion
	}
	originator := strings.TrimSpace(opts.Originator)
	if originator == "" {
		originator = codexOriginator
	}
	userAgent := strings.TrimSpace(opts.UserAgent)
	if userAgent == "" {
		userAgent = defaultCodexUserAgent(originator, clientVersion)
	}
	if client == nil {
		client = http.DefaultClient
	}
	return &Provider{
		observeQuota:  opts.ObserveQuota,
		baseURL:       strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		client:        client,
		logger:        l.With(logger.String("provider", "openai"), logger.String("auth_type", domain.AuthTypeOpenAIOAuth)),
		subscription:  true,
		tokenSource:   source,
		clientVersion: clientVersion,
		originator:    originator,
		userAgent:     userAgent,
	}
}

// IsSubscription 返回该实例是否为 ChatGPT 订阅 OAuth 渠道。
func (p *Provider) IsSubscription() bool {
	return p.subscription
}

// 订阅后端不支持的参数清单，转发前自动剔除以避免上游 400 拒绝。
var unsupportedSubscriptionFields = []string{
	"temperature",
	"top_p",
	"max_output_tokens",
	"max_completion_tokens",
	"max_tokens",
	"previous_response_id",
	"background",
	"service_tier",
	"user",
	"metadata",
	"truncation",
	"safety_identifier",
	"prompt_cache_retention",
	"stream_options",
}

func (p *Provider) sendSubscriptionResponses(ctx context.Context, req *domain.ChatRequest) (io.ReadCloser, error) {
	if req.ResponseOperation != domain.CreateResponse {
		return nil, errs.New(errs.CodeInvalidRequest, "ChatGPT subscription channels only support creating responses")
	}
	if req.StoreResponse || req.Background || req.PreviousResponseID != "" {
		return nil, errs.New(errs.CodeInvalidRequest, "ChatGPT subscription channels do not support store, background, or previous_response_id")
	}
	raw, err := converter.EncodeResponsesRequest(req)
	if err != nil {
		return nil, err
	}
	body, err := sanitizeSubscriptionBody(raw)
	if err != nil {
		return nil, err
	}
	return p.doSubscriptionRequest(ctx, http.MethodPost, p.baseURL+"/responses", body, req, true)
}

func sanitizeSubscriptionBody(raw []byte) ([]byte, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil || fields == nil {
		return nil, errs.ErrInvalidRequest
	}
	for _, k := range unsupportedSubscriptionFields {
		delete(fields, k)
	}
	fields["store"] = json.RawMessage("false")
	fields["stream"] = json.RawMessage("true")

	var instructions string
	if rawInst, ok := fields["instructions"]; ok && len(rawInst) > 0 && string(rawInst) != "null" {
		_ = json.Unmarshal(rawInst, &instructions)
		instructions = strings.TrimSpace(instructions)
	}

	// ChatGPT 订阅后端要求 input 为数组，且将 system/developer 消息归并到 instructions。
	if rawInput, ok := fields["input"]; ok && len(rawInput) > 0 && string(rawInput) != "null" {
		trimmed := bytes.TrimSpace(rawInput)
		if len(trimmed) > 0 && trimmed[0] == '"' {
			var text string
			if err := json.Unmarshal(trimmed, &text); err != nil {
				return nil, errs.ErrInvalidRequest
			}
			normalized, err := json.Marshal([]map[string]any{{
				"type": "message",
				"role": "user",
				"content": []map[string]any{{
					"type": "input_text",
					"text": text,
				}},
			}})
			if err != nil {
				return nil, err
			}
			fields["input"] = normalized
		} else if len(trimmed) > 0 && trimmed[0] == '[' {
			var items []json.RawMessage
			if err := json.Unmarshal(trimmed, &items); err == nil {
				kept := make([]json.RawMessage, 0, len(items))
				var hoisted []string
				for _, item := range items {
					if sysText, ok := extractSystemInstruction(item); ok {
						if sysText != "" {
							hoisted = append(hoisted, sysText)
						}
						continue
					}
					kept = append(kept, item)
				}
				if len(hoisted) > 0 && len(kept) > 0 {
					joined := strings.Join(hoisted, "\n")
					if instructions == "" {
						instructions = joined
					} else {
						instructions = joined + "\n" + instructions
					}
					if normalized, err := json.Marshal(kept); err == nil {
						fields["input"] = normalized
					}
				}
			}
		}
	}

	if instructions == "" {
		instructions = defaultCodexInstructions
	}
	encodedInst, err := json.Marshal(instructions)
	if err != nil {
		return nil, err
	}
	fields["instructions"] = encodedInst

	return json.Marshal(fields)
}

func extractSystemInstruction(raw json.RawMessage) (string, bool) {
	var item struct {
		Type    string          `json:"type"`
		Role    string          `json:"role"`
		Content json.RawMessage `json:"content"`
	}
	if json.Unmarshal(raw, &item) != nil {
		return "", false
	}
	if item.Type != "" && item.Type != "message" {
		return "", false
	}
	if item.Role != "system" && item.Role != "developer" {
		return "", false
	}
	if len(item.Content) == 0 || string(item.Content) == "null" {
		return "", true
	}
	trimmed := bytes.TrimSpace(item.Content)
	if len(trimmed) > 0 && trimmed[0] == '"' {
		var text string
		_ = json.Unmarshal(trimmed, &text)
		return strings.TrimSpace(text), true
	}
	var parts []struct {
		Text string `json:"text"`
	}
	if json.Unmarshal(trimmed, &parts) == nil {
		var texts []string
		for _, part := range parts {
			if t := strings.TrimSpace(part.Text); t != "" {
				texts = append(texts, t)
			}
		}
		return strings.Join(texts, "\n"), true
	}
	return "", true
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
			p.logger.Warn("subscription upstream request failed", logger.Error(err))
			return nil, errs.ErrProviderError
		}
		if p.observeQuota != nil && (resp.StatusCode == http.StatusOK || resp.StatusCode == http.StatusTooManyRequests) {
			if q := codexQuotaHeaders(resp.Header, quotaStarted); !q.Empty() {
				p.observeQuota(ctx, q)
			}
		}
		if resp.StatusCode == http.StatusOK {
			return resp.Body, nil
		}
		if resp.StatusCode == http.StatusUnauthorized && attempt == 0 {
			_ = resp.Body.Close()
			p.logger.Info("subscription upstream returned 401, refreshing oauth token and retrying")
			refreshed, refreshErr := p.tokenSource.Refresh(ctx, cred.AccessToken)
			if refreshErr != nil {
				return nil, refreshErr
			}
			cred = refreshed
			continue
		}

		return nil, native.Rejection(resp, p.logger)
	}
	return nil, errs.ErrProviderError
}

func (p *Provider) defaultSubscriptionHeaders() []domain.HeaderValue {
	originator := p.originator
	if originator == "" {
		originator = codexOriginator
	}
	ua := p.userAgent
	if ua == "" {
		ver := p.clientVersion
		if ver == "" {
			ver = defaultCodexClientVersion
		}
		ua = defaultCodexUserAgent(originator, ver)
	}
	return []domain.HeaderValue{
		{Name: "Originator", Value: originator},
		{Name: "User-Agent", Value: ua},
	}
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
	p.headerPolicy.ApplyOAuth(r.Header, req, domain.ProtocolOpenAI, p.defaultSubscriptionHeaders())
	r.Header.Set("Authorization", "Bearer "+cred.AccessToken)
	if cred.AccountID != "" {
		r.Header.Set("ChatGPT-Account-Id", cred.AccountID)
	}
}

// collectSubscriptionResponse 消费订阅后端强制返回的 SSE 流，聚合并还原为非流式 ChatResponse。
func collectSubscriptionResponse(body io.ReadCloser, nativeResponses bool) (*domain.ChatResponse, error) {
	defer func() { _ = body.Close() }()

	scanner := bufio.NewScanner(body)
	scanner.Buffer(make([]byte, 4096), maxSubscriptionSSEBytes)

	var (
		dataBuf      []byte
		completedRaw json.RawMessage
		thinkingBuf  strings.Builder
		decoder      = responseStreamDecoder{calls: make(map[int]*responseCall)}
		fallbackText strings.Builder
		fallbackTool = make(map[int]*domain.ContentPart)
		fallbackUse  *domain.TokenUsage
		fallbackDone bool
		fallbackEnd  domain.FinishReason
		fallbackID   string
	)

	handlePayload := func(payload []byte) error {
		payload = bytes.TrimSpace(payload)
		if len(payload) == 0 || bytes.Equal(payload, []byte("[DONE]")) {
			return nil
		}
		var ev struct {
			Type     string          `json:"type"`
			Response json.RawMessage `json:"response"`
		}
		if json.Unmarshal(payload, &ev) != nil || ev.Type == "" {
			return errs.ErrProviderError
		}
		switch ev.Type {
		case "response.completed", "response.incomplete":
			if len(ev.Response) > 0 && string(ev.Response) != "null" {
				completedRaw = append(json.RawMessage(nil), ev.Response...)
			}
		case "response.failed", "response.cancelled", "error":
			return errs.ErrProviderError
		}

		d := decoder.decode(payload)
		switch d.Type {
		case "error":
			return errs.ErrProviderError
		case "thinking":
			if d.Content != nil {
				thinkingBuf.WriteString(d.Content.Thinking)
			}
		case "content":
			if d.Content != nil {
				fallbackText.WriteString(d.Content.Text)
			}
		case "tool_use":
			for _, tc := range d.ToolCalls {
				part := fallbackTool[tc.Index]
				if part == nil {
					part = &domain.ContentPart{Type: domain.ContentTypeToolUse}
					fallbackTool[tc.Index] = part
				}
				if tc.ID != "" {
					part.ToolID = tc.ID
				}
				if tc.Name != "" {
					part.ToolName = tc.Name
				}
				if tc.Arguments != "" {
					part.Text += tc.Arguments
				}
			}
		case "done":
			fallbackDone = true
			fallbackID = d.ResponseID
			fallbackUse = d.Usage
			fallbackEnd = d.FinishReason
		}
		return nil
	}

	for scanner.Scan() {
		line := scanner.Bytes()
		if len(line) == 0 {
			if len(dataBuf) > 0 {
				if err := handlePayload(dataBuf); err != nil {
					return nil, err
				}
				dataBuf = dataBuf[:0]
			}
			continue
		}
		if value, ok := bytes.CutPrefix(line, []byte("data:")); ok {
			value = bytes.TrimPrefix(value, []byte(" "))
			if len(dataBuf) > 0 {
				dataBuf = append(dataBuf, '\n')
			}
			dataBuf = append(dataBuf, value...)
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, errs.ErrProviderError
	}
	if len(dataBuf) > 0 {
		if err := handlePayload(dataBuf); err != nil {
			return nil, err
		}
	}

	if len(completedRaw) > 0 {
		resp, err := parseResponse(io.NopCloser(bytes.NewReader(completedRaw)), nativeResponses, false)
		if err != nil {
			return nil, err
		}
		if !nativeResponses && thinkingBuf.Len() > 0 {
			thinkingPart := domain.ContentPart{Type: domain.ContentTypeThinking, Thinking: thinkingBuf.String()}
			resp.Content = append([]domain.ContentPart{thinkingPart}, resp.Content...)
		}
		return resp, nil
	}

	if !fallbackDone || nativeResponses {
		return nil, errs.ErrProviderError
	}

	result := &domain.ChatResponse{
		ID:           fallbackID,
		Usage:        fallbackUse,
		FinishReason: fallbackEnd,
	}
	if thinkingBuf.Len() > 0 {
		result.Content = append(result.Content, domain.ContentPart{
			Type:     domain.ContentTypeThinking,
			Thinking: thinkingBuf.String(),
		})
	}
	if fallbackText.Len() > 0 {
		result.Content = append(result.Content, domain.ContentPart{
			Type: domain.ContentTypeText,
			Text: fallbackText.String(),
		})
	}
	indices := make([]int, 0, len(fallbackTool))
	for idx := range fallbackTool {
		indices = append(indices, idx)
	}
	sort.Ints(indices)
	for _, idx := range indices {
		part := fallbackTool[idx]
		var args map[string]any
		if part.Text != "" && json.Unmarshal([]byte(part.Text), &args) != nil {
			return nil, errs.ErrProviderError
		}
		result.Content = append(result.Content, domain.ContentPart{
			Type:      domain.ContentTypeToolUse,
			ToolID:    part.ToolID,
			ToolName:  part.ToolName,
			ToolInput: args,
		})
	}
	return result, nil
}

func (p *Provider) listSubscriptionModels(ctx context.Context) ([]string, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	endpoint := p.baseURL + "/models?client_version=" + url.QueryEscape(p.clientVersion)
	body, err := p.doSubscriptionRequest(ctx, http.MethodGet, endpoint, nil, nil, false)
	if err != nil {
		return nil, err
	}
	defer func() { _ = body.Close() }()

	const maxBytes = 4 << 20
	raw, err := io.ReadAll(io.LimitReader(body, maxBytes+1))
	if err != nil || len(raw) > maxBytes {
		return nil, errs.New(errs.CodeProviderError, "订阅后端返回的模型列表过大或读取失败")
	}

	var codexResp struct {
		Models []struct {
			Slug       string `json:"slug"`
			Visibility string `json:"visibility"`
			Priority   int    `json:"priority"`
		} `json:"models"`
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if json.Unmarshal(raw, &codexResp) != nil {
		return nil, errs.New(errs.CodeProviderError, "订阅后端返回的模型列表格式无效")
	}

	if codexResp.Models != nil {
		type entry struct {
			slug     string
			priority int
		}
		seen := make(map[string]bool)
		entries := make([]entry, 0, len(codexResp.Models))
		for _, m := range codexResp.Models {
			slug := strings.TrimSpace(m.Slug)
			if slug == "" || seen[slug] {
				continue
			}
			if m.Visibility != "" && m.Visibility != "list" {
				continue
			}
			seen[slug] = true
			entries = append(entries, entry{slug: slug, priority: m.Priority})
		}
		sort.Slice(entries, func(i, j int) bool {
			if entries[i].priority != entries[j].priority {
				return entries[i].priority < entries[j].priority
			}
			return entries[i].slug < entries[j].slug
		})
		models := make([]string, len(entries))
		for i, e := range entries {
			models[i] = e.slug
		}
		return models, nil
	}

	if codexResp.Data != nil {
		seen := make(map[string]bool)
		models := make([]string, 0, len(codexResp.Data))
		for _, m := range codexResp.Data {
			id := strings.TrimSpace(m.ID)
			if id != "" && !seen[id] {
				seen[id] = true
				models = append(models, id)
			}
		}
		sort.Strings(models)
		return models, nil
	}

	return nil, errs.New(errs.CodeProviderError, "订阅后端未返回有效的模型列表")
}
