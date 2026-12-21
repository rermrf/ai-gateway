// Package openai 实现 OpenAI 提供商适配器。
package openai

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"ai-gateway/internal/domain"
	"ai-gateway/internal/errs"
	"ai-gateway/internal/pkg/logger"
	"ai-gateway/internal/providers/modellist"
)

// Provider 为 OpenAI API 实现 Provider 接口。
type Provider struct {
	apiKey  string
	baseURL string
	client  *http.Client
	logger  logger.Logger
}

// NewProvider 创建一个新的 OpenAI 提供商。
func NewProvider(apiKey, baseURL string, client *http.Client, l logger.Logger) *Provider {
	if baseURL == "" {
		baseURL = "https://api.openai.com/v1"
	}
	if client == nil {
		client = http.DefaultClient
	}
	return &Provider{
		apiKey:  apiKey,
		baseURL: strings.TrimRight(baseURL, "/"),
		client:  client,
		logger:  l.With(logger.String("provider", "openai")),
	}
}

func (p *Provider) Name() string { return "openai" }

func (p *Provider) SupportsStreaming() bool { return true }
func (p *Provider) SupportsTools() bool     { return true }
func (p *Provider) SupportsVision() bool    { return true }

// OpenAI API 类型
type chatRequest struct {
	ReasoningEffort   string          `json:"reasoning_effort,omitempty"`
	Model             string          `json:"model"`
	Messages          []message       `json:"messages"`
	Stream            bool            `json:"stream,omitempty"`
	MaxTokens         int             `json:"max_tokens,omitempty"`
	Temperature       *float64        `json:"temperature,omitempty"`
	TopP              *float64        `json:"top_p,omitempty"`
	Stop              []string        `json:"stop,omitempty"`
	Tools             []tool          `json:"tools,omitempty"`
	ToolChoice        interface{}     `json:"tool_choice,omitempty"` // string or object
	ResponseFormat    *responseFormat `json:"response_format,omitempty"`
	PresencePenalty   *float64        `json:"presence_penalty,omitempty"`
	FrequencyPenalty  *float64        `json:"frequency_penalty,omitempty"`
	StreamOptions     *streamOptions  `json:"stream_options,omitempty"`
	ParallelToolCalls *bool           `json:"parallel_tool_calls,omitempty"`
}

type responseFormat struct {
	Type       string            `json:"type"` // text, json_object, json_schema
	JSONSchema *jsonSchemaConfig `json:"json_schema,omitempty"`
}

type jsonSchemaConfig struct {
	Name        string         `json:"name"`
	Description string         `json:"description,omitempty"`
	Schema      map[string]any `json:"schema"`
	Strict      bool           `json:"strict,omitempty"`
}

type streamOptions struct {
	IncludeUsage bool `json:"include_usage"`
}

type message struct {
	Role             string      `json:"role"`
	Content          interface{} `json:"content"`                     // 字符串或 []contentPart
	ReasoningContent string      `json:"reasoning_content,omitempty"` // DeepSeek R1 思考内容
	Name             string      `json:"name,omitempty"`
	ToolCalls        []toolCall  `json:"tool_calls,omitempty"`
	ToolCallID       string      `json:"tool_call_id,omitempty"`
}

type contentPart struct {
	Type     string    `json:"type"`
	Text     string    `json:"text,omitempty"`
	ImageURL *imageURL `json:"image_url,omitempty"`
}

type imageURL struct {
	URL    string `json:"url"`
	Detail string `json:"detail,omitempty"`
}

type tool struct {
	Type     string   `json:"type"`
	Function function `json:"function"`
}

type function struct {
	Name        string         `json:"name"`
	Description string         `json:"description,omitempty"`
	Strict      *bool          `json:"strict,omitempty"`
	Parameters  map[string]any `json:"parameters,omitempty"`
}

type toolCall struct {
	Index    *int         `json:"index,omitempty"`
	ID       string       `json:"id"`
	Type     string       `json:"type"`
	Function functionCall `json:"function"`
}

type functionCall struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

type chatResponse struct {
	ID      string   `json:"id"`
	Object  string   `json:"object"`
	Model   string   `json:"model"`
	Choices []choice `json:"choices"`
	Usage   *usage   `json:"usage,omitempty"`
}

type choice struct {
	Index        int      `json:"index"`
	Message      message  `json:"message"`
	Delta        *message `json:"delta,omitempty"`
	FinishReason string   `json:"finish_reason,omitempty"`
}

