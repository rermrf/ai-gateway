package gateway

import (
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
	n := g.providers[g.typeDefaults[kind]]
	if !allowed(n) {
		n = nil
	}
	// 优先使用组内明确支持该模型的渠道。未知模型仍按原来的类型默认值路由。
	if group != nil && (n == nil || !n.catalog.supports(model)) {
		var supported *providerNode
		for _, candidate := range g.providers {
			if candidate.providerType != kind || !allowed(candidate) {
				continue
			}
			if (supported == nil || candidate.channelID < supported.channelID) && candidate.catalog.supports(model) {
				supported = candidate
			}
			if n == nil || (n.name != g.typeDefaults[kind] && candidate.channelID < n.channelID) {
				n = candidate
			}
		}
		if supported != nil {
			n = supported
		}
	}
	if n == nil {
		return routePlan{}, errs.ErrProviderNotFound
	}
	return routePlan{model: model, nodes: []*providerNode{n}}, nil
}
