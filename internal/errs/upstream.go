package errs

import (
	"fmt"
	"time"
)

// UpstreamError 分开保存上游状态与网关错误。Reason 只允许网关预定义分类，不含上游原文。
type UpstreamError struct {
	Status     int
	Reason     string
	Cause      *AppError
	RetryAfter time.Duration
}

func (e *UpstreamError) Error() string {
	return fmt.Sprintf("上游 HTTP %d · %s", e.Status, e.Reason)
}

func (e *UpstreamError) Unwrap() error { return e.Cause }
