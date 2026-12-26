// Package handler 提供 AI 网关的 HTTP 请求处理器。
package handler

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"ai-gateway/internal/api/http/ginx"
	"ai-gateway/internal/api/http/middleware"
	"ai-gateway/internal/domain"
	"ai-gateway/internal/errs"
	"ai-gateway/internal/pkg/logger"
	"ai-gateway/internal/service/apikey"
	"ai-gateway/internal/service/auth"
	"ai-gateway/internal/service/catalog"
	"ai-gateway/internal/service/gateway"
	"ai-gateway/internal/service/loadbalance"
	"ai-gateway/internal/service/modelrate"
	"ai-gateway/internal/service/monitoring"
	"ai-gateway/internal/service/provider"
	"ai-gateway/internal/service/providergroup"
	"ai-gateway/internal/service/provideroauth"
	"ai-gateway/internal/service/proxy"
	"ai-gateway/internal/service/routingrule"
	"ai-gateway/internal/service/usage"
	"ai-gateway/internal/service/user"
	"ai-gateway/internal/service/wallet"
)

// AdminHandler 处理管理后台 API 请求。
type AdminHandler struct {
	monitoring       *monitoring.Service
	catalog          catalog.Service
	groups           providergroup.Service
	jwtAuth          gin.HandlerFunc
	providerSvc      provider.Service
	providerOAuthSvc provideroauth.Service
	routingRuleSvc   routingrule.Service
	loadBalanceSvc   loadbalance.Service
	apiKeySvc        apikey.Service
	userSvc          user.Service
	usageSvc         usage.Service
	gatewaySvc       gateway.GatewayService
	modelRateSvc     modelrate.Service
	walletSvc        wallet.Service
	proxyHandler     *ProxyHandler
	billingHandler   *BillingHandler
	logger           logger.Logger
}

// NewAdminHandler 创建一个新的 AdminHandler。
func NewAdminHandler(
	providerSvc provider.Service,
	providerOAuthSvc provideroauth.Service,
	routingRuleSvc routingrule.Service,
	loadBalanceSvc loadbalance.Service,
	apiKeySvc apikey.Service,
	userSvc user.Service,
	usageSvc usage.Service,
	gatewaySvc gateway.GatewayService,
	modelRateSvc modelrate.Service,
	walletSvc wallet.Service,
	authService *auth.AuthService,
	l logger.Logger,
) *AdminHandler {
	return &AdminHandler{
		jwtAuth:          middleware.JWTAuth(authService),
		providerSvc:      providerSvc,
		providerOAuthSvc: providerOAuthSvc,
		routingRuleSvc:   routingRuleSvc,
		loadBalanceSvc:   loadBalanceSvc,
		apiKeySvc:        apiKeySvc,
		userSvc:          userSvc,
		usageSvc:         usageSvc,
		gatewaySvc:       gatewaySvc,
		modelRateSvc:     modelRateSvc,
		walletSvc:        walletSvc,
		proxyHandler:     NewProxyHandler(nil),
		billingHandler:   NewBillingHandler(nil, l),
		logger:           l.With(logger.String("handler", "admin")),
	}
}

// WithProxy injects the service used by administrative proxy endpoints.
func (h *AdminHandler) WithProxy(svc proxy.Service) *AdminHandler {
	h.proxyHandler = NewProxyHandler(svc)
	return h
}

