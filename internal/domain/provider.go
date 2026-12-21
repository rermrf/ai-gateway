package domain

import "time"

// OpenAIProtocol 选择 OpenAI 渠道实际调用的接口。空值与 auto 均保留客户端原协议。
const (
	ProtocolAuto      = "auto"
	ProtocolChat      = "chat_completions"
	ProtocolResponses = "responses"
)

// Provider 提供商领域实体。
type Provider struct {
	ID             int64     `json:"id"`
	Name           string    `json:"name"`
	Type           string    `json:"type"` // openai, anthropic
	OpenAIProtocol string    `json:"openaiProtocol,omitempty"`
	APIKey         string    `json:"apiKey"`
	BaseURL        string    `json:"baseURL"`
	Models         []string  `json:"models"` // 支持的模型列表
	TimeoutMs      int       `json:"timeoutMs"`
	IsDefault      bool      `json:"isDefault"`
	Enabled        bool      `json:"enabled"`
	CreatedAt      time.Time `json:"createdAt"`
	UpdatedAt      time.Time `json:"updatedAt"`
}
