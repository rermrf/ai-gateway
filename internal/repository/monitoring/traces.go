package monitoring

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"

	collector "go.opentelemetry.io/proto/otlp/collector/trace/v1"
	common "go.opentelemetry.io/proto/otlp/common/v1"
	otlp "go.opentelemetry.io/proto/otlp/trace/v1"
	"google.golang.org/protobuf/proto"

	"ai-gateway/internal/errs"
)

type Generation struct {
	TraceID     string  `json:"traceId"`
	ExecutionID string  `json:"executionId"`
	At          int64   `json:"at"`
	Duration    float64 `json:"durationMs"`
	Transport   string  `json:"transport"`
	Model       string  `json:"model,omitempty"`
	Result      string  `json:"result"`
	Reason      string  `json:"reason"`
	Attempts    int64   `json:"attempts"`
	Background  bool    `json:"background"`
}

type Stage struct {
	Name     string   `json:"name"`
	Offset   float64  `json:"offsetMs"`
	Duration float64  `json:"durationMs"`
	Result   string   `json:"result,omitempty"`
	Channel  int64    `json:"channel,omitempty"`
	Attempt  int64    `json:"attempt,omitempty"`
	Status   int64    `json:"status,omitempty"`
	Kind     string   `json:"kind,omitempty"`
	Headers  *float64 `json:"headersMs,omitempty"`
}

type Timeline struct {
	Generation
	First  *float64 `json:"firstMs,omitempty"`
	Stages []Stage  `json:"stages"`
}

var traceID = regexp.MustCompile(`^[0-9a-f]{32}$`)
var executionID = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

func traceResult(s string) string {
	switch s {
	case "", "success", "failed", "written", "write_error", "response_storage", "billing_persist",
		"client_cancelled", "invalid_request", "upstream_limited", "upstream_auth", "balance", "client_limit",
		"capacity", "scheduler", "quota", "upstream_timeout", "unavailable", "internal", "missing_terminal":
		return s
	}
	return attemptResult(s)
}

type attributes map[string]string

func (a attributes) number(key string) int64 {
	n, err := strconv.ParseInt(a[key], 10, 64)
	if err != nil || n < 0 {
		return 0
	}
	return n
}

func (a attributes) generation(id string, start, length uint64) Generation {
	g := Generation{TraceID: id, ExecutionID: a["aigw.execution_id"], At: int64(start / 1e6), Duration: float64(length) / 1e6, Attempts: a.number("aigw.attempts"),
		Result: traceResult(a["aigw.result"]), Reason: traceResult(a["aigw.reason"]), Background: a["aigw.mode"] == "background"}
	switch a["aigw.transport"] {
	case "sse", "websocket", "http":
		g.Transport = a["aigw.transport"]
	}
	if model := a["gen_ai.request.model"]; model != "other" && len(model) <= 128 {
		g.Model = model
	}
	return g
}

func (s *Store) Generations(ctx context.Context, w Window, execution, filter string) ([]Generation, error) {
	// 只搜索包含在线生成或后台提交的网关链路，避免管理页轮询和定时任务进入列表。
	match := `resource.service.name="ai-gateway" && name="gateway.generation"`
	if execution != "" {
		if !executionID.MatchString(execution) {
			return nil, errs.ErrInvalidParameter
		}
		match += fmt.Sprintf(` && span.aigw.execution_id="%s"`, execution)
	}
	switch filter {
	case "failed":
		match += ` && span.aigw.result="failed"`
	case "retry":
		match += ` && span.aigw.attempts>1`
	case "slow":
		match += ` && duration>=5s`
	case "":
	default:
		return nil, errs.ErrInvalidParameter
	}
	expr := "{" + match + ` } | select(span.aigw.execution_id,span.aigw.result,span.aigw.attempts,span.aigw.transport,span.gen_ai.request.model,span.aigw.reason,span.aigw.mode)`
	params := url.Values{"q": {expr}, "start": {strconv.FormatInt(w.Start().Unix(), 10)}, "end": {strconv.FormatInt(w.End.Unix(), 10)}, "limit": {"50"}, "spss": {"5"}}
	var res struct {
		Traces []struct {
			TraceID  string
			SpanSets []struct {
				Spans []struct {
					Name              string
					StartTimeUnixNano uint64 `json:"startTimeUnixNano,string"`
					DurationNanos     uint64 `json:"durationNanos,string"`
					Attributes        []struct {
						Key   string
						Value struct {
							StringValue string
							IntValue    string
						}
					}
				}
			}
		}
	}
	if err := s.get(ctx, s.tempo, "/api/search", params, &res); err != nil {
		return nil, err
	}
	out := []Generation{}
	seen := map[string]bool{}
	for _, t := range res.Traces {
		id := strings.Repeat("0", max(0, 32-len(t.TraceID))) + t.TraceID
		if t.TraceID == "" || !traceID.MatchString(id) {
			continue
		}
		for _, set := range t.SpanSets {
			for _, span := range set.Spans {
				if span.Name != "gateway.generation" {
					continue
				}
				a := attributes{}
				for _, kv := range span.Attributes {
					a[kv.Key] = kv.Value.StringValue
					if kv.Value.IntValue != "" {
						a[kv.Key] = kv.Value.IntValue
					}
				}
				g := a.generation(id, span.StartTimeUnixNano, span.DurationNanos)
				if !executionID.MatchString(g.ExecutionID) || seen[g.ExecutionID] || execution != "" && g.ExecutionID != execution {
					continue
				}
				seen[g.ExecutionID] = true
				out = append(out, g)
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].At > out[j].At })
	return out[:min(50, len(out))], nil
}

