//go:build wireinject

package ioc

import (
	"context"
	"time"

	"github.com/google/wire"
	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"

	"ai-gateway/config"
	httpapi "ai-gateway/internal/api/http"
	"ai-gateway/internal/api/http/handler"
	"ai-gateway/internal/job"
	"ai-gateway/internal/pkg/logger"
	"ai-gateway/internal/pkg/ratelimit"
	"ai-gateway/internal/pkg/upstreamproxy"
	"ai-gateway/internal/repository"
	"ai-gateway/internal/repository/cache"
	"ai-gateway/internal/repository/dao"
	"ai-gateway/internal/service/apikey"
	"ai-gateway/internal/service/auth"
	"ai-gateway/internal/service/billing"
	"ai-gateway/internal/service/catalog"
	"ai-gateway/internal/service/chat"
	"ai-gateway/internal/service/gateway"
	"ai-gateway/internal/service/loadbalance"
	"ai-gateway/internal/service/modelrate"
	"ai-gateway/internal/service/oauth/linuxdo"
	"ai-gateway/internal/service/provider"
	"ai-gateway/internal/service/providergroup"
	"ai-gateway/internal/service/provideroauth"
	proxysvc "ai-gateway/internal/service/proxy"
	"ai-gateway/internal/service/routingrule"
	"ai-gateway/internal/service/usage"
	"ai-gateway/internal/service/user"
	"ai-gateway/internal/service/wallet"

	baseioc "ai-gateway/internal/ioc"
)

//go:generate go run github.com/google/wire/cmd/wire@v0.7.0

// App 应用依赖集合。
type App struct {
	Scheduler  *job.Scheduler
	Logger     logger.Logger
	HTTPServer *httpapi.Server
}

var (
	baseSet = wire.NewSet(
		provideLogger, provideDB, provideRedis, provideLimiter, provideAuthService,
	)
	cacheSet = wire.NewSet(
		provideAPIKeyCache, provideProviderCache, provideRoutingRuleCache, provideModelRateCache,
	)
	daoSet = wire.NewSet(
		dao.NewProviderGroupDAO, dao.NewGormProviderDAO, dao.NewGormProviderOAuthDAO,
		dao.NewGormSystemSettingDAO, dao.NewSchedulingDAO, dao.NewResponseRefDAO,
		dao.NewBillingDAO, dao.NewGormRoutingRuleDAO, dao.NewGormAPIKeyDAO,
		dao.NewGormLoadBalanceDAO, dao.NewGormUserDAO, dao.NewGormUsageLogDAO,
		dao.NewGormWalletDAO, dao.NewGormModelRateDAO,
	)
	repositorySet = wire.NewSet(
		repository.NewProviderGroupRepository, repository.NewProviderRepository,
		repository.NewProviderOAuthRepository, repository.NewResponseRefRepository,
		repository.NewBillingRepository, repository.NewRoutingRuleRepository,
		repository.NewAPIKeyRepository, repository.NewLoadBalanceRepository,
		repository.NewSchedulingRepository, repository.NewUserRepository,
		repository.NewUsageLogRepository, repository.NewWalletRepository,
		repository.NewModelRateRepository, repository.NewProxySettingsRepository,
	)
	serviceSet = wire.NewSet(
		provideProxyManager, provideProxyService, provideLinuxDoService,
		providergroup.NewService,
		wire.Bind(new(apikey.GroupAuthorizer), new(providergroup.Service)),
		apikey.NewService, modelrate.NewServiceWithProxy, wallet.NewService,
		user.NewService, usage.NewPricedService, usage.NewSnapshotService,
		billing.NewService,
		wire.Bind(new(chat.Recorder), new(billing.Service)),
		provideroauth.NewServiceWithProxy, provider.NewServiceWithProxy,
		routingrule.NewService, loadbalance.NewService, gateway.NewManagedGateway,
		wire.Bind(new(gateway.GatewayService), new(gateway.ManagedGateway)),
		wire.Bind(new(gateway.QuotaManager), new(gateway.ManagedGateway)),
		provideResponsesConfig, chat.NewPersistentService, provideChatService,
		catalog.NewService,
	)
	jobSet = wire.NewSet(
		job.NewResponsePollJob, job.NewResponseCleanupJob,
		job.NewProviderOAuthRefreshJob, job.NewUsageSnapshotJob,
		job.NewSubscriptionQuotaJob, job.NewBillingJob, provideJobs, job.NewScheduler,
	)
	handlerSet = wire.NewSet(
		handler.NewOpenAIHandler, handler.NewAnthropicHandler,
		handler.NewAuthHandler, handler.NewUserHandler,
		provideAdminHandler, handler.NewHealthHandler, provideOAuthHandler,
	)
	serverSet = wire.NewSet(httpapi.NewServer, wire.Struct(new(App), "*"))
)

