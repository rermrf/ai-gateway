package gateway

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"

	"ai-gateway/internal/domain"
	"ai-gateway/internal/errs"
	"ai-gateway/internal/pkg/logger"
)

// 同一订阅的等价连接共用上游目录，固定开放列表始终由各自渠道决定。
type subscriptionCatalog struct {
	g        *gatewayService
	key      string
	plan     string
	mu       sync.RWMutex
	snapshot domain.SubscriptionDirectory
	ids      []string
	metadata map[string]domain.SubscriptionModel
	fetch    singleflight.Group
}

type modelSource interface {
	SubscriptionModels(context.Context) ([]domain.SubscriptionModel, error)
}

func modelScope(p domain.Provider, st *domain.ProviderOAuthStatus, fingerprint string) string {
	// fingerprint 包含协议、基址及账号，SubscriptionKey 另包含 Claude 组织或绑定版本。
	raw, _ := json.Marshal([]any{subscriptionKey(p, st), fingerprint, st.PlanType, st.AuthMethod, p.HeaderPolicy, p.ProxyMode, p.ProxyURL})
	return fmt.Sprintf("%x", sha256.Sum256(raw))
}

func (g *gatewayService) attachCatalogs(ctx context.Context, nodes map[string]*providerNode, configs []domain.Provider, statuses map[int64]*domain.ProviderOAuthStatus) {
	catalogs := make(map[string]*subscriptionCatalog)
	for _, old := range g.routing().providers {
		if c := old.catalog.subscription; c != nil {
			catalogs[c.key] = c
		}
	}
	active := make(map[string]*subscriptionCatalog)
	for _, p := range configs {
		n := nodes[p.Name]
		if n == nil || n.quotaKey == "" {
			continue
		}
		st := statuses[p.ID]
		key := modelScope(p, st, n.fingerprint)
		c := catalogs[key]
		if c == nil {
			c = &subscriptionCatalog{g: g, key: key, plan: st.PlanType}
			catalogs[key] = c
		}
		n.catalog.subscription = c
		n.catalog.authScope = fmt.Sprintf("%x", sha256.Sum256([]byte(fmt.Sprintf("%d/%s", p.ID, st.BindingID))))
		active[key] = c
	}
	if len(active) == 0 || g.scheduleRepo == nil {
		g.catalogSyncAt.Store(0)
		return
	}
	g.catalogSyncAt.Store(time.Now().Add(time.Minute).Unix())
	g.readModelSnapshots(ctx, active)
}

// 多实例共享 MySQL 中的最新结果。活动实例每分钟至多触发一次批量读取，推理不等待数据库。
func (g *gatewayService) pollModelSnapshots() {
	next := g.catalogSyncAt.Load()
	if next == 0 || time.Now().Unix() < next || !g.catalogSyncAt.CompareAndSwap(next, time.Now().Add(time.Minute).Unix()) {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		active := make(map[string]*subscriptionCatalog)
		for _, n := range g.routing().providers {
			if c := n.catalog.subscription; c != nil {
				active[c.key] = c
			}
		}
		if len(active) > 0 {
			g.readModelSnapshots(ctx, active)
		}
	}()
}

func (g *gatewayService) readModelSnapshots(ctx context.Context, catalogs map[string]*subscriptionCatalog) {
	rows, err := g.scheduleRepo.ModelSnapshots(ctx, slices.Collect(maps.Keys(catalogs)))
	if err != nil {
		g.logger.Warn("failed to restore subscription model catalogs", logger.Error(err))
		return
	}
	for key, row := range rows {
		if c := catalogs[key]; c != nil {
			c.merge(row)
		}
	}
}

func (c *subscriptionCatalog) read() domain.SubscriptionDirectory {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.snapshot
}

func (c *subscriptionCatalog) metadataFor(id string) (domain.SubscriptionModel, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	m, ok := c.metadata[id]
	return m, ok
}

func (c *subscriptionCatalog) merge(update domain.SubscriptionDirectory) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if update.SyncedAt.After(c.snapshot.SyncedAt) {
		c.ids = domain.SubscriptionModelIDs(update.Models)
		c.metadata = make(map[string]domain.SubscriptionModel, len(c.ids))
		for _, m := range update.Models {
			c.metadata[m.ID] = m
		}
	}
	c.snapshot = c.snapshot.Merge(update)
}

func (c *subscriptionCatalog) save(ctx context.Context, update domain.SubscriptionDirectory) {
	c.merge(update)
	if c.g.scheduleRepo == nil {
		return
	}
	saveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer cancel()
	row, err := c.g.scheduleRepo.MergeModelSnapshot(saveCtx, c.key, update)
	if err != nil {
		c.g.logger.Warn("failed to persist subscription model catalog", logger.Error(err))
		return
	}
	c.merge(row)
}