// RegisterRoutes 注册管理员接口路由。
func (h *AdminHandler) RegisterRoutes(server *gin.Engine) {
	g := server.Group("/api/admin", h.jwtAuth)
	if h.userSvc != nil {
		g.Use(middleware.ActiveAccount(h.userSvc))
	}
	g.Use(middleware.RequireAdmin())

	if h.monitoring != nil {
		g.GET("/monitoring/live", h.liveMetrics)
		g.GET("/monitoring/summary", monitoringWindow(h.monitoring.Summary))
		g.GET("/monitoring/alerts", monitoringWindow(h.monitoring.Alerts))
		g.GET("/monitoring/traces", h.traces)
		g.GET("/monitoring/traces/:traceId", h.traceDetail)
		g.GET("/monitoring/models", monitoringWindow(h.monitoring.Models))
		g.GET("/monitoring/channels", h.channelQuality)
		g.GET("/monitoring/channels/:id", h.channelQuality)
	}
	if h.groups != nil {
		h.registerProviderGroups(g)
	}
	// Provider 管理
	g.GET("/providers", h.ListProviders)
	g.POST("/providers", h.CreateProvider)
	g.POST("/providers/fetch-models", h.FetchProviderModels)
	g.POST("/providers/:id/fetch-models", h.FetchProviderModelsByID)
	g.POST("/providers/:id/oauth/openai/start", h.StartOpenAIProviderOAuth)
	g.POST("/providers/:id/oauth/openai/complete", h.CompleteOpenAIProviderOAuth)
	g.POST("/providers/:id/oauth/openai/import", h.ImportOpenAIProviderOAuth)
	g.POST("/providers/:id/oauth/openai/refresh", h.RefreshOpenAIProviderOAuth)
	g.DELETE("/providers/:id/oauth/openai", h.DisconnectOpenAIProviderOAuth)
	g.POST("/providers/:id/oauth/anthropic/start", h.StartAnthropicProviderOAuth)
	g.POST("/providers/:id/oauth/anthropic/complete", h.CompleteAnthropicProviderOAuth)
	g.POST("/providers/:id/oauth/anthropic/import", h.ImportAnthropicProviderOAuth)
	g.POST("/providers/:id/oauth/anthropic/refresh", h.RefreshAnthropicProviderOAuth)
	g.DELETE("/providers/:id/oauth/anthropic", h.DisconnectAnthropicProviderOAuth)
	g.GET("/oauth-providers", h.ListOAuthProviders)
	g.POST("/oauth-providers/start", h.startSubscription)
	g.POST("/oauth-providers", h.createSubscription)
	g.GET("/oauth-providers/models", h.subscriptionModelList)
	g.POST("/oauth-providers/:id/models", h.subscriptionModelAction)
	g.PUT("/oauth-providers/:id/models", h.subscriptionModelAction)
	g.GET("/oauth-providers/quota", h.subscriptionQuotas)
	g.POST("/oauth-providers/:id/quota", h.refreshSubscriptionQuota)
	g.POST("/oauth-providers/batch-quota", h.refreshQuotaBatch)
	g.POST("/oauth-providers/batch-refresh", h.BatchRefreshOAuthProviders)
	g.POST("/oauth-providers/batch-probe", h.BatchProbeOAuthProviders)
	g.POST("/oauth-providers/batch-enabled", h.BatchSetOAuthProvidersEnabled)
	g.GET("/providers/:id", h.GetProvider)
	g.PUT("/providers/:id", h.UpdateProvider)
	g.DELETE("/providers/:id", h.DeleteProvider)

	// 路由规则管理
	g.GET("/routing-rules", h.ListRoutingRules)
	g.POST("/routing-rules", h.CreateRoutingRule)
	g.PUT("/routing-rules/:id", h.UpdateRoutingRule)
	g.DELETE("/routing-rules/:id", h.DeleteRoutingRule)

	// 负载均衡管理
	g.GET("/providers/load", h.ChannelLoads)
	g.GET("/concurrency-groups", h.ListConcurrencyGroups)
	g.POST("/concurrency-groups", h.SaveConcurrencyGroup)
	g.PUT("/concurrency-groups/:id", h.SaveConcurrencyGroup)
	g.DELETE("/concurrency-groups/:id", h.DeleteConcurrencyGroup)
	g.GET("/load-balance-groups", h.ListLoadBalanceGroups)
	g.POST("/load-balance-groups", h.CreateLoadBalanceGroup)
	g.PUT("/load-balance-groups/:id/sticky", h.SetStickyEnabled)
	g.PUT("/load-balance-groups/:id", h.UpdateLoadBalanceGroup)
	g.DELETE("/load-balance-groups/:id", h.DeleteLoadBalanceGroup)

	// 模型费率管理
	g.GET("/model-rates", h.ListModelRates)
	g.GET("/model-rates/catalog", h.ModelRateCatalog)
	g.POST("/model-rates", h.CreateModelRate)
	g.PUT("/model-rates/:id", h.UpdateModelRate)
	g.DELETE("/model-rates/:id", h.DeleteModelRate)

	// 钱包管理 (管理员充值)
	g.POST("/users/:id/top-up", h.TopUpUserWallet)
	g.GET("/users/:id/wallet", h.GetUserWallet)

	// API Key 管理（全局）
	g.GET("/api-keys", h.ListAPIKeys)
	g.GET("/api-keys/load", h.keyLoads)
	g.PUT("/api-keys/:id/concurrency", h.setKeyConcurrency)
	g.DELETE("/api-keys/:id", h.DeleteAPIKey)

	// 用户管理
	g.GET("/users", h.ListUsers)
	g.GET("/users/load", h.userLoads)
	g.GET("/users/:id", h.GetUser)
	g.PUT("/users/:id", h.UpdateUser)
	g.DELETE("/users/:id", h.DeleteUser)

	// 仪表盘统计
	g.GET("/dashboard/stats", h.DashboardStats)
	g.GET("/dashboard/trend", h.DashboardTrend)
	g.GET("/traffic", h.globalTraffic)

	// 全局使用统计
	g.GET("/usage/global", h.GetGlobalUsage)

	// 审计日志列表
	g.GET("/usage-logs", h.ListUsageLogs)
	h.billingHandler.RegisterRoutes(g)

	// 使用量排行榜
	g.GET("/usage/leaderboard", h.GetUsageLeaderboard)
	g.GET("/usage/channels", h.channelUsage("channel_id"))
	g.GET("/usage/channels/:id", h.channelUsage("summary"))
	g.GET("/usage/channels/:id/trend", h.channelUsage("trend"))
	g.GET("/usage/channels/:id/breakdown", h.channelUsage("breakdown"))

	// 全局代理设置与连通性检测
	g.GET("/settings/scheduler", h.SchedulingSettings)
	g.PUT("/settings/scheduler", h.SchedulingSettings)
	h.proxyHandler.RegisterRoutes(g)
}

// --- Provider 管理 API ---

func (h *AdminHandler) FetchProviderModels(c *gin.Context) {
	var req struct {
		HeaderPolicy domain.HeaderPolicy `json:"headerPolicy"`
		Type         string              `json:"type" binding:"required,oneof=openai anthropic"`
		BaseURL      string              `json:"baseURL" binding:"required,max=256"`
		APIKey       string              `json:"apiKey" binding:"required,max=512"`
		ProxyMode    string              `json:"proxyMode" binding:"omitempty,oneof=global direct custom"`
		ProxyURL     string              `json:"proxyURL" binding:"max=512"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		ginx.Fail(c, errs.CodeInvalidParameter, "请检查供应商类型、Base URL、API Key 与代理配置")
		return
	}
	models, err := h.providerSvc.FetchModels(c.Request.Context(), req.Type, req.BaseURL, req.APIKey, req.HeaderPolicy, req.ProxyMode, req.ProxyURL)
	if err != nil {
		ginx.FromErr(c, err)
		return
	}
	ginx.OK(c, gin.H{"models": models, "total": len(models)})
}

func (h *AdminHandler) FetchProviderModelsByID(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		ginx.Fail(c, errs.CodeInvalidParameter, "invalid id")
		return
	}
	models, err := h.fetchChannelModels(c.Request.Context(), id, c.Query("refresh") != "0")
	if err != nil {
		ginx.FromErr(c, err)
		return
	}
	ginx.OK(c, gin.H{"models": models, "total": len(models)})
}

func (h *AdminHandler) StartOpenAIProviderOAuth(c *gin.Context) {
	if h.providerOAuthSvc == nil {
		ginx.Fail(c, errs.CodeProviderUnavailable, "OpenAI OAuth 服务未启用")
		return
	}
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		ginx.Fail(c, errs.CodeInvalidParameter, "invalid id")
		return
	}
	res, err := h.providerOAuthSvc.StartOpenAIPKCE(c.Request.Context(), id, middleware.GetUserID(c))
	if err != nil {
		ginx.FromErr(c, err)
		return
	}
	ginx.OK(c, res)
}

func (h *AdminHandler) CompleteOpenAIProviderOAuth(c *gin.Context) {
	if h.providerOAuthSvc == nil {
		ginx.Fail(c, errs.CodeProviderUnavailable, "OpenAI OAuth 服务未启用")
		return
	}
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		ginx.Fail(c, errs.CodeInvalidParameter, "invalid id")
		return
	}
	var req struct {
		CallbackURL string `json:"callbackURL"`
		Code        string `json:"code"`
		State       string `json:"state"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		ginx.Fail(c, errs.CodeInvalidParameter, "请提供回调 URL 或授权码")
		return
	}
	status, err := h.providerOAuthSvc.CompleteOpenAIPKCE(
		c.Request.Context(), id, middleware.GetUserID(c), req.CallbackURL, req.Code, req.State,
	)
	if err != nil {
		ginx.FromErr(c, err)
		return
	}
	if err := h.gatewaySvc.Reload(c.Request.Context()); err != nil {
		h.logger.Warn("failed to reload gateway configuration after oauth login", logger.Error(err))
	}
	ginx.OK(c, status)
}

