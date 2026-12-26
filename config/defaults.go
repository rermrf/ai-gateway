package config

import "time"

// DefaultConfig 为开发环境返回默认配置。
func DefaultConfig() *Config {
	return &Config{
		Scheduler: DefaultScheduler(),
		Jobs:      defaultJobs(),
		Responses: defaultResponses(),
		Auth: AuthConfig{
			Enabled:        true,
			OpenAIOAuth:    defaultOpenAIOAuth(),
			AnthropicOAuth: defaultAnthropicOAuth(),
		},
		App: AppConfig{
			Name: "ai-gateway",
			Env:  "development",
		},
		Log: LogConfig{
			Level:  "info",
			Format: "console",
		},
		HTTP: HTTPConfig{
			Addr:         ":8080",
			ReadTimeout:  30 * time.Second,
			WriteTimeout: 120 * time.Second,
			SSEHeartbeat: 15 * time.Second,
		},
		Providers: []ProviderConfig{},
		Models: ModelsConfig{
			Routing:       make(map[string]ModelRoute),
			PrefixRouting: make(map[string]PrefixRoute),
			LoadBalancing: make(map[string]LoadBalanceConfig),
		},
		MySQL: MySQLConfig{
			Host:     "127.0.0.1",
			Port:     3306,
			User:     "ai_gateway",
			Database: "ai_gateway",
			Charset:  "utf8mb4",
			MaxIdle:  10,
			MaxOpen:  100,
		},
		Redis: RedisConfig{
			Addr: "localhost:6379",
			DB:   0,
		},
		RateLimit: RateLimitConfig{
			Enabled: false,
			Rate:    100,
			Window:  time.Minute,
		},
	}
}

func (cfg *Config) normalize() {
	// 设置默认值
	if cfg.HTTP.Addr == "" {
		cfg.HTTP.Addr = ":8080"
	}
	if cfg.HTTP.ReadTimeout == 0 {
		cfg.HTTP.ReadTimeout = 30 * time.Second
	}
	if cfg.HTTP.WriteTimeout == 0 {
		cfg.HTTP.WriteTimeout = 120 * time.Second
	}

	if cfg.HTTP.SSEHeartbeat == 0 {
		cfg.HTTP.SSEHeartbeat = 15 * time.Second
	}
	// 为供应商设置默认超时时间
	for i := range cfg.Providers {
		if cfg.Providers[i].Timeout == 0 {
			cfg.Providers[i].Timeout = 60 * time.Second
		}
	}

	// 如果映射为 nil，则初始化
	if cfg.Models.Routing == nil {
		cfg.Models.Routing = make(map[string]ModelRoute)
	}
	if cfg.Models.PrefixRouting == nil {
		cfg.Models.PrefixRouting = make(map[string]PrefixRoute)
	}
	if cfg.Models.LoadBalancing == nil {
		cfg.Models.LoadBalancing = make(map[string]LoadBalanceConfig)
	}

	// 为负载均衡成员设置默认权重
	for model, lb := range cfg.Models.LoadBalancing {
		for i := range lb.Providers {
			if lb.Providers[i].Weight == 0 {
				lb.Providers[i].Weight = 1
			}
		}
		cfg.Models.LoadBalancing[model] = lb
	}
}
