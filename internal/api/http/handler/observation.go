package handler

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"ai-gateway/internal/domain"
	"ai-gateway/internal/pkg/metrics"
	"ai-gateway/internal/pkg/tracing"
)

// Only the downstream writer knows whether delivery succeeded.
func streamOutcome(x *metrics.Execution, d domain.StreamDelta) {
	if d.EventType == "response.cancelled" && !d.LeaseLost && !d.TimedOut {
		x.Outcome("cancelled", "upstream_cancelled")
		return
	}
	if d.Type == "done" {
		switch d.EventType {
		case "response.incomplete":
			x.Outcome("incomplete", "incomplete")
		default:
			x.Outcome("completed", "completed")
		}
		return
	}
	reason := "upstream_error"
	switch {
	case d.LeaseLost:
		reason = "lease_lost"
	case d.FailureReason != "":
		reason = d.FailureReason
	case d.TimedOut:
		reason = "upstream_timeout"
	}
	x.Outcome("failed", reason)
}

func writeInferenceJSON(c *gin.Context, data []byte) {
	_, span := tracing.Start(c.Request.Context(), "gateway.write")
	c.Data(http.StatusOK, "application/json", data)
	if c.Errors.Last() != nil {
		tracing.End(span, "write_error", true)
		return
	}
	tracing.End(span, "written", false)
}