func (h *AdminHandler) ImportOpenAIProviderOAuth(c *gin.Context) {
	if h.providerOAuthSvc == nil {
		ginx.Fail(c, errs.CodeProviderUnavailable, "OpenAI OAuth 服务未启用")
		return
	}
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		ginx.Fail(c, errs.CodeInvalidParameter, "invalid id")
		return
	}
	var req struct {
		AuthJSON string `json:"authJson" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		ginx.Fail(c, errs.CodeInvalidParameter, "请提供 auth.json 凭据内容")
		return
	}
	status, err := h.providerOAuthSvc.ImportOpenAIAuthJSON(c.Request.Context(), id, req.AuthJSON)
	if err != nil {
		ginx.FromErr(c, err)
		return
	}
	if err := h.gatewaySvc.Reload(c.Request.Context()); err != nil {
		h.logger.Warn("failed to reload gateway configuration after oauth import", logger.Error(err))
	}
	ginx.OK(c, status)
}

func (h *AdminHandler) RefreshOpenAIProviderOAuth(c *gin.Context) {
	if h.providerOAuthSvc == nil {
		ginx.Fail(c, errs.CodeProviderUnavailable, "OpenAI OAuth 服务未启用")
		return
	}
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		ginx.Fail(c, errs.CodeInvalidParameter, "invalid id")
		return
	}
	if _, err := h.providerOAuthSvc.ForceRefresh(c.Request.Context(), id, ""); err != nil {
		ginx.FromErr(c, err)
		return
	}
	status, err := h.providerOAuthSvc.GetStatus(c.Request.Context(), id)
	if err != nil {
		ginx.FromErr(c, err)
		return
	}
	if err := h.gatewaySvc.Reload(c.Request.Context()); err != nil {
		h.logger.Warn("failed to reload gateway configuration after oauth refresh", logger.Error(err))
	}
	ginx.OK(c, status)
}

func (h *AdminHandler) DisconnectOpenAIProviderOAuth(c *gin.Context) {
	if h.providerOAuthSvc == nil {
		ginx.Fail(c, errs.CodeProviderUnavailable, "OpenAI OAuth 服务未启用")
		return
	}
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		ginx.Fail(c, errs.CodeInvalidParameter, "invalid id")
		return
	}
	if err := h.providerOAuthSvc.Disconnect(c.Request.Context(), id); err != nil {
		ginx.FromErr(c, err)
		return
	}
	if err := h.gatewaySvc.Reload(c.Request.Context()); err != nil {
		h.logger.Warn("failed to reload gateway configuration after oauth disconnect", logger.Error(err))
	}
	ginx.OK(c, gin.H{"message": "disconnected"})
}

func (h *AdminHandler) StartAnthropicProviderOAuth(c *gin.Context) {
	if h.providerOAuthSvc == nil {
		ginx.Fail(c, errs.CodeProviderUnavailable, "Claude OAuth 服务未启用")
		return
	}
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		ginx.Fail(c, errs.CodeInvalidParameter, "invalid id")
		return
	}
	res, err := h.providerOAuthSvc.StartAnthropicPKCE(c.Request.Context(), id, middleware.GetUserID(c))
	if err != nil {
		ginx.FromErr(c, err)
		return
	}
	ginx.OK(c, res)
}

func (h *AdminHandler) CompleteAnthropicProviderOAuth(c *gin.Context) {
	if h.providerOAuthSvc == nil {
		ginx.Fail(c, errs.CodeProviderUnavailable, "Claude OAuth 服务未启用")
		return
	}
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		ginx.Fail(c, errs.CodeInvalidParameter, "invalid id")
		return
	}
	var req struct {
		CallbackURL string `json:"callbackURL"`
		Code        string `json:"code"`
		State       string `json:"state"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		ginx.Fail(c, errs.CodeInvalidParameter, "请提供授权码（code#state）或回调 URL")
		return
	}
	status, err := h.providerOAuthSvc.CompleteAnthropicPKCE(
		c.Request.Context(), id, middleware.GetUserID(c), req.CallbackURL, req.Code, req.State,
	)
	if err != nil {
		ginx.FromErr(c, err)
		return
	}
	if err := h.gatewaySvc.Reload(c.Request.Context()); err != nil {
		h.logger.Warn("failed to reload gateway configuration after anthropic oauth login", logger.Error(err))
	}
	ginx.OK(c, status)
}

