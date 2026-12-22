package providergroup

import (
	"context"
	"strings"

	"ai-gateway/internal/domain"
	"ai-gateway/internal/errs"
)

func (s *service) Access(ctx context.Context, uid int64) (*domain.GroupAccess, error) {
	if uid <= 0 {
		return nil, errs.ErrInvalidParameter
	}
	return s.repo.Access(ctx, uid)
}

func (s *service) SetAccess(ctx context.Context, uid int64, restrict bool, ids []int64) error {
	if uid <= 0 || ids == nil || len(ids) > 1024 {
		return errs.ErrInvalidParameter
	}
	return s.repo.SetAccess(ctx, uid, restrict, ids)
}

func (s *service) GroupUsers(ctx context.Context, id int64, search string, grantedOnly bool, page, size int) ([]domain.GroupUser, int64, error) {
	search = strings.TrimSpace(search)
	if id <= 0 || len([]rune(search)) > 64 || page < 1 || page > 10000000 || size < 1 || size > 100 {
		return nil, 0, errs.ErrInvalidParameter
	}
	return s.repo.GroupUsers(ctx, id, search, grantedOnly, page, size)
}

func (s *service) ChangeGrants(ctx context.Context, id int64, add, remove []int64) error {
	if id <= 0 || len(add)+len(remove) == 0 || len(add)+len(remove) > 1024 {
		return errs.ErrInvalidParameter
	}
	return s.repo.ChangeGrants(ctx, id, add, remove)
}
