// Package http 为 AI 网关提供 HTTP 服务器。
package http

import (
	"context"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"ai-gateway/config"
	"ai-gateway/internal/api/http/handler"
	"ai-gateway/internal/api/http/middleware"
	"ai-gateway/internal/pkg/logger"
	"ai-gateway/internal/pkg/ratelimit"
)

// Server 是 AI 网关的 HTTP 服务器。
type Server struct {
	cfg    config.HTTPConfig
	engine *gin.Engine
	server *http.Server
	logger logger.Logger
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
	// 默认只信任直连地址，避免客户端自行指定白名单内的转发地址。
	if err := engine.SetTrustedProxies(nil); err != nil {
		panic(err)
	}

	// 全局中间件
	engine.Use(
		middleware.Recovery(l),
		middleware.Logger(l),
		middleware.Cors(),
		middleware.RequestID(),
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

	return &Server{
		cfg:    cfg.HTTP,
		engine: engine,
		logger: l.With(logger.String("service", "http.server")),
	}
}

// Start 启动 HTTP 服务器。
func (s *Server) Start(addr string) error {
	s.server = &http.Server{
		Addr:         addr,
		Handler:      s.engine,
		ReadTimeout:  s.cfg.ReadTimeout,
		WriteTimeout: s.cfg.WriteTimeout,
		IdleTimeout:  60 * time.Second,
	}

	s.logger.Info("starting http server", logger.String("addr", addr))
	return s.server.ListenAndServe()
}

// Shutdown 优雅地关闭服务器。
func (s *Server) Shutdown(ctx context.Context) error {
	s.logger.Info("shutting down http server")
	return s.server.Shutdown(ctx)
}

// Engine 返回 Gin 引擎（用于测试）。
func (s *Server) Engine() *gin.Engine {
	return s.engine
}
