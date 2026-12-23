package gateway

import (
	"context"
	"crypto/sha256"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"ai-gateway/internal/domain"
	"ai-gateway/internal/errs"
	"ai-gateway/internal/pkg/loadbalancer"
	"ai-gateway/internal/pkg/logger"
	"ai-gateway/internal/providers"
	"ai-gateway/internal/providers/anthropic"
	"ai-gateway/internal/providers/headers"
	"ai-gateway/internal/providers/openai"
)

// 写配置的实例可能只承担管理流量。即使没有新推理请求，也要在 Redis 恢复后通知其他实例。
// 同时只运行一个重试任务，耗尽重试后保留 publishPending，等待下次请求重载。
func (g *gatewayService) retryPublish() {
	for delay := time.Second; delay <= 32*time.Second; delay *= 2 {
		time.Sleep(delay)
		g.reloadMu.Lock()
		if g.publishPending {
			_, err := g.store.Version(context.Background(), true)
			g.publishPending = err != nil
		}
		if !g.publishPending || delay == 32*time.Second {
			g.retryPending = false
			g.reloadMu.Unlock()
			return
		}
		g.reloadMu.Unlock()
	}
}

func (g *gatewayService) syncVersion(ctx context.Context) error {
	if g.store == nil || !g.store.Available() {
		return nil
	}
	version, err := g.store.Version(ctx, false)
	if err != nil {
		// 恢复后重新读取数据库，避免丢失故障期间发生的配置变更。
		g.resync.Store(true)
		return nil
	}
	g.mu.RLock()
	current := g.version
	g.mu.RUnlock()
	if version != current || g.resync.Load() {
		if err := g.load(ctx, false, true); err != nil {
			g.logger.Warn("cannot reload scheduler configuration", logger.Error(err))
			return errs.ErrSchedulerUnavailable
		}
	}
	return nil
}

// Reload 从数据库重新加载配置。
func (g *gatewayService) Reload(ctx context.Context) error {
	return g.load(ctx, true, false)
}

