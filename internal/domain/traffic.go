package domain

const RPMWindowSeconds = 60

// RequestRate 区分没有请求（0）和统计不可用（null）。
type RequestRate struct {
	RPM *int64 `json:"rpm"`
}

type Traffic struct {
	RequestRate
	WindowSeconds int  `json:"windowSeconds"`
	Available     bool `json:"available"`
}
