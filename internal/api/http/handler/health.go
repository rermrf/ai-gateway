package handler

import (
	"context"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"

	"ai-gateway/internal/pkg/lifecycle"
	"ai-gateway/internal/pkg/logger"
)

type HealthHandler struct {
	db     *gorm.DB
	redis  redis.Cmdable
	logger logger.Logger
	drain  *lifecycle.Drain
}

// SetDrain 绑定服务器的停机状态，开始排空后 readiness 返回 503。
func (h *HealthHandler) SetDrain(drain *lifecycle.Drain) { h.drain = drain }

func NewHealthHandler(db *gorm.DB, redis redis.Cmdable, l logger.Logger) *HealthHandler {
	return &HealthHandler{
		db:     db,
		redis:  redis,
		logger: l,
	}
}

// RegisterRoutes 注册健康检查路由。
func (h *HealthHandler) RegisterRoutes(server *gin.Engine) {
	g := server.Group("/health")
	g.GET("", h.LivenessCheck)
	g.GET("/live", h.LivenessCheck)
	g.GET("/ready", h.ReadinessCheck)
}

// LivenessCheck godoc
// @Summary SVG 存活检查
// @Description 检查服务是否存活
// @Tags Health
// @Success 200 {object} map[string]string
// @Router /health/live [get]
func (h *HealthHandler) LivenessCheck(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"status": "ok",
		"time":   time.Now().Format(time.RFC3339),
	})
}

// ReadinessCheck godoc
// @Summary 服务就绪检查
// @Description 检查服务及其依赖（DB, Redis）是否就绪
// @Tags Health
// @Success 200 {object} map[string]interface{}
// @Router /health/ready [get]
func (h *HealthHandler) ReadinessCheck(c *gin.Context) {
	if h.drain != nil && h.drain.IsDraining() {
		c.JSON(http.StatusServiceUnavailable, gin.H{
			"status": "draining",
			"time":   time.Now().Format(time.RFC3339),
		})
		return
	}
	status := gin.H{
		"status": "ok",
		"time":   time.Now().Format(time.RFC3339),
		"components": gin.H{
			"database": h.checkDB(c.Request.Context()),
			"redis":    h.checkRedis(c.Request.Context()),
		},
	}

	// 如果任何组件不健康，返回 503
	components := status["components"].(gin.H)
	if components["database"].(gin.H)["status"] != "ok" || components["redis"].(gin.H)["status"] != "ok" {
		status["status"] = "degraded"
		c.JSON(http.StatusServiceUnavailable, status)
		return
	}

	c.JSON(http.StatusOK, status)
}

func (h *HealthHandler) checkDB(ctx context.Context) gin.H {
	start := time.Now()
	sqlDB, err := h.db.DB()
	if err != nil {
		h.logger.Warn("dependency readiness check failed", logger.Error(err))
		return gin.H{"status": "error"}
	}

	if err := sqlDB.PingContext(ctx); err != nil {
		h.logger.Warn("dependency readiness check failed", logger.Error(err))
		return gin.H{"status": "error"}
	}

	return gin.H{
		"status":     "ok",
		"latency_ms": time.Since(start).Milliseconds(),
	}
}

func (h *HealthHandler) checkRedis(ctx context.Context) gin.H {
	if h.redis == nil {
		return gin.H{"status": "disabled"}
	}

	start := time.Now()
	if err := h.redis.Ping(ctx).Err(); err != nil {
		h.logger.Warn("dependency readiness check failed", logger.Error(err))
		return gin.H{"status": "error"}
	}

	return gin.H{
		"status":     "ok",
		"latency_ms": time.Since(start).Milliseconds(),
	}
}
