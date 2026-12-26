package metrics

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"ai-gateway/internal/domain"
	"ai-gateway/internal/pkg/logger"
)

func TestChannelDiscoveryBound(t *testing.T) {
	m := New(nil, 100)
	ids := []int64{-1, 0}
	for i := int64(75); i > 0; i-- {
		ids = append(ids, i)
	}
	var wg sync.WaitGroup
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			m.DiscoverChannels(slices.Values(ids))
			m.TracksChannel(1)
		}()
	}
	wg.Wait()
	m.DiscoverChannels(slices.Values([]int64{101}))
	require.Len(t, m.channels, 64)
	require.True(t, m.TracksChannel(100))
	require.True(t, m.TracksChannel(63))
	require.False(t, m.TracksChannel(64))
	require.False(t, m.TracksChannel(101))
	require.False(t, (*Meter)(nil).TracksChannel(1))
}

func TestChannelRetryStreamAndDelivery(t *testing.T) {
	m := New(nil, 7)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/expired" {
			w.WriteHeader(http.StatusUnauthorized)
		}
	}))
	defer srv.Close()

	start := func(background bool) (context.Context, *Execution) {
		ctx := Start(WithMeter(t.Context(), m), logger.NewNopLogger(), "request", "http", "", time.Now())
		x := Current(ctx)
		ctx = x.Begin(ctx, "openai", "example", true, background)
		return ctx, x
	}
	send := func(ctx context.Context, path string) {
		t.Helper()
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, srv.URL+path, nil)
		require.NoError(t, err)
		resp, err := Do(srv.Client(), req)
		require.NoError(t, err)
		require.NoError(t, resp.Body.Close())
	}
	ctx, x := start(false)
	ctx, attempt := NewAttempt(ctx, "openai", 7, false, false)
	send(ctx, "/expired")
	send(ctx, "/retry")
	x.First()
	x.First()
	require.Nil(t, x.StreamSpeed(1, time.Second))
	require.Nil(t, x.StreamSpeed(12, 0))
	require.Nil(t, x.StreamSpeed(12, time.Millisecond-time.Nanosecond))
	require.Nil(t, x.StreamSpeed(12, -time.Second))
	require.Equal(t, 5.0, *x.StreamSpeed(11, 2*time.Second))
	attempt.Finish("completed")
	x.Outcome("completed", "completed")
	x.Finish()
	x.Finish()

	for _, result := range []string{"cancelled", "incomplete", "failed", "background"} {
		ctx, x := start(result == "background")
		ctx, a := NewAttempt(ctx, "openai", 7, false, false)
		send(ctx, "/")
		if result == "failed" {
			a.Finish("first_output_timeout")
		} else {
			a.Finish(result)
		}
		x.Outcome(result, result)
		x.Finish()
	}
	m.ObserveQuota(7, domain.SubscriptionQuota{FiveHour: &domain.QuotaWindow{ObservedAt: time.Unix(100, 0), UsedPercent: 0}})
	rec := httptest.NewRecorder()
	m.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	body := rec.Body.String()
	for event, value := range map[string]string{
		"attempt": "5", "initial": "4", "finished": "4", "success": "1", "first_success": "0", "auth": "1",
		"retry": "1", "failover": "0", "switched": "0", "delivered": "1", "failed": "1", "timeout": "1", "cancelled": "1", "incomplete": "1",
	} {
		require.Contains(t, body, `aigw_channel_events_total{channel="7",event="`+event+`"} `+value+"\n")
	}
	for _, sample := range []string{
		`aigw_online_requests_total{result="completed"} 1`,
		`aigw_online_requests_total{result="failed"} 1`,
		`aigw_online_requests_total{result="rejected"} 0`,
		`aigw_online_requests_total{result="accepted"} 0`,
		`aigw_tokens_total{model="other",token_type="input"} 0`,
		`aigw_channel_first_output_seconds_count{channel="7"} 1`,
		`aigw_channel_stream_tokens_total{channel="7"} 10`,
		`aigw_channel_stream_seconds_total{channel="7"} 2`,
		`aigw_channel_quota_used_percent{channel="7",window="5h"} 0`,
		`aigw_channel_quota_valid_until_seconds{channel="7",window="5h"} 1000`,
	} {
		require.Contains(t, body, sample+"\n")
	}
}

func TestStreamSpeedDoesNotRequireMonitoring(t *testing.T) {
	for _, x := range []*Execution{nil, {}, {meter: New(nil), mode: "online", lastChannel: "other"}} {
		speed := x.StreamSpeed(111, 2*time.Second)
		require.NotNil(t, speed)
		require.Equal(t, 55.0, *speed)
	}
}

func TestNormalizedChannelTokens(t *testing.T) {
	m := New(nil, 7)
	zero, read, write := 0, 80, 5
	m.Usage(&domain.UsageLog{ChannelID: 7, Provider: "anthropic", InputTokens: 15, CachedTokens: &read, CacheWriteTokens: &write}, "reported")
	m.Usage(&domain.UsageLog{ChannelID: 7, Provider: "responses", InputTokens: 100, CachedTokens: &zero}, "reported")
	m.Usage(&domain.UsageLog{ChannelID: 7, Provider: "openai", InputTokens: 800}, "reported")
	m.Usage(&domain.UsageLog{ChannelID: 7, Provider: "openai", InputTokens: 100, CachedTokens: &read}, "estimated")
	m.Usage(&domain.UsageLog{ChannelID: 99, Provider: "openai", InputTokens: 100, CachedTokens: &read}, "reported")
	rec := httptest.NewRecorder()
	m.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	body := rec.Body.String()
	for kind, value := range map[string]string{"context": "1000", "cache_input": "200", "cache_read": "80", "cache_write": "5", "output": "0"} {
		require.Contains(t, body, `aigw_channel_tokens_total{channel="7",token_type="`+kind+`"} `+value+"\n")
	}
	require.Contains(t, body, `aigw_channel_tokens_total{channel="other",token_type="cache_read"} 80`)
	require.NotContains(t, body, `channel="99"`)
}
