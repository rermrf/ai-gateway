package gateway

import (
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"ai-gateway/internal/errs"
)

func TestClaudeModelLimitIsolated(t *testing.T) {
	g, _, _, _ := schedulerFixture(t, 1, "failover", "soft")
	n := g.providers["p1"]
	err := &errs.UpstreamError{Status: http.StatusTooManyRequests, ModelOnly: true, RetryAfter: time.Hour, Cause: errs.ErrRateLimited}
	require.True(t, g.recordOutcome(n, "demo", nil, err, true))
	require.True(t, g.health.isAvailable(n.channelID))
	plan := routePlan{nodes: []*providerNode{n}, model: "demo"}
	_, errLimit := g.eligible(plan, nil, nil)
	require.ErrorIs(t, errLimit, errs.ErrRateLimited)
	require.NotErrorIs(t, errLimit, errs.ErrSubscriptionQuotaExhausted)
	var pause *errs.QuotaPause
	require.ErrorAs(t, errLimit, &pause)
	require.True(t, pause.ModelOnly)
	plan.model = "other"
	available, e := g.eligible(plan, nil, nil)
	require.NoError(t, e)
	require.Len(t, available, 1)
	n.modelLimits.Store("demo", time.Now().Add(-time.Second))
	plan.model = "demo"
	_, e = g.eligible(plan, nil, nil)
	require.NoError(t, e)
}
