package config

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestSchedulerConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	for _, tc := range []struct {
		settings string
		valid    bool
	}{
		{"{}", true},
		{"sticky: {enabled: false, ttl: 3m, mode: strict}", true},
		{"sticky: {ttl: -1s}", false},
		{"sticky: {mode: unknown}", false},
		{"concurrency: {leaseTTL: 10s, renewInterval: 9s}", false},
		{"redis: {operationTimeout: 0s}", false},
	} {
		require.NoError(t, os.WriteFile(path, []byte("scheduler:\n  "+tc.settings+"\n"), 0600))
		cfg, err := Load(path)
		if !tc.valid {
			require.Error(t, err)
			continue
		}
		require.NoError(t, err)
		require.Equal(t, time.Minute, cfg.Scheduler.Concurrency.LeaseTTL)
		if tc.settings != "{}" {
			require.False(t, cfg.Scheduler.Sticky.Enabled)
			require.Equal(t, 3*time.Minute, cfg.Scheduler.Sticky.TTL)
		}
	}
}
