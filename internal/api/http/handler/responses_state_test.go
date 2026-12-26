package handler

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"ai-gateway/config"
	"ai-gateway/internal/domain"
	"ai-gateway/internal/pkg/lifecycle"
	"ai-gateway/internal/pkg/logger"
	"ai-gateway/internal/pkg/metrics"
	"ai-gateway/internal/repository"
	"ai-gateway/internal/service/chat"
	"ai-gateway/internal/service/gateway"
)

type testRefs struct {
	repository.ResponseRefRepository
	mu   sync.Mutex
	rows map[string]domain.ResponseRef
}

func (r *testRefs) Create(_ context.Context, ref *domain.ResponseRef) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.rows[ref.ResponseID]; ok {
		return fmt.Errorf("duplicate")
	}
	r.rows[ref.ResponseID] = *ref
	return nil
}
func (r *testRefs) Get(_ context.Context, id string, user, key int64) (*domain.ResponseRef, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	v, ok := r.rows[id]
	if !ok || v.UserID != user || v.APIKeyID != key {
		return nil, nil
	}
	return &v, nil
}
func (r *testRefs) Delete(_ context.Context, id string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.rows, id)
	return nil
}
func (r *testRefs) Finish(ctx context.Context, id string, record func(context.Context) error) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	v, ok := r.rows[id]
	if !ok || !v.Pending {
		return nil
	}
	if err := record(ctx); err != nil {
		return err
	}
	v.Pending = false
	r.rows[id] = v
	return nil
}

type ownerKeys struct{ responseKeys }

func (ownerKeys) ValidateAPIKey(ctx context.Context, key string) (*domain.APIKey, error) {
	k, _ := (responseKeys{}).ValidateAPIKey(ctx, key)
	k.Group = &domain.ProviderGroup{ID: 4, Name: "history", Enabled: true, ProviderIDs: []int64{3, 999}}
	switch key {
	case "moved":
		k.Group.ID = 5
	case "removed":
		k.Group.ProviderIDs = nil
	case "policy":
		k.Group.AllowedModels = []string{"other"}
	case "other":
		k.UserID++
	case "different":
		k.ID++
	case "restricted":
		k.AllowedModels = []string{"other"}
	}
	return k, nil
}
func savedEngine(base string, handlers ...gin.HandlerFunc) (*gin.Engine, responseLogs, *testRefs) {
	l := logger.NewNopLogger()
	p := domain.Provider{ID: 3, Models: []string{"upstream-model"}, Type: "openai", BaseURL: base, APIKey: "upstream", Name: "test", Enabled: true}
	gw := gateway.NewGatewayService(responseProviders{provider: p}, responseRules{}, responseGroups{}, l)
	logs := responseLogs{logs: make(chan domain.UsageLog, 20)}
	refs := &testRefs{rows: make(map[string]domain.ResponseRef)}
	svc := chat.NewPersistentService(gw, nil, logs, l, refs, config.DefaultConfig().Responses)
	engine := gin.New()
	engine.Use(handlers...)
	NewOpenAIHandler(gw, svc, ownerKeys{}, l).RegisterRoutes(engine)
	return engine, logs, refs
}
func management(engine *gin.Engine, method, path, key string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, "/v1/responses/"+path, nil)
	req.Header.Set("Authorization", "Bearer "+key)
	w := httptest.NewRecorder()
	engine.ServeHTTP(w, req)
	return w
}

