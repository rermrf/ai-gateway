package handler

import (
	"errors"

	"github.com/gin-gonic/gin"

	"ai-gateway/internal/api/http/ginx"
	"ai-gateway/internal/errs"
	"ai-gateway/internal/pkg/upstreamproxy"
	"ai-gateway/internal/service/proxy"
)

type ProxyHandler struct {
	svc proxy.Service
}

func NewProxyHandler(svc proxy.Service) *ProxyHandler {
	return &ProxyHandler{svc: svc}
}

func (h *ProxyHandler) RegisterRoutes(g *gin.RouterGroup) {
	g.GET("/settings/proxy", h.GetSettings)
	g.PUT("/settings/proxy", h.UpdateSettings)
	g.POST("/settings/proxy/test", h.TestSettings)
}

func writeProxyError(c *gin.Context, err error) {
	var invalid upstreamproxy.ValidationError
	if errors.As(err, &invalid) {
		ginx.Fail(c, errs.CodeInvalidParameter, invalid.Error())
		return
	}
	ginx.FromErr(c, err)
}

type proxySettingsResponse struct {
	Enabled     bool   `json:"enabled"`
	URL         string `json:"url"`
	NoProxy     string `json:"noProxy"`
	EnvFallback string `json:"envFallback,omitempty"`
}

// GetProxySettings 返回当前生效的全局出站代理配置（及环境变量回退提示）。
func (h *ProxyHandler) GetSettings(c *gin.Context) {
	var cfg upstreamproxy.Config
	if h.svc != nil {
		cfg = h.svc.Config()
	}
	ginx.OK(c, proxySettingsResponse{
		Enabled:     cfg.Enabled,
		URL:         cfg.URL,
		NoProxy:     cfg.NoProxy,
		EnvFallback: upstreamproxy.EnvFallbackSummary(),
	})
}

// UpdateProxySettings 校验、持久化并热更新全局出站代理，立即作用于网关推理、模型探测与 OAuth 刷新链路。
func (h *ProxyHandler) UpdateSettings(c *gin.Context) {
	var req struct {
		Enabled bool   `json:"enabled"`
		URL     string `json:"url" binding:"max=512"`
		NoProxy string `json:"noProxy" binding:"max=1024"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		ginx.Fail(c, errs.CodeInvalidParameter, "代理配置参数无效")
		return
	}

	norm, err := upstreamproxy.ValidateGlobalConfig(upstreamproxy.Config{
		Enabled: req.Enabled,
		URL:     req.URL,
		NoProxy: req.NoProxy,
	})
	if err != nil {
		writeProxyError(c, err)
		return
	}

	if h.svc == nil {
		ginx.Fail(c, errs.CodeInternalError, "代理服务不可用")
		return
	}
	if err := h.svc.Update(c.Request.Context(), norm); err != nil {
		writeProxyError(c, err)
		return
	}

	ginx.OK(c, proxySettingsResponse{
		Enabled:     norm.Enabled,
		URL:         norm.URL,
		NoProxy:     norm.NoProxy,
		EnvFallback: upstreamproxy.EnvFallbackSummary(),
	})
}

// TestProxySettings 探测指定代理（全局、直连或单渠道独立代理）到目标端点的连通性。
func (h *ProxyHandler) TestSettings(c *gin.Context) {
	var req struct {
		Mode      string `json:"mode" binding:"omitempty,oneof=global direct custom"`
		ProxyURL  string `json:"proxyURL" binding:"max=512"`
		TargetURL string `json:"targetURL" binding:"max=512"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		ginx.Fail(c, errs.CodeInvalidParameter, "请检查代理检测参数")
		return
	}

	if h.svc == nil {
		ginx.Fail(c, errs.CodeInternalError, "代理服务不可用")
		return
	}
	res, err := h.svc.Test(c.Request.Context(), req.Mode, req.ProxyURL, req.TargetURL)
	if err != nil {
		writeProxyError(c, err)
		return
	}
	ginx.OK(c, res)
}
