package handler

import (
	"context"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"

	"ai-gateway/internal/api/http/ginx"
	"ai-gateway/internal/domain"
	"ai-gateway/internal/errs"
	"ai-gateway/internal/pkg/logger"
	"ai-gateway/internal/service/usage"
)

func (h *AdminHandler) subscriptionScope(ctx context.Context, id int64) (string, error) {
	p, err := h.providerSvc.GetByID(ctx, id)
	if err != nil {
		return "", err
	}
	return usage.AccountScope(p)
}

// 未指定区间时按网关本地自然日。前端传入带时区的起止时间，使趋势、明细与汇总一致。
func (h *AdminHandler) channelUsage(view string) gin.HandlerFunc {
	return func(c *gin.Context) {
		ctx := c.Request.Context()
		now := time.Now()
		q := domain.UsageQuery{Dimension: view, Sort: c.Query("sort"), From: time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location()), To: now}
		if c.Query("from") != "" || c.Query("to") != "" {
			from, e1 := time.Parse(time.RFC3339Nano, c.Query("from"))
			to, e2 := time.Parse(time.RFC3339Nano, c.Query("to"))
			if e1 != nil || e2 != nil || from.Year() < 1000 || to.Year() > 9999 {
				ginx.Fail(c, errs.CodeInvalidParameter, "请提供带时区的有效起止时间")
				return
			}
			q.From, q.To = from.Local(), to.Local()
		}
		if view != "channel_id" {
			id, err := strconv.ParseInt(c.Param("id"), 10, 64)
			if err != nil || id <= 0 {
				ginx.FromErr(c, errs.ErrInvalidParameter)
				return
			}
			q.ChannelID = id
		}
		switch c.DefaultQuery("scope", "channel") {
		case "channel":
		case "account":
			if q.ChannelID == 0 {
				ginx.FromErr(c, errs.ErrInvalidParameter)
				return
			}
			var err error
			q.SubscriptionKey, err = h.subscriptionScope(ctx, q.ChannelID)
			if err != nil {
				ginx.FromErr(c, err)
				return
			}
		default:
			ginx.FromErr(c, errs.ErrInvalidParameter)
			return
		}
		if view == "breakdown" {
			q.Dimension = c.DefaultQuery("dimension", "model")
			switch q.Dimension {
			case "model", "user_id", "api_key_id", "provider_group_id":
			case "channel_id":
				if q.SubscriptionKey == "" {
					ginx.FromErr(c, errs.ErrInvalidParameter)
					return
				}
			default:
				ginx.FromErr(c, errs.ErrInvalidParameter)
				return
			}
			n, err := strconv.Atoi(c.DefaultQuery("limit", "20"))
			if err != nil || n < 1 || n > 100 {
				ginx.FromErr(c, errs.ErrInvalidParameter)
				return
			}
			q.Limit = n
		}
		report, err := h.usageSvc.UsageReport(ctx, q)
		if err != nil {
			if errs.GetCode(err) != errs.CodeInvalidParameter {
				h.logger.Error("cannot load channel usage", logger.Error(err))
			}
			ginx.FromErr(c, err)
			return
		}
		ginx.OK(c, report)
	}
}