func TestStoredResponseLifecycle(t *testing.T) {
	var requests atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		assert.Equal(t, "Bearer upstream", r.Header.Get("Authorization"))
		if r.Method == "POST" {
			var fields map[string]any
			assert.NoError(t, json.NewDecoder(r.Body).Decode(&fields))
			assert.Equal(t, "upstream-model", fields["model"])
			if fields["previous_response_id"] != nil {
				assert.Equal(t, "resp_1", fields["previous_response_id"])
				assert.Equal(t, false, fields["store"])
				_, _ = fmt.Fprint(w, `{"id":"resp_2","status":"completed","output":[]}`)
				return
			}
			assert.Equal(t, true, fields["store"])
		} else {
			assert.Equal(t, "/responses/resp_1", r.URL.Path)
			if r.Method == "DELETE" {
				_, _ = fmt.Fprint(w, `{"id":"resp_1","deleted":true}`)
				return
			}
		}
		_, _ = fmt.Fprint(w, exampleResponse)
	}))
	defer srv.Close()
	engine, logs, refs := savedEngine(srv.URL)
	serveResponse(t, engine, "responses", `{"model":"example","input":"hello","store":true}`, 200)
	require.Equal(t, 8, logs.next(t).OutputTokens)
	require.Equal(t, 404, management(engine, "GET", "resp_1", "other").Code)
	require.Equal(t, 404, management(engine, "DELETE", "resp_1", "different").Code)
	require.Equal(t, 403, management(engine, "POST", "resp_1/cancel", "restricted").Code)
	for _, key := range []string{"moved", "removed", "policy"} {
		require.Equal(t, 403, management(engine, "GET", "resp_1", key).Code)
		require.Equal(t, 403, management(engine, "GET", "resp_1/input_items", key).Code)
		require.Equal(t, 403, management(engine, "DELETE", "resp_1", key).Code)
	}
	require.Equal(t, int64(1), requests.Load())
	require.JSONEq(t, exampleResponse, management(engine, "GET", "resp_1", "client").Body.String())
	serveResponse(t, engine, "responses", `{"model":"example","input":"more","previous_response_id":"resp_1"}`, 200)
	require.Zero(t, logs.next(t).OutputTokens)
	require.Equal(t, 404, management(engine, "GET", "resp_2", "client").Code)
	require.Equal(t, 200, management(engine, "DELETE", "resp_1", "client").Code)
	require.Equal(t, 404, management(engine, "GET", "resp_1", "client").Code)
	serveResponse(t, engine, "responses", `{"model":"example","input":"x","previous_response_id":"resp_1"}`, 404)
	require.Equal(t, int64(4), requests.Load())
	require.NoError(t, refs.Create(t.Context(), &domain.ResponseRef{ProviderGroupID: 4, ResponseID: "old", UserID: 8, APIKeyID: 11, Model: "example", ActualModel: "old", ChannelID: 999}))
	serveResponse(t, engine, "responses", `{"model":"example","input":"x","previous_response_id":"old"}`, 502)
	require.Equal(t, int64(4), requests.Load())
	require.NoError(t, refs.Create(t.Context(), &domain.ResponseRef{ProviderGroupID: 4, ResponseID: "rotated", UserID: 8, APIKeyID: 11, Model: "example", ActualModel: "old", ChannelID: 3, ChannelFingerprint: "removed-account"}))
	require.Equal(t, 502, management(engine, "GET", "rotated", "client").Code)
	require.Equal(t, int64(4), requests.Load())
}

func TestBackgroundResponseLifecycle(t *testing.T) {
	for _, cancel := range []bool{false, true} {
		t.Run(fmt.Sprint(cancel), func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/responses":
					data, _ := io.ReadAll(r.Body)
					assert.Contains(t, string(data), `"store":true`)
					_, _ = fmt.Fprint(w, `{"id":"job","status":"queued","usage":null}`)
				case "/responses/job/cancel":
					assert.Equal(t, "POST", r.Method)
					_, _ = fmt.Fprint(w, `{"id":"job","status":"cancelled"}`)
				case "/responses/job":
					_, _ = fmt.Fprint(w, `{"id":"job","status":"completed","usage":{"input_tokens":50,"output_tokens":30},"output":[{"id":"ws1","type":"web_search_call","status":"completed"},{"id":"ws1","type":"web_search_call","status":"completed"},{"type":"function_call","status":"completed"},{"type":"file_search_call","status":"failed"}]}`)
				default:
					t.Error("unexpected action")
				}
			}))
			defer srv.Close()
			m := metrics.New(nil)
			engine, logs, _ := savedEngine(srv.URL, captureMetrics(m)...)
			serveResponse(t, engine, "responses", `{"model":"example","input":"hi","background":true}`, 200)
			require.Equal(t, 400, management(engine, "DELETE", "job", "client").Code)
			var wg sync.WaitGroup
			for range 12 {
				wg.Add(1)
				go func() {
					defer wg.Done()
					method, path := "GET", "job"
					if cancel {
						method, path = "POST", "job/cancel"
					}
					assert.Equal(t, 200, management(engine, method, path, "client").Code)
				}()
			}
			wg.Wait()
			body := scrapeMetrics(m)
			require.Contains(t, body, `aigw_billing_settlement_total{path="background",result="committed"} 1`)
			require.Contains(t, body, `aigw_generations_total{mode="background",model="other",protocol="responses",reason="accepted",result="accepted",transport="http"} 1`)
			result := "completed"
			if cancel {
				result = "cancelled"
			}
			require.Contains(t, body, `aigw_responses_finished_total{result="`+result+`"} 1`)
			require.Equal(t, 1, strings.Count(body, "\naigw_upstream_attempts_total{"))
			log := logs.next(t)
			require.Equal(t, "history", log.ProviderGroupName)
			require.True(t, log.Background)
			if cancel {
				require.Zero(t, log.InputTokens)
			} else {
				require.Equal(t, 50, log.InputTokens)
				require.Equal(t, map[string]int{"web_search_call": 1}, log.ToolCalls)
			}
			require.Empty(t, logs.logs)
		})
	}
}

