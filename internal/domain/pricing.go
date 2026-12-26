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
	CostMultiplier  *float64 `json:"costMultiplier,omitempty"`
	SubscriptionKey string   `json:"subscriptionKey,omitempty"`

	Multiplier        float64            `json:"multiplier"`
	CacheReadPrice    *float64           `json:"cacheReadPrice,omitempty"`
	CacheWrite5mPrice *float64           `json:"cacheWrite5mPrice,omitempty"`
	CacheWrite1hPrice *float64           `json:"cacheWrite1hPrice,omitempty"`
	PromptPrice       float64            `json:"promptPrice"`
	CompletionPrice   float64            `json:"completionPrice"`
	Tiers             []RateTier         `json:"tiers,omitempty"`
	ToolPrices        map[string]float64 `json:"toolPrices,omitempty"`
}

func ValidPriceMultiplier(m float64) bool {
	return m >= 0.000001 && m <= 100 && math.Round(m*1e6)/1e6 == m
}

func copyPrice(price *float64) *float64 {
	if price == nil {
		return nil
	}
	v := *price
	return &v
}

func NewPriceSnapshot(rate ModelRate, multiplier float64, tools map[string]float64) *PriceSnapshot {
	tiers := slices.Clone(rate.Tiers)
	for i := range tiers {
		tiers[i].CacheReadPrice = copyPrice(tiers[i].CacheReadPrice)
		tiers[i].CacheWrite5mPrice = copyPrice(tiers[i].CacheWrite5mPrice)
		tiers[i].CacheWrite1hPrice = copyPrice(tiers[i].CacheWrite1hPrice)
	}
	return &PriceSnapshot{
		CacheReadPrice:    copyPrice(rate.CacheReadPrice),
		CacheWrite5mPrice: copyPrice(rate.CacheWrite5mPrice),
		CacheWrite1hPrice: copyPrice(rate.CacheWrite1hPrice),
		Multiplier:        multiplier, PromptPrice: rate.PromptPrice, CompletionPrice: rate.CompletionPrice,
		Tiers: tiers, ToolPrices: maps.Clone(tools),
	}
}

// EffectiveRate 返回每百万 Token 的分组单价。保留单价的完整精度，结算时才取整。
func (r ModelRate) EffectiveRate(multiplier float64) ModelRate {
	m := decimal.NewFromFloat(multiplier)
	scale := func(v float64) float64 { return decimal.NewFromFloat(v).Mul(m).InexactFloat64() }
	scaleOptional := func(price *float64) *float64 {
		if price == nil {
			return nil
		}
		v := scale(*price)
		return &v
	}
	r.CacheReadPrice = scaleOptional(r.CacheReadPrice)
	r.CacheWrite5mPrice = scaleOptional(r.CacheWrite5mPrice)
	r.CacheWrite1hPrice = scaleOptional(r.CacheWrite1hPrice)
	r.PromptPrice, r.CompletionPrice = scale(r.PromptPrice), scale(r.CompletionPrice)
	r.Tiers = slices.Clone(r.Tiers)
	for i, tier := range r.Tiers {
		r.Tiers[i].CacheReadPrice = scaleOptional(tier.CacheReadPrice)
		r.Tiers[i].CacheWrite5mPrice = scaleOptional(tier.CacheWrite5mPrice)
		r.Tiers[i].CacheWrite1hPrice = scaleOptional(tier.CacheWrite1hPrice)
		r.Tiers[i].PromptPrice = scale(tier.PromptPrice)
		r.Tiers[i].CompletionPrice = scale(tier.CompletionPrice)
	}
	return r
}

func tokenAmount(tokens int, unitPrice float64) decimal.Decimal {
	return decimal.NewFromInt(int64(tokens)).Mul(decimal.NewFromFloat(unitPrice)).Shift(-6)
}

