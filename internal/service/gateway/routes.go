package gateway

import (
	"slices"
	"sort"
	"strings"

	"ai-gateway/internal/domain"
	"ai-gateway/internal/errs"
)

type modelRoute struct {
	provider string
	actual   string
}

// 重载只替换整张表。一次模型探测和随后的路由匹配必须使用同一份配置。
type routingSnapshot struct {
	providers    map[string]*providerNode
	tables       map[int64]*routeTable
	typeDefaults map[string]string
}

func (g *gatewayService) routing() routingSnapshot {
	g.mu.RLock()
	defer g.mu.RUnlock()
	return routingSnapshot{providers: g.providers, tables: g.tables, typeDefaults: g.typeDefaults}
}

type routeTable struct {
	exact  map[string]modelRoute
	prefix []prefixRouteEntry
	pools  map[string]*pool
}

func tableFor(tables map[int64]*routeTable, id int64) *routeTable {
	if tables[id] == nil {
		tables[id] = &routeTable{exact: make(map[string]modelRoute), pools: make(map[string]*pool)}
	}
	return tables[id]
}

func (t *routeTable) matchPool(model string) *pool {
	if p := t.pools[model]; p != nil {
		return p
	}
	var p *pool
	best := -1
	for pattern, candidate := range t.pools {
		if prefix, ok := strings.CutSuffix(pattern, "*"); ok && len(prefix) > best && strings.HasPrefix(model, prefix) {
			p, best = candidate, len(prefix)
		}
	}
	return p
}

// routePlan 先在分组内匹配规则，再考虑全局规则。任何路径都不能扩大成员范围。
func (g *gatewayService) routePlan(req *domain.ChatRequest) (routePlan, error) {
	group := req.Scheduling.Group
	model := req.Model
	var id int64
	if group != nil {
		if !group.AllowsModel(model) {
			return routePlan{}, errs.ErrForbidden
		}
		id = group.ID
	}
	if req.Previous != nil {
		if group != nil && (req.Previous.ProviderGroupID != id || !group.Contains(req.Previous.ChannelID)) {
			return routePlan{}, errs.ErrForbidden
		}
		n, err := g.responseNode(*req.Previous)
		if err != nil {
			return routePlan{}, err
		}
		return routePlan{model: req.Previous.ActualModel, nodes: []*providerNode{n}}, nil
	}
	return g.routing().match(group, model)
}

func (g routingSnapshot) match(group *domain.ProviderGroup, model string) (routePlan, error) {
	allowed := func(n *providerNode) bool { return n != nil && (group == nil || group.Contains(n.channelID)) }
	scopes := []int64{0}
	if group != nil {
		scopes = []int64{group.ID, 0}
	}
	for _, scope := range scopes {
		t := g.tables[scope]
		if t == nil {
			continue
		}
		if route, ok := t.exact[model]; ok {
			n := g.providers[route.provider]
			if !allowed(n) {
				return routePlan{}, errs.ErrProviderNotFound
			}
			actual := route.actual
			if actual == "" {
				actual = model
			}
			return routePlan{model: actual, nodes: []*providerNode{n}}, nil
		}
		if p := t.matchPool(model); p != nil {
			nodes := make([]*providerNode, 0, len(p.balancer.Nodes()))
			for _, n := range p.balancer.Nodes() {
				if allowed(n) {
					nodes = append(nodes, n)
				}
			}
			if len(nodes) == 0 {
				return routePlan{}, errs.ErrProviderUnavailable
			}
			return routePlan{model: model, nodes: nodes, pool: p}, nil
		}
		var nodes []*providerNode
		matched := false
		seen := map[string]bool{}
		for _, r := range t.prefix {
			if !seen[r.provider] && strings.HasPrefix(strings.ToLower(model), strings.ToLower(r.prefix)) {
				matched = true
				if n := g.providers[r.provider]; allowed(n) {
					nodes = append(nodes, n)
					seen[r.provider] = true
				}
			}
		}
		if matched && len(nodes) == 0 {
			return routePlan{}, errs.ErrProviderUnavailable
		}
		if len(nodes) > 0 {
			return routePlan{model: model, nodes: nodes, prefix: true}, nil
		}
	}
	kind := detectProviderType(model)
	preferred := g.providers[g.typeDefaults[kind]]
	if allowed(preferred) && (model == "" || preferred.catalog.supports(model)) {
		return routePlan{model: model, nodes: []*providerNode{preferred}}, nil
	}
	// 优先选择已确认支持的同类型渠道。没有命中时，在同一份快照内探测候选的动态目录。
	var supported *providerNode
	var pending []*providerNode
	unknown := false
	for _, n := range g.providers {
		if n.providerType != kind || !allowed(n) {
			continue
		}
		ids, valid := n.catalog.cached()
		if valid && len(ids) == 0 && n.catalog.unavailable() {
			unknown = true
		}
		if model != "" && !valid {
			pending = append(pending, n)
		} else if (supported == nil || n.channelID < supported.channelID) && (model == "" || slices.Contains(ids, model)) {
			supported = n
		}
	}
	if supported != nil {
		return routePlan{model: model, nodes: []*providerNode{supported}}, nil
	}
	if len(pending) == 0 {
		if unknown {
			return routePlan{}, errs.ErrProviderUnavailable
		}
		return routePlan{}, errs.ErrModelNotFound
	}
	sort.Slice(pending, func(i, j int) bool {
		if pending[i] == preferred || pending[j] == preferred {
			return i != j && pending[i] == preferred
		}
		return pending[i].channelID < pending[j].channelID
	})
	return routePlan{model: model, nodes: pending}, nil
}
