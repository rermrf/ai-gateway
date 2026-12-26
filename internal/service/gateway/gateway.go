// Package gateway 提供核心网关服务逻辑。
package gateway

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/redis/go-redis/v9"
	"golang.org/x/sync/singleflight"

	"ai-gateway/config"
	"ai-gateway/internal/converter"
	"ai-gateway/internal/domain"
	"ai-gateway/internal/errs"
	"ai-gateway/internal/pkg/loadbalancer"
	"ai-gateway/internal/pkg/logger"
	"ai-gateway/internal/pkg/metrics"
	"ai-gateway/internal/pkg/redislease"
	"ai-gateway/internal/pkg/retry"
	"ai-gateway/internal/pkg/upstreamproxy"
	"ai-gateway/internal/providers"
	"ai-gateway/internal/providers/headers"
	"ai-gateway/internal/providers/openai"
	"ai-gateway/internal/repository"
	"ai-gateway/internal/repository/cache/scheduling"
	"ai-gateway/internal/service/modelrate"
	providerfactory "ai-gateway/internal/service/providerfactory"
	"ai-gateway/internal/service/provideroauth"
	"ai-gateway/internal/service/traffic"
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
	costMultiplier *float64
	modelLimits    sync.Map // 实际模型名 -> 本实例该渠道专属窗口的恢复时间
	quotaKey       string
	organizationID string
	catalog        modelCatalog
	buckets        []redislease.Bucket
	accountID      string
	bindingID      string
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

type gatewayService struct {
	*traffic.Meter
	meter            *metrics.Meter
	discoverChannels bool
	rates            modelrate.Service
	toolPrices       map[string]float64
	tables           map[int64]*routeTable
	store            *scheduling.Store
	scheduler        config.SchedulerConfig
	preferences      *domain.SchedulingSettings
	quotaWrites      quotaBuffer
	quotaQueries     singleflight.Group
	catalogSyncAt    atomic.Int64
	catalogSlots     chan struct{}
	quotaSlots       chan struct{}
	scheduleRepo     repository.SchedulingRepository
	reloadMu         sync.Mutex
	version          string
	resync           atomic.Bool
	publishPending   bool
	retryPending     bool
	providerRepo     repository.ProviderRepository
	routingRuleRepo  repository.RoutingRuleRepository
	loadBalanceRepo  repository.LoadBalanceRepository
	oauthSvc         provideroauth.Service
	providerFactory  *providerfactory.Factory

	mu           sync.RWMutex             // 保护配置数据的读写锁
	providers    map[string]*providerNode // 名称 -> 供应商
	typeDefaults map[string]string        // 类型 -> 默认供应商名称
	health       *channelHealthTracker
	proxyMgr     *upstreamproxy.Manager
	httpConfig   config.HTTPConfig
	logger       logger.Logger
}

type prefixRouteEntry struct {
	prefix   string
	provider string
	priority int
}

var (
	_ traffic.Reporter                 = (*gatewayService)(nil)
	_ QuotaManager                     = (*gatewayService)(nil)
	_ GatewayService                   = (*gatewayService)(nil)
	_ GroupGateway                     = (*gatewayService)(nil)
	_ SettingsManager                  = (*gatewayService)(nil)
	_ LoadReporter                     = (*gatewayService)(nil)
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
	return NewScheduledGateway(providerRepo, routingRuleRepo, loadBalanceRepo, oauthSvc, proxyMgr, l, cfg, nil)
}

// NewScheduledGateway 注入各实例共享的 Redis 调度存储。
func NewScheduledGateway(
	providerRepo repository.ProviderRepository,
	routingRuleRepo repository.RoutingRuleRepository,
	loadBalanceRepo repository.LoadBalanceRepository,
	oauthSvc provideroauth.Service,
	proxyMgr *upstreamproxy.Manager,
	l logger.Logger,
	cfg *config.Config,
	rdb redis.Cmdable,
) GatewayService {
	return NewManagedGateway(providerRepo, routingRuleRepo, loadBalanceRepo, oauthSvc, proxyMgr, l, cfg, rdb, nil, nil)
}