// Apply 按当次报价分别计算普通输入、缓存读写和输出费用。倍率仅作用于模型费用，工具按次计费。
func (p *PriceSnapshot) Apply(log *UsageLog, contextTokens int) error {
	if !ValidPriceMultiplier(p.Multiplier) || log.InputTokens < 0 || log.OutputTokens < 0 {
		return errs.ErrInvalidParameter
	}
	rate := ModelRate{
		PromptPrice: p.PromptPrice, CompletionPrice: p.CompletionPrice, Tiers: p.Tiers,
		CacheReadPrice: p.CacheReadPrice, CacheWrite5mPrice: p.CacheWrite5mPrice, CacheWrite1hPrice: p.CacheWrite1hPrice,
	}
	tier := rate.PriceFor(contextTokens)
	if tier.PromptPrice < 0 || tier.CompletionPrice < 0 {
		return errs.ErrInvalidParameter
	}
	// 旧报价不拆分缓存。读取量缺失或越界时保持原始计费输入，避免错误折扣。
	ordinary := log.InputTokens
	readCost := decimal.Zero
	log.CacheReadUnitPrice, log.CacheReadCost = nil, nil
	if price := tier.CacheReadPrice; price != nil {
		if *price < 0 || math.IsNaN(*price) || math.IsInf(*price, 0) {
			return errs.ErrInvalidParameter
		}
		if stats := log.CacheStats(); stats.CacheSamples > 0 {
			read := int(stats.CacheReadTokens)
			if log.Provider != ProtocolAnthropic {
				ordinary -= read
			}
			readCost = tokenAmount(read, *price)
			amount := readCost.InexactFloat64()
			log.CacheReadUnitPrice, log.CacheReadCost = copyPrice(price), &amount
		}
	}
	input := tokenAmount(ordinary, tier.PromptPrice)
	output := tokenAmount(log.OutputTokens, tier.CompletionPrice)
	writeCost, err := tier.cacheWriteCost(log)
	if err != nil {
		return err
	}
	base := input.Add(readCost).Add(writeCost).Add(output)
	tools := decimal.Zero
	for name, count := range log.ToolCalls {
		if count < 0 || p.ToolPrices[name] < 0 {
			return errs.ErrInvalidParameter
		}
		tools = tools.Add(decimal.NewFromFloat(p.ToolPrices[name]).Mul(decimal.NewFromInt(int64(count))))
	}
	// 渠道采购报价只用于管理员估算成本，不改变用户扣款和工具费。
	log.UpstreamCost = nil
	if m := p.CostMultiplier; m != nil && (*m == 0 || ValidPriceMultiplier(*m)) {
		cost := base.Mul(decimal.NewFromFloat(*m)).Add(tools).Round(8).InexactFloat64()
		log.UpstreamCost = &cost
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

// ClaudeWriteSplit 以总量为上限，只有明确上报且一致的 1h 明细才按长缓存计费。
// 无时长或冲突部分按默认 5m 计价。原始明细仍保留在审计中。
func (log *UsageLog) ClaudeWriteSplit() (int, int) {
	if log.Provider != ProtocolAnthropic || log.CacheWriteTokens == nil || *log.CacheWriteTokens <= 0 {
		return 0, 0
	}
	total := *log.CacheWriteTokens
	if log.CacheWrite1hTokens == nil {
		return total, 0
	}
	long := *log.CacheWrite1hTokens
	if long < 0 || long > total || (log.CacheWrite5mTokens != nil && (*log.CacheWrite5mTokens < 0 || *log.CacheWrite5mTokens > total-long)) {
		return total, 0
	}
	return total - long, long
}

func (tier RateTier) cacheWriteCost(log *UsageLog) (decimal.Decimal, error) {
	log.CacheWrite5mCost, log.CacheWrite1hCost = nil, nil
	log.CacheWrite5mUnitPrice, log.CacheWrite1hUnitPrice = nil, nil
	short, long := log.ClaudeWriteSplit()
	total := decimal.Zero
	for _, row := range []struct {
		count      int
		price      *float64
		unit, cost **float64
	}{
		{short, tier.CacheWrite5mPrice, &log.CacheWrite5mUnitPrice, &log.CacheWrite5mCost},
		{long, tier.CacheWrite1hPrice, &log.CacheWrite1hUnitPrice, &log.CacheWrite1hCost},
	} {
		if row.count == 0 || row.price == nil {
			continue
		}
		if *row.price < 0 || math.IsNaN(*row.price) || math.IsInf(*row.price, 0) {
			return decimal.Zero, errs.ErrInvalidParameter
		}
		cost := tokenAmount(row.count, *row.price)
		amount := cost.InexactFloat64()
		*row.unit, *row.cost = copyPrice(row.price), &amount
		total = total.Add(cost)
	}
	return total, nil
}
