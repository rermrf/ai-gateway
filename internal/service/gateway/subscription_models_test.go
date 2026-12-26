package gateway

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"ai-gateway/config"
	"ai-gateway/internal/domain"
	"ai-gateway/internal/errs"
	"ai-gateway/internal/pkg/logger"
	"ai-gateway/internal/repository"
	"ai-gateway/internal/repository/dao"
	"ai-gateway/internal/repository/repositorytest"
)

func modelGateway(t *testing.T, vendor string, handler http.HandlerFunc) (*gatewayService, *stubGWProviderRepo, *stubGWOAuthSvc) {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	kind := domain.AuthTypeOpenAIOAuth
	if vendor == "anthropic" {
		kind = domain.AuthTypeAnthropicOAuth
	}
	p := &stubGWProviderRepo{providers: []domain.Provider{{ID: 1, Name: "subscription", Type: vendor, AuthType: kind, Enabled: true, BaseURL: server.URL, TimeoutMs: 2000}}}
	s := &stubGWOAuthSvc{statuses: map[int64]*domain.ProviderOAuthStatus{1: {Connected: true, AccountID: "account", OrganizationID: "org", BindingID: "binding", PlanType: "plus"}}, token: "example"}
	g := NewConfiguredGateway(p, stubGWRuleRepo{}, stubGWLBRepo{}, s, logger.NewNopLogger(), config.DefaultConfig()).(*gatewayService)
	return g, p, s
}

func TestSubscriptionDirectorySharedCacheAndRecovery(t *testing.T) {
	for _, vendor := range []string{"openai", "anthropic"} {
		t.Run(vendor, func(t *testing.T) {
			var status, calls atomic.Int32
			ctx := t.Context()
			model := "gpt-demo"
			if vendor == "anthropic" {
				model = "claude-demo"
			}
			g, p, s := modelGateway(t, vendor, func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				if r.Method != "GET" {
					t.Errorf("unexpected inference request")
					w.WriteHeader(500)
					return
				}
				if v := status.Load(); v != 0 {
					w.Header().Set("Retry-After", "600")
					w.WriteHeader(int(v))
					return
				}
				if vendor == "anthropic" {
					_, _ = fmt.Fprint(w, `{"data":[{"id":"claude-demo","display_name":"Demo","max_input_tokens":200000,"max_tokens":4096,"capabilities":{"effort":{"high":{"supported":true}}}}]}`)
				} else {
					_, _ = fmt.Fprint(w, `{"models":[{"slug":"hidden","visibility":"hide"},{"slug":"gpt-demo","display_name":"Demo","context_window":200000,"input_modalities":["text","image"],"supported_reasoning_levels":[{"effort":"high"}],"base_instructions":"private-instructions"}]}`)
				}
			})
			second := p.providers[0]
			second.ID, second.Name = 2, "duplicate"
			p.providers = append(p.providers, second)
			s.statuses[2] = s.statuses[1]
			require.NoError(t, g.Reload(ctx))
			group := &domain.ProviderGroup{ID: 4, Enabled: true, ProviderIDs: []int64{1, 2}}
			var wg sync.WaitGroup
			for range 8 {
				wg.Add(1)
				go func() {
					defer wg.Done()
					list, err := g.GroupModels(ctx, group)
					if err != nil || len(list) != 1 || list[0] != model {
						t.Errorf("models %v %v", list, err)
					}
				}()
			}
			wg.Wait()
			require.EqualValues(t, 1, calls.Load())
			d, err := g.SubscriptionModels(ctx, 1, false)
			require.NoError(t, err)
			require.Equal(t, "upstream", d.Source)
			require.Len(t, d.Models, 1)
			require.Equal(t, 200000, d.Models[0].ContextWindow)
			require.Equal(t, []string{"high"}, d.Models[0].ReasoningLevels)
			raw, err := json.Marshal(d)
			require.NoError(t, err)
			require.NotContains(t, string(raw), "private-instructions")
			status.Store(403)
			d, err = g.SubscriptionModels(ctx, 1, true)
			require.Error(t, err)
			require.Equal(t, "forbidden", d.Failure)
			require.Equal(t, "snapshot", d.Source)
			require.NoError(t, g.Reload(ctx))
			_, err = g.resolveRoute(ctx, groupedRequest(group, model))
			require.NoError(t, err)
			require.EqualValues(t, 2, calls.Load())
			status.Store(0)
			d, err = g.SubscriptionModels(ctx, 2, true)
			require.NoError(t, err)
			require.Empty(t, d.Failure)
			status.Store(429)
			d, err = g.SubscriptionModels(ctx, 1, true)
			require.ErrorIs(t, err, errs.ErrRateLimited)
			require.Equal(t, "limited", d.Failure)
			require.True(t, d.RetryAt.After(time.Now().Add(9*time.Minute)))
			_, err = g.SubscriptionModels(ctx, 2, true)
			require.ErrorIs(t, err, errs.ErrRateLimited)
			require.EqualValues(t, 4, calls.Load())
			require.Equal(t, []string{model}, d.Effective)
			s.statuses[1].AccountID = "other"
			require.NoError(t, g.Reload(ctx))
			status.Store(401)
			d, err = g.SubscriptionModels(ctx, 1, false)
			require.Error(t, err)
			require.Equal(t, "auth", d.Failure)
			require.Empty(t, d.Effective)
			require.Empty(t, d.Models)
			require.EqualValues(t, 6, calls.Load())
		})
	}
}

