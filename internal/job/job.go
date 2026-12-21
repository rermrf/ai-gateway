// Package job 统一管理周期性任务的调度和生命周期。
package job

import (
	"context"
	"time"
)

// Job 只执行一轮工作。实现应响应 ctx 取消并等待本轮启动的子任务退出。
type Job interface {
	Name() string
	Run(ctx context.Context) error
}

type Options struct {
	Enabled    bool
	Interval   time.Duration
	Timeout    time.Duration
	RunOnStart bool
}

type Entry struct {
	Job     Job
	Options Options
}
