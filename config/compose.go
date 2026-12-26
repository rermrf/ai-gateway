package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// applyCompose sets the bundled endpoints before explicit per-service environment overrides.
// Outside Compose neither variable is required, including for custom YAML deployments.
func applyCompose(cfg *Config) error {
	switch os.Getenv("AIGW_PROFILE") {
	case "":
	case "monitoring":
		cfg.MetricsAddr = ":9090"
		cfg.Monitoring.PrometheusURL = "http://prometheus:9090"
		cfg.Monitoring.LokiURL = "http://loki:3100"
		cfg.Monitoring.TempoURL = "http://tempo:3200"
		cfg.Log.Endpoint = "http://loki:3100/otlp/v1/logs"
		cfg.Tracing.Endpoint = "http://tempo:4318/v1/traces"
	default:
		return fmt.Errorf("AIGW_PROFILE must be monitoring or empty")
	}
	dir := os.Getenv("AIGW_KEYS_DIR")
	if dir == "" {
		return nil
	}
	// Explicitly configured directories must be complete. Never fall back to another
	// key on a partial restore, even if the JWT secret would otherwise be usable.
	for name, dst := range map[string]*string{
		"db": &cfg.MySQL.Password, "redis": &cfg.Redis.Password,
		"jwt": &cfg.Auth.JWTSecret, "provider": &cfg.Auth.EncryptionKey,
	} {
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil || strings.TrimSpace(string(b)) == "" {
			return fmt.Errorf("missing or unreadable AIGW_KEYS_DIR/%s", name)
		}
		*dst = strings.TrimSpace(string(b))
	}
	return nil
}