func TestStoredStreams(t *testing.T) {
	for _, bg := range []bool{false, true} {
		t.Run(fmt.Sprint(bg), func(t *testing.T) {
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == "GET" {
					_, _ = fmt.Fprint(w, exampleResponse)
					return
				}
				_, _ = fmt.Fprintf(w, "data: {\"type\":\"response.created\",\"response\":{\"id\":\"resp_1\"}}\n\ndata: {\"type\":\"response.completed\",\"response\":%s}\n\n", exampleResponse)
			}))
			defer upstream.Close()
			engine, logs, _ := savedEngine(upstream.URL)
			body := serveResponse(t, engine, "responses", fmt.Sprintf(`{"model":"example","input":"hello","stream":true,"store":true,"background":%t}`, bg), 200)
			require.Contains(t, body, "response.completed")
			log := logs.next(t)
			require.True(t, *log.IsStream)
			require.Equal(t, bg, log.Background)
			require.Equal(t, 8, log.OutputTokens)
			require.Equal(t, 200, management(engine, "GET", "resp_1", "client").Code)
			require.Empty(t, logs.logs)
		})
	}
}

func TestResponsesWebSocket(t *testing.T) {
	var calls atomic.Int64
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		idx := calls.Add(1)
		raw, _ := io.ReadAll(r.Body)
		assert.NotContains(t, string(raw), "previous_response_id")
		assert.NotContains(t, string(raw), "stream_id")
		if idx == 2 {
			assert.Contains(t, string(raw), "first")
			assert.Contains(t, string(raw), "second")
			assert.Contains(t, string(raw), "hello")
		}
		_, _ = fmt.Fprintf(w, "data: {\"type\":\"response.output_text.delta\",\"delta\":\"hello\"}\n\ndata: {\"type\":\"response.completed\",\"response\":%s}\n\n", exampleResponse)
	}))
	defer upstream.Close()
	m := metrics.New(nil)
	engine, logs, _ := savedEngine(upstream.URL, captureMetrics(m)...)
	server := httptest.NewServer(engine)
	defer server.Close()
	conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http")+"/v1/responses", http.Header{"Authorization": []string{"Bearer client"}})
	require.NoError(t, err)
	defer func() { _ = conn.Close() }()
	require.NoError(t, conn.SetReadDeadline(time.Now().Add(5*time.Second)))
	var previous string
	for _, input := range []string{"first", "second"} {
		req := gin.H{"type": "response.create", "model": "example", "input": input, "stream_id": "main"}
		if input == "second" {
			req["previous_response_id"] = "resp_1"
		}
		require.NoError(t, conn.WriteJSON(req))
		for _, kind := range []string{"response.output_text.delta", "response.completed"} {
			var ev map[string]any
			require.NoError(t, conn.ReadJSON(&ev))
			require.Equal(t, kind, ev["type"])
			require.Equal(t, "main", ev["stream_id"])
		}
		log := logs.next(t)
		require.Equal(t, 8, log.OutputTokens)
		require.NotEmpty(t, log.ExecutionID)
		require.NotEqual(t, previous, log.ExecutionID)
		previous = log.ExecutionID
	}
	require.NoError(t, conn.WriteJSON(gin.H{"type": "response.create", "model": "denied", "input": "x"}))
	var ev map[string]any
	require.NoError(t, conn.ReadJSON(&ev))
	require.Equal(t, float64(403), ev["status"])
	require.Equal(t, int64(2), calls.Load())
	require.NoError(t, conn.Close())
	require.Eventually(t, func() bool {
		return strings.Contains(scrapeMetrics(m), `aigw_websocket_connection_duration_seconds_count{route="/v1/responses"} 1`)
	}, 2*time.Second, 10*time.Millisecond)
	body := scrapeMetrics(m)
	require.Contains(t, body, `aigw_http_requests_total{method="GET",route="/v1/responses",status_class="1xx"} 1`)
	require.Contains(t, body, `result="completed",transport="websocket"} 2`)
}