func TestClaudeSubscriptionCandidatesAndCheck(t *testing.T) {
	ctx := t.Context()
	var posts, gets atomic.Int32
	var deny atomic.Bool
	g, p, s := modelGateway(t, "anthropic", func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/models":
			gets.Add(1)
			w.WriteHeader(403)
		case "/v1/messages":
			posts.Add(1)
			if deny.Load() {
				w.WriteHeader(404)
				_, _ = fmt.Fprint(w, `{"error":{"type":"not_found_error","message":"model: claude-demo"}}`)
				return
			}
			_, _ = fmt.Fprint(w, `{"id":"msg1","type":"message","role":"assistant","model":"claude-demo","content":[{"type":"text","text":"OK"}],"stop_reason":"end_turn","usage":{"input_tokens":4,"output_tokens":1}}`)
		default:
			w.WriteHeader(400)
		}
	})
	d, err := g.SubscriptionModels(ctx, 1, false)
	require.Error(t, err)
	require.Equal(t, "preset", d.Source)
	require.NotEmpty(t, d.Candidates)
	require.Empty(t, d.Effective)
	ids, err := g.ListModels(ctx)
	require.NoError(t, err)
	require.Empty(t, ids)
	require.Zero(t, posts.Load())
	require.ErrorIs(t, g.TestSubscriptionModel(ctx, 1, "*"), errs.ErrInvalidParameter)
	require.NoError(t, g.TestSubscriptionModel(ctx, 1, "claude-demo"))
	d, err = g.SubscriptionModels(ctx, 1, false)
	require.NoError(t, err)
	require.True(t, d.Checks["claude-demo"].Available)
	require.Empty(t, d.Effective)
	p.providers[0].Models = []string{"claude-demo", "claude-other"}
	require.NoError(t, g.Reload(ctx))
	deny.Store(true)
	_, err = g.Chat(ctx, &domain.ChatRequest{Model: "claude-demo", Messages: schedulingRequest().Messages})
	require.Error(t, err)
	require.EqualValues(t, 2, posts.Load())
	ids, err = g.ListModels(ctx)
	require.NoError(t, err)
	require.Equal(t, []string{"claude-other"}, ids)
	_, err = g.resolveRoute(ctx, &domain.ChatRequest{Model: "claude-demo"})
	require.ErrorIs(t, err, errs.ErrModelNotFound)
	require.EqualValues(t, 1, gets.Load())
	deny.Store(false)
	require.NoError(t, g.TestSubscriptionModel(ctx, 1, "claude-demo"))
	ids, err = g.ListModels(ctx)
	require.NoError(t, err)
	require.Len(t, ids, 2)
	s.statuses[1].OrganizationID = "different"
	require.NoError(t, g.Reload(ctx))
	rows, err := g.SubscriptionModelSummaries(ctx)
	require.NoError(t, err)
	require.Empty(t, rows[0].Failure)
	require.Empty(t, g.providers["subscription"].catalog.subscription.read().Checks)
}

