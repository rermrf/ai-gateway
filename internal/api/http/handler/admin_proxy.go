package handler

import (
	"encoding/json"
	"errors"

	"github.com/gin-gonic/gin"

	"ai-gateway/internal/api/http/ginx"
	"ai-gateway/internal/errs"
	"ai-gateway/internal/pkg/logger"
	"ai-gateway/internal/pkg/upstreamproxy"
)

const SettingKeyGlobalProxy = "global_proxy"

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
func (h *AdminHandler) GetProxySettings(c *gin.Context) {
	var cfg upstreamproxy.Config
	if h.proxyMgr != nil {
		cfg = h.proxyMgr.GlobalConfig()
	}
	ginx.OK(c, proxySettingsResponse{
		Enabled:     cfg.Enabled,
		URL:         cfg.URL,
		NoProxy:     cfg.NoProxy,
		EnvFallback: upstreamproxy.EnvFallbackSummary(),
	})
}

// UpdateProxySettings 校验、持久化并热更新全局出站代理，立即作用于网关推理、模型探测与 OAuth 刷新链路。
func (h *AdminHandler) UpdateProxySettings(c *gin.Context) {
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

	if h.settingDAO != nil {
		raw, marshalErr := json.Marshal(norm)
		if marshalErr != nil {
			ginx.Fail(c, errs.CodeInternalError, "序列化代理配置失败")
			return
		}
		if err := h.settingDAO.Set(c.Request.Context(), SettingKeyGlobalProxy, string(raw)); err != nil {
			h.logger.Error("failed to persist global proxy settings", logger.Error(err))
			ginx.Fail(c, errs.CodeInternalError, "保存全局代理配置失败")
			return
		}
	}

	if h.proxyMgr != nil {
		if err := h.proxyMgr.SetGlobalConfig(norm); err != nil {
			writeProxyError(c, err)
			return
		}
	}

	if h.gatewaySvc != nil {
		if err := h.gatewaySvc.Reload(c.Request.Context()); err != nil {
			h.logger.Warn("failed to reload gateway after updating global proxy", logger.Error(err))
		}
	}

	h.logger.Info("updated global proxy settings",
		logger.Any("enabled", norm.Enabled),
		logger.String("proxy", upstreamproxy.MaskURL(norm.URL)),
		logger.String("noProxy", norm.NoProxy),
	)

	ginx.OK(c, proxySettingsResponse{
		Enabled:     norm.Enabled,
		URL:         norm.URL,
		NoProxy:     norm.NoProxy,
		EnvFallback: upstreamproxy.EnvFallbackSummary(),
	})
}

// TestProxySettings 探测指定代理（全局、直连或单渠道独立代理）到目标端点的连通性。
func (h *AdminHandler) TestProxySettings(c *gin.Context) {
	var req struct {
		Mode      string `json:"mode" binding:"omitempty,oneof=global direct custom"`
		ProxyURL  string `json:"proxyURL" binding:"max=512"`
		TargetURL string `json:"targetURL" binding:"max=512"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		ginx.Fail(c, errs.CodeInvalidParameter, "请检查代理检测参数")
		return
	}

	mgr := h.proxyMgr
	if mgr == nil {
		mgr = upstreamproxy.NewDefaultManager()
	}

	res, err := mgr.TestConnectivity(c.Request.Context(), req.Mode, req.ProxyURL, req.TargetURL)
	if err != nil {
		writeProxyError(c, err)
		return
	}
	ginx.OK(c, res)
}
