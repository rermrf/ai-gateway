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

type JobsConfig struct {
	ResponsePoll    JobConfig `yaml:"responsePoll"`
	ResponseCleanup JobConfig `yaml:"responseCleanup"`
}

type ResponsesConfig struct {
	BatchSize     int           `yaml:"batchSize"`
	LeaseDuration time.Duration `yaml:"leaseDuration"`
	QueryTimeout  time.Duration `yaml:"queryTimeout"`
	Retention     time.Duration `yaml:"retention"`
}

func defaultJobs() JobsConfig {
	return JobsConfig{
		ResponsePoll:    JobConfig{Enabled: true, Interval: 5 * time.Second, Timeout: 25 * time.Second, RunOnStart: true},
		ResponseCleanup: JobConfig{Enabled: true, Interval: time.Hour, Timeout: 5 * time.Minute},
	}
}

func defaultResponses() ResponsesConfig {
	return ResponsesConfig{
		BatchSize: 16, LeaseDuration: 30 * time.Second,
		QueryTimeout: 15 * time.Second, Retention: 30 * 24 * time.Hour,
	}
}

func (c *Config) validateJobs() error {
	for name, j := range map[string]JobConfig{"responsePoll": c.Jobs.ResponsePoll, "responseCleanup": c.Jobs.ResponseCleanup} {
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
