package domain

import "time"

// LoadBalanceGroup 负载均衡组领域实体。
type LoadBalanceGroup struct {
	ProviderGroupID   int64               `json:"providerGroupId"`
	InheritProviders  bool                `json:"inheritProviders"`
	StickyScope       string              `json:"stickyScope"`
	StickyMaxLifetime *int                `json:"stickyMaxLifetime"` // nil 继承，0 不限
	Members           []LoadBalanceMember `json:"members"`
	StickyEnabled     bool                `json:"stickyEnabled"`
	StickyMode        string              `json:"stickyMode"`
	StickyTTL         int                 `json:"stickyTTL"`
	ID                int64               `json:"id"`
	Name              string              `json:"name"`
	ModelPattern      string              `json:"modelPattern"`
	Strategy          string              `json:"strategy"` // round-robin, random, failover, weighted
	Enabled           bool                `json:"enabled"`
	CreatedAt         time.Time           `json:"createdAt"`
	UpdatedAt         time.Time           `json:"updatedAt"`
}

// LoadBalanceMember 负载均衡成员领域实体。
type LoadBalanceMember struct {
	ID           int64     `json:"id"`
	GroupID      int64     `json:"groupId"`
	ProviderName string    `json:"providerName"`
	Weight       int       `json:"weight"`
	Priority     int       `json:"priority"`
	CreatedAt    time.Time `json:"createdAt"`
}

// ConcurrencyGroup 表示多个渠道共享的上游容量。
type ConcurrencyGroup struct {
	ID             int64  `json:"id"`
	Name           string `json:"name"`
	MaxConcurrency int    `json:"maxConcurrency"`
}
