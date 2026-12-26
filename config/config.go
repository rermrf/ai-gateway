// Package config 为 AI 网关提供配置管理。
package config

import (
	"fmt"
	"math"
	"os"
	"time"

	"gopkg.in/yaml.v3"
)

// MonitoringConfig 只用于管理端查询。空地址关闭对应查询，不影响推理。
type MonitoringConfig struct {
	PrometheusURL    string `yaml:"prometheusURL"`
	TempoURL         string `yaml:"tempoURL"`
	LokiURL          string `yaml:"lokiURL"`
	DiscoverChannels bool   `yaml:"discoverChannels"`
}

type TracingConfig struct {
	Endpoint          string   `yaml:"endpoint"`
	SampleRatio       *float64 `yaml:"sampleRatio"`
	TrustIncoming     bool     `yaml:"trustIncoming"`
	PropagateUpstream bool     `yaml:"propagateUpstream"`
}

// Config 代表应用程序配置。
type Config struct {
	Monitoring          MonitoringConfig   `yaml:"monitoring"`
	Tracing             TracingConfig      `yaml:"tracing"`
	MetricsAddr         string             `yaml:"metricsAddr"`
	MetricsModels       []string           `yaml:"metricsModels"`
	MetricsChannels     []int64            `yaml:"metricsChannels"`
	BillingSpoolDir     string             `yaml:"billingSpoolDir"`
	Scheduler           SchedulerConfig    `yaml:"scheduler"`
	Jobs                JobsConfig         `yaml:"jobs"`
	Responses           ResponsesConfig    `yaml:"responses"`
	ResponsesToolPrices map[string]float64 `yaml:"responsesToolPrices"`
	App                 AppConfig          `yaml:"app"`
	Log                 LogConfig          `yaml:"log"`
	HTTP                HTTPConfig         `yaml:"http"`
	Proxy               ProxyConfig        `yaml:"proxy"`
	MySQL               MySQLConfig        `yaml:"mysql"`
	Redis               RedisConfig        `yaml:"redis"`
	Auth                AuthConfig         `yaml:"auth"`
	RateLimit           RateLimitConfig    `yaml:"rateLimit"`
	Providers           []ProviderConfig   `yaml:"providers"`
	Models              ModelsConfig       `yaml:"models"`
}

// AppConfig 包含应用程序级别的设置。
type AppConfig struct {
	Name string `yaml:"name"`
	Env  string `yaml:"env"` // development, staging, production
}

// LogConfig 包含日志设置。
type LogConfig struct {
	Endpoint string `yaml:"endpoint"` // OTLP/HTTP，留空仅输出本地日志
	Level    string `yaml:"level"`    // debug, info, warn, error
	Format   string `yaml:"format"`   // json, console
}

// HTTPConfig 包含 HTTP 服务器设置。
type HTTPConfig struct {
	FirstTokenTimeout time.Duration `yaml:"firstTokenTimeout"`
	StreamIdleTimeout time.Duration `yaml:"streamIdleTimeout"`
	SSEHeartbeat      time.Duration `yaml:"sseHeartbeat"`
	Addr              string        `yaml:"addr"`
	ReadTimeout       time.Duration `yaml:"readTimeout"`
	WriteTimeout      time.Duration `yaml:"writeTimeout"`
}

// ProxyConfig 包含上游出站全局代理配置（支持在管理后台运行时热更新并持久化到数据库）。
type ProxyConfig struct {
	Enabled bool   `yaml:"enabled" json:"enabled"`
	URL     string `yaml:"url" json:"url"`
	NoProxy string `yaml:"noProxy" json:"noProxy"`
}

// MySQLConfig 包含 MySQL 数据库设置。
type MySQLConfig struct {
	Host     string `yaml:"host"`
	Port     int    `yaml:"port"`
	User     string `yaml:"user"`
	Password string `yaml:"password"`
	Database string `yaml:"database"`
	Charset  string `yaml:"charset"`
	MaxIdle  int    `yaml:"maxIdle"`
	MaxOpen  int    `yaml:"maxOpen"`
}

// RedisConfig 包含 Redis 设置。
type RedisConfig struct {
	Addr     string `yaml:"addr"`
	Password string `yaml:"password"`
	DB       int    `yaml:"db"`
}

// RateLimitConfig 包含限流设置。
type RateLimitConfig struct {
	Enabled bool          `yaml:"enabled"`
	Rate    int           `yaml:"rate"`   // 窗口内允许请求数
	Window  time.Duration `yaml:"window"` // 窗口大小
}

// ProviderConfig 包含单个供应商实例的设置。
type ProviderConfig struct {
	Name    string        `yaml:"name"` // 唯一标识符
	Type    string        `yaml:"type"` // "openai" | "anthropic"
	APIKey  string        `yaml:"apiKey"`
	BaseURL string        `yaml:"baseURL"`
	Timeout time.Duration `yaml:"timeout"`
	Default bool          `yaml:"default"` // 此类型的默认供应商
}

