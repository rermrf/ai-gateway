package config

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestLoadWithAndWithoutYAML(t *testing.T) {
	t.Setenv("APP_ENV", "development")
	t.Setenv("HTTP_ADDR", ":8088")
	t.Setenv("DB_PORT", "4406")
	t.Setenv("DB_USER", "app-test")
	t.Setenv("REDIS_DB", "2")
	t.Setenv("LOG_LEVEL", "warn")
	t.Setenv("MONITORING_PROMETHEUS_URL", "")
	t.Setenv("METRICS_ADDR", "")
	t.Setenv("OTEL_EXPORTER_OTLP_LOGS_ENDPOINT", "")
	t.Setenv("OTEL_EXPORTER_OTLP_TRACES_ENDPOINT", "")
	for _, path := range []string{"", "config.yaml", "../deploy/config.docker.yaml"} {
		cfg, err := Load(path)
		require.NoError(t, err)
		require.Equal(t, ":8088", cfg.HTTP.Addr)
		require.Equal(t, "app-test", cfg.MySQL.User)
		require.Equal(t, 4406, cfg.MySQL.Port)
		require.Equal(t, 2, cfg.Redis.DB)
		require.Equal(t, "warn", cfg.Log.Level)
		require.Empty(t, cfg.Monitoring.PrometheusURL)
		require.Empty(t, cfg.MetricsAddr)
		require.Empty(t, cfg.Log.Endpoint)
		require.Empty(t, cfg.Tracing.Endpoint)
	}
}

func TestRejectInvalidEnvironment(t *testing.T) {
	for _, tc := range []struct{ key, value string }{
		{"DB_PORT", "3306oops"}, {"DB_PORT", "0"}, {"DB_PORT", "65536"}, {"REDIS_DB", "-1"}, {"LOG_LEVEL", "unknown"},
	} {
		t.Run(tc.key+tc.value, func(t *testing.T) {
			t.Setenv(tc.key, tc.value)
			_, err := Load("")
			require.ErrorContains(t, err, tc.key)
		})
	}
}

func TestContainerConfigAndExistingCredentials(t *testing.T) {
	const file = "../deploy/config.docker.yaml"
	t.Setenv("APP_ENV", "production")
	t.Setenv("DB_PASSWORD", "")
	t.Setenv("JWT_SECRET", "")
	t.Setenv("PROVIDER_ENCRYPTION_KEY", "")
	_, err := Load(file)
	require.ErrorContains(t, err, "DB_PASSWORD")
	t.Setenv("DB_PASSWORD", "test-db")
	_, err = Load(file)
	require.ErrorContains(t, err, "JWT_SECRET")
	t.Setenv("JWT_SECRET", "test-legacy-key")
	cfg, err := Load(file)
	require.NoError(t, err)
	require.Empty(t, cfg.Auth.EncryptionKey, "legacy OAuth fallback must not be silently rotated")
	require.Equal(t, "test-legacy-key", cfg.Auth.JWTSecret)
	require.True(t, cfg.Monitoring.DiscoverChannels)
}

func TestComposeDefaultsAndKeyFiles(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("AIGW_KEYS_DIR", dir)
	for _, k := range []string{"DB_PASSWORD", "REDIS_PASSWORD", "JWT_SECRET", "PROVIDER_ENCRYPTION_KEY"} {
		t.Setenv(k, "")
	}
	for _, k := range []string{"db", "redis", "jwt", "provider"} {
		require.NoError(t, os.WriteFile(filepath.Join(dir, k), []byte("test-"+k+"\n"), 0600))
	}
	const file = "../deploy/config.docker.yaml"
	t.Setenv("AIGW_PROFILE", "monitoring")
	t.Setenv("MONITORING_TEMPO_URL", "")
	cfg, err := Load(file)
	require.NoError(t, err)
	require.Equal(t, "test-db", cfg.MySQL.Password)
	require.Equal(t, "test-redis", cfg.Redis.Password)
	require.Equal(t, "test-jwt", cfg.Auth.JWTSecret)
	require.Equal(t, "test-provider", cfg.Auth.EncryptionKey)
	require.Equal(t, ":9090", cfg.MetricsAddr)
	require.Equal(t, "http://prometheus:9090", cfg.Monitoring.PrometheusURL)
	require.Empty(t, cfg.Monitoring.TempoURL)
	require.NotEmpty(t, cfg.Tracing.Endpoint)
	require.NotEmpty(t, cfg.Log.Endpoint)
	t.Setenv("AIGW_PROFILE", "")
	cfg, err = Load(file)
	require.NoError(t, err)
	require.Empty(t, cfg.MetricsAddr)
	require.Empty(t, cfg.Monitoring.PrometheusURL)
	require.Empty(t, cfg.Tracing.Endpoint)
	require.Empty(t, cfg.Log.Endpoint)
	require.NoError(t, os.Remove(filepath.Join(dir, "provider")))
	_, err = Load(file)
	require.ErrorContains(t, err, "AIGW_KEYS_DIR/provider")
}
