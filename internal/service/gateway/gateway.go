// Package gateway 提供核心网关服务逻辑。
package gateway

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"ai-gateway/config"
	"ai-gateway/internal/converter"
	"ai-gateway/internal/domain"
	"ai-gateway/internal/errs"
	"ai-gateway/internal/pkg/loadbalancer"
	"ai-gateway/internal/pkg/logger"
	"ai-gateway/internal/pkg/retry"
	"ai-gateway/internal/pkg/upstreamproxy"
	"ai-gateway/internal/providers"
	"ai-gateway/internal/providers/anthropic"
	"ai-gateway/internal/providers/headers"
	"ai-gateway/internal/providers/openai"
	"ai-gateway/internal/repository"
	"ai-gateway/internal/service/provideroauth"
)

// GatewayService 定义了网关操作的接口。
//
//go:generate mockgen -source=./gateway.go -destination=./mocks/gateway.mock.go -package=gatewaymocks GatewayService
type GatewayService interface {
	ListResponseInputs(ctx context.Context, ref domain.ResponseRef, query domain.InputItemQuery) ([]byte, error)
	ResponseAction(ctx context.Context, ref domain.ResponseRef, action domain.ResponseAction) (*domain.ChatResponse, error)
	Chat(ctx context.Context, req *domain.ChatRequest) (*domain.ChatResponse, error)
	ChatStream(ctx context.Context, req *domain.ChatRequest) (<-chan domain.StreamDelta, string, error)
	ListModels(ctx context.Context) ([]string, error)
	GetProvider(model string) (providers.Provider, string, error)
	// Reload 从数据库重新加载配置。
	Reload(ctx context.Context) error
}

// providerNode 包装了一个 Provider 以实现 loadbalancer.Node 接口。
type providerNode struct {
	providers.Provider
	name         string
	channelID    int64
	providerType string
	protocol     string
	headerPolicy headers.Policy
	timeout      time.Duration
	fingerprint  string
}

func (n *providerNode) ID() string {
	return n.name
}

func (n *providerNode) allowsClient(req *domain.ChatRequest) bool {
	if req == nil {
		return true
	}
	return n.headerPolicy.AllowsRequest(req, n.providerType)
}

func officialClientRequiredError(providerType string) error {
	if providerType == domain.ProtocolAnthropic {
		return errs.New(errs.CodeForbidden, "当前 Claude OAuth 渠道仅允许官方 Claude Code 客户端访问")
	}
	return errs.New(errs.CodeForbidden, "当前 OpenAI OAuth 渠道仅允许官方 Codex 客户端访问")
}

type oauthTokenSource struct {
	providerID int64
	svc        provideroauth.Service
}

func (s oauthTokenSource) Token(ctx context.Context) (*openai.AuthCredential, error) {
	tok, err := s.svc.GetAccessToken(ctx, s.providerID)
	if err != nil {
		return nil, err
	}
	return &openai.AuthCredential{AccessToken: tok.AccessToken, AccountID: tok.AccountID}, nil
}

func (s oauthTokenSource) Refresh(ctx context.Context, failedAccessToken string) (*openai.AuthCredential, error) {
	tok, err := s.svc.ForceRefresh(ctx, s.providerID, failedAccessToken)
	if err != nil {
		return nil, err
	}
	return &openai.AuthCredential{AccessToken: tok.AccessToken, AccountID: tok.AccountID}, nil
}

type anthropicTokenSource struct {
	providerID int64
	svc        provideroauth.Service
}

func (s anthropicTokenSource) Token(ctx context.Context) (*anthropic.AuthCredential, error) {
	tok, err := s.svc.GetAccessToken(ctx, s.providerID)
	if err != nil {
		return nil, err
	}
	return &anthropic.AuthCredential{AccessToken: tok.AccessToken}, nil
}

func (s anthropicTokenSource) Refresh(ctx context.Context, failedAccessToken string) (*anthropic.AuthCredential, error) {
	tok, err := s.svc.ForceRefresh(ctx, s.providerID, failedAccessToken)
	if err != nil {
		return nil, err
	}
	return &anthropic.AuthCredential{AccessToken: tok.AccessToken}, nil
}

type gatewayService struct {
	providerRepo    repository.ProviderRepository
	routingRuleRepo repository.RoutingRuleRepository
	loadBalanceRepo repository.LoadBalanceRepository
	oauthSvc        provideroauth.Service

	mu               sync.RWMutex                                        // 保护配置数据的读写锁
	providers        map[string]*providerNode                            // 名称 -> 供应商
	configuredModels map[string][]string                                 // 供应商名称 -> 模型列表
	typeDefaults     map[string]string                                   // 类型 -> 默认供应商名称
	routes           map[string]config.ModelRoute                        // 精确的模型路由
	prefixRoutes     []prefixRouteEntry                                  // 按优先级排序
	loadBalancers    map[string]loadbalancer.LoadBalancer[*providerNode] // 模型模式 -> 负载均衡器
	health           *channelHealthTracker
	proxyMgr         *upstreamproxy.Manager
	httpConfig       config.HTTPConfig
	logger           logger.Logger
}

