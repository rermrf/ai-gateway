package modelrate

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"

	"ai-gateway/internal/domain"
	"ai-gateway/internal/errs"
	"ai-gateway/internal/pkg/logger"
)

// CatalogPrice 包含文本基础价与上下文阶梯价，单位为美元 / 百万 Token。
type CatalogPrice struct {
	ProviderID        string            `json:"providerId"`
	Provider          string            `json:"provider"`
	ModelID           string            `json:"modelId"`
	Name              string            `json:"name"`
	CacheReadPrice    *float64          `json:"cacheReadPrice,omitempty"`
	CacheWrite5mPrice *float64          `json:"cacheWrite5mPrice,omitempty"`
	CacheWrite1hPrice *float64          `json:"cacheWrite1hPrice,omitempty"`
	Input             float64           `json:"input"`
	Output            float64           `json:"output"`
	Tiers             []domain.RateTier `json:"tiers,omitempty"`
	Tiered            bool              `json:"tiered,omitempty"`
	Deprecated        bool              `json:"deprecated,omitempty"`
}

// Catalog 仅在管理员请求时读取公开目录，不携带本地的密钥、模型或渠道信息。
func (s *service) Catalog(ctx context.Context) ([]CatalogPrice, error) {
	var client *http.Client
	if s.proxyMgr != nil {
		client = s.proxyMgr.GlobalClient(15*time.Second, true)
	} else {
		client = &http.Client{
			Timeout:       15 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		}
	}
	entries, err := loadCatalog(ctx, client)
	if err != nil {
		s.logger.Warn("failed to load models.dev pricing", logger.Error(err))
		return nil, errs.New(errs.CodeProviderUnavailable, "无法获取 models.dev 定价，请稍后重试或手动输入")
	}
	return entries, nil
}

func loadCatalog(ctx context.Context, client *http.Client) ([]CatalogPrice, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://models.dev/api.json", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("models.dev status %d", resp.StatusCode)
	}
	const maxSize = 32 << 20
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxSize+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxSize {
		return nil, errors.New("models.dev catalog too large")
	}
	return parseCatalog(data)
}

type catalogTier struct {
	Tier struct {
		Type string `json:"type"`
		Size int    `json:"size"`
	} `json:"tier"`
	CacheReadPrice    *float64 `json:"cache_read"`
	CacheWrite5mPrice *float64 `json:"cache_write"`
	CacheWrite1hPrice *float64 `json:"cache_write_1h"`
	Input             *float64 `json:"input"`
	Output            *float64 `json:"output"`
}

func catalogTiers(rows []catalogTier, legacy *catalogTier) ([]domain.RateTier, error) {
	// 兼容字段可能重复给出首档价格，但真实阈值并不一定是 200K。
	if len(rows) == 0 && legacy != nil {
		legacy.Tier.Type = "context"
		legacy.Tier.Size = 200000
		rows = []catalogTier{*legacy}
	}
	var tiers []domain.RateTier
	for _, row := range rows {
		if row.Tier.Type != "context" || row.Input == nil || row.Output == nil {
			return nil, errors.New("incomplete context tier")
		}
		tiers = append(tiers, domain.RateTier{AboveTokens: row.Tier.Size, CacheReadPrice: row.CacheReadPrice, CacheWrite5mPrice: row.CacheWrite5mPrice, CacheWrite1hPrice: row.CacheWrite1hPrice, PromptPrice: *row.Input, CompletionPrice: *row.Output})
	}
	return tiers, normalizeTiers(tiers)
}

func parseCatalog(data []byte) ([]CatalogPrice, error) {
	var providers map[string]struct {
		Name   string `json:"name"`
		Models map[string]struct {
			Name       string `json:"name"`
			Status     string `json:"status"`
			Modalities struct {
				Output []string `json:"output"`
			} `json:"modalities"`
			Cost json.RawMessage `json:"cost"`
		} `json:"models"`
	}
	if err := json.Unmarshal(data, &providers); err != nil {
		return nil, err
	}
	var prices []CatalogPrice
	for providerID, p := range providers {
		for id, m := range p.Models {
			if strings.TrimSpace(id) == "" || (len(m.Modalities.Output) > 0 && !slices.Contains(m.Modalities.Output, "text")) {
				continue
			}
			var cost struct {
				CacheReadPrice    *float64      `json:"cache_read"`
				CacheWrite5mPrice *float64      `json:"cache_write"`
				CacheWrite1hPrice *float64      `json:"cache_write_1h"`
				Input             *float64      `json:"input"`
				Output            *float64      `json:"output"`
				Tiers             []catalogTier `json:"tiers"`
				LongContext       *catalogTier  `json:"context_over_200k"`
			}
			// 明确的零价与缺失报价必须区分，单条异常不影响其他模型。
			if json.Unmarshal(m.Cost, &cost) != nil || cost.Input == nil || cost.Output == nil || !validPrice(*cost.Input) || !validPrice(*cost.Output) || !validCachePrices(cost.CacheReadPrice, cost.CacheWrite5mPrice, cost.CacheWrite1hPrice) {
				continue
			}
			tiers, err := catalogTiers(cost.Tiers, cost.LongContext)
			if err != nil {
				continue
			}
			prices = append(prices, CatalogPrice{
				ProviderID: providerID, Provider: p.Name, ModelID: id, Name: m.Name,
				CacheReadPrice: cost.CacheReadPrice, CacheWrite5mPrice: cost.CacheWrite5mPrice, CacheWrite1hPrice: cost.CacheWrite1hPrice, Input: *cost.Input, Output: *cost.Output,
				Tiers: tiers, Tiered: len(tiers) > 0,
				Deprecated: m.Status == "deprecated",
			})
		}
	}
	if len(prices) == 0 {
		return nil, errors.New("no usable prices in models.dev catalog")
	}
	slices.SortFunc(prices, func(a, b CatalogPrice) int {
		if a.ProviderID != b.ProviderID {
			return strings.Compare(a.ProviderID, b.ProviderID)
		}
		return strings.Compare(a.ModelID, b.ModelID)
	})
	return prices, nil
}
