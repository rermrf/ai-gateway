// Package loadbalance 提供负载均衡管理相关业务逻辑服务。
package loadbalance

import (
	"context"
	"strings"

	"ai-gateway/internal/domain"
	"ai-gateway/internal/errs"
	"ai-gateway/internal/pkg/logger"
	"ai-gateway/internal/repository"
)

// Service 负载均衡管理服务接口。
//
//go:generate mockgen -source=./loadbalance.go -destination=./mocks/loadbalance.mock.go -package=loadbalancemocks Service
type Service interface {
	SetStickyEnabled(ctx context.Context, id int64, enabled bool) error
	ListConcurrencyGroups(ctx context.Context) ([]domain.ConcurrencyGroup, error)
	SaveConcurrencyGroup(ctx context.Context, group *domain.ConcurrencyGroup) error
	DeleteConcurrencyGroup(ctx context.Context, id int64) error
	// ListGroups 获取所有负载均衡组
	ListGroups(ctx context.Context) ([]domain.LoadBalanceGroup, error)
	// GetGroupByID 获取指定ID的负载均衡组
	GetGroupByID(ctx context.Context, id int64) (*domain.LoadBalanceGroup, error)
	// CreateGroup 创建负载均衡组
	CreateGroup(ctx context.Context, group *domain.LoadBalanceGroup) error
	// UpdateGroup 更新负载均衡组
	UpdateGroup(ctx context.Context, group *domain.LoadBalanceGroup) error
	// DeleteGroup 删除负载均衡组
	DeleteGroup(ctx context.Context, id int64) error
}

// service 负载均衡管理服务实现。
type service struct {
	loadBalanceRepo repository.LoadBalanceRepository
	providers       repository.ProviderRepository
	logger          logger.Logger
}

// NewService 创建负载均衡管理服务实例。
func NewService(
	loadBalanceRepo repository.LoadBalanceRepository,
	providers repository.ProviderRepository,
	l logger.Logger,
) Service {
	return &service{
		loadBalanceRepo: loadBalanceRepo, providers: providers,
		logger: l.With(logger.String("service", "loadbalance")),
	}
}

// ListGroups 获取所有负载均衡组。
func (s *service) ListGroups(ctx context.Context) ([]domain.LoadBalanceGroup, error) {
	s.logger.Debug("listing all load balance groups")
	groups, err := s.loadBalanceRepo.ListGroups(ctx)
	if err != nil {
		return nil, err
	}
	for i := range groups {
		groups[i].Members, err = s.loadBalanceRepo.GetMembers(ctx, groups[i].ID)
		if err != nil {
			return nil, err
		}
	}
	return groups, nil
}

// GetGroupByID 获取指定ID的负载均衡组。
func (s *service) GetGroupByID(ctx context.Context, id int64) (*domain.LoadBalanceGroup, error) {
	s.logger.Debug("getting load balance group by id", logger.Int64("id", id))
	return s.loadBalanceRepo.GetGroupByID(ctx, id)
}

// CreateGroup 创建负载均衡组。
func (s *service) CreateGroup(ctx context.Context, group *domain.LoadBalanceGroup) error {
	s.logger.Info("creating load balance group", logger.String("name", group.Name))
	if err := s.validate(ctx, group); err != nil {
		return err
	}
	return s.loadBalanceRepo.CreateGroup(ctx, group)
}

// UpdateGroup 更新负载均衡组。
func (s *service) UpdateGroup(ctx context.Context, group *domain.LoadBalanceGroup) error {
	s.logger.Info("updating load balance group", logger.Int64("id", group.ID), logger.String("name", group.Name))
	if err := s.validate(ctx, group); err != nil {
		return err
	}
	return s.loadBalanceRepo.UpdateGroup(ctx, group)
}

// DeleteGroup 删除负载均衡组。
func (s *service) DeleteGroup(ctx context.Context, id int64) error {
	s.logger.Info("deleting load balance group", logger.Int64("id", id))
	return s.loadBalanceRepo.DeleteGroup(ctx, id)
}

