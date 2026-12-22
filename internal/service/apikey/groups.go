package apikey

import (
	"context"

	"ai-gateway/internal/domain"
)

// GroupAuthorizer 在密钥创建、编辑和每次鉴权时读取当前有效的分组权限。
type GroupAuthorizer interface {
	Authorized(ctx context.Context, userID, groupID int64) (*domain.ProviderGroup, error)
	Default(ctx context.Context, userID int64) (*domain.ProviderGroup, error)
}
