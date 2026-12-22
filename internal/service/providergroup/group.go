// Package providergroup 管理渠道访问范围和用户授权。
package providergroup

import (
	"context"
	"strings"

	"ai-gateway/internal/domain"
	"ai-gateway/internal/errs"
	"ai-gateway/internal/repository"
)

type Service interface {
	List(ctx context.Context) ([]domain.ProviderGroup, error)
	Memberships(ctx context.Context) ([]domain.ProviderGroup, error)
	PopulateMemberships(ctx context.Context, providers []domain.Provider) error
	Available(ctx context.Context, uid int64) ([]domain.ProviderGroup, error)
	Authorized(ctx context.Context, uid, id int64) (*domain.ProviderGroup, error)
	Default(ctx context.Context, uid int64) (*domain.ProviderGroup, error)
	Save(ctx context.Context, g *domain.ProviderGroup) error
	Delete(ctx context.Context, id int64) error
	SetUserGroups(ctx context.Context, uid int64, ids []int64) error
	SetKeyGroup(ctx context.Context, keyID, groupID int64) error
	Access(ctx context.Context, uid int64) (*domain.GroupAccess, error)
	SetAccess(ctx context.Context, uid int64, restrict bool, ids []int64) error
	GroupUsers(ctx context.Context, id int64, search string, grantedOnly bool, page, size int) ([]domain.GroupUser, int64, error)
	ChangeGrants(ctx context.Context, id int64, add, remove []int64) error
}

type service struct {
	repo repository.ProviderGroupRepository
}

func NewService(repo repository.ProviderGroupRepository) Service { return &service{repo: repo} }

func (s *service) List(ctx context.Context) ([]domain.ProviderGroup, error) { return s.repo.List(ctx) }

// Memberships 用于负载监控，不读取全站用户或密钥统计。
func (s *service) Memberships(ctx context.Context) ([]domain.ProviderGroup, error) {
	return s.repo.Memberships(ctx)
}

// PopulateMemberships 为管理端提供商列表补充所属组，网关热路径独立读取实时授权。
func (s *service) PopulateMemberships(ctx context.Context, providers []domain.Provider) error {
	groups, err := s.Memberships(ctx)
	if err != nil {
		return err
	}
	byID := make(map[int64][]int64)
	for _, g := range groups {
		for _, id := range g.ProviderIDs {
			byID[id] = append(byID[id], g.ID)
		}
	}
	for i := range providers {
		providers[i].ProviderGroupIDs = byID[providers[i].ID]
	}
	return nil
}

func (s *service) Available(ctx context.Context, uid int64) ([]domain.ProviderGroup, error) {
	if uid <= 0 {
		return nil, errs.ErrForbidden
	}
	return s.repo.ForUser(ctx, uid, 0)
}

func (s *service) Authorized(ctx context.Context, uid, id int64) (*domain.ProviderGroup, error) {
	if uid <= 0 || id <= 0 {
		return nil, errs.ErrForbidden
	}
	groups, err := s.repo.ForUser(ctx, uid, id)
	if err != nil {
		return nil, err
	}
	if len(groups) != 1 {
		return nil, errs.ErrForbidden
	}
	return &groups[0], nil
}

func (s *service) Default(ctx context.Context, uid int64) (*domain.ProviderGroup, error) {
	groups, err := s.Available(ctx, uid)
	if err != nil {
		return nil, err
	}
	for i := range groups {
		if groups[i].IsDefault {
			return &groups[i], nil
		}
	}
	return nil, errs.New(errs.CodeForbidden, "请指定已获授权的供应商分组")
}

func (s *service) Save(ctx context.Context, g *domain.ProviderGroup) error {
	g.Name = strings.TrimSpace(g.Name)
	if g.ID < 0 || g.Name == "" || len([]rune(g.Name)) > 64 || len([]rune(g.Description)) > 255 || g.MaxConcurrency < 0 || g.MaxConcurrency > 1000000 {
		return errs.ErrInvalidParameter
	}
	if g.PriceMultiplier == 0 && g.ID == 0 {
		g.PriceMultiplier = 1
	}
	if m := g.PriceMultiplier; m != 0 && !domain.ValidPriceMultiplier(m) {
		return errs.New(errs.CodeInvalidParameter, "计费倍率应在 0.000001 至 100 之间，最多 6 位小数")
	}
	// 旧 API 未指定类型时沿用逐人授权，避免把私有渠道公开。
	if g.ID == 0 && g.AccessMode == "" {
		g.AccessMode = domain.GroupExclusive
	}
	if g.AccessMode != "" && g.AccessMode != domain.GroupPublic && g.AccessMode != domain.GroupExclusive {
		return errs.New(errs.CodeInvalidParameter, "无效的分组访问类型")
	}
	if g.IsDefault && g.AccessMode == domain.GroupExclusive {
		return errs.New(errs.CodeInvalidParameter, "专属分组不能设为默认组")
	}
	if g.IsDefault && !g.Enabled {
		return errs.New(errs.CodeInvalidParameter, "请先指定其他默认分组，再停用当前组")
	}
	models, err := domain.NormalizeAllowedModels(g.AllowedModels)
	if err != nil {
		return err
	}
	g.AllowedModels = models
	return s.repo.Save(ctx, g)
}

func (s *service) Delete(ctx context.Context, id int64) error { return s.repo.Delete(ctx, id) }

func (s *service) SetUserGroups(ctx context.Context, uid int64, ids []int64) error {
	return s.SetAccess(ctx, uid, true, ids)
}

func (s *service) SetKeyGroup(ctx context.Context, keyID, groupID int64) error {
	return s.repo.SetKeyGroup(ctx, keyID, groupID)
}