func (s *service) validate(ctx context.Context, g *domain.LoadBalanceGroup) error {
	g.Name = strings.TrimSpace(g.Name)
	g.ModelPattern = strings.TrimSpace(g.ModelPattern)
	if g.Name == "" || g.ModelPattern == "" || strings.Contains(strings.TrimSuffix(g.ModelPattern, "*"), "*") {
		return errs.New(errs.CodeInvalidParameter, "请填写组名和模型名，仅支持末尾的 * 通配符")
	}
	switch g.Strategy {
	case "round-robin", "weighted", "random", "failover", "least-utilization", "least-connections", "least-usage":
	default:
		return errs.New(errs.CodeInvalidParameter, "不支持的负载均衡策略")
	}
	if (g.StickyScope != "" && !domain.ValidStickyScope(g.StickyScope)) || (g.StickyMaxLifetime != nil && (*g.StickyMaxLifetime < 0 || *g.StickyMaxLifetime > 2592000)) {
		return errs.New(errs.CodeInvalidParameter, "会话粒度或最大绑定时长无效")
	}
	if g.StickyTTL < 0 || g.StickyTTL > 604800 || (g.StickyMode != "" && g.StickyMode != "soft" && g.StickyMode != "strict") {
		return errs.New(errs.CodeInvalidParameter, "会话保持时间或模式无效")
	}
	if g.InheritProviders {
		if g.ProviderGroupID <= 0 {
			return errs.New(errs.CodeInvalidParameter, "自动继承需要指定供应商分组")
		}
		g.Members = []domain.LoadBalanceMember{}
		return nil
	}
	members := g.Members
	if members == nil && g.ID > 0 {
		var err error
		members, err = s.loadBalanceRepo.GetMembers(ctx, g.ID)
		if err != nil {
			return err
		}
	}
	if len(members) == 0 {
		return errs.New(errs.CodeInvalidParameter, "请至少选择一个渠道")
	}
	providers, err := s.providers.List(ctx)
	if err != nil {
		return err
	}
	available := make(map[string]bool, len(providers))
	for _, p := range providers {
		available[p.Name] = true
	}
	for i := range members {
		m := &members[i]
		if !available[m.ProviderName] {
			return errs.New(errs.CodeInvalidParameter, "成员渠道不存在或重复")
		}
		delete(available, m.ProviderName)
		if m.Weight == 0 {
			m.Weight = 1
		}
		if m.Weight < 1 || m.Weight > 1000000 || m.Priority < 0 || m.Priority > 1000000 {
			return errs.New(errs.CodeInvalidParameter, "成员权重或优先级无效")
		}
	}
	return nil
}

func (s *service) ListConcurrencyGroups(ctx context.Context) ([]domain.ConcurrencyGroup, error) {
	return s.loadBalanceRepo.ListConcurrencyGroups(ctx)
}

func (s *service) SaveConcurrencyGroup(ctx context.Context, g *domain.ConcurrencyGroup) error {
	g.Name = strings.TrimSpace(g.Name)
	if g.Name == "" || len([]rune(g.Name)) > 64 || g.MaxConcurrency < 1 || g.MaxConcurrency > 1000000 {
		return errs.New(errs.CodeInvalidParameter, "请填写并发组名称，最大并发数应为 1 至 1000000")
	}
	return s.loadBalanceRepo.SaveConcurrencyGroup(ctx, g)
}

func (s *service) DeleteConcurrencyGroup(ctx context.Context, id int64) error {
	return s.loadBalanceRepo.DeleteConcurrencyGroup(ctx, id)
}

func (s *service) SetStickyEnabled(ctx context.Context, id int64, enabled bool) error {
	g, err := s.loadBalanceRepo.GetGroupByID(ctx, id)
	if err != nil {
		return err
	}
	if g == nil {
		return errs.ErrNotFound
	}
	if enabled && !g.InheritProviders {
		members, err := s.loadBalanceRepo.GetMembers(ctx, id)
		if err != nil {
			return err
		}
		if len(members) == 0 {
			return errs.New(errs.CodeInvalidParameter, "请先为此策略组添加成员")
		}
	}
	return s.loadBalanceRepo.SetStickyEnabled(ctx, id, enabled)
}
