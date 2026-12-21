// Package gateway 提供核心网关服务逻辑。
package gateway

import (
	"context"
	"crypto/sha256"
	"fmt"
	"net/http"
	"sort"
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
	"ai-gateway/internal/providers"
	"ai-gateway/internal/providers/anthropic"
	"ai-gateway/internal/providers/openai"
	"ai-gateway/internal/repository"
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
	name        string
	channelID   int64
	protocol    string
	timeout     time.Duration
	fingerprint string
}

func (n *providerNode) ID() string {
	return n.name
}

type gatewayService struct {
	providerRepo    repository.ProviderRepository
	routingRuleRepo repository.RoutingRuleRepository
	loadBalanceRepo repository.LoadBalanceRepository

	mu               sync.RWMutex                                        // 保护配置数据的读写锁
	providers        map[string]*providerNode                            // 名称 -> 供应商
	configuredModels map[string][]string                                 // 供应商名称 -> 模型列表
	typeDefaults     map[string]string                                   // 类型 -> 默认供应商名称
	routes           map[string]config.ModelRoute                        // 精确的模型路由
	prefixRoutes     []prefixRouteEntry                                  // 按优先级排序
	loadBalancers    map[string]loadbalancer.LoadBalancer[*providerNode] // 模型模式 -> 负载均衡器
	httpClient       *http.Client
	httpConfig       config.HTTPConfig
	logger           logger.Logger
}

type prefixRouteEntry struct {
	prefix   string
	provider string
	priority int
}

var _ GatewayService = (*gatewayService)(nil)

// NewGatewayService 创建一个新的网关服务，从数据库加载配置。
func NewGatewayService(
	providerRepo repository.ProviderRepository,
	routingRuleRepo repository.RoutingRuleRepository,
	loadBalanceRepo repository.LoadBalanceRepository,
	l logger.Logger,
) GatewayService {
	return NewConfiguredGateway(providerRepo, routingRuleRepo, loadBalanceRepo, l, config.DefaultConfig())
}