// ModelsConfig 定义模型路由和负载均衡。
type ModelsConfig struct {
	// Routing 包含精确的模型 -> 供应商映射
	Routing map[string]ModelRoute `yaml:"routing"`
	// PrefixRouting 包含基于前缀的路由规则
	PrefixRouting map[string]PrefixRoute `yaml:"prefixRouting"`
	// LoadBalancing 包含负载均衡配置
	LoadBalancing map[string]LoadBalanceConfig `yaml:"loadBalancing"`
}

// ModelRoute 定义模型请求应路由到的位置（精确匹配）。
type ModelRoute struct {
	Provider    string `yaml:"provider"`    // 供应商名称
	ActualModel string `yaml:"actualModel"` // 可选：要使用的实际模型名称
}

// PrefixRoute 定义基于前缀的路由（例如，"deepseek-" -> siliconflow）。
type PrefixRoute struct {
	Provider string `yaml:"provider"`
	Priority int    `yaml:"priority"` // 当多个前缀匹配时，优先级较高的胜出
}

// LoadBalanceConfig 定义模型模式的负载均衡。
type LoadBalanceConfig struct {
	Strategy  string              `yaml:"strategy"` // "round-robin" | "random" | "failover" | "weighted"
	Providers []LoadBalanceMember `yaml:"providers"`
}

// LoadBalanceMember 代表负载均衡组中的一个供应商。
type LoadBalanceMember struct {
	Name     string `yaml:"name"`     // 供应商名称
	Weight   int    `yaml:"weight"`   // 用于权重策略
	Priority int    `yaml:"priority"` // 用于故障转移策略（数值越小优先级越高）
}

// LinuxDoOAuthConfig 包含 LinuxDo OAuth2 设置。
type LinuxDoOAuthConfig struct {
	Enabled      bool   `yaml:"enabled"`
	ClientID     string `yaml:"clientId"`
	ClientSecret string `yaml:"clientSecret"`
	RedirectURL  string `yaml:"redirectUrl"`
}

// DefaultCodexClientVersion 供模型目录查询和默认 User-Agent 共用。
const DefaultCodexClientVersion = "0.179.0"

// OpenAIOAuthConfig 包含上游 OpenAI ChatGPT 订阅 OAuth 配置。
type OpenAIOAuthConfig struct {
	Issuer        string        `yaml:"issuer"`
	ClientID      string        `yaml:"clientId"`
	RedirectURI   string        `yaml:"redirectUri"`
	Scopes        string        `yaml:"scopes"`
	CodexBaseURL  string        `yaml:"codexBaseUrl"`
	ClientVersion string        `yaml:"clientVersion"`
	Originator    string        `yaml:"originator"`
	UserAgent     string        `yaml:"userAgent"`
	RefreshBefore time.Duration `yaml:"refreshBefore"`
	SessionTTL    time.Duration `yaml:"sessionTtl"`
}

func defaultOpenAIOAuth() OpenAIOAuthConfig {
	return OpenAIOAuthConfig{
		Issuer:        "https://auth.openai.com",
		ClientID:      "app_EMoamEEZ73f0CkXaXp7hrann",
		RedirectURI:   "http://localhost:1455/auth/callback",
		Scopes:        "openid profile email offline_access",
		CodexBaseURL:  "https://chatgpt.com/backend-api/codex",
		ClientVersion: DefaultCodexClientVersion,
		Originator:    "codex_cli_rs",
		RefreshBefore: 6 * time.Hour,
		SessionTTL:    10 * time.Minute,
	}
}

// AnthropicOAuthConfig 包含上游 Anthropic Claude 订阅 OAuth 配置。
type AnthropicOAuthConfig struct {
	ConvertedCacheTTL       string        `yaml:"convertedCacheTTL"`
	AuthorizeURL            string        `yaml:"authorizeUrl"`
	TokenURL                string        `yaml:"tokenUrl"`
	ClientID                string        `yaml:"clientId"`
	RedirectURI             string        `yaml:"redirectUri"`
	Scopes                  string        `yaml:"scopes"`
	APIBaseURL              string        `yaml:"apiBaseUrl"`
	OAuthBeta               string        `yaml:"oauthBeta"`
	UserAgent               string        `yaml:"userAgent"`
	StainlessLang           string        `yaml:"stainlessLang"`
	StainlessPackageVersion string        `yaml:"stainlessPackageVersion"`
	StainlessRuntime        string        `yaml:"stainlessRuntime"`
	StainlessRuntimeVersion string        `yaml:"stainlessRuntimeVersion"`
	StainlessOS             string        `yaml:"stainlessOs"`
	StainlessArch           string        `yaml:"stainlessArch"`
	StainlessRetryCount     string        `yaml:"stainlessRetryCount"`
	StainlessTimeout        string        `yaml:"stainlessTimeout"`
	InjectClaudeCodeSystem  bool          `yaml:"injectClaudeCodeSystem"`
	RefreshBefore           time.Duration `yaml:"refreshBefore"`
	SessionTTL              time.Duration `yaml:"sessionTtl"`
}

