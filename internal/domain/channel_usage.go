package domain

import "time"

// UsageQuery 一次报表读取的半开时间区间。账号维度只使用服务端解析的订阅摘要。
type UsageQuery struct {
	From, To        time.Time
	ChannelID       int64
	SubscriptionKey string
	Dimension       string
	Sort            string
	Limit           int
	StepSeconds     int
}

// UsageReport 按请求开始时间归属。趋势的 value 是从区间起点算起的桶序号。
type UsageReport struct {
	From        time.Time               `json:"from"`
	To          time.Time               `json:"to"`
	StepSeconds int                     `json:"stepSeconds,omitempty"`
	Rows        []UsageLeaderboardEntry `json:"rows"`
}
