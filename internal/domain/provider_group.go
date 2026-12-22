package domain

import "slices"

const (
	GroupPublic    = "public"
	GroupExclusive = "exclusive"
)

// ProviderGroup 是网关密钥的访问范围。UserIDs 只用于显式提交专属组授权。
type ProviderGroup struct {
	AccessMode      string   `json:"accessMode"`
	UserCount       int64    `json:"userCount"`
	PriceMultiplier float64  `json:"priceMultiplier"`
	ID              int64    `json:"id"`
	Name            string   `json:"name"`
	Description     string   `json:"description"`
	Enabled         bool     `json:"enabled"`
	IsDefault       bool     `json:"isDefault"`
	MaxConcurrency  int      `json:"maxConcurrency"`
	AllowedModels   []string `json:"allowedModels"`
	ProviderIDs     []int64  `json:"providerIds,omitempty"`
	UserIDs         []int64  `json:"userIds,omitempty"`
	KeyCount        int64    `json:"keyCount,omitempty"`
}

func (g *ProviderGroup) AllowsModel(model string) bool {
	return g != nil && g.ID > 0 && g.Enabled && (len(g.AllowedModels) == 0 || slices.Contains(g.AllowedModels, model))
}

func (g *ProviderGroup) Contains(id int64) bool {
	return g != nil && g.ID > 0 && g.Enabled && slices.Contains(g.ProviderIDs, id)
}

// GroupAccess 分开返回配置和当前生效的授权。停用分组的显式授权仍可管理。
type GroupAccess struct {
	RestrictPublicGroups bool       `json:"restrictPublicGroups"`
	ProviderGroupIDs     []int64    `json:"providerGroupIds"`
	AvailableGroupIDs    []int64    `json:"availableGroupIds"`
	Status               UserStatus `json:"status"`
}

type GroupUser struct {
	ID       int64      `json:"id"`
	Username string     `json:"username"`
	Status   UserStatus `json:"status"`
	Granted  bool       `json:"granted"`
}
