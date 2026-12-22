package gateway

import (
	"context"
	"slices"
	"sort"
	"sync"
	"time"

	"golang.org/x/sync/errgroup"
	"golang.org/x/sync/singleflight"

	"ai-gateway/internal/domain"
	"ai-gateway/internal/errs"
)

type modelCatalog struct {
	static []string
	mu     sync.RWMutex
	models []string
	until  time.Time
	fetch  singleflight.Group
}

func (c *modelCatalog) supports(model string) bool {
	ids, ok := c.cached()
	return ok && slices.Contains(ids, model)
}

func (c *modelCatalog) cached() ([]string, bool) {
	if len(c.static) > 0 {
		return c.static, true
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.models, time.Now().Before(c.until)
}

func (n *providerNode) modelIDs(ctx context.Context) []string {
	if ctx.Err() != nil {
		return nil
	}
	c := &n.catalog
	result := c.fetch.DoChan("models", func() (any, error) {
		if ids, valid := c.cached(); valid {
			return ids, nil
		}
		probe, cancel := context.WithTimeout(context.WithoutCancel(ctx), 8*time.Second)
		defer cancel()
		ids, err := n.ListModels(probe)
		ttl := 5 * time.Minute
		if err != nil {
			ids = nil
			ttl = 30 * time.Second
		}
		c.mu.Lock()
		c.models, c.until = ids, time.Now().Add(ttl)
		c.mu.Unlock()
		return ids, nil
	})
	select {
	case <-ctx.Done():
		return nil
	case res := <-result:
		return res.Val.([]string)
	}
}

// 模型探测仅针对获准的渠道，失败或未知不会被视为支持全部模型。
func catalogs(ctx context.Context, nodes []*providerNode) map[*providerNode][]string {
	var wg errgroup.Group
	wg.SetLimit(12)
	var mu sync.Mutex
	out := make(map[*providerNode][]string, len(nodes))
	var missing []*providerNode
	for _, n := range nodes {
		if ids, valid := n.catalog.cached(); valid {
			out[n] = ids
		} else {
			missing = append(missing, n)
		}
	}
	for _, n := range missing {
		if ctx.Err() != nil {
			break
		}
		wg.Go(func() error {
			ids := n.modelIDs(ctx)
			mu.Lock()
			out[n] = ids
			mu.Unlock()
			return nil
		})
	}
	_ = wg.Wait()
	return out
}

func (g *gatewayService) filterInherited(ctx context.Context, plan routePlan, req *domain.ChatRequest) (routePlan, error) {
	if plan.pool == nil || !plan.pool.group.InheritProviders {
		return plan, nil
	}
	probe, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	allowed, err := g.eligible(plan, req, nil)
	if err != nil {
		return plan, err
	}
	models := catalogs(probe, allowed)
	plan.nodes = slices.DeleteFunc(allowed, func(n *providerNode) bool { return !slices.Contains(models[n], plan.model) })
	if ctx.Err() != nil {
		return plan, ctx.Err()
	}
	if len(plan.nodes) == 0 {
		return plan, errs.ErrModelNotFound
	}
	return plan, nil
}

// ListModels 返回管理端全部渠道的模型，复用分组目录的缓存和并行探测。
func (g *gatewayService) ListModels(ctx context.Context) ([]string, error) {
	if err := g.syncVersion(ctx); err != nil {
		return nil, err
	}
	routes := g.routing()
	nodes := make([]*providerNode, 0, len(routes.providers))
	for _, node := range routes.providers {
		nodes = append(nodes, node)
	}
	probe, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	seen := make(map[string]bool)
	names := make([]string, 0)
	for _, models := range catalogs(probe, nodes) {
		for _, name := range models {
			if !seen[name] {
				seen[name] = true
				names = append(names, name)
			}
		}
	}
	sort.Strings(names)
	return names, ctx.Err()
}

type CatalogModel struct {
	Name        string
	ActualModel string
}

type GroupGateway interface {
	GroupCatalog(ctx context.Context, groups ...*domain.ProviderGroup) (map[int64][]CatalogModel, error)
	GroupModels(ctx context.Context, groups ...*domain.ProviderGroup) ([]string, error)
	GroupLoads(ctx context.Context, groups []domain.ProviderGroup) (map[int64]GroupLoad, error)
}

func (g *gatewayService) GroupModels(ctx context.Context, groups ...*domain.ProviderGroup) ([]string, error) {
	catalog, err := g.GroupCatalog(ctx, groups...)
	if err != nil {
		return nil, err
	}
	names := make([]string, 0)
	seen := make(map[string]bool)
	for _, models := range catalog {
		for _, model := range models {
			if !seen[model.Name] {
				seen[model.Name] = true
				names = append(names, model.Name)
			}
		}
	}
	sort.Strings(names)
	return names, nil
}

// GroupCatalog 按真实路由保留每个分组的可用模型和计费目标，别名可以在不同组指向不同目标。
func (g *gatewayService) GroupCatalog(ctx context.Context, groups ...*domain.ProviderGroup) (map[int64][]CatalogModel, error) {
	if len(groups) == 0 {
		return map[int64][]CatalogModel{}, nil
	}
	// 取各授权分组的模型并集时只探测一次，同一个渠道不会按分组重复请求。
	ids := make(map[int64]bool)
	for _, group := range groups {
		if group == nil || !group.Enabled || group.ID <= 0 {
			return nil, errs.ErrForbidden
		}
		for _, id := range group.ProviderIDs {
			ids[id] = true
		}
	}
	if err := g.syncVersion(ctx); err != nil {
		return nil, err
	}
	routes := g.routing()
	var nodes []*providerNode
	for _, n := range routes.providers {
		if ids[n.channelID] {
			nodes = append(nodes, n)
		}
	}
	tables := routes.tables
	probe, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	catalog := catalogs(probe, nodes)
	result := make(map[int64][]CatalogModel, len(groups))
	for _, group := range groups {
		candidates := make(map[string]bool)
		for node, names := range catalog {
			if !group.Contains(node.channelID) {
				continue
			}
			for _, model := range names {
				candidates[model] = true
			}
		}
		for _, scope := range []int64{group.ID, 0} {
			if t := tables[scope]; t != nil {
				for alias := range t.exact {
					candidates[alias] = true
				}
			}
		}
		for model := range candidates {
			if !group.AllowsModel(model) {
				continue
			}
			plan, err := routes.match(group, model)
			if err != nil {
				continue
			}
			for _, n := range plan.nodes {
				if slices.Contains(catalog[n], plan.model) {
					result[group.ID] = append(result[group.ID], CatalogModel{Name: model, ActualModel: plan.model})
					break
				}
			}
		}
		items := result[group.ID]
		sort.Slice(items, func(i, j int) bool { return items[i].Name < items[j].Name })
	}
	return result, ctx.Err()
}
