package handler

import (
	"context"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"

	"ai-gateway/internal/api/http/ginx"
	"ai-gateway/internal/errs"
	"ai-gateway/internal/service/monitoring"
)

func (h *AdminHandler) WithMonitoring(s *monitoring.Service) *AdminHandler {
	h.monitoring = s
	return h
}

func (h *AdminHandler) channelQuality(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 6*time.Second)
	defer cancel()
	period := c.DefaultQuery("period", "1h")
	var result any
	var err error
	if raw := c.Param("id"); raw != "" {
		id, e := strconv.ParseInt(raw, 10, 64)
		if e != nil || id <= 0 {
			ginx.FromErr(c, errs.ErrInvalidParameter)
			return
		}
		result, err = h.monitoring.Detail(ctx, id, period)
	} else {
		result, err = h.monitoring.Overview(ctx, period)
	}
	monitoringResult(c, result, err)
}

func monitoringResult(c *gin.Context, data any, err error) {
	if err != nil {
		ginx.FromErr(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	ginx.OK(c, data)
}

func (h *AdminHandler) liveMetrics(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Second)
	defer cancel()
	monitoringResult(c, h.monitoring.Live(ctx), nil)
}

func monitoringWindow[T any](read func(context.Context, string) (T, error)) gin.HandlerFunc {
	return func(c *gin.Context) {
		ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Second)
		defer cancel()
		rows, err := read(ctx, c.DefaultQuery("period", "1h"))
		monitoringResult(c, rows, err)
	}
}

func (h *AdminHandler) traces(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Second)
	defer cancel()
	rows, err := h.monitoring.Traces(ctx, c.DefaultQuery("period", "1h"), c.Query("executionId"), c.Query("filter"), c.Query("bucketEnd"))
	monitoringResult(c, rows, err)
}

func (h *AdminHandler) traceDetail(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Second)
	defer cancel()
	data, err := h.monitoring.Trace(ctx, c.Param("traceId"), c.Query("executionId"))
	monitoringResult(c, data, err)
}
