package domain

import "time"

// ModelPerformance 汇总已入库请求，响应状态与网关实际交付结果分开统计。
type ModelPerformance struct {
	CacheStats
	Model      string   `json:"model"`
	Requests   int64    `json:"requests"`
	Successful int64    `json:"successful"`
	FirstMs    *float64 `json:"firstMs"`
	LatencyMs  float64  `json:"latencyMs"`
	Output     int64    `json:"output"`
	Switches   int64    `json:"switches"`
}

type ChannelRequest struct {
	CreatedAt   time.Time `json:"at"`
	ExecutionID string    `json:"executionId"`
	Model       string    `json:"model"`
	Status      int       `json:"status"`
	LatencyMs   int       `json:"latencyMs"`
	Failovers   int       `json:"failovers"`
}