// InitApp 初始化应用（Wire 生成实现位于 wire_gen.go）。
func InitApp(cfg *config.Config) (*App, error) {
	wire.Build(
		baseSet,
		cacheSet,
		daoSet,
		repositorySet,
		serviceSet,
		jobSet,
		handlerSet,
		serverSet,
	)
	return nil, nil
}

func provideLogger(cfg *config.Config) logger.Logger {
	return baseioc.InitLogger(cfg)
}

func provideDB(cfg *config.Config, l logger.Logger) (*gorm.DB, error) {
	return baseioc.InitDB(cfg, l)
}

func provideRedis(cfg *config.Config, l logger.Logger) (redis.Cmdable, error) {
	return baseioc.InitRedis(cfg, l)
}

func provideLimiter(cfg *config.Config, rdb redis.Cmdable) ratelimit.Limiter {
	if !cfg.RateLimit.Enabled || rdb == nil {
		return nil
	}
	window := cfg.RateLimit.Window
	if window <= 0 {
		window = time.Minute
	}
	rate := cfg.RateLimit.Rate
	if rate <= 0 {
		rate = 100
	}
	return ratelimit.NewRedisSlidingWindowLimiter(rdb, window, rate)
}

func provideAuthService(cfg *config.Config) *auth.AuthService {
	secret := cfg.Auth.JWTSecret
	if secret == "" {
		secret = "ai-gateway-default-secret-change-in-production"
	}
	return auth.NewAuthService(secret, 24*time.Hour)
}

func provideAPIKeyCache(rdb redis.Cmdable) cache.APIKeyCache {
	if rdb == nil {
		return nil
	}
	return cache.NewRedisAPIKeyCache(rdb)
}

func provideProviderCache(rdb redis.Cmdable) cache.ProviderCache {
	if rdb == nil {
		return nil
	}
	return cache.NewRedisProviderCache(rdb)
}

func provideRoutingRuleCache(rdb redis.Cmdable) cache.RoutingRuleCache {
	if rdb == nil {
		return nil
	}
	return cache.NewRedisRoutingRuleCache(rdb)
}

func provideModelRateCache(rdb redis.Cmdable) cache.ModelRateCache {
	if rdb == nil {
		return nil
	}
	return cache.NewRedisModelRateCache(rdb)
}

func provideLinuxDoService(cfg *config.Config, l logger.Logger) linuxdo.Service {
	if !cfg.Auth.LinuxDo.Enabled {
		return nil
	}
	return linuxdo.NewService(
		cfg.Auth.LinuxDo.ClientID,
		cfg.Auth.LinuxDo.ClientSecret,
		cfg.Auth.LinuxDo.RedirectURL,
		l,
	)
}

func provideProxyManager(cfg *config.Config, settings repository.ProxySettingsRepository, l logger.Logger) *upstreamproxy.Manager {
	proxyCfg := upstreamproxy.Config{
		Enabled: cfg.Proxy.Enabled,
		URL:     cfg.Proxy.URL,
		NoProxy: cfg.Proxy.NoProxy,
	}
	if settings != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		persisted, err := settings.Get(ctx)
		cancel()
		if err != nil {
			l.Warn("failed to load persisted global proxy setting; falling back to config file", logger.Error(err))
		} else if persisted != nil {
			proxyCfg = *persisted
		}
	}
	mgr, err := upstreamproxy.NewManager(proxyCfg)
	if err != nil {
		l.Warn("invalid global proxy config; falling back to default environment proxy", logger.Error(err))
		return upstreamproxy.NewDefaultManager()
	}
	if proxyCfg.Enabled && proxyCfg.URL != "" {
		l.Info("initialized upstream global proxy",
			logger.String("proxy", upstreamproxy.MaskURL(proxyCfg.URL)),
			logger.String("noProxy", proxyCfg.NoProxy),
		)
	}
	return mgr
}

func provideProxyService(
	settings repository.ProxySettingsRepository,
	manager *upstreamproxy.Manager,
	gw gateway.GatewayService,
	l logger.Logger,
) proxysvc.Service {
	return proxysvc.NewService(settings, manager, gw, l)
}

func provideAdminHandler(
	billingSvc billing.Service,
	directory catalog.Service,
	groups providergroup.Service,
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
	proxyService proxysvc.Service,
	l logger.Logger,
) *handler.AdminHandler {
	return handler.NewAdminHandler(
		providerSvc,
		providerOAuthSvc,
		routingRuleSvc,
		loadBalanceSvc,
		apiKeySvc,
		userSvc,
		usageSvc,
		gatewaySvc,
		modelRateSvc,
		walletSvc,
		authService,
		l,
	).WithProxy(proxyService).WithProviderGroups(groups, directory).WithBilling(billingSvc)
}

func provideOAuthHandler(
	linuxDoSvc linuxdo.Service,
	userSvc user.Service,
	authService *auth.AuthService,
	cfg *config.Config,
	l logger.Logger,
) *handler.OAuthHandler {
	return handler.NewOAuthHandler(
		linuxDoSvc,
		userSvc,
		authService,
		cfg.Auth.LinuxDo.Enabled,
		l,
	)
}
