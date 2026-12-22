package config

import (
	"fmt"
	"time"
)

// SchedulerConfig 控制推理请求的会话亲和性和分布式并发租约。
type SchedulerConfig struct {
	Sticky struct {
		Enabled        bool          `yaml:"enabled"`
		TTL            time.Duration `yaml:"ttl"`
		MaxLifetime    time.Duration `yaml:"maxLifetime"`
		Scope          string        `yaml:"scope"`
		Mode           string        `yaml:"mode"`
		Prefix         bool          `yaml:"prefix"`
		PromptCacheKey bool          `yaml:"promptCacheKey"`
		APIKeyFallback bool          `yaml:"apiKeyFallback"`
	} `yaml:"sticky"`
	Concurrency struct {
		Enabled       bool          `yaml:"enabled"`
		LeaseTTL      time.Duration `yaml:"leaseTTL"`
		RenewInterval time.Duration `yaml:"renewInterval"`
	} `yaml:"concurrency"`
	Redis struct {
		OperationTimeout time.Duration `yaml:"operationTimeout"`
	} `yaml:"redis"`
}

func DefaultScheduler() SchedulerConfig {
	var c SchedulerConfig
	c.Sticky.Enabled = true
	c.Sticky.TTL = 30 * time.Minute
	c.Sticky.Mode = "soft"
	c.Sticky.Scope = "session"
	c.Sticky.MaxLifetime = 2 * time.Hour
	c.Concurrency.Enabled = true
	c.Concurrency.LeaseTTL = time.Minute
	c.Concurrency.RenewInterval = 20 * time.Second
	c.Redis.OperationTimeout = 100 * time.Millisecond
	return c
}

func (c SchedulerConfig) validate() error {
	if c.Sticky.Scope != "session" && c.Sticky.Scope != "thread" && c.Sticky.Scope != "api_key" {
		return fmt.Errorf("scheduler.sticky.scope must be session, thread or api_key")
	}
	if c.Sticky.MaxLifetime < 0 || c.Sticky.MaxLifetime > 30*24*time.Hour || c.Sticky.MaxLifetime%time.Second != 0 || c.Sticky.TTL%time.Second != 0 {
		return fmt.Errorf("sticky durations must use whole seconds, maxLifetime must be between 0 and 720h")
	}
	if c.Sticky.Mode != "soft" && c.Sticky.Mode != "strict" {
		return fmt.Errorf("scheduler.sticky.mode must be soft or strict")
	}
	if c.Sticky.TTL < time.Second || c.Sticky.TTL > 7*24*time.Hour {
		return fmt.Errorf("scheduler.sticky.ttl must be between 1s and 168h")
	}
	if c.Redis.OperationTimeout < time.Millisecond || c.Concurrency.RenewInterval <= c.Redis.OperationTimeout ||
		c.Concurrency.LeaseTTL < time.Second || c.Concurrency.RenewInterval > c.Concurrency.LeaseTTL/2 {
		return fmt.Errorf("scheduler requires 1ms <= operationTimeout < renewInterval <= leaseTTL/2 and leaseTTL >= 1s")
	}
	return nil
}
