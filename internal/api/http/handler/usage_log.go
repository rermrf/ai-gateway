package handler

import (
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"ai-gateway/internal/api/http/ginx"
	"ai-gateway/internal/api/http/middleware"
	"ai-gateway/internal/domain"
	"ai-gateway/internal/errs"
	"ai-gateway/internal/pkg/logger"
	"ai-gateway/internal/pkg/metrics"
	"ai-gateway/internal/service/usage"
)

func (h *UserHandler) ListMyUsageLogs(c *gin.Context) {
	userID := middleware.GetUserID(c)
	if userID <= 0 {
		ginx.FromErr(c, errs.ErrUnauthorized)
		return
	}
	listUsageLogs(c, h.usageSvc, h.logger, &userID)
}

func (h *AdminHandler) ListUsageLogs(c *gin.Context) {
	listUsageLogs(c, h.usageSvc, h.logger, nil)
}

func listUsageLogs(c *gin.Context, svc usage.Service, l logger.Logger, owner *int64) {
	page, err := strconv.Atoi(c.DefaultQuery("page", "1"))
	size, sizeErr := strconv.Atoi(c.DefaultQuery("pageSize", "20"))
	if err != nil || sizeErr != nil || page < 1 || page > 10000000 || size < 1 {
		ginx.Fail(c, errs.CodeInvalidParameter, "分页参数无效")
		return
	}
	size = min(size, 100)
	filters := make(map[string]any)
	if owner != nil {
		filters["user_id"] = *owner
	}
	switch state := c.Query("cache"); state {
	case "":
	case "hit", "miss", "unknown":
		filters["cache"] = state
	default:
		ginx.Fail(c, errs.CodeInvalidParameter, "缓存状态无效")
		return
	}
	for key, column := range map[string]string{"providerGroupId": "provider_group_id", "apiKeyId": "api_key_id", "statusCode": "status_code", "userId": "user_id"} {
		if key == "userId" && owner != nil {
			continue
		}
		if raw := c.Query(key); raw != "" {
			value, err := strconv.ParseInt(raw, 10, 64)
			if err != nil || value <= 0 {
				ginx.Fail(c, errs.CodeInvalidParameter, "无效的 "+key)
				return
			}
			filters[column] = value
		}
	}
	for key, column := range map[string]string{"clientIp": "client_ip", "channel": "channel_name", "model": "model", "effort": "reasoning_effort"} {
		if value := strings.TrimSpace(c.Query(key)); value != "" {
			filters[column] = value
		}
	}
	for key, column := range map[string]string{"requestId": "request_id", "executionId": "execution_id", "upstreamRequestId": "upstream_request_id"} {
		if id := strings.TrimSpace(c.Query(key)); id != "" {
			if !metrics.SafeID(id) || (key == "executionId" && len(id) > 36) || (owner != nil && key == "upstreamRequestId") {
				ginx.Fail(c, errs.CodeInvalidParameter, "无效的 "+key)
				return
			}
			filters[column] = id
		}
	}
	for _, key := range []string{"from", "to"} {
		if value := c.Query(key); value != "" {
			timestamp, err := time.Parse(time.RFC3339, value)
			if err != nil {
				ginx.Fail(c, errs.CodeInvalidParameter, "时间格式无效")
				return
			}
			filters[key] = timestamp
		}
	}
	// 汇总和分页共用权限与筛选，翻页和仪表盘最近调用不触发全量聚合。
	if c.Query("summary") == "1" {
		stats, err := svc.GetFilteredStats(c.Request.Context(), filters)
		if err != nil {
			l.Error("failed to summarize usage logs", logger.Error(err))
			ginx.FromErr(c, err)
			return
		}
		ginx.OK(c, stats)
		return
	}
	logs, total, err := svc.ListLogs(c.Request.Context(), page, size, filters)
	if err != nil {
		l.Error("failed to list usage logs", logger.Error(err))
		ginx.FromErr(c, err)
		return
	}
	type logRow struct {
		*domain.UsageLog
		ContextTokens    int64 `json:"contextTokens"`
		CacheInputTokens int64 `json:"cacheInputTokens"`
	}
	rows := make([]logRow, len(logs))
	for i, row := range logs {
		if owner != nil {
			safe := *row
			safe.UpstreamRequestID = ""
			row = &safe
		}
		tokens := row.CacheStats()
		rows[i] = logRow{row, tokens.ContextTokens, tokens.CacheInputTokens}
	}
	ginx.OK(c, gin.H{"data": rows, "total": total, "page": page, "size": size})
}
