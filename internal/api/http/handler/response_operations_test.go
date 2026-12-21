package handler

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestResponseOperations(t *testing.T) {
	const compact = `{"id":"cmp_1","object":"response.compaction","created_at":123,"output":[{"type":"web_search_call","status":"completed","id":"old"},{"type":"compaction","encrypted_content":"opaque"}],"usage":{"input_tokens":88,"output_tokens":10,"input_tokens_details":{"cached_tokens":5}}}`
	const counted = `{"object":"response.input_tokens","input_tokens":901}`
	const items = `{"object":"list","data":[{"type":"message","id":"msg_1","content":[]}],"has_more":true,"first_id":"msg_1","last_id":"msg_1"}`
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		assert.Equal(t, "Bearer upstream", r.Header.Get("Authorization"))
		b, _ := io.ReadAll(r.Body)
		switch r.Method + " " + r.URL.Path {
		case "POST /responses":
			_, _ = fmt.Fprint(w, exampleResponse)
		case "POST /responses/compact":
			assert.JSONEq(t, `{"model":"upstream-model","previous_response_id":"resp_1","instructions":"keep","tools":[{"type":"web_search"}]}`, string(b))
			_, _ = fmt.Fprint(w, compact)
		case "POST /responses/input_tokens":
			if strings.Contains(string(b), "previous_response_id") {
				assert.JSONEq(t, `{"model":"upstream-model","previous_response_id":"resp_1"}`, string(b))
			} else {
				assert.JSONEq(t, `{"model":"upstream-model","input":"hi","tools":[{"type":"web_search"}]}`, string(b))
			}
			_, _ = fmt.Fprint(w, counted)
		case "GET /responses/resp_1/input_items":
			q := r.URL.Query()
			assert.Equal(t, "10", q.Get("limit"))
			assert.Equal(t, "asc", q.Get("order"))
			assert.Equal(t, "msg+1", q.Get("after"))
			assert.Equal(t, []string{"message.input_image.image_url", "reasoning.encrypted_content"}, q["include[]"])
			assert.False(t, q.Has("extra"))
			_, _ = fmt.Fprint(w, items)
		default:
			t.Error(r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	engine, logs, _ := savedEngine(srv.URL)
	serveResponse(t, engine, "responses", `{"model":"example","input":"hello","store":true}`, 200)
	logs.next(t)
	got := serveResponse(t, engine, "responses/compact", `{"model":"example","previous_response_id":"resp_1","instructions":"keep","tools":[{"type":"web_search"}]}`, 200)
	require.JSONEq(t, compact, got)
	log := logs.next(t)
	require.Equal(t, 88, log.InputTokens)
	require.Equal(t, 10, log.OutputTokens)
	require.Equal(t, 5, *log.CachedTokens)
	require.Empty(t, log.ToolCalls)
	got = serveResponse(t, engine, "responses/input_tokens", `{"model":"example","input":"hi","tools":[{"type":"web_search"}]}`, 200)
	require.JSONEq(t, counted, got)
	log = logs.next(t)
	require.Zero(t, log.InputTokens)
	require.Zero(t, log.OutputTokens)
	page := management(engine, "GET", "resp_1/input_items?after=msg%2B1&limit=10&order=asc&include[]=message.input_image.image_url&include[]=reasoning.encrypted_content&extra=ignore", "client")
	require.Equal(t, 200, page.Code)
	require.JSONEq(t, items, page.Body.String())
	require.Equal(t, 404, management(engine, "GET", "resp_1/input_items", "other").Code)
	require.Equal(t, 404, management(engine, "GET", "resp_1/input_items", "different").Code)
	require.Equal(t, 403, management(engine, "GET", "resp_1/input_items", "restricted").Code)
	for _, query := range []string{"limit=0", "limit=101", "order=random"} {
		require.Equal(t, 400, management(engine, "GET", "resp_1/input_items?"+query, "client").Code)
	}
	serveResponse(t, engine, "responses/compact", `{"model":"example","previous_response_id":"unknown"}`, 404)
	serveResponse(t, engine, "responses/input_tokens", `{"model":"denied","input":"hi"}`, 403)
	serveResponse(t, engine, "responses/input_tokens", `{"input":"hi"}`, 400)
	serveResponse(t, engine, "responses/compact", `{"model":"example","input":"hi","stream":true}`, 400)
	got = serveResponse(t, engine, "responses/input_tokens", `{"previous_response_id":"resp_1"}`, 200)
	require.JSONEq(t, counted, got)
	require.Equal(t, int32(5), calls.Load())
}

func TestResponseOperationsRequireNativeChannel(t *testing.T) {
	for _, kind := range []string{"openai", "anthropic"} {
		e, _ := responsesEngine(kind, "chat_completions", "http://unused.invalid", nil)
		for _, op := range []string{"compact", "input_tokens"} {
			serveResponse(t, e, "responses/"+op, `{"model":"example","input":"text"}`, 400)
		}
	}
}

func TestResponseOperationsErrorsAndBalance(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Path == "/responses/input_tokens" {
			_, _ = fmt.Fprint(w, `{"object":"response.input_tokens","input_tokens":0}`)
			return
		}
		http.Error(w, "private", http.StatusTooManyRequests)
	}))
	defer srv.Close()
	e, _ := responsesEngine("openai", "auto", srv.URL, emptyWallet{})
	const body = `{"model":"example","input":"hello"}`
	serveResponse(t, e, "responses/compact", body, 402)
	serveResponse(t, e, "responses/input_tokens", body, 200)
	e, _ = responsesEngine("openai", "auto", srv.URL, nil)
	require.NotContains(t, serveResponse(t, e, "responses/compact", body, 429), "private")
	require.Equal(t, int32(2), calls.Load())
}