func TestSubscriptionModelsMySQL(t *testing.T) {
	db := repositorytest.NewMySQL(t)
	ctx := t.Context()
	require.NoError(t, db.AutoMigrate(&dao.SubscriptionModelSnapshot{}, &dao.Provider{}, &dao.ProviderOAuthCredential{}, &dao.SystemSetting{}))
	repo := repository.NewSchedulingRepository(dao.NewGormSystemSettingDAO(db), dao.NewSchedulingDAO(db))
	var hits atomic.Int32
	g, providers, oauth := modelGateway(t, "openai", func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		_, _ = fmt.Fprint(w, `{"models":[{"slug":"gpt-demo","display_name":"Demo","context_window":4096,"visibility":"list"}]}`)
	})
	g.scheduleRepo = repo
	d, err := g.SubscriptionModels(ctx, 1, true)
	require.NoError(t, err)
	require.Len(t, d.Models, 1)
	key := g.providers["subscription"].catalog.subscription.key
	_, err = repo.MergeModelSnapshot(ctx, key, domain.SubscriptionDirectory{AttemptedAt: d.SyncedAt.Add(-time.Second), Failure: "auth"})
	require.NoError(t, err)
	_, err = repo.MergeModelSnapshot(ctx, key, domain.SubscriptionDirectory{AttemptedAt: d.SyncedAt.Add(time.Nanosecond), Failure: "forbidden", RetryAt: time.Now().Add(time.Minute)})
	require.NoError(t, err)
	cold := NewManagedGateway(providers, stubGWRuleRepo{}, stubGWLBRepo{}, oauth, nil, logger.NewNopLogger(), config.DefaultConfig(), nil, repo, nil).(*gatewayService)
	ids, err := cold.ListModels(ctx)
	require.NoError(t, err)
	require.Equal(t, []string{"gpt-demo"}, ids)
	require.EqualValues(t, 1, hits.Load())
	d, err = cold.SubscriptionModels(ctx, 1, false)
	require.NoError(t, err)
	require.Equal(t, "snapshot", d.Source)
	require.Equal(t, 4096, d.Models[0].ContextWindow)
	// 另一个实例验证后，下一轮批量读取应移除刚被拒绝的模型，不请求上游。
	g.providers["subscription"].recordModelCheck(ctx, "gpt-demo", time.Now().UTC(), false)
	cold.catalogSyncAt.Store(time.Now().Add(-time.Second).Unix())
	cold.pollModelSnapshots()
	require.Eventually(t, func() bool {
		check, ok := cold.providers["subscription"].catalog.subscription.read().Checks["gpt-demo"]
		return ok && !check.Available
	}, 2*time.Second, 10*time.Millisecond)
	ids, err = cold.ListModels(ctx)
	require.NoError(t, err)
	require.Empty(t, ids)
	require.EqualValues(t, 1, hits.Load())

	providerRepo := repository.NewProviderRepository(dao.NewGormProviderDAO(db), nil)
	p := providers.providers[0]
	require.NoError(t, providerRepo.Create(ctx, &p))
	require.NoError(t, db.Create(&dao.ProviderOAuthCredential{ProviderID: p.ID, BindingID: "bound", ExpiresAt: time.Now()}).Error)
	p.OAuth = &domain.ProviderOAuthStatus{BindingID: "wrong"}
	p.Models = []string{"gpt-manual"}
	require.ErrorIs(t, providerRepo.UpdateSubscriptionModels(ctx, &p), errs.ErrProviderUnavailable)
	p.OAuth.BindingID = "bound"
	require.NoError(t, providerRepo.UpdateSubscriptionModels(ctx, &p))
	saved, err := providerRepo.GetByID(ctx, p.ID)
	require.NoError(t, err)
	require.Equal(t, p.Models, saved.Models)
	require.Equal(t, p.Name, saved.Name)
	p.Models = []string{}
	require.NoError(t, providerRepo.UpdateSubscriptionModels(ctx, &p))
	saved, err = providerRepo.GetByID(ctx, p.ID)
	require.NoError(t, err)
	require.Empty(t, saved.Models)
}

func TestSubscriptionStaleWhileRefreshing(t *testing.T) {
	ctx := t.Context()
	started, release := make(chan struct{}), make(chan struct{})
	var count atomic.Int32
	g, _, _ := modelGateway(t, "openai", func(w http.ResponseWriter, r *http.Request) {
		if count.Add(1) == 1 {
			close(started)
		}
		select {
		case <-r.Context().Done():
			return
		case <-release:
		}
		_, _ = fmt.Fprint(w, `{"models":[{"slug":"gpt-updated","visibility":"list"}]}`)
	})
	c := g.providers["subscription"].catalog.subscription
	past := time.Now().Add(-7 * time.Hour)
	c.merge(domain.SubscriptionDirectory{SyncedAt: past, AttemptedAt: past, Models: []domain.SubscriptionModel{{ID: "gpt-old"}}})
	group := &domain.ProviderGroup{ID: 1, Enabled: true, ProviderIDs: []int64{1}}
	_, err := g.resolveRoute(ctx, groupedRequest(group, "gpt-old"))
	require.NoError(t, err)
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("no background refresh")
	}
	for range 3 {
		ids, err := g.GroupModels(ctx, group)
		require.NoError(t, err)
		require.Equal(t, []string{"gpt-old"}, ids)
	}
	close(release)
	require.Eventually(t, func() bool {
		ids, valid := g.providers["subscription"].catalog.cached()
		return valid && len(ids) == 1 && ids[0] == "gpt-updated"
	}, time.Second, 5*time.Millisecond)
	require.EqualValues(t, 1, count.Load())
	_, err = g.resolveRoute(ctx, groupedRequest(group, "gpt-old"))
	require.ErrorIs(t, err, errs.ErrModelNotFound)
}