// NewConfiguredGateway 使用同一套 HTTP 配置创建渠道和流式超时策略。
func NewConfiguredGateway(
	providerRepo repository.ProviderRepository,
	routingRuleRepo repository.RoutingRuleRepository,
	loadBalanceRepo repository.LoadBalanceRepository,
	l logger.Logger,
	cfg *config.Config,
) GatewayService {
	g := &gatewayService{
		httpConfig:       cfg.HTTP,
		providerRepo:     providerRepo,
		routingRuleRepo:  routingRuleRepo,
		loadBalanceRepo:  loadBalanceRepo,
		providers:        make(map[string]*providerNode),
		configuredModels: make(map[string][]string),
		typeDefaults:     make(map[string]string),
		routes:           make(map[string]config.ModelRoute),
		loadBalancers:    make(map[string]loadbalancer.LoadBalancer[*providerNode]),
		httpClient:       &http.Client{},
		logger:           l.With(logger.String("service", "gateway")),
	}

	// 初始从数据库加载
	if err := g.Reload(context.Background()); err != nil {
		g.logger.Error("failed to load initial configuration from database", logger.Error(err))
	}

	return g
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

	for _, p := range dbProviders {
		if p.APIKey == "" {
			continue
		}

		var provider providers.Provider
		switch p.Type {
		case "openai":
			provider = openai.NewProvider(
				p.APIKey,
				p.BaseURL,
				g.httpClient,
				g.logger,
			)
		case "anthropic":
			provider = anthropic.NewProvider(
				p.APIKey,
				p.BaseURL,
				g.httpClient,
				g.logger,
			)
		default:
			g.logger.Warn("unknown provider type", logger.String("type", p.Type))
			continue
		}

		// 即使渠道 ID 被复用，也不能把旧会话发送到更换后的地址或上游账号。
		fingerprint := sha256.Sum256([]byte(p.Type + "\x00" + strings.TrimRight(p.BaseURL, "/") + "\x00" + p.APIKey))
		newProviders[p.Name] = &providerNode{
			Provider: provider, name: p.Name, channelID: p.ID, protocol: p.OpenAIProtocol,
			fingerprint: fmt.Sprintf("%x", fingerprint),
			timeout:     providerTimeout(p.TimeoutMs),
		}
		// 存储配置的模型列表
		if len(p.Models) > 0 {
			newConfiguredModels[p.Name] = p.Models
		}

		g.logger.Info("registered provider from database",
			logger.String("name", p.Name),
			logger.String("type", p.Type),
			logger.String("baseURL", p.BaseURL),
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
	g.mu.Lock()
	g.providers = newProviders
	g.configuredModels = newConfiguredModels
	g.typeDefaults = newTypeDefaults
	g.routes = newRoutes
	g.prefixRoutes = newPrefixRoutes
	g.loadBalancers = newLoadBalancers
	g.mu.Unlock()

	g.logger.Info("configuration reloaded from database",
		logger.Int("providers", len(g.providers)),
		logger.Int("routes", len(g.routes)),
		logger.Int("prefixRoutes", len(g.prefixRoutes)),
		logger.Int("loadBalancers", len(g.loadBalancers)),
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

func (g *gatewayService) route(req *domain.ChatRequest) (*providerNode, error) {
	var node *providerNode
	var model string
	var err error
	if req.Previous != nil {
		node, err = g.responseNode(*req.Previous)
		model = req.Previous.ActualModel
	} else {
		node, model, err = g.selectProvider(req.Model)
	}
	if err != nil {
		return nil, err
	}
	upstream := node.Name()
	if upstream == domain.ProtocolOpenAI && (node.protocol == domain.ProtocolResponses ||
		(node.protocol != domain.ProtocolChat && req.Responses != nil)) {
		upstream = domain.ProtocolResponses
	}
	// 仅选一次渠道。延迟到此处解码可避免同协议请求丢失未知字段。
	err = converter.PrepareMessageRequest(req, upstream)
	req.Model = model
	req.ChannelFingerprint = node.fingerprint
	req.ChannelID, req.ChannelName, req.ChannelType = node.channelID, node.name, upstream
	if err != nil {
		return nil, err
	}
	if upstream == domain.ProtocolResponses {
		return node, nil
	}
	if req.ResponseOperation != domain.CreateResponse {
		return nil, errs.New(errs.CodeInvalidRequest, "This endpoint requires a native Responses channel")
	} else if req.StoreResponse || req.Background || req.PreviousResponseID != "" {
		return nil, errs.New(errs.CodeInvalidRequest, "Stored responses require a native Responses channel")
	} else if req.Responses != nil {
		if err := converter.ResponsesToChat(req); err != nil {
			return nil, err
		}
	}
	return node, nil
}

func (g *gatewayService) selectProvider(model string) (*providerNode, string, error) {
	g.mu.RLock()
	defer g.mu.RUnlock()

	// 1. 检查精确路由
	if route, ok := g.routes[model]; ok {
		provider, ok := g.providers[route.Provider]
		if !ok {
			return nil, "", fmt.Errorf("%w: %s", errs.ErrProviderNotFound, route.Provider)
		}
		actualModel := route.ActualModel
		if actualModel == "" {
			actualModel = model
		}
		g.logger.Debug("using exact route", logger.String("model", model), logger.String("provider", route.Provider))
		return provider, actualModel, nil
	}

	// 2. 检查负载均衡
	if lb, ok := g.loadBalancers[model]; ok {
		node, err := lb.Select()
		if err == nil && node != nil {
			g.logger.Debug("using load balancer", logger.String("model", model), logger.String("provider", node.ID()))
			return node, model, nil
		}
	}

	// 3. 检查前缀路由
	for _, entry := range g.prefixRoutes {
		if strings.HasPrefix(strings.ToLower(model), strings.ToLower(entry.prefix)) {
			provider, ok := g.providers[entry.provider]
			if ok {
				g.logger.Debug("using prefix route",
					logger.String("model", model),
					logger.String("prefix", entry.prefix),
					logger.String("provider", entry.provider),
				)
				return provider, model, nil
			}
		}
	}

	// 4. 回退到类型默认值
	providerType := g.detectProviderType(model)
	providerName := g.typeDefaults[providerType]
	if providerName == "" {
		return nil, "", fmt.Errorf("%w: no provider for type %s", errs.ErrProviderNotFound, providerType)
	}

	provider, ok := g.providers[providerName]
	if !ok {
		return nil, "", fmt.Errorf("%w: %s", errs.ErrProviderNotFound, providerName)
	}

	g.logger.Debug("using type default",
		logger.String("model", model),
		logger.String("type", providerType),
		logger.String("provider", providerName),
	)
	return provider, model, nil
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
	provider, err := g.route(req)
	if err != nil {
		return nil, err
	}

	g.logger.Info("routing chat request",
		logger.String("model", req.Model),
		logger.String("provider", provider.Name()),
		logger.Any("stream", req.Stream),
	)

	ctx, cancel := context.WithTimeout(ctx, provider.timeout)
	defer cancel()
	var resp *domain.ChatResponse
	cfg := retry.DefaultConfig
	// 原生请求可能包含上游托管工具，执行结果未知时避免自动重放。
	if req.ChannelType == domain.ProtocolResponses || req.IsNative() {
		cfg.MaxAttempts = 1
	}
	err = retry.Do(ctx, cfg, func() error {
		var e error
		resp, e = provider.Chat(ctx, req)
		// 如果需要，可以在这里决定哪些错误不需要重试
		return e
	})

	if err != nil {
		return nil, upstreamError(ctx, err)
	}
	resp.Provider = req.ChannelType
	return resp, nil
}

// ChatStream 处理流式聊天请求。
// 注意：流式请求不使用重试，因为一旦开始流式传输，重试会导致数据丢失或重复。
func (g *gatewayService) ChatStream(ctx context.Context, req *domain.ChatRequest) (<-chan domain.StreamDelta, string, error) {
	provider, err := g.route(req)
	if err != nil {
		return nil, "", err
	}

	g.logger.Info("routing streaming chat request",
		logger.String("model", req.Model),
		logger.String("provider", provider.Name()),
	)

	// 流式请求不重试 - 重试会导致：
	// 1. 之前的 channel 可能已经开始发送数据
	// 2. 客户端可能收到重复或乱序的数据
	// 3. 无法保证数据完整性
	ch, err := g.timedStream(ctx, provider, req)
	if err != nil {
		return nil, "", err
	}
	return ch, req.ChannelType, nil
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

	var allModels []string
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
		// 无状态 WebSocket 历史可在原 Chat 或 Anthropic 渠道重放。
		if ref.ResponseID == "" || (n.Name() == "openai" && n.protocol != domain.ProtocolChat) {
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
