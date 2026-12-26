package openai

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strings"
	"time"

	"ai-gateway/config"
	"ai-gateway/internal/converter"
	"ai-gateway/internal/domain"
	"ai-gateway/internal/errs"
	"ai-gateway/internal/pkg/logger"
	"ai-gateway/internal/pkg/metrics"
	"ai-gateway/internal/providers/headers"
	"ai-gateway/internal/providers/native"
)

const (
	defaultCodexInstructions = "You are a helpful assistant."
	codexOriginator          = "codex_cli_rs"
	maxSubscriptionSSEBytes  = 16 << 20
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
		clientVersion = config.DefaultCodexClientVersion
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
	body, err := sanitizeSubscriptionBody(raw, &req.Codex)
	if err != nil {
		return nil, err
	}
	return p.doSubscriptionRequest(ctx, http.MethodPost, p.baseURL+"/responses", body, req, true)
}

func sanitizeSubscriptionBody(raw []byte, routing *domain.CodexRouting) ([]byte, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil || fields == nil {
		return nil, errs.ErrInvalidRequest
	}
	for _, k := range unsupportedSubscriptionFields {
		delete(fields, k)
	}
	fields["store"] = json.RawMessage("false")
	fields["stream"] = json.RawMessage("true")
	var instructions, model string
	_ = json.Unmarshal(fields["model"], &model)
	_ = json.Unmarshal(fields["instructions"], &instructions)
	cacheable := model == "gpt-6.2" || model == "gpt-6.3" || strings.HasPrefix(model, "gpt-6.2-") || strings.HasPrefix(model, "gpt-6.3-")

	var items []json.RawMessage
	input := bytes.TrimSpace(fields["input"])
	if len(input) > 0 && input[0] == '"' {
		var text string
		if json.Unmarshal(input, &text) != nil {
			return nil, errs.ErrInvalidRequest
		}
		msg, _ := json.Marshal(map[string]any{
			"type": "message", "role": "user",
			"content": []map[string]string{{"type": "input_text", "text": text}},
		})
		items = []json.RawMessage{msg}
	} else if json.Unmarshal(input, &items) != nil {
		return nil, errs.ErrInvalidRequest
	}

	// Codex 不支持 system 角色。原位改成 developer，保留消息边界、内容块和工具顺序。
	// 把历史 developer 合并到顶层会改变指令语义，6.2/6.3 也不会缓存顶层指令。
	hasPrefixInstruction := false
	startsWithUser := false
	prefixEnd := 0
	for i, item := range items {
		var kind struct{ Type, Role string }
		if json.Unmarshal(item, &kind) != nil {
			return nil, errs.ErrInvalidRequest
		}
		if (kind.Type == "" || kind.Type == "message") && kind.Role == "system" {
			var msg map[string]json.RawMessage
			if json.Unmarshal(item, &msg) != nil {
				return nil, errs.ErrInvalidRequest
			}
			msg["role"] = json.RawMessage(`"developer"`)
			items[i], _ = json.Marshal(msg)
			kind.Role = "developer"
		}
		if i == prefixEnd {
			switch {
			case kind.Type == "additional_tools" || kind.Type == "configuration_update":
				prefixEnd++
			case kind.Role == "developer":
				hasPrefixInstruction = true
				prefixEnd++
			case kind.Role == "user":
				startsWithUser = true
			}
		}
	}
	if strings.TrimSpace(instructions) == "" {
		instructions = ""
		if !hasPrefixInstruction {
			if cacheable && startsWithUser {
				msg, _ := json.Marshal(map[string]string{"type": "message", "role": "developer", "content": defaultCodexInstructions})
				items = slices.Insert(items, prefixEnd, json.RawMessage(msg))
				prefixEnd++
			} else {
				instructions = defaultCodexInstructions
			}
		}
	}
	fields["instructions"], _ = json.Marshal(instructions)
	fields["input"], _ = json.Marshal(items)

	if routing != nil {
		applyCodexRouting(fields, routing)
		if routing.SessionID != "" {
			routing.Prefix = codexPrefix(fields, items[:min(prefixEnd+1, len(items))], cacheable)
		}
	}
	return json.Marshal(fields)
}

func applyCodexRouting(fields map[string]json.RawMessage, routing *domain.CodexRouting) {
	if routing.CacheKey != "" {
		fields["prompt_cache_key"], _ = json.Marshal(routing.CacheKey)
	}
	// 不允许通过 client_metadata 绕过轮次校验。会话别名与请求头使用同一份隔离后的 ID。
	raw := fields["client_metadata"]
	if len(raw) == 0 {
		return
	}
	var meta map[string]json.RawMessage
	if json.Unmarshal(raw, &meta) != nil || meta == nil {
		return
	}
	for key := range meta {
		var id string
		switch strings.ToLower(key) {
		case "session_id", "session-id":
			id = routing.SessionID
		case "thread_id", "thread-id":
			id = routing.ThreadID
		case "x-codex-turn-state", "x_codex_turn_state":
			// 轮次状态只能通过已验证的专用请求头转发。
		default:
			continue
		}
		if id == "" {
			delete(meta, key)
		} else {
			meta[key], _ = json.Marshal(id)
		}
	}
	fields["client_metadata"], _ = json.Marshal(meta)
}

