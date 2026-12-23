package traffic

import (
	"testing"

	"github.com/stretchr/testify/require"

	"ai-gateway/internal/pkg/logger"
)

func TestMeterWithoutRedisReportsUnavailable(t *testing.T) {
	meter := NewMeter(nil, logger.NewNopLogger())
	meter.RecordRequest(t.Context(), 10)
	global := meter.GlobalRPM(t.Context())
	require.False(t, global.Available)
	require.Nil(t, global.RPM)
	require.Equal(t, 60, global.WindowSeconds)
	user := meter.UserRPM(t.Context(), 10)
	require.False(t, user.Available)
	require.Nil(t, user.RPM)
}