func (h *AdminHandler) ImportAnthropicProviderOAuth(c *gin.Context) {
	if h.providerOAuthSvc == nil {
		ginx.Fail(c, errs.CodeProviderUnavailable, "Claude OAuth 服务未启用")
		return
	}
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		ginx.Fail(c, errs.CodeInvalidParameter, "invalid id")
		return
	}
	var req struct {
		AuthInput string `json:"authInput"`
		AuthJSON  string `json:"authJson"`
		Token     string `json:"token"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		ginx.Fail(c, errs.CodeInvalidParameter, "请提供 setup-token 或 .credentials.json 内容")
		return
	}
	rawInput := req.AuthInput
	if rawInput == "" {
		rawInput = req.AuthJSON
	}
	if rawInput == "" {
		rawInput = req.Token
	}
	status, err := h.providerOAuthSvc.ImportAnthropicAuth(c.Request.Context(), id, rawInput)
	if err != nil {
		ginx.FromErr(c, err)
		return
	}
	if err := h.gatewaySvc.Reload(c.Request.Context()); err != nil {
		h.logger.Warn("failed to reload gateway configuration after anthropic oauth import", logger.Error(err))
	}
	ginx.OK(c, status)
}

func (h *AdminHandler) RefreshAnthropicProviderOAuth(c *gin.Context) {
	h.RefreshOpenAIProviderOAuth(c)
}

func (h *AdminHandler) DisconnectAnthropicProviderOAuth(c *gin.Context) {
	h.DisconnectOpenAIProviderOAuth(c)
}

// ListProviders 获取所有提供商列表。
func (h *AdminHandler) ListProviders(c *gin.Context) {
	providers, err := h.providerSvc.List(c.Request.Context())
	if err != nil {
		h.logger.Error("failed to list providers", logger.Error(err))
		ginx.FromErr(c, err)
		return
	}
	if h.groups != nil {
		if err := h.groups.PopulateMemberships(c.Request.Context(), providers); err != nil {
			ginx.FromErr(c, err)
			return
		}
	}
	ginx.OK(c, providers)
}

// GetProvider 获取单个提供商详情。
func (h *AdminHandler) GetProvider(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		ginx.Fail(c, errs.CodeInvalidParameter, "invalid id")
		return
	}

	provider, err := h.providerSvc.GetByID(c.Request.Context(), id)
	if err != nil {
		h.logger.Error("failed to get provider", logger.Error(err))
		ginx.FromErr(c, err)
		return
	}
	if provider == nil {
		ginx.Fail(c, errs.CodeNotFound, "provider not found")
		return
	}
	if h.groups != nil {
		rows := []domain.Provider{*provider}
		if err := h.groups.PopulateMemberships(c.Request.Context(), rows); err != nil {
			ginx.FromErr(c, err)
			return
		}
		provider = &rows[0]
	}
	ginx.OK(c, provider)
}

// CreateProviderRequest 创建提供商的请求体。
type CreateProviderRequest struct {
	CostMultiplier     nullableField[float64] `json:"costMultiplier"`
	ProviderGroupIDs   []int64                `json:"providerGroupIds" binding:"omitempty,max=1024,dive,gt=0"`
	MaxConcurrency     *int                   `json:"maxConcurrency" binding:"omitempty,min=0,max=1000000"`
	ConcurrencyGroupID *int64                 `json:"concurrencyGroupId" binding:"omitempty,min=0"`
	HeaderPolicy       *domain.HeaderPolicy   `json:"headerPolicy"`
	AuthType           string                 `json:"authType" binding:"omitempty,oneof=api_key openai_oauth anthropic_oauth"`
	OpenAIProtocol     string                 `json:"openaiProtocol" binding:"omitempty,oneof=auto chat_completions responses"`
	Name               string                 `json:"name" binding:"required"`
	Type               string                 `json:"type" binding:"required,oneof=openai anthropic"` // openai, anthropic
	APIKey             string                 `json:"apiKey"`
	BaseURL            string                 `json:"baseURL"`
	ProxyMode          string                 `json:"proxyMode" binding:"omitempty,oneof=global direct custom"`
	ProxyURL           string                 `json:"proxyURL" binding:"max=512"`
	Models             []string               `json:"models"` // Optional list of supported models
	TimeoutMs          int                    `json:"timeoutMs" binding:"min=0,max=9223372036854"`
	IsDefault          bool                   `json:"isDefault"`
	Enabled            bool                   `json:"enabled"`
}

// CreateProvider 创建新的提供商。
func (h *AdminHandler) CreateProvider(c *gin.Context) {
	var req CreateProviderRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		ginx.Fail(c, errs.CodeInvalidParameter, err.Error())
		return
	}

	provider := &domain.Provider{
		AuthType:       req.AuthType,
		OpenAIProtocol: req.OpenAIProtocol,
		Name:           req.Name,
		Type:           req.Type,
		APIKey:         req.APIKey,
		BaseURL:        req.BaseURL,
		ProxyMode:      req.ProxyMode,
		ProxyURL:       req.ProxyURL,
		Models:         req.Models,
		TimeoutMs:      req.TimeoutMs,
		IsDefault:      req.IsDefault,
		Enabled:        req.Enabled,
	}

	if req.CostMultiplier.present {
		provider.CostMultiplier = req.CostMultiplier.value
	}
	provider.ProviderGroupIDs = req.ProviderGroupIDs
	if req.MaxConcurrency != nil {
		provider.MaxConcurrency = *req.MaxConcurrency
	}
	if req.ConcurrencyGroupID != nil {
		provider.ConcurrencyGroupID = *req.ConcurrencyGroupID
	}
	if req.HeaderPolicy != nil {
		provider.HeaderPolicy = *req.HeaderPolicy
	}
	if err := h.providerSvc.Create(c.Request.Context(), provider); err != nil {
		h.logger.Error("failed to create provider", logger.Error(err))
		ginx.FromErr(c, err)
		return
	}
	if !h.reloadScheduling(c) {
		return
	}
	c.Status(http.StatusCreated)
	ginx.OK(c, provider)
}

// UpdateProvider 更新提供商。
func (h *AdminHandler) UpdateProvider(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		ginx.Fail(c, errs.CodeInvalidParameter, "invalid id")
		return
	}

	provider, err := h.providerSvc.GetByID(c.Request.Context(), id)
	if err != nil {
		h.logger.Error("failed to get provider", logger.Error(err))
		ginx.FromErr(c, err)
		return
	}
	if provider == nil {
		ginx.Fail(c, errs.CodeNotFound, "provider not found")
		return
	}

	var req CreateProviderRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		ginx.Fail(c, errs.CodeInvalidParameter, err.Error())
		return
	}

	oldType := provider.Type
	provider.Name = req.Name
	provider.Type = req.Type
	if req.AuthType != "" {
		provider.AuthType = req.AuthType
	} else if oldType != req.Type {
		provider.AuthType = domain.AuthTypeAPIKey
	}
	if req.OpenAIProtocol != "" || req.Type != "openai" {
		provider.OpenAIProtocol = req.OpenAIProtocol
	}
	if req.CostMultiplier.present {
		provider.CostMultiplier = req.CostMultiplier.value
	}
	provider.ProviderGroupIDs = req.ProviderGroupIDs
	if req.MaxConcurrency != nil {
		provider.MaxConcurrency = *req.MaxConcurrency
	}
	if req.ConcurrencyGroupID != nil {
		provider.ConcurrencyGroupID = *req.ConcurrencyGroupID
	}
	if req.HeaderPolicy != nil {
		provider.HeaderPolicy = *req.HeaderPolicy
	}
	provider.APIKey = req.APIKey
	provider.BaseURL = req.BaseURL
	provider.ProxyMode = req.ProxyMode
	provider.ProxyURL = req.ProxyURL
	provider.Models = req.Models
	provider.TimeoutMs = req.TimeoutMs
	provider.IsDefault = req.IsDefault
	provider.Enabled = req.Enabled

	if err := h.providerSvc.Update(c.Request.Context(), provider); err != nil {
		h.logger.Error("failed to update provider", logger.Error(err))
		ginx.FromErr(c, err)
		return
	}
	if !h.reloadScheduling(c) {
		return
	}
	ginx.OK(c, provider)
}

// DeleteProvider 删除提供商。
func (h *AdminHandler) DeleteProvider(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		ginx.Fail(c, errs.CodeInvalidParameter, "invalid id")
		return
	}

	if err := h.providerSvc.Delete(c.Request.Context(), id); err != nil {
		h.logger.Error("failed to delete provider", logger.Error(err))
		ginx.FromErr(c, err)
		return
	}
	if !h.reloadScheduling(c) {
		return
	}
	ginx.OK(c, gin.H{"message": "deleted"})
}

// --- 路由规则管理 API ---

// ListRoutingRules 获取所有路由规则。
func (h *AdminHandler) ListRoutingRules(c *gin.Context) {
	rules, err := h.routingRuleSvc.List(c.Request.Context())
	if err != nil {
		h.logger.Error("failed to list routing rules", logger.Error(err))
		ginx.FromErr(c, err)
		return
	}
	ginx.OK(c, rules)
}

// CreateRoutingRuleRequest 创建路由规则的请求体。
type CreateRoutingRuleRequest struct {
	ProviderGroupID *int64 `json:"providerGroupId" binding:"omitempty,min=0"`
	RuleType        string `json:"ruleType" binding:"required"` // exact, prefix, wildcard
	Pattern         string `json:"pattern" binding:"required"`
	ProviderName    string `json:"providerName" binding:"required"`
	ActualModel     string `json:"actualModel"`
	Priority        int    `json:"priority"`
	Enabled         bool   `json:"enabled"`
}

// CreateRoutingRule 创建新的路由规则。
func (h *AdminHandler) CreateRoutingRule(c *gin.Context) {
	var req CreateRoutingRuleRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		ginx.Fail(c, errs.CodeInvalidParameter, err.Error())
		return
	}

	rule := &domain.RoutingRule{
		RuleType:     req.RuleType,
		Pattern:      req.Pattern,
		ProviderName: req.ProviderName,
		ActualModel:  req.ActualModel,
		Priority:     req.Priority,
		Enabled:      req.Enabled,
	}

	if req.ProviderGroupID != nil {
		rule.ProviderGroupID = *req.ProviderGroupID
	}
	if err := h.routingRuleSvc.Create(c.Request.Context(), rule); err != nil {
		h.logger.Error("failed to create routing rule", logger.Error(err))
		ginx.FromErr(c, err)
		return
	}
	if !h.reloadScheduling(c) {
		return
	}
	c.Status(http.StatusCreated)
	ginx.OK(c, rule)
}

// UpdateRoutingRule 更新路由规则。
func (h *AdminHandler) UpdateRoutingRule(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		ginx.Fail(c, errs.CodeInvalidParameter, "invalid id")
		return
	}

	var req CreateRoutingRuleRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		ginx.Fail(c, errs.CodeInvalidParameter, err.Error())
		return
	}

	current, err := h.routingRuleSvc.GetByID(c.Request.Context(), id)
	if err != nil {
		ginx.FromErr(c, err)
		return
	}
	rule := &domain.RoutingRule{
		ID:              id,
		ProviderGroupID: current.ProviderGroupID,
		RuleType:        req.RuleType,
		Pattern:         req.Pattern,
		ProviderName:    req.ProviderName,
		ActualModel:     req.ActualModel,
		Priority:        req.Priority,
		Enabled:         req.Enabled,
	}

	if req.ProviderGroupID != nil {
		rule.ProviderGroupID = *req.ProviderGroupID
	}
	if err := h.routingRuleSvc.Update(c.Request.Context(), rule); err != nil {
		h.logger.Error("failed to update routing rule", logger.Error(err))
		ginx.FromErr(c, err)
		return
	}
	if !h.reloadScheduling(c) {
		return
	}
	ginx.OK(c, rule)
}

// DeleteRoutingRule 删除路由规则。
func (h *AdminHandler) DeleteRoutingRule(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		ginx.Fail(c, errs.CodeInvalidParameter, "invalid id")
		return
	}

	if err := h.routingRuleSvc.Delete(c.Request.Context(), id); err != nil {
		h.logger.Error("failed to delete routing rule", logger.Error(err))
		ginx.FromErr(c, err)
		return
	}
	if !h.reloadScheduling(c) {
		return
	}
	ginx.OK(c, gin.H{"message": "deleted"})
}

// --- 负载均衡组管理 API ---

// ListLoadBalanceGroups 获取所有负载均衡组。
func (h *AdminHandler) ListLoadBalanceGroups(c *gin.Context) {
	groups, err := h.loadBalanceSvc.ListGroups(c.Request.Context())
	if err != nil {
		h.logger.Error("failed to list load balance groups", logger.Error(err))
		ginx.FromErr(c, err)
		return
	}
	ginx.OK(c, groups)
}

// CreateLoadBalanceGroupRequest 创建负载均衡组的请求体。
type CreateLoadBalanceGroupRequest struct {
	ProviderGroupID   *int64                     `json:"providerGroupId" binding:"omitempty,min=0"`
	InheritProviders  *bool                      `json:"inheritProviders"`
	StickyScope       *string                    `json:"stickyScope"`
	StickyMaxLifetime *int                       `json:"stickyMaxLifetime"` // -1 还原继承
	Members           []domain.LoadBalanceMember `json:"members" binding:"omitempty,max=512"`
	StickyEnabled     *bool                      `json:"stickyEnabled"`
	StickyMode        *string                    `json:"stickyMode"`
	StickyTTL         *int                       `json:"stickyTTL"`
	Name              string                     `json:"name" binding:"required"`
	ModelPattern      string                     `json:"modelPattern" binding:"required"`
	Strategy          string                     `json:"strategy" binding:"required"` // round-robin, random, failover, weighted
	Enabled           bool                       `json:"enabled"`
}

func (req CreateLoadBalanceGroupRequest) applyScheduling(group *domain.LoadBalanceGroup) {
	group.Members = req.Members
	if req.ProviderGroupID != nil {
		group.ProviderGroupID = *req.ProviderGroupID
	}
	if req.InheritProviders != nil {
		group.InheritProviders = *req.InheritProviders
	}
	if req.StickyScope != nil {
		group.StickyScope = *req.StickyScope
	}
	if v := req.StickyMaxLifetime; v != nil {
		group.StickyMaxLifetime = v
		if *v == -1 {
			group.StickyMaxLifetime = nil
		}
	}
	if req.StickyEnabled != nil {
		group.StickyEnabled = *req.StickyEnabled
	}
	if req.StickyMode != nil {
		group.StickyMode = *req.StickyMode
	}
	if req.StickyTTL != nil {
		group.StickyTTL = *req.StickyTTL
	}
}

// CreateLoadBalanceGroup 创建新的负载均衡组。
func (h *AdminHandler) CreateLoadBalanceGroup(c *gin.Context) {
	var req CreateLoadBalanceGroupRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		ginx.Fail(c, errs.CodeInvalidParameter, err.Error())
		return
	}

	group := &domain.LoadBalanceGroup{
		Name:         req.Name,
		ModelPattern: req.ModelPattern,
		Strategy:     req.Strategy,
		Enabled:      req.Enabled,
	}

	req.applyScheduling(group)
	if err := h.loadBalanceSvc.CreateGroup(c.Request.Context(), group); err != nil {
		h.logger.Error("failed to create load balance group", logger.Error(err))
		ginx.FromErr(c, err)
		return
	}
	if !h.reloadScheduling(c) {
		return
	}
	c.Status(http.StatusCreated)
	ginx.OK(c, group)
}

// UpdateLoadBalanceGroup 更新负载均衡组。
func (h *AdminHandler) UpdateLoadBalanceGroup(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		ginx.Fail(c, errs.CodeInvalidParameter, "invalid id")
		return
	}

	group, err := h.loadBalanceSvc.GetGroupByID(c.Request.Context(), id)
	if err != nil {
		h.logger.Error("failed to get load balance group", logger.Error(err))
		ginx.FromErr(c, err)
		return
	}
	if group == nil {
		ginx.Fail(c, errs.CodeNotFound, "load balance group not found")
		return
	}

	var req CreateLoadBalanceGroupRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		ginx.Fail(c, errs.CodeInvalidParameter, err.Error())
		return
	}

	group.Name = req.Name
	group.ModelPattern = req.ModelPattern
	group.Strategy = req.Strategy
	group.Enabled = req.Enabled

	req.applyScheduling(group)
	if err := h.loadBalanceSvc.UpdateGroup(c.Request.Context(), group); err != nil {
		h.logger.Error("failed to update load balance group", logger.Error(err))
		ginx.FromErr(c, err)
		return
	}
	if !h.reloadScheduling(c) {
		return
	}
	ginx.OK(c, group)
}

// DeleteLoadBalanceGroup 删除负载均衡组。
func (h *AdminHandler) DeleteLoadBalanceGroup(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		ginx.Fail(c, errs.CodeInvalidParameter, "invalid id")
		return
	}

	if err := h.loadBalanceSvc.DeleteGroup(c.Request.Context(), id); err != nil {
		h.logger.Error("failed to delete load balance group", logger.Error(err))
		ginx.FromErr(c, err)
		return
	}
	if !h.reloadScheduling(c) {
		return
	}
	ginx.OK(c, gin.H{"message": "deleted"})
}

// --- API Key 管理 API ---

// ListAPIKeys 获取所有 API 密钥。
func (h *AdminHandler) ListAPIKeys(c *gin.Context) {
	keys, err := h.apiKeySvc.List(c.Request.Context())
	if err != nil {
		h.logger.Error("failed to list api keys", logger.Error(err))
		ginx.FromErr(c, err)
		return
	}

	// Service 已经脱敏，不需要再次脱敏
	ginx.OK(c, keys)
}

// DeleteAPIKey 删除 API 密钥。
func (h *AdminHandler) DeleteAPIKey(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		ginx.Fail(c, errs.CodeInvalidParameter, "invalid id")
		return
	}

	if err := h.apiKeySvc.DeleteByID(c.Request.Context(), id); err != nil {
		h.logger.Error("failed to delete api key", logger.Error(err))
		ginx.FromErr(c, err)
		return
	}
	ginx.OK(c, gin.H{"message": "deleted"})
}

// --- 用户管理 API ---

// ListUsers 获取所有用户。
func (h *AdminHandler) ListUsers(c *gin.Context) {
	users, err := h.userSvc.List(c.Request.Context())
	if err != nil {
		h.logger.Error("failed to list users", logger.Error(err))
		ginx.FromErr(c, err)
		return
	}

	responses := make([]map[string]interface{}, len(users))
	for i, u := range users {
		responses[i] = h.toUserResponse(&u)
	}
	ginx.OK(c, responses)
}

// GetUser 获取单个用户详情。
func (h *AdminHandler) GetUser(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		ginx.Fail(c, errs.CodeInvalidParameter, "invalid id")
		return
	}

	u, err := h.userSvc.GetByID(c.Request.Context(), id)
	if err != nil {
		h.logger.Error("failed to get user", logger.Error(err))
		ginx.FromErr(c, err)
		return
	}
	ginx.OK(c, h.toUserResponse(u))
}

// UpdateUserRequest 更新用户的请求体。
type UpdateUserRequest struct {
	MaxConcurrency *int   `json:"maxConcurrency" binding:"omitempty,min=0,max=1000000"`
	Email          string `json:"email"`
	Role           string `json:"role"`   // user, admin
	Status         string `json:"status"` // active, disabled
}

// UpdateUser 更新用户信息。
func (h *AdminHandler) UpdateUser(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		ginx.Fail(c, errs.CodeInvalidParameter, "invalid id")
		return
	}

	var req UpdateUserRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		ginx.Fail(c, errs.CodeInvalidParameter, err.Error())
		return
	}

	u, err := h.userSvc.UpdateUser(c.Request.Context(), id, domain.UserRole(req.Role), domain.UserStatus(req.Status), req.MaxConcurrency)
	if err != nil {
		h.logger.Error("failed to update user", logger.Error(err))
		ginx.FromErr(c, err)
		return
	}
	ginx.OK(c, h.toUserResponse(u))
}

// DeleteUser 删除用户。
func (h *AdminHandler) DeleteUser(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		ginx.Fail(c, errs.CodeInvalidParameter, "invalid id")
		return
	}

	// 禁止删除管理员用户（ID 1）
	if id == 1 {
		ginx.Fail(c, errs.CodeForbidden, "cannot delete admin user")
		return
	}

	if err := h.userSvc.Delete(c.Request.Context(), id); err != nil {
		h.logger.Error("failed to delete user", logger.Error(err))
		ginx.FromErr(c, err)
		return
	}
	ginx.OK(c, gin.H{"message": "deleted"})
}

// --- 仪表盘统计 API ---

func (h *AdminHandler) DashboardTrend(c *gin.Context) {
	trend, err := h.usageSvc.GetGlobalTrend(c.Request.Context(), c.DefaultQuery("period", "24h"))
	if err != nil {
		ginx.FromErr(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	ginx.OK(c, trend)
}

// DashboardStats 获取仪表盘统计数据。
func (h *AdminHandler) DashboardStats(c *gin.Context) {
	// 获取用户数量
	users, _ := h.userSvc.List(c.Request.Context())
	userCount := len(users)

	// 获取 API Key 数量
	keys, _ := h.apiKeySvc.List(c.Request.Context())
	keyCount := len(keys)

	// 获取全局使用统计
	stats, err := h.usageSvc.GetGlobalStats(c.Request.Context())
	if err != nil {
		h.logger.Error("failed to get global stats", logger.Error(err))
	}

	platformWallet, err := h.walletSvc.GetPlatformSummary(c.Request.Context())
	if err != nil {
		h.logger.Error("failed to get platform wallet summary", logger.Error(err))
		ginx.FromErr(c, err)
		return
	}

	ginx.OK(c, gin.H{
		"platformWallet": platformWallet,
		"userCount":      userCount,
		"apiKeyCount":    keyCount,
		"usage":          stats,
	})
}

// toUserResponse 将 domain.User 转换为响应格式。
func (h *AdminHandler) toUserResponse(u *domain.User) map[string]interface{} {
	return map[string]interface{}{
		"id":                   u.ID,
		"restrictPublicGroups": u.RestrictPublicGroups,
		"maxConcurrency":       u.MaxConcurrency,
		"username":             u.Username,
		"email":                u.Email,
		"role":                 u.Role.String(),
		"status":               u.Status.String(),
		"createdAt":            u.CreatedAt.UnixMilli(),
		"updatedAt":            u.UpdatedAt.UnixMilli(),
	}
}

// GetGlobalUsage 获取全局使用统计（管理员）。
func (h *AdminHandler) GetGlobalUsage(c *gin.Context) {
	stats, err := h.usageSvc.GetGlobalStats(c.Request.Context())
	if err != nil {
		h.logger.Error("failed to get global usage", logger.Error(err))
		ginx.FromErr(c, err)
		return
	}
	ginx.OK(c, stats)
}

// ModelRateCatalog 获取可选的 models.dev 参考定价，不修改本地费率。
func (h *AdminHandler) ModelRateCatalog(c *gin.Context) {
	prices, err := h.modelRateSvc.Catalog(c.Request.Context())
	if err != nil {
		ginx.FromErr(c, err)
		return
	}
	ginx.OK(c, prices)
}

// --- 模型费率管理 API ---
type rateTierRequest struct {
	CacheReadPrice    nullableField[float64] `json:"cacheReadPrice"`
	CacheWrite5mPrice nullableField[float64] `json:"cacheWrite5mPrice"`
	CacheWrite1hPrice nullableField[float64] `json:"cacheWrite1hPrice"`
	AboveTokens       int                    `json:"aboveTokens" binding:"gt=0"`
	PromptPrice       *float64               `json:"promptPrice" binding:"required,gte=0"`
	CompletionPrice   *float64               `json:"completionPrice" binding:"required,gte=0"`
}

type CreateModelRateRequest struct {
	CacheReadPrice    nullableField[float64] `json:"cacheReadPrice"`
	CacheWrite5mPrice nullableField[float64] `json:"cacheWrite5mPrice"`
	CacheWrite1hPrice nullableField[float64] `json:"cacheWrite1hPrice"`
	Tiers             []rateTierRequest      `json:"tiers" binding:"dive"`
	ModelPattern      string                 `json:"modelPattern" binding:"required"`
	PromptPrice       *float64               `json:"promptPrice" binding:"required,gte=0"`
	CompletionPrice   *float64               `json:"completionPrice" binding:"required,gte=0"`
	Enabled           bool                   `json:"enabled"`
}

func (req CreateModelRateRequest) apply(rate *domain.ModelRate) {
	rate.ModelPattern = req.ModelPattern
	if req.CacheWrite5mPrice.present {
		rate.CacheWrite5mPrice = req.CacheWrite5mPrice.value
	}
	if req.CacheWrite1hPrice.present {
		rate.CacheWrite1hPrice = req.CacheWrite1hPrice.value
	}
	if req.CacheReadPrice.present {
		rate.CacheReadPrice = req.CacheReadPrice.value
	}
	rate.PromptPrice = *req.PromptPrice
	rate.CompletionPrice = *req.CompletionPrice
	rate.Enabled = req.Enabled
	// 旧版客户端省略 tiers 时保留原配置，显式提交 [] 才清空。
	if req.Tiers != nil {
		previous := make(map[int]domain.RateTier, len(rate.Tiers))
		for _, t := range rate.Tiers {
			previous[t.AboveTokens] = t
		}
		rate.Tiers = make([]domain.RateTier, len(req.Tiers))
		for i, t := range req.Tiers {
			tier := previous[t.AboveTokens]
			tier.AboveTokens, tier.PromptPrice, tier.CompletionPrice = t.AboveTokens, *t.PromptPrice, *t.CompletionPrice
			if t.CacheReadPrice.present {
				tier.CacheReadPrice = t.CacheReadPrice.value
			}
			if t.CacheWrite5mPrice.present {
				tier.CacheWrite5mPrice = t.CacheWrite5mPrice.value
			}
			if t.CacheWrite1hPrice.present {
				tier.CacheWrite1hPrice = t.CacheWrite1hPrice.value
			}
			rate.Tiers[i] = tier
		}
	}
}

// ListModelRates 获取所有模型费率。
func (h *AdminHandler) ListModelRates(c *gin.Context) {
	rates, err := h.modelRateSvc.List(c.Request.Context())
	if err != nil {
		h.logger.Error("failed to list model rates", logger.Error(err))
		ginx.FromErr(c, err)
		return
	}
	ginx.OK(c, rates)
}

// CreateModelRate 创建模型费率。
func (h *AdminHandler) CreateModelRate(c *gin.Context) {
	var req CreateModelRateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		ginx.Fail(c, errs.CodeInvalidParameter, err.Error())
		return
	}

	rate := &domain.ModelRate{}
	req.apply(rate)
	if err := h.modelRateSvc.Create(c.Request.Context(), rate); err != nil {
		h.logger.Error("failed to create model rate", logger.Error(err))
		ginx.FromErr(c, err)
		return
	}
	c.Status(http.StatusCreated)
	ginx.OK(c, rate)
}

// UpdateModelRate 更新模型费率。
func (h *AdminHandler) UpdateModelRate(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		ginx.Fail(c, errs.CodeInvalidParameter, "invalid id")
		return
	}

	rate, err := h.modelRateSvc.GetByID(c.Request.Context(), id)
	if err != nil {
		h.logger.Error("failed to get model rate", logger.Error(err))
		ginx.FromErr(c, err)
		return
	}
	if rate == nil {
		ginx.Fail(c, errs.CodeNotFound, "model rate not found")
		return
	}

	var req CreateModelRateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		ginx.Fail(c, errs.CodeInvalidParameter, err.Error())
		return
	}

	req.apply(rate)
	if err := h.modelRateSvc.Update(c.Request.Context(), rate); err != nil {
		h.logger.Error("failed to update model rate", logger.Error(err))
		ginx.FromErr(c, err)
		return
	}
	ginx.OK(c, rate)
}

// DeleteModelRate 删除模型费率。
func (h *AdminHandler) DeleteModelRate(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		ginx.Fail(c, errs.CodeInvalidParameter, "invalid id")
		return
	}

	if err := h.modelRateSvc.Delete(c.Request.Context(), id); err != nil {
		h.logger.Error("failed to delete model rate", logger.Error(err))
		ginx.FromErr(c, err)
		return
	}
	ginx.OK(c, gin.H{"message": "deleted"})
}

// --- 钱包管理 API ---

type TopUpRequest struct {
	Amount float64 `json:"amount" binding:"required,gt=0"`
}

// TopUpUserWallet 为用户钱包充值。
func (h *AdminHandler) TopUpUserWallet(c *gin.Context) {
	userID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		ginx.Fail(c, errs.CodeInvalidParameter, "invalid user id")
		return
	}

	var req TopUpRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		ginx.Fail(c, errs.CodeInvalidParameter, err.Error())
		return
	}

	// 从认证上下文获取管理员信息
	adminUsername := middleware.GetUsername(c)
	if adminUsername == "" {
		adminUsername = "system" // 兜底值
	}
	referenceID := fmt.Sprintf("admin:%s", adminUsername)

	if err := h.walletSvc.TopUp(c.Request.Context(), userID, req.Amount, referenceID); err != nil {
		h.logger.Error("failed to top up wallet", logger.Error(err))
		ginx.FromErr(c, err)
		return
	}
	ginx.OK(c, gin.H{"message": "success"})
}

// GetUserWallet 获取用户钱包信息。
func (h *AdminHandler) GetUserWallet(c *gin.Context) {
	userID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		ginx.Fail(c, errs.CodeInvalidParameter, "invalid user id")
		return
	}

	wallet, err := h.walletSvc.GetBalance(c.Request.Context(), userID)
	if err != nil {
		h.logger.Error("failed to get wallet", logger.Error(err))
		ginx.FromErr(c, err)
		return
	}
	// 如果钱包不存在，返回余额0
	if wallet == nil {
		wallet = &domain.Wallet{UserID: userID, Balance: 0}
	}
	ginx.OK(c, wallet)
}

// --- 审计日志 API ---

// GetUsageLeaderboard 获取使用量排行榜。
func (h *AdminHandler) GetUsageLeaderboard(c *gin.Context) {
	dimension := c.DefaultQuery("dimension", "user_id")
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "10"))
	days, _ := strconv.Atoi(c.DefaultQuery("days", "30"))

	if limit > 100 {
		limit = 100
	}
	if days > 365 {
		days = 365
	}

	entries, err := h.usageSvc.GetLeaderboard(c.Request.Context(), dimension, limit, days, c.DefaultQuery("sort", "requests"))
	if err != nil {
		if errors.Is(err, errs.ErrInvalidParameter) {
			ginx.Fail(c, errs.CodeInvalidParameter, "排行维度、排序或时间范围无效")
			return
		}
		h.logger.Error("failed to get leaderboard", logger.Error(err))
		ginx.FromErr(c, err)
		return
	}
	ginx.OK(c, entries)
}
