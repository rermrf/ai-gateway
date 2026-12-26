package dao

import (
	"context"

	"ai-gateway/internal/domain"
	"ai-gateway/internal/errs"
)

// 旧版可能把单渠道满载时的准入拒绝记到该渠道。拒绝和未选渠道的请求不归入上游用量。
const attributedUsageSQL = `channel_id > 0 AND local_reject = FALSE AND NOT (
	status_code = 429 AND COALESCE(capacity_skips,0) > 0 AND COALESCE(error_message,'') = '网关并发名额已满')`

// 未提供可靠缓存读数的 OpenAI 输入无法拆分，不将其算成未命中。
// 采购费用仅在时段内所有已结算请求都有采购快照时展示，避免历史缺失被当成零成本。
const channelStatsSQL = `COUNT(*) AS request_count,
	COUNT(CASE WHEN status_code BETWEEN 200 AND 299 THEN 1 END) AS success_count,
	COUNT(CASE WHEN status_code >= 400 THEN 1 END) AS error_count,
	COUNT(CASE WHEN status_code = 429 THEN 1 END) AS limited_count,
	COUNT(CASE WHEN failovers > 0 THEN 1 END) AS failover_count,
	AVG(latency_ms) AS avg_latency_ms, AVG(first_token_ms) AS avg_first_ms,
	COALESCE(SUM(output_tokens),0) AS output_tokens,
	COALESCE(SUM(CASE WHEN provider = 'anthropic' THEN GREATEST(input_tokens,0)
		WHEN ` + validCacheSQL + ` THEN input_tokens - cached_tokens ELSE 0 END),0) AS uncached_tokens,
	COALESCE(SUM(CASE WHEN COALESCE(provider,'') <> 'anthropic' AND (` + validCacheSQL + `) IS NOT TRUE
		THEN GREATEST(input_tokens,0) ELSE 0 END),0) AS unknown_input_tokens,
	COALESCE(SUM(GREATEST(cache_write_5m_tokens,0)),0) AS cache_write5m_tokens,
	COALESCE(SUM(GREATEST(cache_write_1h_tokens,0)),0) AS cache_write1h_tokens,
	COUNT(cost) AS priced_requests, COUNT(upstream_cost) AS estimated_requests,
	COALESCE(SUM(cost),0) AS cost,
	CASE WHEN COUNT(base_cost)=COUNT(cost) THEN SUM(base_cost+COALESCE(tool_cost,0)) END AS standard_cost,
	CASE WHEN COUNT(upstream_cost)=COUNT(cost) THEN SUM(upstream_cost) END AS upstream_cost,
	CASE WHEN COUNT(upstream_cost)=COUNT(cost) THEN SUM(cost-upstream_cost) END AS profit, ` + cacheStatsSQL

// UsageReport 先聚合再按最近一条入库记录取展示名。渠道改名、删除和密钥撤销不拆分历史。
// 查询列和排序均来自固定白名单，输入参数只作为绑定值。
func (d *GormUsageLogDAO) UsageReport(ctx context.Context, q domain.UsageQuery) ([]domain.UsageLeaderboardEntry, error) {
	base := d.filteredLogs(ctx, map[string]any{"from": q.From, "to": q.To})
	if q.SubscriptionKey != "" {
		base = base.Where("subscription_key = ?", q.SubscriptionKey)
	} else if q.ChannelID > 0 {
		base = base.Where("channel_id = ?", q.ChannelID)
	}
	if q.ChannelID > 0 || q.SubscriptionKey != "" || q.Dimension == "channel_id" || q.Dimension == "provider_group_id" {
		base = base.Where(attributedUsageSQL)
	}
	column, label := "", ""
	var args []any
	switch q.Dimension {
	case "summary":
		column = "''"
	case "trend":
		column = "TIMESTAMPDIFF(SECOND, ?, created_at) DIV ?"
		args = []any{q.From, q.StepSeconds}
	case "model":
		column = "model"
	case "channel_id":
		column, label = "channel_id", "channel_name"
	case "provider_group_id":
		column, label = "provider_group_id", "provider_group_name"
		if q.ChannelID == 0 {
			base = base.Where("provider_group_id > 0")
		}
	case "api_key_id":
		column, label = "api_key_id", "api_key_name"
		if q.ChannelID == 0 {
			base = base.Where("api_key_id IS NOT NULL")
		}
	case "user_id":
		column = "user_id"
	case "client_ip":
		column = "client_ip"
		base = base.Where("client_ip <> ''")
	default:
		return nil, errs.ErrInvalidParameter
	}
	base = base.Select(column+" AS dimension_value, MAX(id) AS last_id, "+channelStatsSQL, args...)
	if q.Dimension != "summary" {
		base = base.Group("dimension_value")
	}
	query := d.db.WithContext(ctx).Table("(?) AS totals", base)
	selection := "totals.*, COALESCE(CAST(totals.dimension_value AS CHAR),'') AS value"
	if label != "" {
		query = query.Joins("LEFT JOIN usage_logs AS latest ON latest.id=totals.last_id")
		selection += ", latest." + label + " AS name"
	}
	query = query.Select(selection)
	if q.Dimension != "trend" && q.Dimension != "summary" {
		switch q.Sort {
		case "", "requests":
			query = query.Order("totals.request_count DESC")
		case "tokens":
			query = query.Order("totals.context_tokens + totals.output_tokens DESC")
		case "uncached":
			query = query.Order("totals.uncached_tokens DESC")
		case "cache":
			query = query.Order("totals.cache_read_tokens / NULLIF(totals.cache_input_tokens,0) DESC")
		case "cost":
			query = query.Order("totals.cost DESC")
		case "errors":
			query = query.Order("totals.error_count DESC")
		default:
			return nil, errs.ErrInvalidParameter
		}
	}
	if q.Limit > 0 {
		query = query.Limit(q.Limit)
	}
	rows := []domain.UsageLeaderboardEntry{}
	err := query.Order("totals.dimension_value ASC").Scan(&rows).Error
	return rows, err
}