// 观测工具、固定指令与首个交互项。追加后续历史不改变此摘要。
func codexPrefix(fields map[string]json.RawMessage, prefix []json.RawMessage, turnInstructions bool) [32]byte {
	h := sha256.New()
	for _, key := range []string{"tools", "tool_choice", "parallel_tool_calls", "prompt_cache_key"} {
		h.Write(fields[key])
		h.Write([]byte{0})
	}
	if !turnInstructions {
		h.Write(fields["instructions"])
	}
	for _, item := range prefix {
		h.Write(item)
	}
	var digest [32]byte
	copy(digest[:], h.Sum(nil))
	return digest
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
		if resp.StatusCode == http.StatusOK || resp.StatusCode == http.StatusTooManyRequests {
			q := codexQuotaHeaders(resp.Header, quotaStarted)
			if p.observeQuota != nil && !q.Empty() {
				p.observeQuota(ctx, q)
			}
			if resp.StatusCode == http.StatusTooManyRequests {
				return nil, p.codexRateLimit(resp, q)
			}
		}
		if resp.StatusCode == http.StatusOK {
			if req != nil && req.Codex.SessionID != "" {
				req.Codex.ResponseTurnState = headers.CodexTurnState(resp.Header)
			}
			return resp.Body, nil
		}
		if resp.StatusCode == http.StatusUnauthorized && attempt == 0 {
			_ = resp.Body.Close()
			p.logger.Info("subscription upstream returned 401, refreshing oauth token and retrying")
			refreshed, refreshErr := p.tokenSource.Refresh(ctx, cred.AccessToken)
			if refreshErr != nil || refreshed == nil || refreshed.AccessToken == "" {
				if method == http.MethodGet && req == nil {
					return nil, &errs.UpstreamError{Status: http.StatusUnauthorized, Reason: "订阅授权失效", Cause: errs.New(errs.CodeProviderError, "订阅授权失效，请重新授权")}
				}
				if refreshErr == nil {
					return nil, errs.ErrProviderUnavailable
				}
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
			ver = config.DefaultCodexClientVersion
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
	if req != nil && req.Codex.SessionID != "" {
		r.Header.Set("Session-Id", req.Codex.SessionID)
		if req.Codex.ThreadID != "" {
			r.Header.Set("Thread-Id", req.Codex.ThreadID)
		}
		if req.Codex.TurnState != "" {
			r.Header.Set("X-Codex-Turn-State", req.Codex.TurnState)
		}
	}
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

func (p *Provider) SubscriptionModels(ctx context.Context) ([]domain.SubscriptionModel, error) {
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

	var manifest struct {
		Models []struct {
			Slug             string `json:"slug"`
			Visibility       string `json:"visibility"`
			Priority         int    `json:"priority"`
			DisplayName      string `json:"display_name"`
			ContextWindow    int    `json:"context_window"`
			MaxContextWindow int    `json:"max_context_window"`
			DefaultReasoning string `json:"default_reasoning_level"`
			Levels           []struct {
				Effort string `json:"effort"`
			} `json:"supported_reasoning_levels"`
			Modalities       []string `json:"input_modalities"`
			ParallelTools    bool     `json:"supports_parallel_tool_calls"`
			ReasoningSummary bool     `json:"supports_reasoning_summary_parameter"`
			Verbosity        bool     `json:"support_verbosity"`
			SearchTool       bool     `json:"supports_search_tool"`
			ApplyPatch       string   `json:"apply_patch_tool_type"`
		} `json:"models"`
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if json.Unmarshal(raw, &manifest) != nil || (manifest.Models == nil && manifest.Data == nil) {
		return nil, errs.New(errs.CodeProviderError, "订阅后端返回的模型列表格式无效")
	}
	seen := make(map[string]bool)
	models := make([]domain.SubscriptionModel, 0)
	upstreamCount, hiddenCount := len(manifest.Data), 0
	add := func(m domain.SubscriptionModel) {
		m = m.Normalized()
		if domain.ValidSubscriptionModelID(m.ID) && !seen[m.ID] {
			seen[m.ID] = true
			models = append(models, m)
		}
	}
	if manifest.Models != nil {
		upstreamCount = len(manifest.Models)
		sort.SliceStable(manifest.Models, func(i, j int) bool {
			a, b := manifest.Models[i], manifest.Models[j]
			if a.Priority != b.Priority {
				return a.Priority < b.Priority
			}
			return a.Slug < b.Slug
		})
		for _, entry := range manifest.Models {
			if entry.Visibility != "" && entry.Visibility != "list" {
				hiddenCount++
				continue
			}
			m := domain.SubscriptionModel{
				ID: entry.Slug, DisplayName: entry.DisplayName, ContextWindow: entry.ContextWindow,
				MaxContextWindow: entry.MaxContextWindow, DefaultReasoning: entry.DefaultReasoning, InputModalities: entry.Modalities,
				ParallelTools: entry.ParallelTools, ReasoningSummary: entry.ReasoningSummary,
				Verbosity: entry.Verbosity, SearchTool: entry.SearchTool, ApplyPatch: entry.ApplyPatch == "freeform",
			}
			for _, l := range entry.Levels {
				m.ReasoningLevels = append(m.ReasoningLevels, l.Effort)
			}
			add(m)
		}
	} else {
		for _, entry := range manifest.Data {
			add(domain.SubscriptionModel{ID: entry.ID})
		}
		sort.Slice(models, func(i, j int) bool { return models[i].ID < models[j].ID })
	}
	if len(models) > 2048 {
		return nil, errs.ErrProviderError
	}
	if len(models) == 0 {
		// 只记录目录统计，不输出原始响应、模型名、账号或令牌。
		version := p.clientVersion
		if len(version) > 32 || strings.Trim(version, "0123456789.") != "" {
			version = "custom"
		}
		p.logger.Warn("empty codex model directory",
			logger.String("client_version", version),
			logger.Int("upstream_count", upstreamCount),
			logger.Int("hidden_count", hiddenCount),
			logger.Int("valid_count", len(models)),
		)
	}
	return models, nil
}
