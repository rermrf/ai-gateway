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
	subscription *subscriptionCatalog
	authScope    string
	static       []string
	mu           sync.RWMutex
	models       []string
	until        time.Time
	fetch        singleflight.Group
}

func (c *modelCatalog) supports(model string) bool {
	ids, ok := c.cached()
	return ok && slices.Contains(ids, model)
}

func (c *modelCatalog) cached() ([]string, bool) {
	if c.subscription != nil {
		s, ids := c.subscription.available(c.static, c.authScope)
		return ids, (len(c.static) > 0 && s.Failure != "auth") || directoryFresh(s, time.Now())
	}
	if len(c.static) > 0 {
		return c.static, true
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.models, time.Now().Before(c.until)
}

// 从未获取过目录或快照已经过期时，目录不可读并不能证明模型不存在。
func (c *modelCatalog) unavailable() bool {
	if c.subscription == nil {
		return false
	}
	s := directoryForBinding(c.subscription.read(), c.authScope)
	return s.Failure == "auth" || (len(c.static) == 0 && s.Failure != "" && !time.Now().Before(s.SyncedAt.Add(domain.ModelDirectoryRetention)))
}

func (n *providerNode) modelIDs(ctx context.Context) []string {
	if ctx.Err() != nil {
		return nil
	}
	c := &n.catalog
	if sub := c.subscription; sub != nil {
		if ids, valid := c.cached(); valid {
			return ids
		} else if len(ids) > 0 {
			// 已有可用快照时不阻塞本轮推理。
			sub.refresh(ctx, n, false)
			return ids
		}
		_ = sub.load(ctx, n, false)
		ids, _ := c.cached()
		return ids
	}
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
		if c := n.catalog.subscription; c != nil {
			if _, isolated, _ := c.g.health.status(n.channelID); isolated {
				continue
			}
		}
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

// resolveRoute 对所有路由按实际的上游模型过滤，准入和故障转移只使用过滤后的候选。
func (g *gatewayService) resolveRoute(ctx context.Context, req *domain.ChatRequest) (routePlan, error) {
	plan, err := g.routePlan(req)
	if err != nil {
		return plan, err
	}
	// 不引用历史的输入计数可以省略模型。指定了模型或续接历史时仍校验实际模型。
	if req.ResponseOperation == domain.CountResponseTokens && req.Previous == nil && plan.model == "" {
		return plan, nil
	}
	// 候选切片由本次路由独占。固定模型和有效缓存都只需在内存中检查。
	missing := false
	unknown := false
	plan.nodes = slices.DeleteFunc(plan.nodes, func(n *providerNode) bool {
		ids, valid := n.catalog.cached()
		if !valid {
			missing = true
			return false
		}
		if len(ids) == 0 && n.catalog.unavailable() {
			unknown = true
		}
		return !slices.Contains(ids, plan.model)
	})
	if missing {
		// 禁止探测不符合客户端策略或已隔离的渠道。
		allowed, err := g.eligible(plan, req, nil)
		if err != nil {
			return plan, err
		}
		probe, cancel := context.WithTimeout(ctx, 8*time.Second)
		defer cancel()
		models := catalogs(probe, allowed)
		plan.nodes = slices.DeleteFunc(allowed, func(n *providerNode) bool {
			if len(models[n]) == 0 && (n.catalog.unavailable() || (probe.Err() != nil && n.catalog.subscription != nil)) {
				unknown = true
			}
			return !slices.Contains(models[n], plan.model)
		})
	}
	if ctx.Err() != nil {
		return plan, ctx.Err()
	}
	if len(plan.nodes) == 0 {
		if unknown {
			return plan, errs.ErrProviderUnavailable
		}
		return plan, errs.ErrModelNotFound
	}
	// 类型默认路由只选一个支持该模型的目标，不跨渠道转移。
	if plan.pool == nil && !plan.prefix {
		plan.nodes = plan.nodes[:1]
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
	Metadata    *domain.SubscriptionModel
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
					entry := CatalogModel{Name: model, ActualModel: plan.model}
					if sub := n.catalog.subscription; sub != nil {
						if m, ok := sub.metadataFor(plan.model); ok {
							// 只有公开 ID 可以进入客户端目录，别名不能泄漏实际路由目标。
							if model != m.ID {
								m.DisplayName = model
							}
							m.ID = model
							entry.Metadata = &m
						}
					}
					result[group.ID] = append(result[group.ID], entry)
					break
				}
			}
		}
		items := result[group.ID]
		sort.Slice(items, func(i, j int) bool { return items[i].Name < items[j].Name })
	}
	return result, ctx.Err()
}