func modelFailure(err error) (string, time.Duration) {
	var up *errs.UpstreamError
	if errors.As(err, &up) {
		switch up.Status {
		case http.StatusUnauthorized:
			return "auth", time.Minute
		case http.StatusForbidden:
			return "forbidden", domain.ModelDirectoryFresh
		case http.StatusTooManyRequests:
			return "limited", max(5*time.Minute, up.RetryAfter)
		case http.StatusNotFound:
			return "unsupported", time.Hour
		}
	}
	switch {
	case errors.Is(err, errs.ErrUnauthorized), errors.Is(err, errs.ErrAuthRequired):
		return "auth", time.Minute
	case errors.Is(err, errs.ErrRateLimited):
		return "limited", 5 * time.Minute
	case errors.Is(err, errs.ErrForbidden):
		return "forbidden", domain.ModelDirectoryFresh
	case errors.Is(err, errs.ErrNotFound):
		return "unsupported", time.Hour
	case err == nil:
		return "empty", 5 * time.Minute
	default:
		return "unavailable", time.Minute
	}
}

func directoryFresh(s domain.SubscriptionDirectory, now time.Time) bool {
	return now.Before(s.RetryAt) || (s.Failure == "" && now.Before(s.SyncedAt.Add(domain.ModelDirectoryFresh)))
}

// 目录限流期间不向上游重放。手动刷新可以提前重试其他错误。
func (c *subscriptionCatalog) refresh(ctx context.Context, n *providerNode, force bool) <-chan singleflight.Result {
	return c.fetch.DoChan("catalog", func() (any, error) {
		s := directoryForBinding(c.read(), n.catalog.authScope)
		now := time.Now()
		if !force && directoryFresh(s, now) {
			return nil, nil
		}
		if s.Failure == "limited" && now.Before(s.RetryAt) {
			return nil, errs.ErrRateLimited
		}
		if _, isolated, _ := c.g.health.status(n.channelID); isolated {
			return nil, errs.ErrProviderUnavailable
		}
		probe, cancel := context.WithTimeout(context.WithoutCancel(ctx), 8*time.Second)
		defer cancel()
		select {
		case c.g.catalogSlots <- struct{}{}:
			defer func() { <-c.g.catalogSlots }()
		case <-probe.Done():
			return nil, probe.Err()
		}
		source, ok := n.Provider.(modelSource)
		if !ok {
			return nil, errs.ErrProviderUnavailable
		}
		update := domain.SubscriptionDirectory{AttemptedAt: time.Now().UTC()}
		items, err := source.SubscriptionModels(probe)
		if err != nil || len(items) == 0 {
			kind, delay := modelFailure(err)
			if _, isolated, _ := c.g.health.status(n.channelID); isolated {
				kind = "auth"
			}
			if kind == "auth" {
				update.AuthScope = n.catalog.authScope
			}
			update.Failure, update.RetryAt = kind, time.Now().UTC().Add(delay)
			if err == nil {
				err = errs.New(errs.CodeProviderError, "订阅未返回可用的模型目录")
			}
		} else {
			update.Models, update.SyncedAt = items, update.AttemptedAt
		}
		c.save(ctx, update)
		return nil, err
	})
}

func (c *subscriptionCatalog) load(ctx context.Context, n *providerNode, force bool) error {
	ch := c.refresh(ctx, n, force)
	select {
	case <-ctx.Done():
		return ctx.Err()
	case res := <-ch:
		return res.Err
	}
}

// 已失效的目录不能无限期放行推理，固定白名单也不能忽略已确认的模型拒绝。
func (c *subscriptionCatalog) available(fixed []string, authScope string) (domain.SubscriptionDirectory, []string) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	s := directoryForBinding(c.snapshot, authScope)
	return s, effectiveModels(s, fixed, c.ids, time.Now())
}

// 同一账号的多个渠道共用模型信息，单个凭据 401 不判定其他绑定也已失效。
func directoryForBinding(s domain.SubscriptionDirectory, scope string) domain.SubscriptionDirectory {
	if s.Failure == "auth" && s.AuthScope != "" && s.AuthScope != scope {
		s.Failure = ""
		s.RetryAt = time.Time{}
	}
	return s
}

func effectiveModels(s domain.SubscriptionDirectory, fixed, discovered []string, now time.Time) []string {
	if s.Failure == "auth" {
		return nil
	}
	ids := fixed
	if len(ids) == 0 && now.Before(s.SyncedAt.Add(domain.ModelDirectoryRetention)) {
		ids = discovered
	}
	if len(s.Checks) == 0 {
		return ids
	}
	return slices.DeleteFunc(slices.Clone(ids), func(id string) bool {
		check := s.Checks[id]
		return check.Active(now) && !check.Available
	})
}

type ModelDirectory struct {
	ID         int64                        `json:"id"`
	Source     string                       `json:"source"`
	Failure    string                       `json:"failure,omitempty"`
	SyncedAt   *time.Time                   `json:"syncedAt,omitempty"`
	RetryAt    *time.Time                   `json:"retryAt,omitempty"`
	Fixed      []string                     `json:"fixed"`
	Effective  []string                     `json:"effective"`
	Models     []domain.SubscriptionModel   `json:"models,omitempty"`
	Candidates []string                     `json:"candidates,omitempty"`
	Checks     map[string]domain.ModelCheck `json:"checks,omitempty"`
}