func fields(attrs []*common.KeyValue) attributes {
	a := attributes{}
	for _, kv := range attrs {
		if v, ok := kv.Value.GetValue().(*common.AnyValue_IntValue); ok {
			a[kv.Key] = strconv.FormatInt(v.IntValue, 10)
		} else {
			a[kv.Key] = kv.Value.GetStringValue()
		}
	}
	return a
}

func (s *Store) Timeline(ctx context.Context, id, execution string) (*Timeline, error) {
	if !traceID.MatchString(id) || execution != "" && !executionID.MatchString(execution) {
		return nil, errs.ErrInvalidParameter
	}
	body, err := s.read(ctx, s.tempo, "/api/traces/"+id, nil, "application/protobuf")
	if errors.Is(err, errMissing) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	// Tempo v1 Trace 的字段 1 是 repeated ResourceSpans，与 OTLP 导出请求的二进制格式一致。
	var batch collector.ExportTraceServiceRequest
	if proto.Unmarshal(body, &batch) != nil {
		return nil, errUnavailable
	}
	return projectTrace(&batch, id, execution), nil
}

func elapsed(start, end uint64) float64 {
	if end < start {
		return 0
	}
	return float64(end-start) / 1e6
}

func projectTrace(batch *collector.ExportTraceServiceRequest, id, execution string) *Timeline {
	spans := map[string]*otlp.Span{}
	var gen *otlp.Span
	for _, b := range batch.ResourceSpans {
		if fields(b.Resource.GetAttributes())["service.name"] != "ai-gateway" {
			continue
		}
		for _, scope := range b.ScopeSpans {
			if scope.Scope.GetName() != "ai-gateway" {
				continue
			}
			for _, sp := range scope.Spans {
				if hex.EncodeToString(sp.TraceId) != id || len(sp.SpanId) != 8 || sp.EndTimeUnixNano < sp.StartTimeUnixNano {
					continue
				}
				spans[string(sp.SpanId)] = sp
				if sp.Name == "gateway.generation" {
					e := fields(sp.Attributes)["aigw.execution_id"]
					if executionID.MatchString(e) && (execution == "" || e == execution) && (gen == nil || sp.StartTimeUnixNano < gen.StartTimeUnixNano) {
						gen = sp
					}
				}
			}
		}
	}
	if gen == nil {
		return nil
	}
	start := gen.StartTimeUnixNano
	if root := spans[string(gen.ParentSpanId)]; root != nil && root.StartTimeUnixNano < start {
		start = root.StartTimeUnixNano
	}
	out := &Timeline{Generation: fields(gen.Attributes).generation(id, start, gen.EndTimeUnixNano-start)}
	// 同一外部追踪可能包含多次网关调用。只选取这一轮生成的子阶段及其入口下的鉴权、写出。
	for _, sp := range spans {
		switch sp.Name {
		case "gateway.auth", "gateway.write", "gateway.sse.delivery":
			if len(gen.ParentSpanId) == 0 || string(sp.ParentSpanId) != string(gen.ParentSpanId) {
				continue
			}
		case "gateway.balance", "gateway.route", "gateway.pricing", "gateway.admission", "gateway.convert", "gateway.upstream", "billing.enqueue", "billing.settle", "responses.settle":
			if string(sp.ParentSpanId) != string(gen.SpanId) {
				continue
			}
		case "gateway.generation":
			if sp != gen {
				continue
			}
		default:
			continue
		}
		a := fields(sp.Attributes)
		row := Stage{Name: sp.Name, Offset: elapsed(start, sp.StartTimeUnixNano), Duration: elapsed(sp.StartTimeUnixNano, sp.EndTimeUnixNano),
			Result: traceResult(a["aigw.result"]), Attempt: a.number("aigw.attempt"), Status: a.number("http.response.status_code"), Channel: a.number("aigw.channel")}
		switch a["aigw.kind"] {
		case "initial", "retry", "failover":
			row.Kind = a["aigw.kind"]
		}
		for _, event := range sp.Events {
			if event.TimeUnixNano < sp.StartTimeUnixNano || event.TimeUnixNano > sp.EndTimeUnixNano {
				continue
			}
			if sp == gen && event.Name == "first_output" {
				ms := elapsed(start, event.TimeUnixNano)
				out.First = &ms
			}
			if sp.Name == "gateway.upstream" && event.Name == "response_headers" {
				ms := elapsed(sp.StartTimeUnixNano, event.TimeUnixNano)
				row.Headers = &ms
			}
		}
		out.Stages = append(out.Stages, row)
	}
	sort.Slice(out.Stages, func(i, j int) bool { return out.Stages[i].Offset < out.Stages[j].Offset })
	return out
}
