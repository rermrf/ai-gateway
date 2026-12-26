// Package domain 定义 AI 网关的核心领域模型。
package domain

import (
	"encoding/json"
	"time"
)

// ToolChoiceType 表示工具选择的类型。
type ToolChoiceType string

const (
	// ToolChoiceAuto 让模型自动决定是否使用工具
	ToolChoiceAuto ToolChoiceType = "auto"
	// ToolChoiceNone 禁止模型使用任何工具
	ToolChoiceNone ToolChoiceType = "none"
	// ToolChoiceAny 强制模型使用任意一个工具（Anthropic）/ required（OpenAI）
	ToolChoiceAny ToolChoiceType = "any"
	// ToolChoiceTool 强制模型使用指定的工具
	ToolChoiceTool ToolChoiceType = "tool"
)

// ToolChoice 表示工具选择配置。
type ToolChoice struct {
	// Type 是工具选择类型：auto, none, any, tool
	Type ToolChoiceType `json:"type"`
	// Name 是指定工具的名称（仅当 Type 为 "tool" 时使用）
	Name string `json:"name,omitempty"`
	// DisableParallelToolUse 禁用并行工具调用（Anthropic 特有）
	DisableParallelToolUse bool `json:"disable_parallel_tool_use,omitempty"`
}

// ToolDefinition 表示可以由模型调用的工具/函数。
type ToolDefinition struct {
	// 转换到仅支持平铺工具列表的渠道时，保留原命名空间。
	Namespace   string         `json:"-"`
	Name        string         `json:"name"`
	Description string         `json:"description,omitempty"`
	Strict      *bool          `json:"strict,omitempty"`
	InputSchema map[string]any `json:"input_schema"` // JSON Schema
}

// ResponseFormatType 表示响应格式类型。
type ResponseFormatType string

const (
	// ResponseFormatText 返回普通文本（默认）
	ResponseFormatText ResponseFormatType = "text"
	// ResponseFormatJSONObject 返回有效的 JSON 对象
	ResponseFormatJSONObject ResponseFormatType = "json_object"
	// ResponseFormatJSONSchema 返回符合指定 JSON Schema 的对象
	ResponseFormatJSONSchema ResponseFormatType = "json_schema"
)

// ResponseFormat 表示响应格式配置。
type ResponseFormat struct {
	// Type 是响应格式类型：text, json_object, json_schema
	Type ResponseFormatType `json:"type"`
	// JSONSchema 仅当 Type 为 "json_schema" 时使用
	JSONSchema *JSONSchemaConfig `json:"json_schema,omitempty"`
}

// JSONSchemaConfig 表示 JSON Schema 配置。
type JSONSchemaConfig struct {
	// Name 是 schema 的名称
	Name string `json:"name"`
	// Description 是 schema 的描述
	Description string `json:"description,omitempty"`
	// Schema 是 JSON Schema 定义
	Schema map[string]any `json:"schema"`
	// Strict 是否严格模式
	Strict bool `json:"strict,omitempty"`
}

// ThinkingConfig 表示扩展思考配置（Anthropic 特有）。
type ThinkingConfig struct {
	// Type 是思考类型：enabled 或 disabled
	Type string `json:"type"`
	// BudgetTokens 是思考的 token 预算（仅当 Type 为 "enabled" 时使用）
	// 必须 >= 1024 且 < max_tokens
	BudgetTokens int `json:"budget_tokens,omitempty"`
}

// InboundRequest 保留入口 JSON 和允许转发的协议头。网关密钥不进入此结构。
type InboundRequest struct {
	CodexTurnState   string `json:"-"`
	Fields           map[string]json.RawMessage
	Protocol         string
	Model            string
	Body             json.RawMessage
	Headers          map[string]string `json:"-"`
	AnthropicVersion string
	Beta             string
}

// CodexRouting 仅属于一次 OAuth 尝试。只有成功选定的渠道可以向下游提交响应状态。
type CodexRouting struct {
	SessionID, ThreadID, CacheKey string
	TurnState, ResponseTurnState  string
	Prefix                        [32]byte
}

// ChatRequest 在路由前只解析公共字段，跨协议时再填充消息和工具。
type ChatRequest struct {
	ClaudePrefix       [32]byte     `json:"-"`
	ClaudePrefixStatus string       `json:"-"`
	Codex              CodexRouting `json:"-"`
	Scheduling         ScheduleMeta `json:"-"`

	Inbound            *InboundRequest   `json:"-"`
	ResponseOperation  ResponseOperation `json:"-"`
	ChannelFingerprint string            `json:"-"`
	StoreResponse      bool              `json:"-"`
	Background         bool              `json:"-"`
	PreviousResponseID string            `json:"-"`
	Previous           *ResponseRef      `json:"-"`
	// Responses 入口的原始字段。路由后按上游协议转换，或原生转发。
	Responses map[string]json.RawMessage `json:"-"`

	// 模型标识符（例如 "gpt-4"、"claude-3-opus"）
	Model string `json:"model"`

	// 系统提示词（为了 Claude 兼容性而分离）
	System string `json:"system,omitempty"`

	// 会话消息
	Messages []Message `json:"messages"`

	// 可用工具
	Tools []ToolDefinition `json:"tools,omitempty"`

	// 工具选择策略
	ToolChoice        *ToolChoice `json:"tool_choice,omitempty"`
	ParallelToolCalls *bool       `json:"parallel_tool_calls,omitempty"`

	// 是否流式传输响应
	Stream bool `json:"stream"`

	// 生成参数
	MaxTokens        int      `json:"max_tokens,omitempty"`
	Temperature      *float64 `json:"temperature,omitempty"`
	TopP             *float64 `json:"top_p,omitempty"`
	TopK             *int     `json:"top_k,omitempty"`
	StopSequences    []string `json:"stop,omitempty"`
	PresencePenalty  *float64 `json:"presence_penalty,omitempty"`
	FrequencyPenalty *float64 `json:"frequency_penalty,omitempty"`

	// 响应格式（JSON 模式）
	ResponseFormat *ResponseFormat `json:"response_format,omitempty"`

	// 扩展思考配置（Anthropic 特有）
	Thinking *ThinkingConfig `json:"thinking,omitempty"`

	ReasoningEffort string `json:"reasoning_effort,omitempty"`
	// 网关选定的实际渠道，仅用于内部统计。
	ChannelID   int64  `json:"-"`
	ChannelName string `json:"-"`
	ChannelType string `json:"-"`

	// 提供商特定的元数据（用于透传）
	Metadata map[string]any `json:"metadata,omitempty"`
}