type prefixRouteEntry struct {
	prefix   string
	provider string
	priority int
}

var (
	_ GatewayService                   = (*gatewayService)(nil)
	_ HealthReporter                   = (*gatewayService)(nil)
	_ provideroauth.CredentialObserver = (*gatewayService)(nil)
)

// NewGatewayService 创建一个新的网关服务，从数据库加载配置。
func NewGatewayService(
	providerRepo repository.ProviderRepository,
	routingRuleRepo repository.RoutingRuleRepository,
	loadBalanceRepo repository.LoadBalanceRepository,
	l logger.Logger,
) GatewayService {
	return NewConfiguredGateway(providerRepo, routingRuleRepo, loadBalanceRepo, nil, l, config.DefaultConfig())
}

// NewConfiguredGateway 使用同一套 HTTP 配置创建渠道和流式超时策略。
func NewConfiguredGateway(
	providerRepo repository.ProviderRepository,
	routingRuleRepo repository.RoutingRuleRepository,
	loadBalanceRepo repository.LoadBalanceRepository,
	oauthSvc provideroauth.Service,
	l logger.Logger,
	cfg *config.Config,
) GatewayService {
	proxyMgr, err := upstreamproxy.NewManager(upstreamproxy.Config{
		Enabled: cfg.Proxy.Enabled,
		URL:     cfg.Proxy.URL,
		NoProxy: cfg.Proxy.NoProxy,
	})
	if err != nil {
		proxyMgr = upstreamproxy.NewDefaultManager()
	}
	return NewGatewayWithProxy(providerRepo, routingRuleRepo, loadBalanceRepo, oauthSvc, proxyMgr, l, cfg)
}

// NewGatewayWithProxy 创建注入共享代理管理器的网关服务实例。
func NewGatewayWithProxy(
	providerRepo repository.ProviderRepository,
	routingRuleRepo repository.RoutingRuleRepository,
	loadBalanceRepo repository.LoadBalanceRepository,
	oauthSvc provideroauth.Service,
	proxyMgr *upstreamproxy.Manager,
	l logger.Logger,
	cfg *config.Config,
) GatewayService {
	if proxyMgr == nil {
		proxyMgr = upstreamproxy.NewDefaultManager()
	}
	g := &gatewayService{
		httpConfig:       cfg.HTTP,
		providerRepo:     providerRepo,
		routingRuleRepo:  routingRuleRepo,
		loadBalanceRepo:  loadBalanceRepo,
		oauthSvc:         oauthSvc,
		providers:        make(map[string]*providerNode),
		configuredModels: make(map[string][]string),
		typeDefaults:     make(map[string]string),
		routes:           make(map[string]config.ModelRoute),
		loadBalancers:    make(map[string]loadbalancer.LoadBalancer[*providerNode]),
		health:           newChannelHealthTracker(),
		proxyMgr:         proxyMgr,
		logger:           l.With(logger.String("service", "gateway")),
	}

	if oauthSvc != nil {
		oauthSvc.RegisterObserver(g)
	}

	// 初始从数据库加载
	if err := g.Reload(context.Background()); err != nil {
		g.logger.Error("failed to load initial configuration from database", logger.Error(err))
	}

	return g
}

// ChannelHealthMap 返回当前处于隔离或冷却中的渠道实时健康快照。
func (g *gatewayService) ChannelHealthMap() map[int64]ChannelHealth {
	return g.health.snapshot()
}

// OnCredentialInvalidated 在 OAuth 凭据永久失效或解绑时立即将渠道从流量调度中隔离。
func (g *gatewayService) OnCredentialInvalidated(providerID int64, reason string) {
	if reason == "" {
		reason = "OAuth 凭据已失效，请重新授权"
	}
	g.health.markIsolated(providerID, reason, true)
	g.logger.Warn("isolated provider channel due to oauth invalidation",
		logger.Int64("channelId", providerID),
		logger.String("reason", reason),
	)
}

// OnCredentialRecovered 在 OAuth 凭据刷新成功或重新授权后立即恢复该渠道的流量调度。
func (g *gatewayService) OnCredentialRecovered(providerID int64) {
	g.health.markRecovered(providerID)
	g.logger.Info("recovered provider channel after oauth refresh",
		logger.Int64("channelId", providerID),
	)
}

