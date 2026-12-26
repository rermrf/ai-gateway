// Package config 为 AI 网关提供配置管理。
package config

import (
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

// Load 是所有启动方式的配置入口。未指定文件时直接使用默认值和环境变量。
func Load(path string) (*Config, error) {
	cfg := DefaultConfig()
	if path != "" {
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		// 旧 YAML 未配置 Redis 时保持关闭，避免隐式连接本机实例。
		cfg.Redis.Addr = ""
		if err := yaml.Unmarshal(data, cfg); err != nil {
			return nil, err
		}
	} else {
		loadEnvProviders(cfg)
	}
	if err := applyCompose(cfg); err != nil {
		return nil, err
	}
	if err := overrideFromEnv(cfg); err != nil {
		return nil, err
	}
	cfg.normalize()
	if err := cfg.validate(); err != nil {
		return nil, err
	}
	return cfg, nil
}