// 多实例共用版本标识。重载失败时保留当前快照，不回写已失效的版本。
func (g *gatewayService) load(ctx context.Context, change, ifChanged bool) error {
	g.reloadMu.Lock()
	defer g.reloadMu.Unlock()
	publish := change || g.publishPending
	version, versionErr := g.store.Version(ctx, publish)
	if versionErr != nil {
		g.resync.Store(true)
		g.publishPending = publish
		if publish && !g.retryPending {
			g.retryPending = true
			go g.retryPublish()
		}
		if ifChanged {
			return versionErr
		}
		g.logger.Warn("cannot sync scheduler configuration version", logger.Error(versionErr))
		version = g.version
	} else {
		g.publishPending = false
		if ifChanged && version == g.version && !g.resync.Load() {
			return nil
		}
	}
	// 故障期间缓存失效通知可能未送达。只在重载时强制回源。
	list := g.providerRepo.List
	if repo, ok := g.providerRepo.(interface {
		ListFresh(context.Context) ([]domain.Provider, error)
	}); ok {
		list = repo.ListFresh
	}
	dbProviders, err := list(ctx)
	if err != nil {
		return fmt.Errorf("从数据库加载供应商失败: %w", err)
	}

	var preferences *domain.SchedulingSettings
	if g.scheduleRepo != nil {
		preferences, err = g.scheduleRepo.Settings(ctx)
		if err != nil {
			return fmt.Errorf("加载粘性会话配置失败: %w", err)
		}
		if preferences != nil && !preferences.Valid() {
			return errs.ErrInvalidParameter
		}
	}
	// 初始化供应商
	newProviders := make(map[string]*providerNode)
	newTypeDefaults := make(map[string]string)

	// 批量查询已启用 OAuth 供应商的绑定状态（避免 N+1）
	var oauthIDs []int64
	for _, p := range dbProviders {
		if p.Enabled && p.IsOAuth() {
			oauthIDs = append(oauthIDs, p.ID)
		}
	}
	var oauthStatuses map[int64]*domain.ProviderOAuthStatus
	if len(oauthIDs) > 0 && g.oauthSvc != nil {
		oauthStatuses, err = g.oauthSvc.GetStatusMap(ctx, oauthIDs)
		if err != nil {
			return fmt.Errorf("加载供应商 OAuth 状态失败: %w", err)
		}
	}

	capacities, err := g.capacities(ctx, dbProviders, oauthStatuses)
	if err != nil {
		return fmt.Errorf("加载渠道并发配置失败: %w", err)
	}
	for _, p := range dbProviders {
		if !p.Enabled {
			continue
		}
		policy, err := headers.CompileForAuth(p.HeaderPolicy, p.Type, p.EffectiveAuthType())
		if err != nil {
			g.logger.Warn("skipping provider with invalid header policy", logger.Int64("id", p.ID), logger.Error(err))
			continue
		}
		client, err := g.proxyMgr.ClientFor(p.ProxyMode, p.ProxyURL, 0, false)
		if err != nil {
			g.logger.Warn("skipping provider with invalid proxy configuration",
				logger.Int64("id", p.ID),
				logger.String("name", p.Name),
				logger.Error(err),
			)
			continue
		}
		var (
			provider    providers.Provider
			protocol    = p.OpenAIProtocol
			baseURL     = strings.TrimRight(p.BaseURL, "/")
			fingerprint [32]byte
		)

		quotaKey := subscriptionKey(p, oauthStatuses[p.ID])
		if p.IsOpenAIOAuth() {
			if g.oauthSvc == nil {
				g.logger.Warn("skipping openai oauth provider because oauth service is not configured", logger.String("name", p.Name))
				continue
			}
			status := oauthStatuses[p.ID]
			if status == nil || !status.Connected {
				g.logger.Info("skipping unbound openai oauth provider", logger.String("name", p.Name), logger.Int64("id", p.ID))
				continue
			}
			if baseURL == "" {
				baseURL = strings.TrimRight(g.oauthSvc.DefaultCodexBaseURL(), "/")
			}
			ocfg := g.oauthSvc.OpenAIConfig()
			provider = openai.NewSubscriptionProviderWithOptions(
				baseURL,
				oauthTokenSource{providerID: p.ID, svc: g.oauthSvc, accountID: status.AccountID, bindingID: status.BindingID},
				client,
				g.logger,
				openai.SubscriptionOptions{
					ObserveQuota:  g.observeQuota(quotaKey),
					ClientVersion: ocfg.ClientVersion,
					Originator:    ocfg.Originator,
					UserAgent:     ocfg.UserAgent,
				},
			).WithHeaderPolicy(policy)
			protocol = domain.ProtocolResponses
			// OAuth 渠道用稳定的账号标识（而非轮换的 access_token）计算指纹。
			identity := status.AccountID
			if identity == "" {
				identity = strconv.FormatInt(p.ID, 10) + ":" + status.BindingID
			}
			fingerprint = sha256.Sum256([]byte(p.Type + "\x00" + domain.AuthTypeOpenAIOAuth + "\x00" + baseURL + "\x00" + identity))
		} else if p.IsAnthropicOAuth() {
			if g.oauthSvc == nil {
				g.logger.Warn("skipping anthropic oauth provider because oauth service is not configured", logger.String("name", p.Name))
				continue
			}
			status := oauthStatuses[p.ID]
			if status == nil || !status.Connected {
				g.logger.Info("skipping unbound anthropic oauth provider", logger.String("name", p.Name), logger.Int64("id", p.ID))
				continue
			}
			if baseURL == "" {
				baseURL = strings.TrimRight(g.oauthSvc.DefaultAnthropicBaseURL(), "/")
			}
			acfg := g.oauthSvc.AnthropicConfig()
			provider = anthropic.NewSubscriptionProvider(
				baseURL,
				anthropicTokenSource{
					providerID: p.ID, svc: g.oauthSvc,
					accountID: status.AccountID, bindingID: status.BindingID,
					organizationID: status.OrganizationID,
				},
				client,
				g.logger,
				anthropic.SubscriptionOptions{
					ObserveQuota:            g.observeQuota(quotaKey),
					OAuthBeta:               acfg.OAuthBeta,
					UserAgent:               acfg.UserAgent,
					StainlessLang:           acfg.StainlessLang,
					StainlessPackageVersion: acfg.StainlessPackageVersion,
					StainlessRuntime:        acfg.StainlessRuntime,
					StainlessRuntimeVersion: acfg.StainlessRuntimeVersion,
					StainlessOS:             acfg.StainlessOS,
					StainlessArch:           acfg.StainlessArch,
					StainlessRetryCount:     acfg.StainlessRetryCount,
					StainlessTimeout:        acfg.StainlessTimeout,
					InjectClaudeCodeSystem:  acfg.InjectClaudeCodeSystem,
				},
			).WithHeaderPolicy(policy)
			identity := status.AccountID
			if identity == "" {
				identity = strconv.FormatInt(p.ID, 10) + ":" + status.BindingID
			}
			fingerprint = sha256.Sum256([]byte(p.Type + "\x00" + domain.AuthTypeAnthropicOAuth + "\x00" + baseURL + "\x00" + identity))
		} else {
			if p.APIKey == "" {
				continue
			}
			switch p.Type {
			case "openai":
				provider = openai.NewProvider(
					p.APIKey,
					p.BaseURL,
					client,
					g.logger,
				).WithHeaderPolicy(policy)
			case "anthropic":
				provider = anthropic.NewProvider(
					p.APIKey,
					p.BaseURL,
					client,
					g.logger,
				).WithHeaderPolicy(policy)
			default:
				g.logger.Warn("unknown provider type", logger.String("type", p.Type))
				continue
			}
			// 即使渠道 ID 被复用，也不能把旧会话发送到更换后的地址或上游账号。
			fingerprint = sha256.Sum256([]byte(p.Type + "\x00" + baseURL + "\x00" + p.APIKey))
		}

		newProviders[p.Name] = &providerNode{
			quotaKey: quotaKey,
			catalog:  modelCatalog{static: p.Models},
			buckets:  capacities[p.ID],
			Provider: provider, name: p.Name, channelID: p.ID, providerType: p.Type, protocol: protocol,
			headerPolicy: policy,
			fingerprint:  fmt.Sprintf("%x", fingerprint),
			timeout:      providerTimeout(p.TimeoutMs),
		}
		if st := oauthStatuses[p.ID]; st != nil {
			newProviders[p.Name].organizationID = st.OrganizationID
			newProviders[p.Name].accountID = st.AccountID
			newProviders[p.Name].bindingID = st.BindingID
		}
		g.logger.Info("registered provider from database",
			logger.String("name", p.Name),
			logger.String("type", p.Type),
			logger.String("baseURL", p.BaseURL),
			logger.String("proxy", g.proxyMgr.EffectiveProxyLabel(p.ProxyMode, p.ProxyURL)),
			logger.Int("models", len(p.Models)),
		)

		// 跟踪每种类型的默认供应商
		if p.IsDefault {
			newTypeDefaults[p.Type] = p.Name
		} else if newTypeDefaults[p.Type] == "" {
			newTypeDefaults[p.Type] = p.Name
		}
	}

	// 从数据库加载路由规则
	listRules := g.routingRuleRepo.List
	if repo, ok := g.routingRuleRepo.(interface {
		ListFresh(context.Context) ([]domain.RoutingRule, error)
	}); ok {
		listRules = repo.ListFresh
	}
	routingRules, err := listRules(ctx)
	if err != nil {
		return fmt.Errorf("从数据库加载路由规则失败: %w", err)
	}

	tables := make(map[int64]*routeTable)
	global := tableFor(tables, 0)
	for _, rule := range routingRules {
		if !rule.Enabled {
			continue
		}
		t := tableFor(tables, rule.ProviderGroupID)
		switch rule.RuleType {
		case "exact":
			if _, exists := t.exact[rule.Pattern]; !exists {
				t.exact[rule.Pattern] = modelRoute{provider: rule.ProviderName, actual: rule.ActualModel}
			}
		case "prefix", "wildcard":
			prefix := rule.Pattern
			if rule.RuleType == "wildcard" {
				if !strings.HasSuffix(prefix, "*") {
					continue
				}
				prefix = strings.TrimSuffix(prefix, "*")
			}
			t.prefix = append(t.prefix, prefixRouteEntry{prefix: prefix, provider: rule.ProviderName, priority: rule.Priority})
		}
	}
	for _, t := range tables {
		sort.SliceStable(t.prefix, func(i, j int) bool {
			if t.prefix[i].priority != t.prefix[j].priority {
				return t.prefix[i].priority > t.prefix[j].priority
			}
			return len(t.prefix[i].prefix) > len(t.prefix[j].prefix)
		})
	}

	// 从数据库加载负载均衡组
	lbGroups, err := g.loadBalanceRepo.ListGroups(ctx)
	if err != nil {
		return fmt.Errorf("从数据库加载负载均衡组失败: %w", err)
	}

	for _, group := range lbGroups {
		if !group.Enabled {
			continue
		}
		members, err := g.loadBalanceRepo.GetMembers(ctx, group.ID)
		if err != nil {
			return fmt.Errorf("加载负载均衡组 %d 的成员失败: %w", group.ID, err)
		}

		if group.InheritProviders {
			if group.ProviderGroupID <= 0 {
				return errs.ErrInvalidParameter
			}
			members = nil
			for _, p := range dbProviders {
				if newProviders[p.Name] != nil {
					members = append(members, domain.LoadBalanceMember{ProviderName: p.Name, Weight: 1})
				}
			}
		}
		var nodes []*providerNode
		var weights []int
		capacityWeights := make(map[string]int, len(members))

		for _, member := range members {
			if p, ok := newProviders[member.ProviderName]; ok && (group.Strategy != "weighted" || member.Weight > 0) {
				nodes = append(nodes, p)
				weights = append(weights, member.Weight)
				capacityWeights[p.name] = max(1, member.Weight)
			}
		}

		// 删除最后一个成员后仍保留匹配项，防止落到更宽泛的路由。
		var lb loadbalancer.LoadBalancer[*providerNode]
		switch group.Strategy {
		case "round-robin", "least-utilization", "least-connections", "least-usage":
			lb = loadbalancer.NewRoundRobin(nodes)
		case "random":
			lb = loadbalancer.NewRandom(nodes)
		case "failover":
			lb = loadbalancer.NewFailover(nodes)
		case "weighted":
			lb = loadbalancer.NewWeighted(nodes, weights)
		default:
			lb = loadbalancer.NewRoundRobin(nodes)
		}

		tableFor(tables, group.ProviderGroupID).pools[group.ModelPattern] = &pool{group: group, balancer: lb, weights: capacityWeights}
		g.logger.Info("created load balancer from database",
			logger.String("model", group.ModelPattern),
			logger.String("strategy", group.Strategy),
			logger.Int("providers", len(nodes)),
		)
	}

	// 使用写锁原子更新配置
	activeFingerprints := make(map[int64]string, len(newProviders))
	for _, n := range newProviders {
		if n.channelID > 0 {
			activeFingerprints[n.channelID] = n.fingerprint
		}
	}

	g.mu.Lock()
	g.preferences = preferences
	g.version = version
	g.resync.Store(versionErr != nil)
	g.providers = newProviders
	g.typeDefaults = newTypeDefaults
	g.tables = tables
	g.health.syncOnReload(activeFingerprints, oauthStatuses)
	g.mu.Unlock()

	g.logger.Info("configuration reloaded from database",
		logger.Int("providers", len(newProviders)),
		logger.Int("routes", len(routingRules)),
		logger.Int("prefixRoutes", len(global.prefix)),
		logger.Int("loadBalancers", len(lbGroups)),
	)

	return nil
}