func TestResponsesWebSocketClosesForServiceRestart(t *testing.T) {
	drain := lifecycle.NewDrain()
	l := logger.NewNopLogger()
	p := domain.Provider{ID: 3, Type: "openai", BaseURL: "http://127.0.0.1:1", APIKey: "upstream", Name: "test", Enabled: true}
	gw := gateway.NewGatewayService(responseProviders{provider: p}, responseRules{}, responseGroups{}, l)
	h := NewOpenAIHandler(gw, chat.NewPersistentService(gw, nil, nil, l, nil, config.DefaultConfig().Responses), ownerKeys{}, l)
	h.SetDrain(drain)
	engine := gin.New()
	h.RegisterRoutes(engine)
	server := httptest.NewServer(engine)
	defer server.Close()
	conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http")+"/v1/responses", http.Header{"Authorization": []string{"Bearer client"}})
	require.NoError(t, err)
	defer func() { _ = conn.Close() }()
	drain.Begin()
	require.NoError(t, conn.SetReadDeadline(time.Now().Add(3*time.Second)))
	_, _, err = conn.ReadMessage()
	var closeErr *websocket.CloseError
	require.ErrorAs(t, err, &closeErr)
	require.Equal(t, websocket.CloseServiceRestart, closeErr.Code)
}

func (r *testRefs) Lease(_ context.Context, now time.Time, limit int, lease time.Duration) ([]domain.ResponseRef, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var refs []domain.ResponseRef
	for _, v := range r.rows {
		if v.Pending && !now.Before(v.NextPoll) {
			v.NextPoll = now.Add(lease)
			r.rows[v.ResponseID] = v
			refs = append(refs, v)
			if len(refs) == limit {
				break
			}
		}
	}
	return refs, nil
}

func TestBackgroundStreamRecovery(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "GET" {
			assert.Equal(t, "/responses/resp_1", r.URL.Path)
			_, _ = fmt.Fprint(w, exampleResponse)
			return
		}
		// 服务端流在收到首个 ID 后中断。新的服务实例必须能继续轮询。
		_, _ = fmt.Fprint(w, "data: {\"type\":\"response.created\",\"response\":{\"id\":\"resp_1\"}}\n\n")
	}))
	defer upstream.Close()
	engine, logs, refs := savedEngine(upstream.URL)
	got := serveResponse(t, engine, "responses", `{"model":"example","input":"hi","background":true,"stream":true}`, 200)
	require.Contains(t, got, "response.created")
	ref, err := refs.Get(t.Context(), "resp_1", 8, 11)
	require.NoError(t, err)
	require.NotNil(t, ref)
	require.True(t, ref.Pending)
	l := logger.NewNopLogger()
	p := domain.Provider{ID: 3, Type: "openai", BaseURL: upstream.URL, APIKey: "upstream", Name: "test", Enabled: true}
	gw := gateway.NewGatewayService(responseProviders{provider: p}, responseRules{}, responseGroups{}, l)
	svc := chat.NewPersistentService(gw, nil, logs, l, refs, config.DefaultConfig().Responses)
	require.NoError(t, svc.PollPendingResponses(t.Context()))
	log := logs.next(t)
	require.Equal(t, "history", log.ProviderGroupName)
	require.True(t, log.Background)
	require.Equal(t, 8, log.OutputTokens)
	require.Equal(t, "upstream-model", log.Model)
	require.Equal(t, 200, management(engine, "GET", "resp_1", "client").Code)
	require.Empty(t, logs.logs)
}
