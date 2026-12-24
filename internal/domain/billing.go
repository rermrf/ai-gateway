package domain

import "time"

// BillingTask 仅对管理员展示待结算任务的摘要。NextAttemptAt 为空表示自动重试已停止。
type BillingTask struct {
	ID            string     `json:"id"`
	UserID        int64      `json:"userId"`
	ExecutionID   string     `json:"executionId,omitempty"`
	RequestID     string     `json:"requestId"`
	Model         string     `json:"model"`
	Attempts      int        `json:"attempts"`
	LastError     string     `json:"lastError,omitempty"`
	NextAttemptAt *time.Time `json:"nextAttemptAt,omitempty"`
	CreatedAt     time.Time  `json:"createdAt"`
}
