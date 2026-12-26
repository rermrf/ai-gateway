package errs

import (
	"fmt"
	"time"
)

// UpstreamError 分开保存上游状态与网关错误。Reason 只允许网关预定义分类，不含上游原文。
type UpstreamError struct {
	ModelRejected bool // 仅上游明确指出模型不存在或当前账号无权访问时设置。
	ModelOnly     bool // 模型专属限额，不影响该渠道上的其他模型。
	Status        int
	Reason        string
	Cause         *AppError
	RetryAfter    time.Duration
}

func (e *UpstreamError) Error() string {
	return fmt.Sprintf("上游 HTTP %d · %s", e.Status, e.Reason)
}

func (e *UpstreamError) Unwrap() error { return e.Cause }

// QuotaPause 表示候选账号都已耗尽，调度拒绝发生在上游调用之前。
type QuotaPause struct {
	ModelOnly bool
	ResumeAt  time.Time
}

func (e *QuotaPause) Error() string { return e.Unwrap().Error() }
func (e *QuotaPause) Unwrap() error {
	if e.ModelOnly {
		return ErrRateLimited
	}
	return ErrSubscriptionQuotaExhausted
}