// Reload 从数据库重新加载配置。
func (g *gatewayService) Reload(ctx context.Context) error {
	// 从数据库加载供应商
	dbProviders, err := g.providerRepo.List(ctx)
	if err != nil {
		return fmt.Errorf("从数据库加载供应商失败: %w", err)
	}

	// 初始化供应商
	newProviders := make(map[string]*providerNode)
	newConfiguredModels := make(map[string][]string)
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
				oauthTokenSource{providerID: p.ID, svc: g.oauthSvc},
				client,
				g.logger,
				openai.SubscriptionOptions{
					ClientVersion: ocfg.ClientVersion,
					Originator:    ocfg.Originator,
					UserAgent:     ocfg.UserAgent,
				},
			).WithHeaderPolicy(policy)
			protocol = domain.ProtocolResponses
			// OAuth 渠道用稳定的账号标识（而非轮换的 access_token）计算指纹。
			identity := status.AccountID
			if identity == "" {
				identity = strconv.FormatInt(p.ID, 10)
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
				anthropicTokenSource{providerID: p.ID, svc: g.oauthSvc},
				client,
				g.logger,
				anthropic.SubscriptionOptions{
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
				identity = strconv.FormatInt(p.ID, 10)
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
			Provider: provider, name: p.Name, channelID: p.ID, providerType: p.Type, protocol: protocol,
			headerPolicy: policy,
			fingerprint:  fmt.Sprintf("%x", fingerprint),
			timeout:      providerTimeout(p.TimeoutMs),
		}
		// 存储配置的模型列表
		if len(p.Models) > 0 {
			newConfiguredModels[p.Name] = p.Models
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
	routingRules, err := g.routingRuleRepo.List(ctx)
	if err != nil {
		return fmt.Errorf("从数据库加载路由规则失败: %w", err)
	}

	newRoutes := make(map[string]config.ModelRoute)
	var newPrefixRoutes []prefixRouteEntry

	for _, rule := range routingRules {
		if rule.RuleType == "exact" {
			newRoutes[rule.Pattern] = config.ModelRoute{
				Provider:    rule.ProviderName,
				ActualModel: rule.ActualModel,
			}
		} else if rule.RuleType == "prefix" {
			newPrefixRoutes = append(newPrefixRoutes, prefixRouteEntry{
				prefix:   rule.Pattern,
				provider: rule.ProviderName,
				priority: rule.Priority,
			})
		}
	}

	// 按优先级降序排序前缀路由，然后按长度降序排序
	sort.Slice(newPrefixRoutes, func(i, j int) bool {
		if newPrefixRoutes[i].priority != newPrefixRoutes[j].priority {
			return newPrefixRoutes[i].priority > newPrefixRoutes[j].priority
		}
		return len(newPrefixRoutes[i].prefix) > len(newPrefixRoutes[j].prefix)
	})

	// 从数据库加载负载均衡组
	lbGroups, err := g.loadBalanceRepo.ListGroups(ctx)
	if err != nil {
		return fmt.Errorf("从数据库加载负载均衡组失败: %w", err)
	}

	newLoadBalancers := make(map[string]loadbalancer.LoadBalancer[*providerNode])
	for _, group := range lbGroups {
		members, err := g.loadBalanceRepo.GetMembers(ctx, group.ID)
		if err != nil {
			g.logger.Warn("failed to load members for load balance group",
				logger.String("group", group.Name),
				logger.Error(err),
			)
			continue
		}

		var nodes []*providerNode
		var weights []int

		for _, member := range members {
			if p, ok := newProviders[member.ProviderName]; ok {
				nodes = append(nodes, p)
				weights = append(weights, member.Weight)
			}
		}

		if len(nodes) == 0 {
			continue
		}

		var lb loadbalancer.LoadBalancer[*providerNode]
		switch group.Strategy {
		case "round-robin":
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

		newLoadBalancers[group.ModelPattern] = lb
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
	g.providers = newProviders
	g.configuredModels = newConfiguredModels
	g.typeDefaults = newTypeDefaults
	g.routes = newRoutes
	g.prefixRoutes = newPrefixRoutes
	g.loadBalancers = newLoadBalancers
	g.health.syncOnReload(activeFingerprints, oauthStatuses)
	g.mu.Unlock()

	g.logger.Info("configuration reloaded from database",
		logger.Int("providers", len(newProviders)),
		logger.Int("routes", len(newRoutes)),
		logger.Int("prefixRoutes", len(newPrefixRoutes)),
		logger.Int("loadBalancers", len(newLoadBalancers)),
	)

	return nil
}

// GetProvider 返回给定模型的供应商。
// 优先级：精确匹配 -> 负载均衡 -> 前缀匹配 -> 类型默认
func (g *gatewayService) GetProvider(model string) (providers.Provider, string, error) {
	node, actualModel, err := g.selectProvider(model)
	if err != nil {
		return nil, "", err
	}
	return node, actualModel, nil
}

func (g *gatewayService) prepareNodeRequest(req *domain.ChatRequest, node *providerNode, model string) error {
	upstream := node.Name()
	if upstream == domain.ProtocolOpenAI && (node.protocol == domain.ProtocolResponses ||
		(node.protocol != domain.ProtocolChat && req.Responses != nil)) {
		upstream = domain.ProtocolResponses
	}
	// 仅选一次渠道。延迟到此处解码可避免同协议请求丢失未知字段。
	err := converter.PrepareMessageRequest(req, upstream)
	req.Model = model
	req.ChannelFingerprint = node.fingerprint
	req.ChannelID, req.ChannelName, req.ChannelType = node.channelID, node.name, upstream
	if err != nil {
		return err
	}
	if upstream == domain.ProtocolResponses {
		return nil
	}
	if req.ResponseOperation != domain.CreateResponse {
		return errs.New(errs.CodeInvalidRequest, "This endpoint requires a native Responses channel")
	} else if req.StoreResponse || req.Background || req.PreviousResponseID != "" {
		return errs.New(errs.CodeInvalidRequest, "Stored responses require a native Responses channel")
	} else if req.Responses != nil {
		if err := converter.ResponsesToChat(req); err != nil {
			return err
		}
	}
	return nil
}

func (g *gatewayService) selectProvider(model string) (*providerNode, string, error) {
	node, actualModel, _, err := g.selectProviderCandidate(model, nil, nil)
	return node, actualModel, err
}

// checkSingleNodeAvailability 检查单节点直连路由的可用性。
// 永久隔离（如 OAuth 失效或 401）必须立即拦截；仅临时冷却且无备选节点时允许继续探测上游（同时保留健康快照供管理后台观测）。
func (g *gatewayService) checkSingleNodeAvailability(node *providerNode) error {
	_, isolated, _ := g.health.status(node.channelID)
	if isolated {
		return errs.ErrProviderUnavailable
	}
	return nil
}

func (g *gatewayService) selectProviderCandidate(model string, req *domain.ChatRequest, exclude map[string]bool) (*providerNode, string, loadbalancer.LoadBalancer[*providerNode], error) {
	g.mu.RLock()
	defer g.mu.RUnlock()

	// 1. 检查精确路由
	if route, ok := g.routes[model]; ok {
		provider, ok := g.providers[route.Provider]
		if !ok {
			return nil, "", nil, fmt.Errorf("%w: %s", errs.ErrProviderNotFound, route.Provider)
		}
		if exclude[provider.name] {
			return nil, "", nil, loadbalancer.ErrNoAvailableNode
		}
		if !provider.allowsClient(req) {
			return nil, "", nil, officialClientRequiredError(provider.providerType)
		}
		if err := g.checkSingleNodeAvailability(provider); err != nil {
			return nil, "", nil, err
		}
		actualModel := route.ActualModel
		if actualModel == "" {
			actualModel = model
		}
		g.logger.Debug("using exact route", logger.String("model", model), logger.String("provider", route.Provider))
		return provider, actualModel, nil, nil
	}

	// 2. 检查负载均衡（多节点池自动跳过已隔离、冷却中或不满足官方客户端门禁的渠道）
	if lb, ok := g.loadBalancers[model]; ok {
		node, err := lb.SelectIf(func(n *providerNode) bool {
			return !exclude[n.name] && g.health.isAvailable(n.channelID) && n.allowsClient(req)
		})
		if err == nil && node != nil {
			g.logger.Debug("using load balancer", logger.String("model", model), logger.String("provider", node.ID()))
			return node, model, lb, nil
		}

		var (
			hasCooling, hasIsolated bool
			restrictedType          string
		)
		for _, cand := range lb.Nodes() {
			if exclude[cand.name] {
				continue
			}
			if !cand.allowsClient(req) {
				if restrictedType == "" {
					restrictedType = cand.providerType
				}
				continue
			}
			_, isolated, cooling := g.health.status(cand.channelID)
			if cooling {
				hasCooling = true
			}
			if isolated {
				hasIsolated = true
			}
		}
		if hasCooling {
			return nil, "", lb, errs.ErrRateLimited
		}
		if hasIsolated {
			return nil, "", lb, errs.ErrProviderUnavailable
		}
		if restrictedType != "" {
			return nil, "", lb, officialClientRequiredError(restrictedType)
		}
		if len(exclude) > 0 {
			return nil, "", lb, loadbalancer.ErrNoAvailableNode
		}
	}

	// 3. 检查前缀路由（若多条前缀匹配同一模型，优先选健康且满足门禁的渠道；若仅有冷却渠道且无其他健康备选则回退探测）
	var (
		matchedPrefix   bool
		coolingFallback *providerNode
		prefixIsol      bool
		prefixRestrict  string
	)
	for _, entry := range g.prefixRoutes {
		if strings.HasPrefix(strings.ToLower(model), strings.ToLower(entry.prefix)) {
			provider, ok := g.providers[entry.provider]
			if !ok || exclude[provider.name] {
				continue
			}
			matchedPrefix = true
			if !provider.allowsClient(req) {
				if prefixRestrict == "" {
					prefixRestrict = provider.providerType
				}
				continue
			}
			avail, isolated, cooling := g.health.status(provider.channelID)
			if !avail {
				if cooling && !isolated && coolingFallback == nil {
					coolingFallback = provider
				}
				if isolated {
					prefixIsol = true
				}
				continue
			}
			g.logger.Debug("using prefix route",
				logger.String("model", model),
				logger.String("prefix", entry.prefix),
				logger.String("provider", entry.provider),
			)
			return provider, model, nil, nil
		}
	}
	if matchedPrefix {
		if coolingFallback != nil {
			return coolingFallback, model, nil, nil
		}
		if prefixIsol {
			return nil, "", nil, errs.ErrProviderUnavailable
		}
		if prefixRestrict != "" {
			return nil, "", nil, officialClientRequiredError(prefixRestrict)
		}
	}

	// 4. 回退到类型默认值
	providerType := g.detectProviderType(model)
	providerName := g.typeDefaults[providerType]
	if providerName == "" {
		return nil, "", nil, fmt.Errorf("%w: no provider for type %s", errs.ErrProviderNotFound, providerType)
	}

	provider, ok := g.providers[providerName]
	if !ok {
		return nil, "", nil, fmt.Errorf("%w: %s", errs.ErrProviderNotFound, providerName)
	}
	if exclude[provider.name] {
		return nil, "", nil, loadbalancer.ErrNoAvailableNode
	}
	if !provider.allowsClient(req) {
		return nil, "", nil, officialClientRequiredError(provider.providerType)
	}
	if err := g.checkSingleNodeAvailability(provider); err != nil {
		return nil, "", nil, err
	}

	g.logger.Debug("using type default",
		logger.String("model", model),
		logger.String("type", providerType),
		logger.String("provider", providerName),
	)
	return provider, model, nil, nil
}

const maxLBFailoverAttempts = 3

func cloneChatRequestForAttempt(src *domain.ChatRequest) domain.ChatRequest {
	cp := *src
	if src.Inbound != nil {
		in := *src.Inbound
		if src.Inbound.Fields != nil {
			fields := make(map[string]json.RawMessage, len(src.Inbound.Fields))
			for k, v := range src.Inbound.Fields {
				fields[k] = v
			}
			in.Fields = fields
		}
		cp.Inbound = &in
	}
	return cp
}

func copyRouteMeta(dst, src *domain.ChatRequest) {
	dst.Model = src.Model
	dst.ChannelID = src.ChannelID
	dst.ChannelName = src.ChannelName
	dst.ChannelType = src.ChannelType
	dst.ChannelFingerprint = src.ChannelFingerprint
}

// 只能用已经选定渠道的请求判断原生协议。执行结果未知时，同节点和跨节点均禁止重放。
func requiresSingleExecution(req *domain.ChatRequest) bool {
	return req.IsNative() || req.ChannelType == domain.ProtocolResponses
}

func shouldRetrySameNode(err error) bool {
	if err == nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	var upstream *errs.UpstreamError
	if errors.As(err, &upstream) {
		switch upstream.Status {
		case http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden,
			http.StatusNotFound, http.StatusUnprocessableEntity,
			http.StatusTooManyRequests, http.StatusServiceUnavailable, 529:
			return false
		default:
			return upstream.Status >= 500
		}
	}
	switch errs.GetCode(err) {
	case errs.CodeInvalidRequest, errs.CodeInvalidParameter, errs.CodeForbidden, errs.CodeNotFound,
		errs.CodeRateLimited, errs.CodeProviderUnavailable, errs.CodeProviderOverloaded,
		errs.CodeProviderTimeout:
		return false
	}
	return true
}

// recordOutcome 将单次上游调用结果反馈给通道健康追踪器与负载均衡器，并返回是否应尝试故障转移到同组其他健康节点。
func (g *gatewayService) recordOutcome(
	node *providerNode,
	lb loadbalancer.LoadBalancer[*providerNode],
	err error,
	nativeAmbiguous bool,
) bool {
	if err == nil {
		g.health.markSuccess(node.channelID)
		if lb != nil {
			lb.ReportSuccess(node)
		}
		return false
	}
	if errors.Is(err, context.Canceled) {
		return false
	}

	var upstream *errs.UpstreamError
	if errors.As(err, &upstream) {
		switch upstream.Status {
		case http.StatusTooManyRequests:
			d := g.health.markRateLimitCooldown(node.channelID, upstream.RetryAfter, "上游限流 (HTTP 429)")
			if lb != nil {
				lb.ReportFailure(node)
			}
			g.logger.Warn("provider entered rate-limit cooldown",
				logger.Int64("channelId", node.channelID),
				logger.String("provider", node.name),
				logger.String("cooldown", d.Round(time.Second).String()),
			)
			return true
		case http.StatusServiceUnavailable, 529:
			d := upstream.RetryAfter
			if d <= 0 {
				d = defaultOverloadCooldown
			}
			g.health.markCooldown(node.channelID, d, fmt.Sprintf("上游过载 (HTTP %d)", upstream.Status))
			if lb != nil {
				lb.ReportFailure(node)
			}
			g.logger.Warn("provider entered overload cooldown",
				logger.Int64("channelId", node.channelID),
				logger.String("provider", node.name),
				logger.Int("status", upstream.Status),
				logger.String("cooldown", d.Round(time.Second).String()),
			)
			return true
		case http.StatusUnauthorized:
			g.health.markIsolated(node.channelID, "上游认证失败 (HTTP 401)", false)
			if lb != nil {
				lb.ReportFailure(node)
			}
			g.logger.Warn("isolated provider channel after upstream 401",
				logger.Int64("channelId", node.channelID),
				logger.String("provider", node.name),
			)
			return true
		case http.StatusForbidden:
			g.health.markCooldown(node.channelID, defaultForbiddenCooldown, "上游拒绝访问 (HTTP 403)")
			if lb != nil {
				lb.ReportFailure(node)
			}
			g.logger.Warn("provider entered temporary cooldown after upstream 403",
				logger.Int64("channelId", node.channelID),
				logger.String("provider", node.name),
				logger.String("cooldown", defaultForbiddenCooldown.String()),
			)
			return true
		case http.StatusBadRequest, http.StatusNotFound, http.StatusUnprocessableEntity:
			// 请求本身不合法或模型不存在，不惩罚渠道健康状态。
			return false
		default:
			if lb != nil {
				lb.ReportFailure(node)
			}
			return !nativeAmbiguous
		}
	}

	switch errs.GetCode(err) {
	case errs.CodeInvalidRequest, errs.CodeInvalidParameter, errs.CodeForbidden, errs.CodeNotFound:
		return false
	case errs.CodeRateLimited:
		g.health.markRateLimitCooldown(node.channelID, 0, "上游限流")
		if lb != nil {
			lb.ReportFailure(node)
		}
		return true
	case errs.CodeProviderOverloaded:
		g.health.markCooldown(node.channelID, defaultOverloadCooldown, "上游服务过载")
		if lb != nil {
			lb.ReportFailure(node)
		}
		return true
	case errs.CodeProviderUnavailable:
		// 例如 OAuth 令牌失效、已过期或处于刷新退避期，执行前即失败，可安全切换至同组其他健康账号。
		if lb != nil {
			lb.ReportFailure(node)
		}
		return true
	default:
		if lb != nil {
			lb.ReportFailure(node)
		}
		return !nativeAmbiguous
	}
}

func (g *gatewayService) detectProviderType(model string) string {
	lower := strings.ToLower(model)
	switch {
	case strings.HasPrefix(lower, "gpt") || strings.HasPrefix(lower, "o1"):
		return "openai"
	case strings.HasPrefix(lower, "claude"):
		return "anthropic"
	default:
		return "openai"
	}
}

// Chat 处理非流式聊天请求。
func (g *gatewayService) Chat(ctx context.Context, req *domain.ChatRequest) (*domain.ChatResponse, error) {
	if req.Previous != nil {
		node, err := g.responseNode(*req.Previous)
		if err != nil {
			return nil, err
		}
		if !node.allowsClient(req) {
			return nil, officialClientRequiredError(node.providerType)
		}
		if err := g.prepareNodeRequest(req, node, req.Previous.ActualModel); err != nil {
			return nil, err
		}
		resp, err := g.executeChat(ctx, node, nil, req)
		if err != nil {
			g.recordOutcome(node, nil, err, true)
			return nil, err
		}
		return resp, nil
	}

	baseReq := *req
	origModel := req.Model
	tried := make(map[string]bool)
	var (
		lastErr error
		lastReq domain.ChatRequest
	)

	for attempt := 0; attempt < maxLBFailoverAttempts; attempt++ {
		node, model, lb, err := g.selectProviderCandidate(origModel, &baseReq, tried)
		if err != nil {
			if attempt > 0 && lastErr != nil {
				copyRouteMeta(req, &lastReq)
				return nil, lastErr
			}
			return nil, err
		}

		attemptReq := cloneChatRequestForAttempt(&baseReq)
		if err := g.prepareNodeRequest(&attemptReq, node, model); err != nil {
			copyRouteMeta(req, &attemptReq)
			return nil, err
		}

		resp, callErr := g.executeChat(ctx, node, lb, &attemptReq)
		if callErr == nil {
			*req = attemptReq
			return resp, nil
		}

		nativeAmbiguous := requiresSingleExecution(&attemptReq)
		canFailover := g.recordOutcome(node, lb, callErr, nativeAmbiguous)
		lastErr = callErr
		lastReq = attemptReq

		if lb == nil || !canFailover || ctx.Err() != nil {
			break
		}
		tried[node.name] = true
		g.logger.Warn("failing over chat request to next healthy load balancer node",
			logger.String("model", origModel),
			logger.String("failedProvider", node.name),
			logger.Error(callErr),
		)
	}

	copyRouteMeta(req, &lastReq)
	return nil, lastErr
}

func (g *gatewayService) executeChat(
	ctx context.Context,
	provider *providerNode,
	lb loadbalancer.LoadBalancer[*providerNode],
	req *domain.ChatRequest,
) (*domain.ChatResponse, error) {
	g.logger.Info("routing chat request",
		logger.String("model", req.Model),
		logger.String("provider", provider.Name()),
		logger.String("channel", provider.name),
		logger.Any("stream", req.Stream),
	)

	callCtx, cancel := context.WithTimeout(ctx, provider.timeout)
	defer cancel()

	var resp *domain.ChatResponse
	cfg := retry.DefaultConfig
	cfg.ShouldRetry = shouldRetrySameNode
	// 原生请求可能包含上游托管工具，执行结果未知时避免自动重放。
	if requiresSingleExecution(req) {
		cfg.MaxAttempts = 1
	}
	err := retry.Do(callCtx, cfg, func() error {
		var e error
		resp, e = provider.Chat(callCtx, req)
		return e
	})

	if err != nil {
		return nil, upstreamError(callCtx, err)
	}
	g.recordOutcome(provider, lb, nil, false)
	resp.Provider = req.ChannelType
	return resp, nil
}

// ChatStream 处理流式聊天请求。
// 注意：一旦上游返回 200 OK 开始流式传输，绝不重试；仅在建流前遭遇 429/401/503 等节点故障时在负载均衡组内安全切换。
func (g *gatewayService) ChatStream(ctx context.Context, req *domain.ChatRequest) (<-chan domain.StreamDelta, string, error) {
	if req.Previous != nil {
		node, err := g.responseNode(*req.Previous)
		if err != nil {
			return nil, "", err
		}
		if !node.allowsClient(req) {
			return nil, "", officialClientRequiredError(node.providerType)
		}
		if err := g.prepareNodeRequest(req, node, req.Previous.ActualModel); err != nil {
			return nil, "", err
		}
		ch, err := g.executeChatStream(ctx, node, nil, req)
		if err != nil {
			g.recordOutcome(node, nil, err, true)
			return nil, "", err
		}
		return ch, req.ChannelType, nil
	}

	baseReq := *req
	origModel := req.Model
	tried := make(map[string]bool)
	var (
		lastErr error
		lastReq domain.ChatRequest
	)

	for attempt := 0; attempt < maxLBFailoverAttempts; attempt++ {
		node, model, lb, err := g.selectProviderCandidate(origModel, &baseReq, tried)
		if err != nil {
			if attempt > 0 && lastErr != nil {
				copyRouteMeta(req, &lastReq)
				return nil, "", lastErr
			}
			return nil, "", err
		}

		attemptReq := cloneChatRequestForAttempt(&baseReq)
		if err := g.prepareNodeRequest(&attemptReq, node, model); err != nil {
			copyRouteMeta(req, &attemptReq)
			return nil, "", err
		}

		ch, callErr := g.executeChatStream(ctx, node, lb, &attemptReq)
		if callErr == nil {
			*req = attemptReq
			return ch, attemptReq.ChannelType, nil
		}

		nativeAmbiguous := requiresSingleExecution(&attemptReq)
		canFailover := g.recordOutcome(node, lb, callErr, nativeAmbiguous)
		lastErr = callErr
		lastReq = attemptReq

		if lb == nil || !canFailover || ctx.Err() != nil {
			break
		}
		tried[node.name] = true
		g.logger.Warn("failing over streaming request before stream start to next healthy node",
			logger.String("model", origModel),
			logger.String("failedProvider", node.name),
			logger.Error(callErr),
		)
	}

	copyRouteMeta(req, &lastReq)
	return nil, "", lastErr
}

func (g *gatewayService) executeChatStream(
	ctx context.Context,
	provider *providerNode,
	lb loadbalancer.LoadBalancer[*providerNode],
	req *domain.ChatRequest,
) (<-chan domain.StreamDelta, error) {
	g.logger.Info("routing streaming chat request",
		logger.String("model", req.Model),
		logger.String("provider", provider.Name()),
		logger.String("channel", provider.name),
	)

	ch, err := g.timedStream(ctx, provider, req)
	if err != nil {
		return nil, err
	}
	g.recordOutcome(provider, lb, nil, false)
	return ch, nil
}

// ListModels 返回所有供应商提供的所有可用模型。
func (g *gatewayService) ListModels(ctx context.Context) ([]string, error) {
	g.mu.RLock()
	// 复制所需数据以减少锁持有时间
	configuredModels := make(map[string][]string)
	for k, v := range g.configuredModels {
		configuredModels[k] = v
	}
	providersCopy := make(map[string]*providerNode)
	for k, v := range g.providers {
		providersCopy[k] = v
	}
	g.mu.RUnlock()

	allModels := make([]string, 0)
	seen := make(map[string]bool)

	// 1. 从配置的静态模型列表中获取
	for _, models := range configuredModels {
		for _, model := range models {
			if !seen[model] {
				allModels = append(allModels, model)
				seen[model] = true
			}
		}
	}

	// 2. 如果需要，可以从 Provider 动态获取（目前作为回退或补充）
	// 如果配置了静态模型，通常以此为准。
	// 但如果某个 Provider 没有配置静态模型，我们可能希望尝试调用 API 获取。
	for name, provider := range providersCopy {
		// 如果该 Provider 已经有配置的模型，跳过动态获取以节省 API 调用
		if len(configuredModels[name]) > 0 {
			continue
		}

		models, err := provider.ListModels(ctx)
		if err != nil {
			g.logger.Warn("failed to list models from provider",
				logger.String("provider", name),
				logger.Error(err),
			)
			continue
		}
		for _, model := range models {
			if !seen[model] {
				allModels = append(allModels, model)
				seen[model] = true
			}
		}
	}

	sort.Strings(allModels)
	return allModels, nil
}

// 已保存的响应只能回到原渠道。渠道停用或协议变更时不回退到其他账户。
func (g *gatewayService) responseNode(ref domain.ResponseRef) (*providerNode, error) {
	g.mu.RLock()
	defer g.mu.RUnlock()
	for _, n := range g.providers {
		if n.channelID != ref.ChannelID || n.fingerprint != ref.ChannelFingerprint {
			continue
		}
		// 订阅渠道不支持服务端持久化 Responses，不允许按 response_id 回溯。
		if ref.ResponseID != "" {
			if op, ok := n.Provider.(*openai.Provider); ok && op.IsSubscription() {
				continue
			}
		}
		// 无状态 WebSocket 历史可在原 Chat 或 Anthropic 渠道重放。
		if ref.ResponseID == "" || (n.Name() == "openai" && n.protocol != domain.ProtocolChat) {
			if err := g.checkSingleNodeAvailability(n); err != nil {
				return nil, err
			}
			return n, nil
		}
	}
	return nil, errs.ErrProviderUnavailable
}

func (g *gatewayService) ResponseAction(ctx context.Context, ref domain.ResponseRef, action domain.ResponseAction) (*domain.ChatResponse, error) {
	node, err := g.responseNode(ref)
	if err != nil {
		return nil, err
	}
	p, ok := node.Provider.(*openai.Provider)
	if !ok {
		return nil, errs.ErrProviderUnavailable
	}
	ctx, cancel := context.WithTimeout(ctx, node.timeout)
	defer cancel()
	resp, err := p.ResponseAction(ctx, ref.ResponseID, action)
	return resp, upstreamError(ctx, err)
}

func (g *gatewayService) ListResponseInputs(ctx context.Context, ref domain.ResponseRef, query domain.InputItemQuery) ([]byte, error) {
	node, err := g.responseNode(ref)
	if err != nil {
		return nil, err
	}
	p, ok := node.Provider.(*openai.Provider)
	if !ok {
		return nil, errs.ErrProviderUnavailable
	}
	ctx, cancel := context.WithTimeout(ctx, node.timeout)
	defer cancel()
	body, err := p.ListResponseInputs(ctx, ref.ResponseID, query)
	return body, upstreamError(ctx, err)
}
