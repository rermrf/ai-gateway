package config

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func loadJobs(t *testing.T, body string) (*Config, error) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.yaml")
	require.NoError(t, os.WriteFile(path, []byte(body), 0600))
	return Load(path)
}

func TestJobsConfigDefaultsAndOverrides(t *testing.T) {
	cfg, err := loadJobs(t, "http: {}")
	require.NoError(t, err)
	defaults := DefaultConfig()
	require.Equal(t, defaults.Jobs, cfg.Jobs)
	require.Equal(t, defaults.Responses, cfg.Responses)
	require.True(t, cfg.Jobs.ResponsePoll.RunOnStart)
	require.False(t, cfg.Jobs.ResponseCleanup.RunOnStart)
	require.Equal(t, 5*time.Second, cfg.Jobs.ResponsePoll.Interval)
	require.Equal(t, 30*24*time.Hour, cfg.Responses.Retention)
	cfg, err = loadJobs(t, `
jobs:
  responsePoll:
    runOnStart: false
    interval: 12s
    timeout: 20s
  responseCleanup:
    enabled: false
responses:
  batchSize: 4
  retention: 48h
  queryTimeout: 8s
`)
	require.NoError(t, err)
	require.True(t, cfg.Jobs.ResponsePoll.Enabled)
	require.False(t, cfg.Jobs.ResponsePoll.RunOnStart)
	require.Equal(t, 12*time.Second, cfg.Jobs.ResponsePoll.Interval)
	require.False(t, cfg.Jobs.ResponseCleanup.Enabled)
	require.Equal(t, time.Hour, cfg.Jobs.ResponseCleanup.Interval)
	require.Equal(t, 4, cfg.Responses.BatchSize)
	require.Equal(t, 48*time.Hour, cfg.Responses.Retention)
	require.Equal(t, 8*time.Second, cfg.Responses.QueryTimeout)
	require.Equal(t, 30*time.Second, cfg.Responses.LeaseDuration)
}

func TestInvalidJobConfig(t *testing.T) {
	for _, body := range []string{
		"jobs: {responsePoll: {interval: 0s}}",
		"jobs: {responsePoll: {timeout: 35s}}",
		"jobs: {responseCleanup: {timeout: -1s}}",
		"responses: {batchSize: 0}",
		"responses: {leaseDuration: 0s}",
		"responses: {queryTimeout: -15s}",
		"responses: {retention: 0s}",
	} {
		_, err := loadJobs(t, body)
		require.Error(t, err, body)
	}
}

func TestMetricsConfig(t *testing.T) {
	cfg, err := loadJobs(t, `
metricsAddr: "127.0.0.1:9090"
metricsModels: ["model-a", "model-b"]
metricsChannels: [12, 34]
`)
	require.NoError(t, err)
	require.Equal(t, "127.0.0.1:9090", cfg.MetricsAddr)
	require.Equal(t, []string{"model-a", "model-b"}, cfg.MetricsModels)
	require.Equal(t, []int64{12, 34}, cfg.MetricsChannels)
}
