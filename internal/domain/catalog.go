package domain

// 个人目录仅返回授权组和可请求的名称。真实路由目标仅用于后台配置费率。
type CatalogGroup struct {
	AccessMode      string        `json:"accessMode"`
	PriceMultiplier float64       `json:"priceMultiplier"`
	ID              int64         `json:"id"`
	Name            string        `json:"name"`
	IsDefault       bool          `json:"isDefault"`
	Models          []CatalogItem `json:"models"`
}

type CatalogItem struct {
	BasePrice   *CatalogPrice `json:"basePrice,omitempty"`
	ModelName   string        `json:"modelName"`
	ActualModel string        `json:"actualModel,omitempty"`
	Price       *CatalogPrice `json:"price,omitempty"`
}

type CatalogPrice struct {
	CacheReadPrice    *float64   `json:"cacheReadPrice,omitempty"`
	CacheWrite5mPrice *float64   `json:"cacheWrite5mPrice,omitempty"`
	CacheWrite1hPrice *float64   `json:"cacheWrite1hPrice,omitempty"`
	PromptPrice       float64    `json:"promptPrice"`
	CompletionPrice   float64    `json:"completionPrice"`
	Tiers             []RateTier `json:"tiers,omitempty"`
}

// ModelWithPricing 模型及定价信息。
type ModelWithPricing struct {
	ProviderGroupID   int64      `json:"providerGroupId,omitempty"`
	PriceMultiplier   float64    `json:"priceMultiplier,omitempty"`
	Tiers             []RateTier `json:"tiers"`
	ModelName         string     `json:"modelName"` // 模型名称
	CacheReadPrice    *float64   `json:"cacheReadPrice,omitempty"`
	CacheWrite5mPrice *float64   `json:"cacheWrite5mPrice,omitempty"`
	CacheWrite1hPrice *float64   `json:"cacheWrite1hPrice,omitempty"`
	PromptPrice       float64    `json:"promptPrice"`     // 输入价格（每 1M tokens）
	CompletionPrice   float64    `json:"completionPrice"` // 输出价格（每 1M tokens）
}
