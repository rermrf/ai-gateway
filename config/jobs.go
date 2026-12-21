package config

import (
	"fmt"
	"time"
)

// JobConfig 只描述执行时机，Responses 业务参数由 ResponsesConfig 管理。
type JobConfig struct {
	Enabled    bool          `yaml:"enabled"`
	Interval   time.Duration `yaml:"interval"`
	Timeout    time.Duration `yaml:"timeout"`
	RunOnStart bool          `yaml:"runOnStart"`
}

// JobsConfig 为轮询、清理和 OAuth 预刷新分别配置启停、周期和单轮超时。
type JobsConfig struct {
	ResponsePoll         JobConfig `yaml:"responsePoll"`
	ResponseCleanup      JobConfig `yaml:"responseCleanup"`
	ProviderOAuthRefresh JobConfig `yaml:"providerOAuthRefresh"`
}

// ResponsesConfig 控制每轮轮询的工作量和响应记录的保留期限。
type ResponsesConfig struct {
	// BatchSize 同时限制单个实例每轮领取的记录数和并发查询数。
	BatchSize int `yaml:"batchSize"`
	// LeaseDuration 从领取时开始计算，租约到期后未结算的记录可再次领取。
	LeaseDuration time.Duration `yaml:"leaseDuration"`
	// QueryTimeout 仅限制单次上游查询，查询和结算还受整轮超时约束。
	QueryTimeout time.Duration `yaml:"queryTimeout"`
	// Retention 从记录创建时起算。超期后 API 不再返回记录，未结算记录仍保留供轮询。
	Retention time.Duration `yaml:"retention"`
}

func defaultJobs() JobsConfig {
	return JobsConfig{
		ResponsePoll:         JobConfig{Enabled: true, Interval: 5 * time.Second, Timeout: 25 * time.Second, RunOnStart: true},
		ResponseCleanup:      JobConfig{Enabled: true, Interval: time.Hour, Timeout: 5 * time.Minute},
		ProviderOAuthRefresh: JobConfig{Enabled: true, Interval: 5 * time.Minute, Timeout: time.Minute, RunOnStart: true},
	}
}

func defaultResponses() ResponsesConfig {
	return ResponsesConfig{
		BatchSize: 16, LeaseDuration: 30 * time.Second,
		QueryTimeout: 15 * time.Second, Retention: 30 * 24 * time.Hour,
	}
}

func (c *Config) validateJobs() error {
	for name, j := range map[string]JobConfig{
		"responsePoll":         c.Jobs.ResponsePoll,
		"responseCleanup":      c.Jobs.ResponseCleanup,
		"providerOAuthRefresh": c.Jobs.ProviderOAuthRefresh,
	} {
		if j.Enabled && (j.Interval <= 0 || j.Timeout <= 0) {
			return fmt.Errorf("jobs.%s requires a positive interval and timeout", name)
		}
	}
	r := c.Responses
	if r.BatchSize <= 0 || r.LeaseDuration <= 0 || r.QueryTimeout <= 0 || r.Retention <= 0 {
		return fmt.Errorf("responses.batchSize, leaseDuration, queryTimeout and retention must be positive")
	}
	// 单轮执行上限必须落在领取租约内，否则另一实例可能在本轮仍运行时重新领取。
	if poll := c.Jobs.ResponsePoll; poll.Enabled && poll.Timeout > r.LeaseDuration {
		return fmt.Errorf("jobs.responsePoll.timeout cannot exceed responses.leaseDuration")
	}
	return nil
}
