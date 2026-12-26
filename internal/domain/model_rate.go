package domain

import "time"

// ModelRate 模型费率配置
type ModelRate struct {
	Tiers             []RateTier `json:"tiers"`
	ID                int64      `json:"id"`
	ModelPattern      string     `json:"modelPattern"` // 模型匹配模式，支持通配符
	CacheReadPrice    *float64   `json:"cacheReadPrice,omitempty"`
	CacheWrite5mPrice *float64   `json:"cacheWrite5mPrice,omitempty"`
	CacheWrite1hPrice *float64   `json:"cacheWrite1hPrice,omitempty"`
	PromptPrice       float64    `json:"promptPrice"`     // 输入价格（每 1M tokens）
	CompletionPrice   float64    `json:"completionPrice"` // 输出价格（每 1M tokens）
	Enabled           bool       `json:"enabled"`
	CreatedAt         time.Time  `json:"createdAt"`
	UpdatedAt         time.Time  `json:"updatedAt"`
}

// RateTier 当单次请求的输入上下文严格超过阈值时，整次请求使用该档单价。
type RateTier struct {
	AboveTokens       int      `json:"aboveTokens"`
	CacheReadPrice    *float64 `json:"cacheReadPrice,omitempty"`
	CacheWrite5mPrice *float64 `json:"cacheWrite5mPrice,omitempty"`
	CacheWrite1hPrice *float64 `json:"cacheWrite1hPrice,omitempty"`
	PromptPrice       float64  `json:"promptPrice"`
	CompletionPrice   float64  `json:"completionPrice"`
}

// PriceFor 选择超过的最高阈值，0 代表基础价。
func (r ModelRate) PriceFor(contextTokens int) RateTier {
	price := RateTier{CacheReadPrice: r.CacheReadPrice, PromptPrice: r.PromptPrice, CompletionPrice: r.CompletionPrice}
	for _, tier := range r.Tiers {
		if contextTokens > tier.AboveTokens && tier.AboveTokens > price.AboveTokens {
			price = tier
		}
	}
	if price.CacheReadPrice == nil {
		price.CacheReadPrice = r.CacheReadPrice
	}
	if price.CacheWrite5mPrice == nil {
		price.CacheWrite5mPrice = r.CacheWrite5mPrice
	}
	if price.CacheWrite1hPrice == nil {
		price.CacheWrite1hPrice = r.CacheWrite1hPrice
	}
	return price
}
