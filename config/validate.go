package config

import (
	"fmt"
	"math"
	"strings"
)

func (cfg *Config) validate() error {
	if cfg.MySQL.Port < 1 || cfg.MySQL.Port > 65535 {
		return fmt.Errorf("DB_PORT must be between 1 and 65535")
	}
	if cfg.Redis.DB < 0 {
		return fmt.Errorf("REDIS_DB must be non-negative")
	}
	switch cfg.Log.Level {
	case "debug", "info", "warn", "error":
	default:
		return fmt.Errorf("invalid LOG_LEVEL: expected debug, info, warn or error")
	}
	if cfg.Log.Format != "console" && cfg.Log.Format != "json" {
		return fmt.Errorf("LOG_FORMAT must be console or json")
	}
	if v := cfg.Auth.LinuxDo; v.Enabled && (v.ClientID == "" || v.ClientSecret == "" || v.RedirectURL == "") {
		return fmt.Errorf("LINUXDO_ENABLED requires client ID, secret and redirect URL")
	}
	if strings.EqualFold(strings.TrimSpace(cfg.App.Env), "production") {
		if cfg.MySQL.Password == "" {
			return fmt.Errorf("DB_PASSWORD is required in production")
		}
		switch strings.TrimSpace(cfg.Auth.JWTSecret) {
		case "", "dev_secret_change_me", "ai-gateway-default-secret-change-in-production":
			return fmt.Errorf("a non-default JWT_SECRET is required in production")
		}
	}
	if cfg.HTTP.FirstTokenTimeout < 0 || cfg.HTTP.StreamIdleTimeout < 0 || cfg.HTTP.SSEHeartbeat < 0 || cfg.HTTP.WriteTimeout < 0 || cfg.HTTP.ReadTimeout < 0 {
		return fmt.Errorf("HTTP timeout and heartbeat durations cannot be negative")
	}
	switch cfg.Auth.AnthropicOAuth.ConvertedCacheTTL {
	case "off", "5m", "1h":
	default:
		return fmt.Errorf("auth.anthropicOAuth.convertedCacheTTL must be off, 5m or 1h")
	}
	if err := cfg.Scheduler.validate(); err != nil {
		return err
	}
	if err := cfg.validateJobs(); err != nil {
		return err
	}
	for name, price := range cfg.ResponsesToolPrices {
		switch name {
		case "web_search_call", "file_search_call", "image_generation_call", "code_interpreter_call", "mcp_call":
		default:
			return fmt.Errorf("unknown Responses tool price %q", name)
		}
		if price < 0 || price >= 1e12 || math.IsNaN(price) || math.Round(price*1e8)/1e8 != price {
			return fmt.Errorf("invalid Responses tool price %q", name)
		}
	}
	return nil
}