// NewManagedGateway 加载全局调度配置，使用 Redis 版本通知其他实例。
func NewManagedGateway(
	providerRepo repository.ProviderRepository,
	routingRuleRepo repository.RoutingRuleRepository,
	loadBalanceRepo repository.LoadBalanceRepository,
	oauthSvc provideroauth.Service,
	proxyMgr *upstreamproxy.Manager,
	l logger.Logger,
	cfg *config.Config,
	rdb redis.Cmdable,
	scheduleRepo repository.SchedulingRepository,
	rates modelrate.Service,
) ManagedGateway {
	return NewMonitoredGateway(providerRepo, routingRuleRepo, loadBalanceRepo, oauthSvc, proxyMgr, l, cfg, rdb, scheduleRepo, rates, nil)
}

// NewMonitoredGateway 与 HTTP 入口共用同一份有界指标目录。
func NewMonitoredGateway(
	providerRepo repository.ProviderRepository,
	routingRuleRepo repository.RoutingRuleRepository,
	loadBalanceRepo repository.LoadBalanceRepository,
	oauthSvc provideroauth.Service,
	proxyMgr *upstreamproxy.Manager,
	l logger.Logger,
	cfg *config.Config,
	rdb redis.Cmdable,
	scheduleRepo repository.SchedulingRepository,
	rates modelrate.Service,
	m *metrics.Meter,
) ManagedGateway {
	scheduler := cfg.Scheduler
	if scheduler.Concurrency.LeaseTTL == 0 {
		scheduler = config.DefaultScheduler()
	}
	if proxyMgr == nil {
		proxyMgr = upstreamproxy.NewDefaultManager()
	}
	g := &gatewayService{
		meter:            m,
		discoverChannels: cfg.Monitoring.DiscoverChannels && len(cfg.MetricsChannels) == 0,
		Meter:            traffic.NewMeter(rdb, l),
		rates:            rates,
		toolPrices:       maps.Clone(cfg.ResponsesToolPrices),
		store:            scheduling.New(rdb, scheduler),
		scheduler:        scheduler,
		scheduleRepo:     scheduleRepo,
		catalogSlots:     make(chan struct{}, 3),
		quotaSlots:       make(chan struct{}, 3),
		httpConfig:       cfg.HTTP,
		providerRepo:     providerRepo,
		routingRuleRepo:  routingRuleRepo,
		loadBalanceRepo:  loadBalanceRepo,
		oauthSvc:         oauthSvc,
		providerFactory:  providerfactory.New(proxyMgr, oauthSvc, l),
		providers:        make(map[string]*providerNode),
		typeDefaults:     make(map[string]string),
		health:           newChannelHealthTracker(),
		proxyMgr:         proxyMgr,
		logger:           l.With(logger.String("service", "gateway")),
	}

	if oauthSvc != nil {
		oauthSvc.RegisterObserver(g)
	}

	// 初始从数据库加载
	if err := g.load(context.Background(), false, false); err != nil {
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
	// 旧版 Claude 绑定可能仅有组织 ID，首次刷新获得账号 UUID 后必须重新计算容量。
	g.mu.RLock()
	var source *providerNode
	for _, n := range g.providers {
		if n.channelID == providerID {
			source = n
			break
		}
	}
	g.mu.RUnlock()
	if source != nil && g.oauthSvc != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		st, err := g.oauthSvc.GetStatus(ctx, providerID)
		if err == nil && st != nil && (st.AccountID != source.accountID ||
			st.BindingID != source.bindingID || st.OrganizationID != source.organizationID) {
			if err := g.Reload(ctx); err != nil {
				g.logger.Warn("failed to refresh account scheduling", logger.Error(err))
			}
		}
	}
	g.logger.Info("recovered provider channel after oauth refresh",
		logger.Int64("channelId", providerID),
	)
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

func (node *providerNode) upstreamProtocol(req *domain.ChatRequest) string {
	upstream := node.Name()
	if upstream == domain.ProtocolOpenAI && (node.protocol == domain.ProtocolResponses ||
		(node.protocol != domain.ProtocolChat && req.Responses != nil)) {
		upstream = domain.ProtocolResponses
	}
	return upstream
}

func (g *gatewayService) prepareNodeRequest(req *domain.ChatRequest, node *providerNode, model string) error {
	upstream := node.upstreamProtocol(req)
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

// checkSingleNodeAvailability 检查单节点直连路由的可用性。
// 永久隔离（如 OAuth 失效或 401）必须立即拦截；仅临时冷却且无备选节点时允许继续探测上游（同时保留健康快照供管理后台观测）。
func (g *gatewayService) checkSingleNodeAvailability(node *providerNode) error {
	_, isolated, _ := g.health.status(node.channelID)
	if isolated {
		return errs.ErrProviderUnavailable
	}
	return nil
}

const maxLBFailoverAttempts = 3

func cloneChatRequestForAttempt(src *domain.ChatRequest) domain.ChatRequest {
	cp := *src
	if src.Responses != nil {
		cp.Responses = maps.Clone(src.Responses)
	}
	if src.Inbound != nil {
		in := *src.Inbound
		in.Fields = maps.Clone(src.Inbound.Fields)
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
	model string,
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
		if upstream.ModelRejected && node.catalog.subscription != nil {
			return true
		}
		switch upstream.Status {
		case http.StatusTooManyRequests:
			if upstream.ModelOnly {
				// 不对整个渠道报告失败。较晚到达的短冷却不能提前清除已知限制。
				until := time.Now().Add(upstream.RetryAfter)
				for {
					existing, loaded := node.modelLimits.LoadOrStore(model, until)
					if !loaded || !existing.(time.Time).Before(until) || node.modelLimits.CompareAndSwap(model, existing, until) {
						break
					}
				}
				return true
			}
			reason := "上游限流 (HTTP 429)"
			if errors.Is(err, errs.ErrSubscriptionQuotaExhausted) {
				reason = "上游订阅额度已耗尽 (HTTP 429)"
			}
			d := g.health.markRateLimitCooldown(node.channelID, upstream.RetryAfter, reason)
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

func detectProviderType(model string) string {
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
	result, err := g.dispatch(ctx, req, false)
	return result.response, err
}

func (g *gatewayService) executeChat(
	ctx context.Context,
	provider *providerNode,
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
	repeated := false
	err := retry.Do(callCtx, cfg, func() error {
		ctx, attempt := metrics.NewAttempt(callCtx, provider.Name(), provider.channelID, req.Scheduling.Failovers > 0, repeated)
		repeated = true
		var e error
		resp, e = provider.Chat(ctx, req)
		reason := "completed"
		if e != nil {
			reason = "provider_error"
		} else if resp != nil {
			switch resp.Status {
			case "failed":
				reason = "upstream_error"
			case "cancelled":
				reason = "upstream_cancelled"
			case "incomplete":
				reason = "incomplete"
			case "queued", "in_progress":
				reason = "accepted"
			}
		}
		attempt.Finish(reason)
		return e
	})

	if err != nil {
		return nil, upstreamError(callCtx, err)
	}
	resp.Provider = req.ChannelType
	return resp, nil
}

// ChatStream 处理流式聊天请求。
// 注意：一旦上游返回 200 OK 开始流式传输，绝不重试；仅在建流前遭遇 429/401/503 等节点故障时在负载均衡组内安全切换。
func (g *gatewayService) ChatStream(ctx context.Context, req *domain.ChatRequest) (<-chan domain.StreamDelta, string, error) {
	result, err := g.dispatch(ctx, req, true)
	if err != nil {
		return nil, "", err
	}
	return result.stream, req.ChannelType, nil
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
	if err := g.syncVersion(ctx); err != nil {
		return nil, err
	}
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
	if err := g.syncVersion(ctx); err != nil {
		return nil, err
	}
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