func (n *providerNode) directory(details bool) ModelDirectory {
	c := n.catalog.subscription
	fixed := n.catalog.static
	s, ids := c.available(fixed, n.catalog.authScope)
	now := time.Now()
	row := ModelDirectory{ID: n.channelID, Failure: s.Failure, Source: "unknown", Fixed: fixed, Effective: ids}
	if _, isolated, _ := c.g.health.status(n.channelID); isolated {
		row.Failure = "auth"
		row.Effective = nil
	}
	if !s.SyncedAt.IsZero() {
		row.SyncedAt = &s.SyncedAt
	}
	if now.Before(s.RetryAt) {
		row.RetryAt = &s.RetryAt
	}
	switch {
	case len(fixed) > 0:
		row.Source = "fixed"
	case len(s.Models) > 0 && (s.Failure != "" || !now.Before(s.SyncedAt.Add(domain.ModelDirectoryFresh))):
		row.Source = "snapshot"
	case len(s.Models) > 0:
		row.Source = "upstream"
	case s.Failure != "":
		row.Source = "preset"
	}
	if details {
		row.Models = s.Models
		row.Candidates = domain.SubscriptionCandidates(n.providerType, c.plan)
		row.Checks = map[string]domain.ModelCheck{}
		for id, check := range s.Checks {
			if check.Active(now) {
				row.Checks[id] = check
			}
		}
	}
	return row
}

type SubscriptionModelManager interface {
	SubscriptionModelSummaries(context.Context) ([]ModelDirectory, error)
	SubscriptionModels(context.Context, int64, bool) (ModelDirectory, error)
	TestSubscriptionModel(context.Context, int64, string) error
}

func (g *gatewayService) SubscriptionModelSummaries(ctx context.Context) ([]ModelDirectory, error) {
	if err := g.syncVersion(ctx); err != nil {
		return nil, err
	}
	result := []ModelDirectory{}
	for _, n := range g.subscriptionNodes() {
		result = append(result, n.directory(false))
	}
	return result, nil
}

func (g *gatewayService) subscriptionNode(ctx context.Context, id int64) (*providerNode, error) {
	if err := g.syncVersion(ctx); err != nil {
		return nil, err
	}
	for _, n := range g.routing().providers {
		if n.channelID == id && n.catalog.subscription != nil {
			return n, nil
		}
	}
	return nil, errs.ErrProviderNotFound
}

// 管理员和运行时复用同一份目录。失败时返回最后的目录及错误，调用方决定如何展示。
func (g *gatewayService) SubscriptionModels(ctx context.Context, id int64, force bool) (ModelDirectory, error) {
	n, err := g.subscriptionNode(ctx, id)
	if err != nil {
		return ModelDirectory{}, err
	}
	err = n.catalog.subscription.load(ctx, n, force)
	return n.directory(true), err
}

// TestSubscriptionModel 只允许管理员指定一个已绑定的渠道，固定短提示，无工具、无重试或故障转移。
func (g *gatewayService) TestSubscriptionModel(ctx context.Context, id int64, model string) error {
	if !domain.ValidSubscriptionModelID(model) {
		return errs.ErrInvalidParameter
	}
	n, err := g.subscriptionNode(ctx, id)
	if err != nil {
		return err
	}
	if !g.health.isAvailable(id) || directoryForBinding(n.catalog.subscription.read(), n.catalog.authScope).Failure == "auth" {
		return errs.ErrProviderUnavailable
	}
	req := &domain.ChatRequest{Model: model, MaxTokens: 16, Messages: []domain.Message{{Role: domain.RoleUser, Content: []domain.ContentPart{{Type: domain.ContentTypeText, Text: "Reply only OK."}}}}}
	plan := routePlan{model: model, nodes: []*providerNode{n}}
	slot, err := g.admit(ctx, req, plan, &dispatchState{tried: map[string]bool{}})
	if err != nil {
		return err
	}
	defer g.release(slot.lease)
	if err := g.prepareNodeRequest(req, n, model); err != nil {
		return err
	}
	probe, cancel := context.WithTimeout(slot.ctx, min(n.timeout, 30*time.Second))
	defer cancel()
	start := time.Now().UTC()
	resp, err := n.Chat(probe, req)
	if err != nil {
		n.recordModelRejection(ctx, model, start, err)
		return err
	}
	if resp == nil || resp.Status == "failed" || resp.Status == "cancelled" || (len(resp.Content) == 0 && resp.Usage == nil && strings.TrimSpace(resp.ID) == "") {
		return errs.ErrProviderError
	}
	n.recordModelCheck(ctx, model, start, true)
	return nil
}

func (n *providerNode) recordModelCheck(ctx context.Context, model string, at time.Time, ok bool) {
	if c := n.catalog.subscription; c != nil && domain.ValidSubscriptionModelID(model) {
		c.save(ctx, domain.SubscriptionDirectory{Checks: map[string]domain.ModelCheck{model: {Available: ok, At: at}}})
	}
}
func (n *providerNode) recordModelRejection(ctx context.Context, model string, at time.Time, err error) {
	var up *errs.UpstreamError
	if errors.As(err, &up) && up.ModelRejected {
		n.recordModelCheck(ctx, model, at, false)
	}
}