// FinishReason 表示模型停止生成的原因。
type FinishReason string

const (
	FinishReasonStop      FinishReason = "stop"
	FinishReasonLength    FinishReason = "length"
	FinishReasonToolCalls FinishReason = "tool_calls"
	FinishReasonError     FinishReason = "error"
)

// TokenUsage 表示令牌消耗统计数据。
type TokenUsage struct {
	// 流式转换时沿用的早期用量仍参与原有结算，但不能当作最终输出数计算速度。
	PartialOutput bool `json:"-"`
	// Anthropic 的普通输入不含缓存读写。仅转换到 OpenAI 响应时合并。
	SeparateCache      bool `json:"-"`
	CacheWrite5mTokens *int `json:"cache_write_5m_tokens,omitempty"`
	CacheWrite1hTokens *int `json:"cache_write_1h_tokens,omitempty"`

	ToolCalls        map[string]int `json:"tool_calls,omitempty"`
	ReasoningTokens  *int           `json:"reasoning_tokens,omitempty"`
	CachedTokens     *int           `json:"cached_tokens,omitempty"`
	CacheWriteTokens *int           `json:"cache_write_tokens,omitempty"`
	PromptTokens     int            `json:"prompt_tokens"`
	CompletionTokens int            `json:"completion_tokens"`
	TotalTokens      int            `json:"total_tokens"`
}

// ChatResponse 表示统一的聊天补全响应。
type ChatResponse struct {
	Status     string          `json:"-"`
	NativeBody json.RawMessage `json:"-"`

	// 此响应的唯一 ID
	ID string `json:"id"`

	// 生成响应的模型标识符
	Model string `json:"model"`

	// 响应内容
	Content []ContentPart `json:"content"`

	// 生成停止的原因
	FinishReason FinishReason `json:"finish_reason,omitempty"`

	// 令牌使用统计数据
	Usage *TokenUsage `json:"usage,omitempty"`

	// 提供商名称 (内部使用)
	Provider string `json:"-"`
}

// ToolCallDelta 中的参数是原始增量，只有同一索引的全部分片拼接后才是完整 JSON。
type ToolCallDelta struct {
	Index     int    `json:"index"`
	ID        string `json:"id,omitempty"`
	Name      string `json:"name,omitempty"`
	Arguments string `json:"arguments"`
}

// StreamDelta 表示流式响应中的单个分块。
type StreamDelta struct {
	// 上游事件进入网关缓冲队列前的时间，不用下游消费分块的间隔推算速度。
	ObservedAt time.Time `json:"-"`
	// 原生 SSE 事件直接写出，额外提取的元数据只用于统计和超时判断。
	NativeFrame   []byte `json:"-"`
	HasOutput     bool   `json:"-"`
	ReasoningOnly bool   `json:"-"` // 原生流纯推理事件，不作为非推理输出的计时边界。
	LeaseLost     bool   `json:"-"`
	FailureReason string `json:"-"`
	TimedOut      bool   `json:"-"`
	ResponseID    string `json:"-"`
	// 原生事件独立于计费所需的统一增量，保留工具、推理及新事件字段。
	EventType string          `json:"-"`
	EventData json.RawMessage `json:"-"`

	// 增量类型
	Type string `json:"type"` // "content", "tool_use", "thinking", "done"

	// 内容增量
	Content   *ContentPart    `json:"content,omitempty"`
	ToolCalls []ToolCallDelta `json:"tool_calls,omitempty"`

	// 最终分块
	FinishReason FinishReason `json:"finish_reason,omitempty"`
	Usage        *TokenUsage  `json:"usage,omitempty"`
}

// IsNative 仅在实际选定的上游协议和客户端入口相同时启用原生转发。
func (r *ChatRequest) IsNative() bool {
	return r.Inbound != nil && r.Inbound.Protocol == r.ChannelType
}

// ScheduleMeta 仅供网关内部使用。身份来自已认证的请求，不能从请求正文绑定。
type ScheduleMeta struct {
	LocalReject     bool              `json:"-"`
	SubscriptionKey string            `json:"-"`
	Limits          ConcurrencyLimits `json:"-"`
	Pricing         *PriceSnapshot    `json:"-"`
	Group           *ProviderGroup    `json:"-"`
	ThreadID        string            `json:"-"`
	SharedKey       string            `json:"-"`
	UserID          int64
	APIKeyID        int64
	Protocol        string
	SessionID       string `json:"-"`
	StickyHit       bool
	CapacitySkips   int
	Failovers       int
	ScheduleMs      int64
}
