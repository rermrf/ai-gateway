package repository

import (
	"context"

	"ai-gateway/internal/domain"
	"ai-gateway/internal/repository/dao"
)

type ProviderGroupRepository interface {
	List(ctx context.Context) ([]domain.ProviderGroup, error)
	Memberships(ctx context.Context) ([]domain.ProviderGroup, error)
	ForUser(ctx context.Context, uid, id int64) ([]domain.ProviderGroup, error)
	Save(ctx context.Context, g *domain.ProviderGroup) error
	Delete(ctx context.Context, id int64) error
	SetAccess(ctx context.Context, uid int64, restrict bool, ids []int64) error
	Access(ctx context.Context, uid int64) (*domain.GroupAccess, error)
	GroupUsers(ctx context.Context, id int64, search string, grantedOnly bool, page, size int) ([]domain.GroupUser, int64, error)
	ChangeGrants(ctx context.Context, id int64, add, remove []int64) error
	SetKeyGroup(ctx context.Context, keyID, groupID int64) error
}

type providerGroupRepository struct{ dao dao.ProviderGroupDAO }

func NewProviderGroupRepository(d dao.ProviderGroupDAO) ProviderGroupRepository {
	return &providerGroupRepository{dao: d}
}

func projectGroups(idx dao.GroupIndex) []domain.ProviderGroup {
	out := make([]domain.ProviderGroup, len(idx.Groups))
	byID := make(map[int64]*domain.ProviderGroup, len(idx.Groups))
	for i, g := range idx.Groups {
		out[i] = domain.ProviderGroup{
			ID:              g.ID,
			Name:            g.Name,
			AccessMode:      g.AccessMode,
			Description:     g.Description,
			PriceMultiplier: g.PriceMultiplier,
			Enabled:         g.Enabled,
			IsDefault:       g.IsDefault,
			MaxConcurrency:  g.MaxConcurrency,
			AllowedModels:   g.AllowedModels,
		}
		byID[g.ID] = &out[i]
	}
	for _, m := range idx.Members {
		if g := byID[m.GroupID]; g != nil {
			g.ProviderIDs = append(g.ProviderIDs, m.ProviderID)
		}
	}
	for _, m := range idx.Grants {
		if g := byID[m.ProviderGroupID]; g != nil {
			g.UserCount = m.Total
		}
	}
	for _, c := range idx.Counts {
		if g := byID[c.ProviderGroupID]; g != nil {
			g.KeyCount = c.Total
		}
	}
	return out
}

func (r *providerGroupRepository) List(ctx context.Context) ([]domain.ProviderGroup, error) {
	return r.index(ctx, true)
}

func (r *providerGroupRepository) Memberships(ctx context.Context) ([]domain.ProviderGroup, error) {
	return r.index(ctx, false)
}

func (r *providerGroupRepository) index(ctx context.Context, details bool) ([]domain.ProviderGroup, error) {
	idx, err := r.dao.Index(ctx, details)
	if err != nil {
		return nil, err
	}
	return projectGroups(idx), nil
}

func (r *providerGroupRepository) ForUser(ctx context.Context, uid, id int64) ([]domain.ProviderGroup, error) {
	groups, members, err := r.dao.ForUser(ctx, uid, id)
	if err != nil {
		return nil, err
	}
	return projectGroups(dao.GroupIndex{Groups: groups, Members: members}), nil
}

func (r *providerGroupRepository) Save(ctx context.Context, g *domain.ProviderGroup) error {
	row := &dao.ProviderGroup{
		ID:              g.ID,
		Name:            g.Name,
		AccessMode:      g.AccessMode,
		Description:     g.Description,
		PriceMultiplier: g.PriceMultiplier,
		Enabled:         g.Enabled,
		IsDefault:       g.IsDefault,
		MaxConcurrency:  g.MaxConcurrency,
		AllowedModels:   g.AllowedModels,
	}
	if err := r.dao.Save(ctx, row, g.ProviderIDs, g.UserIDs); err != nil {
		return err
	}
	g.ID, g.AllowedModels, g.PriceMultiplier, g.AccessMode = row.ID, row.AllowedModels, row.PriceMultiplier, row.AccessMode
	return nil
}

func (r *providerGroupRepository) Delete(ctx context.Context, id int64) error {
	return r.dao.Delete(ctx, id)
}

func (r *providerGroupRepository) SetAccess(ctx context.Context, uid int64, restrict bool, ids []int64) error {
	return r.dao.SetAccess(ctx, uid, restrict, ids)
}

func (r *providerGroupRepository) Access(ctx context.Context, uid int64) (*domain.GroupAccess, error) {
	user, grants, available, err := r.dao.Access(ctx, uid)
	if err != nil {
		return nil, err
	}
	return &domain.GroupAccess{Status: domain.UserStatus(user.Status), RestrictPublicGroups: user.RestrictPublicGroups, ProviderGroupIDs: grants, AvailableGroupIDs: available}, nil
}

func (r *providerGroupRepository) GroupUsers(ctx context.Context, id int64, search string, grantedOnly bool, page, size int) ([]domain.GroupUser, int64, error) {
	rows, total, err := r.dao.GroupUsers(ctx, id, search, grantedOnly, page, size)
	if err != nil {
		return nil, 0, err
	}
	users := make([]domain.GroupUser, len(rows))
	for i, row := range rows {
		users[i] = domain.GroupUser{ID: row.ID, Username: row.Username, Status: domain.UserStatus(row.Status), Granted: row.Granted}
	}
	return users, total, nil
}

func (r *providerGroupRepository) ChangeGrants(ctx context.Context, id int64, add, remove []int64) error {
	return r.dao.ChangeGrants(ctx, id, add, remove)
}

func (r *providerGroupRepository) SetKeyGroup(ctx context.Context, keyID, groupID int64) error {
	return r.dao.SetKeyGroup(ctx, keyID, groupID)
}