func TestSubscriptionUnknownIsNotModelNotFound(t *testing.T) {
	var calls atomic.Int32
	g, _, _ := modelGateway(t, "anthropic", func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusForbidden)
	})
	for range 2 {
		_, err := g.resolveRoute(t.Context(), &domain.ChatRequest{Model: "claude-demo"})
		require.ErrorIs(t, err, errs.ErrProviderUnavailable)
	}
	require.EqualValues(t, 1, calls.Load())
}

func TestCodexDirectoryPreservesGroupAliases(t *testing.T) {
	g, _, _ := modelGateway(t, "openai", func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprint(w, `{"models":[{"slug":"gpt-private","visibility":"list","display_name":"gpt-private","context_window":128000,"supports_parallel_tool_calls":true},{"slug":"gpt-other"}]}`)
	})
	g.routingRuleRepo = stubRoutingRuleRepo{rules: []domain.RoutingRule{{Enabled: true, RuleType: "exact", Pattern: "public", ActualModel: "gpt-private", ProviderName: "subscription"}}}
	ctx := t.Context()
	require.NoError(t, g.Reload(ctx))
	a := &domain.ProviderGroup{ID: 7, Enabled: true, ProviderIDs: []int64{1}, AllowedModels: []string{"public"}}
	b := &domain.ProviderGroup{ID: 8, Enabled: true, ProviderIDs: []int64{2}}
	cat, err := g.GroupCatalog(ctx, a, b)
	require.NoError(t, err)
	require.Empty(t, cat[8])
	require.Len(t, cat[7], 1)
	item := cat[7][0]
	require.Equal(t, "public", item.Name)
	require.Equal(t, "public", item.Metadata.ID)
	require.Equal(t, "public", item.Metadata.DisplayName)
	require.Equal(t, 128000, item.Metadata.ContextWindow)
	require.True(t, item.Metadata.ParallelTools)
}

func TestCodexSubscriptionManualCheck(t *testing.T) {
	var calls atomic.Int32
	g, _, _ := modelGateway(t, "openai", func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Method != "POST" || r.URL.Path != "/responses" {
			t.Errorf("unexpected endpoint %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = fmt.Fprint(w, "event: response.completed\ndata: "+`{"type":"response.completed","response":{"id":"resp_123","status":"completed","model":"gpt-demo","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"OK"}]}],"usage":{"input_tokens":1,"output_tokens":1}}}`+"\n\n")
	})
	require.NoError(t, g.TestSubscriptionModel(t.Context(), 1, "gpt-demo"))
	require.EqualValues(t, 1, calls.Load())
	require.True(t, g.providers["subscription"].catalog.subscription.read().Checks["gpt-demo"].Available)
}

func TestSubscriptionCredentialFailureScope(t *testing.T) {
	ctx := t.Context()
	var blocked atomic.Bool
	g, p, s := modelGateway(t, "anthropic", func(w http.ResponseWriter, r *http.Request) {
		if blocked.Load() {
			w.WriteHeader(401)
			return
		}
		_, _ = fmt.Fprint(w, `{"data":[{"id":"claude-demo"}]}`)
	})
	dup := p.providers[0]
	dup.ID, dup.Name = 2, "second"
	p.providers = append(p.providers, dup)
	other := *s.statuses[1]
	other.BindingID = "other-binding"
	s.statuses[2] = &other
	require.NoError(t, g.Reload(ctx))
	_, err := g.SubscriptionModels(ctx, 1, true)
	require.NoError(t, err)
	blocked.Store(true)
	first, err := g.SubscriptionModels(ctx, 1, true)
	require.Error(t, err)
	require.Equal(t, "auth", first.Failure)
	require.Empty(t, first.Effective)
	second, err := g.SubscriptionModels(ctx, 2, false)
	require.NoError(t, err)
	require.Empty(t, second.Failure)
	require.Equal(t, []string{"claude-demo"}, second.Effective)
}