func defaultAnthropicOAuth() AnthropicOAuthConfig {
	return AnthropicOAuthConfig{
		AuthorizeURL:            "https://claude.ai/oauth/authorize",
		TokenURL:                "https://console.anthropic.com/v1/oauth/token",
		ClientID:                "9d1c250a-e61b-44d9-88ed-5944d1962f5e",
		RedirectURI:             "https://console.anthropic.com/oauth/code/callback",
		Scopes:                  "org:create_api_key user:profile user:inference",
		APIBaseURL:              "https://api.anthropic.com",
		OAuthBeta:               "oauth-2025-04-20,claude-code-20250219",
		UserAgent:               "claude-cli/2.1.0 (external, cli)",
		StainlessLang:           "js",
		StainlessPackageVersion: "0.55.1",
		StainlessRuntime:        "node",
		StainlessRuntimeVersion: "v22.14.0",
		StainlessOS:             "MacOS",
		StainlessArch:           "arm64",
		StainlessRetryCount:     "0",
		StainlessTimeout:        "600",
		InjectClaudeCodeSystem:  true,
		ConvertedCacheTTL:       "5m",
		RefreshBefore:           45 * time.Minute,
		SessionTTL:              10 * time.Minute,
	}
}

// AuthConfig 包含身份验证设置。
type AuthConfig struct {
	Enabled        bool                 `yaml:"enabled"`
	JWTSecret      string               `yaml:"jwtSecret"`
	EncryptionKey  string               `yaml:"encryptionKey"`
	LinuxDo        LinuxDoOAuthConfig   `yaml:"linuxdo"`
	OpenAIOAuth    OpenAIOAuthConfig    `yaml:"openaiOAuth"`
	AnthropicOAuth AnthropicOAuthConfig `yaml:"anthropicOAuth"`
	// 注意：API Keys 现在在数据库中管理，不再从配置文件读取
}

// Load 从 YAML 文件读取配置。
func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}

	// 先设置默认值再覆盖 YAML，保留显式的 enabled: false。
	cfg := Config{
		Scheduler: DefaultScheduler(),
		Jobs:      defaultJobs(),
		Responses: defaultResponses(),
		Auth: AuthConfig{
			OpenAIOAuth:    defaultOpenAIOAuth(),
			AnthropicOAuth: defaultAnthropicOAuth(),
		},
	}
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return nil, err
	}

	switch cfg.Auth.AnthropicOAuth.ConvertedCacheTTL {
	case "off", "5m", "1h":
	default:
		return nil, fmt.Errorf("auth.anthropicOAuth.convertedCacheTTL must be off, 5m or 1h")
	}
	if err := cfg.Scheduler.validate(); err != nil {
		return nil, err
	}
	if err := cfg.validateJobs(); err != nil {
		return nil, err
	}
	for name, price := range cfg.ResponsesToolPrices {
		switch name {
		case "web_search_call", "file_search_call", "image_generation_call", "code_interpreter_call", "mcp_call":
		default:
			return nil, fmt.Errorf("unknown Responses tool price %q", name)
		}
		if price < 0 || price >= 1e12 || math.IsNaN(price) || math.Round(price*1e8)/1e8 != price {
			return nil, fmt.Errorf("invalid Responses tool price %q", name)
		}
	}
	// 环境变量覆盖（优先级高于配置文件）
	overrideFromEnv(&cfg)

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

	if cfg.HTTP.FirstTokenTimeout < 0 || cfg.HTTP.StreamIdleTimeout < 0 || cfg.HTTP.SSEHeartbeat < 0 || cfg.HTTP.WriteTimeout < 0 || cfg.HTTP.ReadTimeout < 0 {
		return nil, fmt.Errorf("HTTP timeout and heartbeat durations cannot be negative")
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

	return &cfg, nil
}

