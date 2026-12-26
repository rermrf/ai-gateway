package config

import (
	"fmt"
	"os"
	"strconv"
)

// 仅未指定 YAML 时才兼容原来的快捷供应商配置。
func loadEnvProviders(cfg *Config) {
	if apiKey := os.Getenv("OPENAI_API_KEY"); apiKey != "" {
		baseURL := os.Getenv("OPENAI_BASE_URL")
		if baseURL == "" {
			baseURL = "https://api.openai.com/v1"
		}
		cfg.Providers = append(cfg.Providers, ProviderConfig{
			Name:    "openai",
			Type:    "openai",
			APIKey:  apiKey,
			BaseURL: baseURL,
			Default: true,
		})
	}

	if apiKey := os.Getenv("ANTHROPIC_API_KEY"); apiKey != "" {
		baseURL := os.Getenv("ANTHROPIC_BASE_URL")
		if baseURL == "" {
			baseURL = "https://api.anthropic.com"
		}
		cfg.Providers = append(cfg.Providers, ProviderConfig{
			Name:    "anthropic",
			Type:    "anthropic",
			APIKey:  apiKey,
			BaseURL: baseURL,
			Default: true,
		})
	}
}

func overrideFromEnv(cfg *Config) error {
	for key, target := range map[string]*string{
		"APP_ENV":                       &cfg.App.Env,
		"HTTP_ADDR":                     &cfg.HTTP.Addr,
		"LOG_LEVEL":                     &cfg.Log.Level,
		"LOG_FORMAT":                    &cfg.Log.Format,
		"DB_HOST":                       &cfg.MySQL.Host,
		"DB_USER":                       &cfg.MySQL.User,
		"DB_PASSWORD":                   &cfg.MySQL.Password,
		"DB_NAME":                       &cfg.MySQL.Database,
		"JWT_SECRET":                    &cfg.Auth.JWTSecret,
		"PROVIDER_ENCRYPTION_KEY":       &cfg.Auth.EncryptionKey,
		"OPENAI_OAUTH_ISSUER":           &cfg.Auth.OpenAIOAuth.Issuer,
		"OPENAI_OAUTH_CLIENT_ID":        &cfg.Auth.OpenAIOAuth.ClientID,
		"OPENAI_OAUTH_REDIRECT_URI":     &cfg.Auth.OpenAIOAuth.RedirectURI,
		"OPENAI_CODEX_BASE_URL":         &cfg.Auth.OpenAIOAuth.CodexBaseURL,
		"OPENAI_OAUTH_CLIENT_VERSION":   &cfg.Auth.OpenAIOAuth.ClientVersion,
		"OPENAI_OAUTH_ORIGINATOR":       &cfg.Auth.OpenAIOAuth.Originator,
		"OPENAI_OAUTH_USER_AGENT":       &cfg.Auth.OpenAIOAuth.UserAgent,
		"ANTHROPIC_OAUTH_AUTHORIZE_URL": &cfg.Auth.AnthropicOAuth.AuthorizeURL,
		"ANTHROPIC_OAUTH_TOKEN_URL":     &cfg.Auth.AnthropicOAuth.TokenURL,
		"ANTHROPIC_OAUTH_CLIENT_ID":     &cfg.Auth.AnthropicOAuth.ClientID,
		"ANTHROPIC_OAUTH_REDIRECT_URI":  &cfg.Auth.AnthropicOAuth.RedirectURI,
		"ANTHROPIC_OAUTH_API_BASE_URL":  &cfg.Auth.AnthropicOAuth.APIBaseURL,
		"ANTHROPIC_OAUTH_BETA":          &cfg.Auth.AnthropicOAuth.OAuthBeta,
		"ANTHROPIC_OAUTH_USER_AGENT":    &cfg.Auth.AnthropicOAuth.UserAgent,
		"LINUXDO_CLIENT_ID":             &cfg.Auth.LinuxDo.ClientID,
		"LINUXDO_CLIENT_SECRET":         &cfg.Auth.LinuxDo.ClientSecret,
		"LINUXDO_REDIRECT_URL":          &cfg.Auth.LinuxDo.RedirectURL,
		"REDIS_ADDR":                    &cfg.Redis.Addr,
		"REDIS_PASSWORD":                &cfg.Redis.Password,
		"UPSTREAM_PROXY_URL":            &cfg.Proxy.URL,
		"UPSTREAM_NO_PROXY":             &cfg.Proxy.NoProxy,
	} {
		if v := os.Getenv(key); v != "" {
			*target = v
		}
	}
	// 监控地址显式传空表示禁用，不能回退到 YAML 中的旧地址。
	for key, target := range map[string]*string{
		"MONITORING_PROMETHEUS_URL":          &cfg.Monitoring.PrometheusURL,
		"MONITORING_LOKI_URL":                &cfg.Monitoring.LokiURL,
		"MONITORING_TEMPO_URL":               &cfg.Monitoring.TempoURL,
		"METRICS_ADDR":                       &cfg.MetricsAddr,
		"OTEL_EXPORTER_OTLP_TRACES_ENDPOINT": &cfg.Tracing.Endpoint,
		"OTEL_EXPORTER_OTLP_LOGS_ENDPOINT":   &cfg.Log.Endpoint,
	} {
		if v, ok := os.LookupEnv(key); ok {
			*target = v
		}
	}
	for key, target := range map[string]*int{"DB_PORT": &cfg.MySQL.Port, "REDIS_DB": &cfg.Redis.DB} {
		if v := os.Getenv(key); v != "" {
			n, err := strconv.Atoi(v)
			if err != nil {
				return fmt.Errorf("%s must be an integer", key)
			}
			*target = n
		}
	}

	if v := os.Getenv("LINUXDO_ENABLED"); v != "" {
		enabled, err := strconv.ParseBool(v)
		if err != nil {
			return fmt.Errorf("LINUXDO_ENABLED must be true or false")
		}
		cfg.Auth.LinuxDo.Enabled = enabled
	}
	if os.Getenv("UPSTREAM_PROXY_URL") != "" {
		cfg.Proxy.Enabled = true
	}
	return nil
}
