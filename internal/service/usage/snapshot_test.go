package usage

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"ai-gateway/internal/domain"
	"ai-gateway/internal/repository/cache/scheduling"
)

func TestSnapshotWindows(t *testing.T) {
	now := time.Now().Truncate(domain.UsageBucketWidth)
	buckets := map[int64][]domain.UsageBucket{}
	for _, age := range []time.Duration{0, 55 * time.Minute, time.Hour, 4 * time.Hour, 5 * time.Hour, 23 * time.Hour, 24 * time.Hour} {
		ts := now.Add(-age).Unix()
		buckets[ts] = []domain.UsageBucket{{Start: ts, ChannelID: 1, ProviderGroupID: 10, SharedKey: "group:1", Requests: 1, Input: 50}}
	}
	snapshot := aggregate(now, buckets)
	u := snapshot.Usage[scheduling.Channel(1)]
	require.Equal(t, int64(100), u.Hour.Input)
	require.Equal(t, int64(200), u.FiveHours.Input)
	require.Equal(t, int64(300), u.Day.Input)
	require.Equal(t, u, snapshot.Usage["group:1"])
	require.Equal(t, u, snapshot.Usage[scheduling.ProviderGroup(10)])
}