// overrideFromEnv 从环境变量覆盖配置。
// 支持的环境变量：
//   - DB_HOST: 数据库主机
//   - DB_PORT: 数据库端口
//   - DB_USER: 数据库用户
//   - DB_PASSWORD: 数据库密码
//   - DB_NAME: 数据库名称
//   - JWT_SECRET: JWT 密钥
func overrideFromEnv(cfg *Config) {
	// 数据库配置
	if v := os.Getenv("DB_HOST"); v != "" {
		cfg.MySQL.Host = v
	}
	if v := os.Getenv("DB_PORT"); v != "" {
		// 简单的端口号转换，生产环境应该有更完善的错误处理
		var port int
		if _, err := fmt.Sscanf(v, "%d", &port); err == nil {
			cfg.MySQL.Port = port
		}
	}
	if v := os.Getenv("DB_USER"); v != "" {
		cfg.MySQL.User = v
	}
	if v := os.Getenv("DB_PASSWORD"); v != "" {
		cfg.MySQL.Password = v
	}
	if v := os.Getenv("DB_NAME"); v != "" {
		cfg.MySQL.Database = v
	}

	// JWT 密钥与供应商凭据加密密钥
	if v := os.Getenv("JWT_SECRET"); v != "" {
		cfg.Auth.JWTSecret = v
	}
	if v := os.Getenv("PROVIDER_ENCRYPTION_KEY"); v != "" {
		cfg.Auth.EncryptionKey = v
	}
	if v := os.Getenv("OPENAI_OAUTH_ISSUER"); v != "" {
		cfg.Auth.OpenAIOAuth.Issuer = v
	}
	if v := os.Getenv("OPENAI_OAUTH_CLIENT_ID"); v != "" {
		cfg.Auth.OpenAIOAuth.ClientID = v
	}
	if v := os.Getenv("OPENAI_OAUTH_REDIRECT_URI"); v != "" {
		cfg.Auth.OpenAIOAuth.RedirectURI = v
	}
	if v := os.Getenv("OPENAI_CODEX_BASE_URL"); v != "" {
		cfg.Auth.OpenAIOAuth.CodexBaseURL = v
	}
	if v := os.Getenv("OPENAI_OAUTH_CLIENT_VERSION"); v != "" {
		cfg.Auth.OpenAIOAuth.ClientVersion = v
	}
	if v := os.Getenv("OPENAI_OAUTH_ORIGINATOR"); v != "" {
		cfg.Auth.OpenAIOAuth.Originator = v
	}
	if v := os.Getenv("OPENAI_OAUTH_USER_AGENT"); v != "" {
		cfg.Auth.OpenAIOAuth.UserAgent = v
	}
	if v := os.Getenv("ANTHROPIC_OAUTH_AUTHORIZE_URL"); v != "" {
		cfg.Auth.AnthropicOAuth.AuthorizeURL = v
	}
	if v := os.Getenv("ANTHROPIC_OAUTH_TOKEN_URL"); v != "" {
		cfg.Auth.AnthropicOAuth.TokenURL = v
	}
	if v := os.Getenv("ANTHROPIC_OAUTH_CLIENT_ID"); v != "" {
		cfg.Auth.AnthropicOAuth.ClientID = v
	}
	if v := os.Getenv("ANTHROPIC_OAUTH_REDIRECT_URI"); v != "" {
		cfg.Auth.AnthropicOAuth.RedirectURI = v
	}
	if v := os.Getenv("ANTHROPIC_OAUTH_API_BASE_URL"); v != "" {
		cfg.Auth.AnthropicOAuth.APIBaseURL = v
	}
	if v := os.Getenv("ANTHROPIC_OAUTH_BETA"); v != "" {
		cfg.Auth.AnthropicOAuth.OAuthBeta = v
	}
	if v := os.Getenv("ANTHROPIC_OAUTH_USER_AGENT"); v != "" {
		cfg.Auth.AnthropicOAuth.UserAgent = v
	}

	// LinuxDo OAuth 配置覆盖
	if v := os.Getenv("LINUXDO_CLIENT_ID"); v != "" {
		cfg.Auth.LinuxDo.ClientID = v
	}
	if v := os.Getenv("LINUXDO_CLIENT_SECRET"); v != "" {
		cfg.Auth.LinuxDo.ClientSecret = v
	}
	if v := os.Getenv("LINUXDO_REDIRECT_URL"); v != "" {
		cfg.Auth.LinuxDo.RedirectURL = v
	}

	// Redis 覆盖
	if v := os.Getenv("REDIS_ADDR"); v != "" {
		cfg.Redis.Addr = v
	}
	if v := os.Getenv("REDIS_PASSWORD"); v != "" {
		cfg.Redis.Password = v
	}

	// 全局上游代理覆盖
	if v := os.Getenv("UPSTREAM_PROXY_URL"); v != "" {
		cfg.Proxy.URL = v
		cfg.Proxy.Enabled = true
	}
	if v := os.Getenv("UPSTREAM_NO_PROXY"); v != "" {
		cfg.Proxy.NoProxy = v
	}
}

// DefaultConfig 为开发环境返回默认配置。
func DefaultConfig() *Config {
	return &Config{
		Scheduler: DefaultScheduler(),
		Jobs:      defaultJobs(),
		Responses: defaultResponses(),
		Auth: AuthConfig{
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
