package domain

import (
	"maps"
	"math"
	"slices"

	"github.com/shopspring/decimal"

	"ai-gateway/internal/errs"
)

// PriceSnapshot 保存上游请求发出前的报价。只在最终用量确定后选择上下文档位。
type PriceSnapshot struct {
	Multiplier      float64            `json:"multiplier"`
	PromptPrice     float64            `json:"promptPrice"`
	CompletionPrice float64            `json:"completionPrice"`
	Tiers           []RateTier         `json:"tiers,omitempty"`
	ToolPrices      map[string]float64 `json:"toolPrices,omitempty"`
}

func ValidPriceMultiplier(m float64) bool {
	return m >= 0.000001 && m <= 100 && math.Round(m*1e6)/1e6 == m
}

func NewPriceSnapshot(rate ModelRate, multiplier float64, tools map[string]float64) *PriceSnapshot {
	return &PriceSnapshot{
		Multiplier: multiplier, PromptPrice: rate.PromptPrice, CompletionPrice: rate.CompletionPrice,
		Tiers: slices.Clone(rate.Tiers), ToolPrices: maps.Clone(tools),
	}
}

// EffectiveRate 返回每百万 Token 的分组单价。保留单价的完整精度，结算时才取整。
func (r ModelRate) EffectiveRate(multiplier float64) ModelRate {
	m := decimal.NewFromFloat(multiplier)
	scale := func(v float64) float64 { return decimal.NewFromFloat(v).Mul(m).InexactFloat64() }
	r.PromptPrice, r.CompletionPrice = scale(r.PromptPrice), scale(r.CompletionPrice)
	r.Tiers = slices.Clone(r.Tiers)
	for i, tier := range r.Tiers {
		r.Tiers[i].PromptPrice = scale(tier.PromptPrice)
		r.Tiers[i].CompletionPrice = scale(tier.CompletionPrice)
	}
	return r
}

func tokenAmount(tokens int, unitPrice float64) decimal.Decimal {
	return decimal.NewFromInt(int64(tokens)).Mul(decimal.NewFromFloat(unitPrice)).Shift(-6)
}

// Apply 按基础单价分别计算原始输入和输出费用。倍率仅作用于模型费用，工具按次计费。
func (p *PriceSnapshot) Apply(log *UsageLog, contextTokens int) error {
	if !ValidPriceMultiplier(p.Multiplier) || log.InputTokens < 0 || log.OutputTokens < 0 {
		return errs.ErrInvalidParameter
	}
	rate := ModelRate{PromptPrice: p.PromptPrice, CompletionPrice: p.CompletionPrice, Tiers: p.Tiers}
	tier := rate.PriceFor(contextTokens)
	if tier.PromptPrice < 0 || tier.CompletionPrice < 0 {
		return errs.ErrInvalidParameter
	}
	input := tokenAmount(log.InputTokens, tier.PromptPrice)
	output := tokenAmount(log.OutputTokens, tier.CompletionPrice)
	base := input.Add(output)
	tools := decimal.Zero
	for name, count := range log.ToolCalls {
		if count < 0 || p.ToolPrices[name] < 0 {
			return errs.ErrInvalidParameter
		}
		tools = tools.Add(decimal.NewFromFloat(p.ToolPrices[name]).Mul(decimal.NewFromInt(int64(count))))
	}
	total := base.Mul(decimal.NewFromFloat(p.Multiplier)).Add(tools).Round(8)
	inputCost, outputCost, baseCost := input.InexactFloat64(), output.InexactFloat64(), base.InexactFloat64()
	cost := total.InexactFloat64()
	log.InputUnitPrice, log.OutputUnitPrice = &tier.PromptPrice, &tier.CompletionPrice
	log.InputCost, log.OutputCost = &inputCost, &outputCost
	log.BaseCost, log.PriceMultiplier, log.Cost = &baseCost, &p.Multiplier, &cost
	log.TierAboveTokens = &tier.AboveTokens
	if len(log.ToolCalls) > 0 {
		toolCost := tools.InexactFloat64()
		log.ToolCost = &toolCost
	}
	return nil
}
