package handler

import (
	"github.com/gin-gonic/gin"

	"ai-gateway/internal/api/http/ginx"
	"ai-gateway/internal/api/http/middleware"
	"ai-gateway/internal/errs"
	"ai-gateway/internal/service/traffic"
)

func (h *AdminHandler) globalTraffic(c *gin.Context) {
	reporter, ok := h.gatewaySvc.(traffic.Reporter)
	if !ok {
		ginx.FromErr(c, errs.ErrSchedulerUnavailable)
		return
	}
	ginx.OK(c, reporter.GlobalRPM(c.Request.Context()))
}

func (h *UserHandler) myTraffic(c *gin.Context) {
	uid := middleware.GetUserID(c)
	if uid <= 0 {
		ginx.FromErr(c, errs.ErrUnauthorized)
		return
	}
	reporter, ok := h.gw.(traffic.Reporter)
	if !ok {
		ginx.FromErr(c, errs.ErrSchedulerUnavailable)
		return
	}
	ginx.OK(c, reporter.UserRPM(c.Request.Context(), uid))
}
