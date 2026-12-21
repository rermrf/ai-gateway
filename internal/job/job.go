// Package job 统一管理周期性任务的调度和生命周期。
package job

import (
	"context"
	"time"
)

// Job 定义一次可由调度器重复执行的工作。
type Job interface {
	// Name 返回稳定的任务名，用于注册去重和日志定位。
	Name() string
	// Run 执行一轮。收到取消信号后应停止派发新工作，等待本轮子任务退出再返回。
	Run(ctx context.Context) error
}

// Options 定义单个任务的调度策略。启用时 Interval 和 Timeout 必须为正数。
type Options struct {
	Enabled    bool
	Interval   time.Duration // 固定触发周期，执行期间错过的轮次会跳过。
	Timeout    time.Duration // 单轮执行期限，到期后通过 Run 的上下文通知取消。
	RunOnStart bool          // 启动时立即执行一轮，后续仍按原周期触发。
}

// Entry 将任务实现与调度策略绑定，供 Wire 集中注册。
type Entry struct {
	Job     Job
	Options Options
}
