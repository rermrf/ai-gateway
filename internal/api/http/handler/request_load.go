package handler

import (
	"strconv"

	"github.com/gin-gonic/gin"

	"ai-gateway/internal/api/http/ginx"
	"ai-gateway/internal/api/http/middleware"
	"ai-gateway/internal/errs"
	"ai-gateway/internal/service/gateway"
)

func (h *AdminHandler) setKeyConcurrency(c *gin.Context) {
	var req struct {
		MaxConcurrency *int `json:"maxConcurrency" binding:"required,min=0,max=1000000"`
	}
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 || c.ShouldBindJSON(&req) != nil {
		ginx.FromErr(c, errs.ErrInvalidParameter)
		return
	}
	if err := h.apiKeySvc.SetAdminConcurrency(c.Request.Context(), id, *req.MaxConcurrency); err != nil {
		ginx.FromErr(c, err)
		return
	}
	ginx.OK(c, gin.H{"adminMaxConcurrency": *req.MaxConcurrency})
}

func (h *AdminHandler) userLoads(c *gin.Context) { writeRequestLoads(c, h.gatewaySvc, 0, false) }
func (h *AdminHandler) keyLoads(c *gin.Context)  { writeRequestLoads(c, h.gatewaySvc, 0, true) }
func (h *UserHandler) myKeyLoads(c *gin.Context) {
	uid := middleware.GetUserID(c)
	if uid <= 0 {
		ginx.FromErr(c, errs.ErrUnauthorized)
		return
	}
	writeRequestLoads(c, h.gw, uid, true)
}

func writeRequestLoads(c *gin.Context, gw gateway.GatewayService, uid int64, keys bool) {
	reporter, ok := gw.(gateway.RequestLoadReporter)
	if !ok {
		ginx.FromErr(c, errs.ErrSchedulerUnavailable)
		return
	}
	loads, err := reporter.RequestLoads(c.Request.Context(), uid, keys)
	if err != nil {
		ginx.FromErr(c, err)
		return
	}
	ginx.OK(c, loads)
}