type usage struct {
	CompletionTokensDetails struct {
		ReasoningTokens int `json:"reasoning_tokens"`
	} `json:"completion_tokens_details"`
	PromptTokensDetails struct {
		CachedTokens *int `json:"cached_tokens"`
	} `json:"prompt_tokens_details"`
	PromptCacheHitTokens *int `json:"prompt_cache_hit_tokens"`
	PromptTokens         int  `json:"prompt_tokens"`
	CompletionTokens     int  `json:"completion_tokens"`
	TotalTokens          int  `json:"total_tokens"`
}

func (u *usage) tokens() *domain.TokenUsage {
	cached := u.PromptTokensDetails.CachedTokens
	if cached == nil {
		cached = u.PromptCacheHitTokens
	}
	return &domain.TokenUsage{PromptTokens: u.PromptTokens, CompletionTokens: u.CompletionTokens, TotalTokens: u.TotalTokens, CachedTokens: cached, ReasoningTokens: u.CompletionTokensDetails.ReasoningTokens}
}

// Chat 发送非流式聊天请求。
func (p *Provider) Chat(ctx context.Context, req *domain.ChatRequest) (*domain.ChatResponse, error) {
	if req.ChannelType == domain.ProtocolResponses {
		return p.responses(ctx, req)
	}
	oaiReq := p.toOpenAIRequest(req)
	oaiReq.Stream = false

	body, err := json.Marshal(oaiReq)
	if err != nil {
		return nil, fmt.Errorf("marshal request: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, "POST", p.baseURL+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}
	p.setHeaders(httpReq)

	resp, err := p.client.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("do request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		respBody, _ := io.ReadAll(resp.Body)
		p.logger.Error("OpenAI API error",
			logger.Int("status", resp.StatusCode),
			logger.String("body", string(respBody)),
		)
		return nil, fmt.Errorf("%w: status %d", errs.ErrProviderError, resp.StatusCode)
	}

	var oaiResp chatResponse
	if err := json.NewDecoder(resp.Body).Decode(&oaiResp); err != nil {
		return nil, fmt.Errorf("decode response: %w", err)
	}

	return p.fromOpenAIResponse(&oaiResp), nil
}

// ChatStream 发送流式聊天请求。
func (p *Provider) ChatStream(ctx context.Context, req *domain.ChatRequest) (<-chan domain.StreamDelta, error) {
	if req.ChannelType == domain.ProtocolResponses {
		return p.responsesStream(ctx, req)
	}
	oaiReq := p.toOpenAIRequest(req)
	oaiReq.Stream = true
	oaiReq.StreamOptions = &streamOptions{IncludeUsage: true}

	body, err := json.Marshal(oaiReq)
	if err != nil {
		return nil, fmt.Errorf("marshal request: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, "POST", p.baseURL+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}
	p.setHeaders(httpReq)

	resp, err := p.client.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("do request: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		defer resp.Body.Close()
		respBody, _ := io.ReadAll(resp.Body)
		p.logger.Error("OpenAI API error",
			logger.Int("status", resp.StatusCode),
			logger.String("body", string(respBody)),
		)
		return nil, fmt.Errorf("%w: status %d", errs.ErrProviderError, resp.StatusCode)
	}

	ch := make(chan domain.StreamDelta, 100)
	go p.readStream(ctx, resp.Body, ch)

	return ch, nil
}

func (p *Provider) readStream(ctx context.Context, body io.ReadCloser, ch chan<- domain.StreamDelta) {
	defer close(ch)
	defer body.Close()

	scanner := bufio.NewScanner(body)
	scanner.Buffer(make([]byte, 4096), 4<<20)
	// 上游可能在 finish_reason 之后单独发送 usage，最后只发一次 done。
	done := domain.StreamDelta{Type: "done"}
	hasTools := false
	for scanner.Scan() {
		line, ok := strings.CutPrefix(scanner.Text(), "data:")
		if !ok {
			continue
		}
		data := strings.TrimSpace(line)
		if data == "[DONE]" {
			if done.FinishReason == "" {
				done.FinishReason = domain.FinishReasonStop
				if hasTools {
					done.FinishReason = domain.FinishReasonToolCalls
				}
			}
			break
		}

		var chunk chatResponse
		if err := json.Unmarshal([]byte(data), &chunk); err != nil {
			p.logger.Warn("failed to parse SSE chunk", logger.Error(err))
			continue
		}
		if u := chunk.Usage; u != nil {
			done.Usage = u.tokens()
		}
		if len(chunk.Choices) == 0 {
			continue
		}
		choice := chunk.Choices[0]
		// 一个分块可能同时包含文本、多个调用及结束标记，必须先转发所有内容。
		for _, delta := range streamDeltas(choice.Delta) {
			hasTools = hasTools || len(delta.ToolCalls) > 0
			select {
			case ch <- delta:
			case <-ctx.Done():
				return
			}
		}
		if choice.FinishReason != "" {
			done.FinishReason = domain.FinishReason(choice.FinishReason)
		}
	}
	if err := scanner.Err(); err != nil {
		p.logger.Warn("failed to read SSE stream", logger.Error(err))
	}
	if done.FinishReason != "" || done.Usage != nil {
		select {
		case ch <- done:
		case <-ctx.Done():
		}
	}
}

func streamDeltas(m *message) []domain.StreamDelta {
	if m == nil {
		return nil
	}
	var deltas []domain.StreamDelta
	if m.ReasoningContent != "" {
		deltas = append(deltas, domain.StreamDelta{Type: "thinking", Content: &domain.ContentPart{
			Type: domain.ContentTypeThinking, Thinking: m.ReasoningContent,
		}})
	}
	if text, _ := m.Content.(string); text != "" {
		deltas = append(deltas, domain.StreamDelta{Type: "content", Content: &domain.ContentPart{
			Type: domain.ContentTypeText, Text: text,
		}})
	}
	if len(m.ToolCalls) > 0 {
		calls := make([]domain.ToolCallDelta, 0, len(m.ToolCalls))
		for i, tc := range m.ToolCalls {
			index := i
			if tc.Index != nil {
				index = *tc.Index
			}
			calls = append(calls, domain.ToolCallDelta{
				Index: index, ID: tc.ID, Name: tc.Function.Name, Arguments: tc.Function.Arguments,
			})
		}
		deltas = append(deltas, domain.StreamDelta{Type: "tool_use", ToolCalls: calls})
	}
	return deltas
}

func (p *Provider) setHeaders(req *http.Request) {
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+p.apiKey)
}

func (p *Provider) toOpenAIRequest(req *domain.ChatRequest) *chatRequest {
	oaiReq := &chatRequest{
		ReasoningEffort:   req.ReasoningEffort,
		Model:             req.Model,
		MaxTokens:         req.MaxTokens,
		Temperature:       req.Temperature,
		TopP:              req.TopP,
		Stop:              req.StopSequences,
		PresencePenalty:   req.PresencePenalty,
		FrequencyPenalty:  req.FrequencyPenalty,
		ParallelToolCalls: req.ParallelToolCalls,
	}

	// 转换消息
	for _, m := range req.Messages {
		// Anthropic 的一条 user 消息可能包含多个工具结果，OpenAI 需要逐条关联调用 ID。
		if len(m.Content) > 1 && m.Role == domain.RoleUser {
			var remaining []domain.ContentPart
			for _, part := range m.Content {
				if part.Type == domain.ContentTypeToolResult {
					oaiReq.Messages = append(oaiReq.Messages, message{
						Role: "tool", ToolCallID: part.ToolUseID, Content: part.Text,
					})
				} else {
					remaining = append(remaining, part)
				}
			}
			if len(remaining) == 0 {
				continue
			}
			m.Content = remaining
		}
		oaiReq.Messages = append(oaiReq.Messages, p.toOpenAIMessage(m))
	}

	// 如果存在系统消息，则先添加系统消息
	if req.System != "" {
		sysMsg := message{Role: "system", Content: req.System}
		oaiReq.Messages = append([]message{sysMsg}, oaiReq.Messages...)
	}

	// 转换工具
	for _, t := range req.Tools {
		oaiReq.Tools = append(oaiReq.Tools, tool{
			Type: "function",
			Function: function{
				Name:        t.Name,
				Description: t.Description,
				Parameters:  t.InputSchema,
				Strict:      t.Strict,
			},
		})
	}

	// 转换 tool_choice
	if req.ToolChoice != nil {
		oaiReq.ToolChoice = p.toOpenAIToolChoice(req.ToolChoice)
		// 处理并行工具调用
		if req.ToolChoice.DisableParallelToolUse {
			falseVal := false
			oaiReq.ParallelToolCalls = &falseVal
		}
	}

	// 转换 response_format
	if req.ResponseFormat != nil {
		oaiReq.ResponseFormat = p.toOpenAIResponseFormat(req.ResponseFormat)
	}

	return oaiReq
}

// toOpenAIToolChoice 将统一格式的 ToolChoice 转换为 OpenAI 格式
func (p *Provider) toOpenAIToolChoice(tc *domain.ToolChoice) interface{} {
	if tc == nil {
		return nil
	}

	switch tc.Type {
	case domain.ToolChoiceNone:
		return "none"
	case domain.ToolChoiceAuto:
		return "auto"
	case domain.ToolChoiceAny:
		return "required"
	case domain.ToolChoiceTool:
		return map[string]interface{}{
			"type": "function",
			"function": map[string]string{
				"name": tc.Name,
			},
		}
	default:
		return "auto"
	}
}

// toOpenAIResponseFormat 将统一格式的 ResponseFormat 转换为 OpenAI 格式
func (p *Provider) toOpenAIResponseFormat(rf *domain.ResponseFormat) *responseFormat {
	if rf == nil {
		return nil
	}

	format := &responseFormat{
		Type: string(rf.Type),
	}

	if rf.Type == domain.ResponseFormatJSONSchema && rf.JSONSchema != nil {
		format.JSONSchema = &jsonSchemaConfig{
			Name:        rf.JSONSchema.Name,
			Description: rf.JSONSchema.Description,
			Schema:      rf.JSONSchema.Schema,
			Strict:      rf.JSONSchema.Strict,
		}
	}

	return format
}

func (p *Provider) toOpenAIMessage(m domain.Message) message {
	msg := message{
		Role: string(m.Role),
		Name: m.Name,
	}

	// 检查是否所有内容都是纯文本
	allText := true
	for _, part := range m.Content {
		if part.Type != domain.ContentTypeText {
			allText = false
			break
		}
	}

	if allText && len(m.Content) == 1 {
		// 简单文本消息
		msg.Content = m.Content[0].Text
	} else {
		// 多部分内容
		var parts []contentPart
		for _, part := range m.Content {
			switch part.Type {
			case domain.ContentTypeText:
				parts = append(parts, contentPart{Type: "text", Text: part.Text})
			case domain.ContentTypeImage:
				url := part.URL
				if url == "" && part.Data != "" {
					url = fmt.Sprintf("data:%s;base64,%s", part.MediaType, part.Data)
				}
				parts = append(parts, contentPart{
					Type:     "image_url",
					ImageURL: &imageURL{URL: url},
				})
			case domain.ContentTypeToolResult:
				msg.Role = "tool"
				msg.ToolCallID = part.ToolUseID
				msg.Content = part.Text
			case domain.ContentTypeToolUse:
				// OpenAI 在 assistant 消息中使用 tool_calls
				args, _ := json.Marshal(part.ToolInput)
				msg.ToolCalls = append(msg.ToolCalls, toolCall{
					ID:   part.ToolID,
					Type: "function",
					Function: functionCall{
						Name:      part.ToolName,
						Arguments: string(args),
					},
				})
			}
		}
		if len(parts) > 0 {
			msg.Content = parts
		}
	}

	return msg
}

func (p *Provider) fromOpenAIResponse(resp *chatResponse) *domain.ChatResponse {
	result := &domain.ChatResponse{
		ID:    resp.ID,
		Model: resp.Model,
	}

	if len(resp.Choices) > 0 {
		c := resp.Choices[0]
		result.FinishReason = domain.FinishReason(c.FinishReason)

		// 解析内容
		if c.Message.ReasoningContent != "" {
			result.Content = append(result.Content, domain.ContentPart{Type: domain.ContentTypeThinking, Thinking: c.Message.ReasoningContent})
		}
		switch content := c.Message.Content.(type) {
		case string:
			result.Content = append(result.Content, domain.ContentPart{
				Type: domain.ContentTypeText,
				Text: content,
			})
		}

		// 解析工具调用
		for _, tc := range c.Message.ToolCalls {
			var args map[string]any
			json.Unmarshal([]byte(tc.Function.Arguments), &args)
			result.Content = append(result.Content, domain.ContentPart{
				Type:      domain.ContentTypeToolUse,
				ToolID:    tc.ID,
				ToolName:  tc.Function.Name,
				ToolInput: args,
			})
		}
	}

	if resp.Usage != nil {
		result.Usage = resp.Usage.tokens()
	}

	return result
}

// ListModels 获取当前 API Key 对应的模型列表。
func (p *Provider) ListModels(ctx context.Context) ([]string, error) {
	return modellist.Fetch(ctx, p.client, p.baseURL+"/models", p.setHeaders)
}
