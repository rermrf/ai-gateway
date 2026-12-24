// Package http 为 AI 网关提供 HTTP 服务器。
package http

import (
	"context"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"ai-gateway/config"
	"ai-gateway/internal/api/http/handler"
	"ai-gateway/internal/api/http/middleware"
	"ai-gateway/internal/pkg/lifecycle"
	"ai-gateway/internal/pkg/logger"
	"ai-gateway/internal/pkg/metrics"
	"ai-gateway/internal/pkg/ratelimit"
	"ai-gateway/internal/pkg/tracing"
)

// Server 是 AI 网关的 HTTP 服务器。
type Server struct {
	engine *gin.Engine
	server *http.Server
	logger logger.Logger
	drain  *lifecycle.Drain
}

// NewServer 创建一个新的 HTTP 服务器。
func NewServer(
	openaiHandler *handler.OpenAIHandler,
	anthropicHandler *handler.AnthropicHandler,
	adminHandler *handler.AdminHandler,
	authHandler *handler.AuthHandler,
	userHandler *handler.UserHandler,
	healthHandler *handler.HealthHandler,
	oauthHandler *handler.OAuthHandler,
	limiter ratelimit.Limiter,
	l logger.Logger,
	cfg *config.Config,
) *Server {
	gin.SetMode(gin.ReleaseMode)

	engine := gin.New()
	drain := lifecycle.NewDrain()
	// 默认只信任直连地址，避免客户端自行指定白名单内的转发地址。
	if err := engine.SetTrustedProxies(nil); err != nil {
		panic(err)
	}

	// 全局中间件
	engine.Use(
		middleware.RequestID(),
		middleware.Logger(l),
		middleware.Recovery(l),
		middleware.Cors(),
		rejectDrainingInference(drain),
		handler.InferenceHTTP(cfg.HTTP),
		middleware.RateLimiter(limiter, l),
	)

	healthHandler.RegisterRoutes(engine)
	authHandler.RegisterRoutes(engine)
	oauthHandler.RegisterRoutes(engine)
	userHandler.RegisterRoutes(engine)
	openaiHandler.RegisterRoutes(engine)
	anthropicHandler.RegisterRoutes(engine)
	adminHandler.RegisterRoutes(engine)
	handler.RegisterAdminUI(engine)

	healthHandler.SetDrain(drain)
	openaiHandler.SetDrain(drain)
	return &Server{
		engine: engine,
		server: &http.Server{
			Addr: cfg.HTTP.Addr, Handler: engine,
			ReadTimeout: cfg.HTTP.ReadTimeout, WriteTimeout: cfg.HTTP.WriteTimeout,
			IdleTimeout: 60 * time.Second,
		},
		logger: l.With(logger.String("service", "http.server")),
		drain:  drain,
	}
}

func rejectDrainingInference(drain *lifecycle.Drain) gin.HandlerFunc {
	return func(c *gin.Context) {
		if drain != nil && drain.IsDraining() && strings.HasPrefix(c.Request.URL.Path, "/v1/") {
			c.Header("Retry-After", "1")
			c.AbortWithStatusJSON(http.StatusServiceUnavailable, gin.H{
				"error": gin.H{
					"type":    "server_error",
					"message": "Gateway is restarting, please retry",
				},
			})
			return
		}
		c.Next()
	}
}

// BeginDrain 标记实例不可再接收新流量，并关闭已有 WebSocket。
func (s *Server) BeginDrain() { s.drain.Begin() }

// SetTelemetry 在监听前为每个请求设置应用私有的采集器。
func (s *Server) SetTelemetry(m *metrics.Meter, p *tracing.Provider) {
	s.server.BaseContext = func(net.Listener) context.Context {
		return tracing.WithProvider(metrics.WithMeter(context.Background(), m), p)
	}
}

// Start 启动 HTTP 服务器。提前构造 server，保证启动期间收到停机信号也能安全关闭。
func (s *Server) Start() error {
	s.logger.Info("starting http server", logger.String("addr", s.server.Addr))
	return s.server.ListenAndServe()
}

// Shutdown 优雅地关闭服务器。
func (s *Server) Shutdown(ctx context.Context) error {
	s.logger.Info("shutting down http server")
	s.BeginDrain()
	return s.server.Shutdown(ctx)
}

// Engine 返回 Gin 引擎（用于测试）。
func (s *Server) Engine() *gin.Engine {
	return s.engine
}
