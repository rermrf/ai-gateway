// Package catalog 根据分组授权和实际路由生成模型目录与用户报价。
package catalog

import (
	"context"
	"slices"
	"sort"

	"ai-gateway/internal/domain"
	"ai-gateway/internal/errs"
	"ai-gateway/internal/pkg/logger"
	"ai-gateway/internal/service/gateway"
	"ai-gateway/internal/service/modelrate"
	"ai-gateway/internal/service/providergroup"
)

type Service interface {
	Models(ctx context.Context, uid, groupID int64) ([]string, error)
	Quotes(ctx context.Context, uid, groupID int64) ([]domain.CatalogGroup, bool, error)
	Prices(ctx context.Context, uid, groupID int64) ([]domain.ModelWithPricing, error)
	Admin(ctx context.Context) ([]domain.CatalogGroup, error)
}

type service struct {
	groups providergroup.Service
	gw     gateway.GroupGateway
	rates  modelrate.Service
	logger logger.Logger
}

func NewService(groups providergroup.Service, gw gateway.GatewayService, rates modelrate.Service, l logger.Logger) Service {
	directory, _ := gw.(gateway.GroupGateway)
	return &service{groups: groups, gw: directory, rates: rates, logger: l.With(logger.String("service", "catalog"))}
}

func (s *service) authorized(ctx context.Context, uid, groupID int64) ([]domain.ProviderGroup, error) {
	if s.gw == nil {
		return nil, errs.ErrSchedulerUnavailable
	}
	if groupID == 0 {
		return s.groups.Available(ctx, uid)
	}
	group, err := s.groups.Authorized(ctx, uid, groupID)
	if err != nil {
		return nil, err
	}
	return []domain.ProviderGroup{*group}, nil
}

func (s *service) Models(ctx context.Context, uid, groupID int64) ([]string, error) {
	groups, err := s.authorized(ctx, uid, groupID)
	if err != nil {
		return nil, err
	}
	return s.gw.GroupModels(ctx, enabledGroups(groups)...)
}

func (s *service) Quotes(ctx context.Context, uid, groupID int64) ([]domain.CatalogGroup, bool, error) {
	groups, err := s.authorized(ctx, uid, groupID)
	if err != nil {
		return nil, false, err
	}
	var rates []domain.ModelRate
	if len(groups) > 0 {
		rates, err = s.rates.List(ctx)
		if err != nil {
			s.logger.Warn("cannot read catalog prices", logger.Error(err))
			rates = nil
		}
		rates = slices.DeleteFunc(slices.Clone(rates), func(r domain.ModelRate) bool { return !r.Enabled })
	}
	items, catalogErr := s.project(ctx, groups, func(m gateway.CatalogModel, multiplier float64) domain.CatalogItem {
		item := domain.CatalogItem{ModelName: m.Name}
		if rate := modelrate.Match(rates, m.ActualModel); rate.Enabled {
			item.BasePrice = catalogPrice(rate)
			item.Price = catalogPrice(rate.EffectiveRate(multiplier))
		}
		return item
	})
	return items, err != nil, catalogErr
}

func (s *service) Admin(ctx context.Context) ([]domain.CatalogGroup, error) {
	groups, err := s.groups.Memberships(ctx)
	if err != nil {
		return nil, err
	}
	return s.project(ctx, groups, func(m gateway.CatalogModel, _ float64) domain.CatalogItem {
		return domain.CatalogItem{ModelName: m.Name, ActualModel: m.ActualModel}
	})
}

func enabledGroups(groups []domain.ProviderGroup) []*domain.ProviderGroup {
	enabled := make([]*domain.ProviderGroup, 0, len(groups))
	for i := range groups {
		if groups[i].Enabled {
			enabled = append(enabled, &groups[i])
		}
	}
	return enabled
}

func (s *service) project(ctx context.Context, groups []domain.ProviderGroup, project func(gateway.CatalogModel, float64) domain.CatalogItem) ([]domain.CatalogGroup, error) {
	if s.gw == nil {
		return nil, errs.ErrSchedulerUnavailable
	}
	enabled := enabledGroups(groups)
	models, err := s.gw.GroupCatalog(ctx, enabled...)
	if err != nil {
		return nil, err
	}
	result := make([]domain.CatalogGroup, 0, len(enabled))
	for _, group := range enabled {
		out := domain.CatalogGroup{
			ID:              group.ID,
			Name:            group.Name,
			AccessMode:      group.AccessMode,
			PriceMultiplier: group.PriceMultiplier,
			IsDefault:       group.IsDefault,
			Models:          make([]domain.CatalogItem, 0, len(models[group.ID])),
		}
		for _, m := range models[group.ID] {
			out.Models = append(out.Models, project(m, group.PriceMultiplier))
		}
		result = append(result, out)
	}
	return result, nil
}

// 旧接口保留按名称去重的列表。未选组时优先使用获授权的默认组，否则使用首个可用组。
// 每行都标出报价对应的组。跨组比较使用 model-catalog。
func (s *service) Prices(ctx context.Context, uid, groupID int64) ([]domain.ModelWithPricing, error) {
	items, unavailable, err := s.Quotes(ctx, uid, groupID)
	if err != nil {
		return nil, err
	}
	if unavailable {
		return nil, errs.New(errs.CodeInternalError, "暂时无法获取模型价格")
	}
	result := make([]domain.ModelWithPricing, 0)
	seen := make(map[string]bool)
	for _, g := range items {
		for _, item := range g.Models {
			if seen[item.ModelName] {
				continue
			}
			seen[item.ModelName] = true
			row := domain.ModelWithPricing{ModelName: item.ModelName, ProviderGroupID: g.ID, PriceMultiplier: g.PriceMultiplier}
			if p := item.Price; p != nil {
				row.CacheReadPrice = p.CacheReadPrice
				row.CacheWrite5mPrice, row.CacheWrite1hPrice = p.CacheWrite5mPrice, p.CacheWrite1hPrice
				row.Tiers, row.PromptPrice, row.CompletionPrice = p.Tiers, p.PromptPrice, p.CompletionPrice
			}
			result = append(result, row)
		}
	}
	sort.Slice(result, func(i, j int) bool { return result[i].ModelName < result[j].ModelName })
	return result, nil
}

func catalogPrice(rate domain.ModelRate) *domain.CatalogPrice {
	return &domain.CatalogPrice{
		PromptPrice: rate.PromptPrice, CompletionPrice: rate.CompletionPrice, Tiers: rate.Tiers,
		CacheReadPrice: rate.CacheReadPrice, CacheWrite5mPrice: rate.CacheWrite5mPrice, CacheWrite1hPrice: rate.CacheWrite1hPrice,
	}
}
