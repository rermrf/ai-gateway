package modelrate

import (
	"cmp"
	"context"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"ai-gateway/internal/domain"
	"ai-gateway/internal/errs"
	"ai-gateway/internal/pkg/logger"
	"ai-gateway/internal/pkg/upstreamproxy"
	"ai-gateway/internal/repository"
)

// Service 模型费率服务接口
//
//go:generate mockgen -source=./modelrate.go -destination=./mocks/modelrate.mock.go -package=modelratemocks Service
type Service interface {
	Catalog(ctx context.Context) ([]CatalogPrice, error)
	Create(ctx context.Context, rate *domain.ModelRate) error
	Update(ctx context.Context, rate *domain.ModelRate) error
	Delete(ctx context.Context, id int64) error
	GetByID(ctx context.Context, id int64) (*domain.ModelRate, error)
	List(ctx context.Context) ([]domain.ModelRate, error)
	Resolve(ctx context.Context, modelName string) (domain.ModelRate, error)
	GetRateForModel(ctx context.Context, modelName string) (promptPrice, completionPrice float64, err error)
}

type service struct {
	repo     repository.ModelRateRepository
	proxyMgr *upstreamproxy.Manager
	logger   logger.Logger
}

func NewService(repo repository.ModelRateRepository, l logger.Logger) Service {
	return NewServiceWithProxy(repo, nil, l)
}

func NewServiceWithProxy(repo repository.ModelRateRepository, proxyMgr *upstreamproxy.Manager, l logger.Logger) Service {
	return &service{
		repo:     repo,
		proxyMgr: proxyMgr,
		logger:   l.With(logger.String("service", "modelrate")),
	}
}

// 价格和 MySQL DECIMAL(20,8) 保持一致，不静默舍入。
func validPrice(price float64) bool {
	if !(price >= 0 && price < 1e12) {
		return false
	}
	_, fraction, _ := strings.Cut(strconv.FormatFloat(price, 'f', -1, 64), ".")
	return len(fraction) <= 8
}

func validCachePrices(prices ...*float64) bool {
	for _, price := range prices {
		if price != nil && !validPrice(*price) {
			return false
		}
	}
	return true
}

func validateRate(rate *domain.ModelRate) error {
	rate.ModelPattern = strings.TrimSpace(rate.ModelPattern)
	if rate.ModelPattern == "" || utf8.RuneCountInString(rate.ModelPattern) > 128 || strings.Contains(strings.TrimSuffix(rate.ModelPattern, "*"), "*") {
		return errs.New(errs.CodeInvalidParameter, "请填写模型 ID 或以单个 * 结尾的前缀规则，最长 128 个字符")
	}
	if !validPrice(rate.PromptPrice) || !validPrice(rate.CompletionPrice) || !validCachePrices(rate.CacheReadPrice, rate.CacheWrite5mPrice, rate.CacheWrite1hPrice) {
		return errs.New(errs.CodeInvalidParameter, "单价必须非负，最多 12 位整数和 8 位小数")
	}
	return normalizeTiers(rate.Tiers)
}

func normalizeTiers(tiers []domain.RateTier) error {
	slices.SortFunc(tiers, func(a, b domain.RateTier) int { return cmp.Compare(a.AboveTokens, b.AboveTokens) })
	previous := 0
	for _, tier := range tiers {
		if tier.AboveTokens <= previous || tier.AboveTokens > 9007199254740991 {
			return errs.New(errs.CodeInvalidParameter, "阶梯阈值必须是互不重复的正整数且不超过安全整数范围")
		}
		if !validPrice(tier.PromptPrice) || !validPrice(tier.CompletionPrice) || !validCachePrices(tier.CacheReadPrice, tier.CacheWrite5mPrice, tier.CacheWrite1hPrice) {
			return errs.New(errs.CodeInvalidParameter, "阶梯单价必须非负，最多 12 位整数和 8 位小数")
		}
		previous = tier.AboveTokens
	}
	return nil
}

func (s *service) Create(ctx context.Context, rate *domain.ModelRate) error {
	if err := validateRate(rate); err != nil {
		return err
	}
	s.logger.Info("creating model rate", logger.String("pattern", rate.ModelPattern))
	return s.repo.Create(ctx, rate)
}

func (s *service) Update(ctx context.Context, rate *domain.ModelRate) error {
	if err := validateRate(rate); err != nil {
		return err
	}
	s.logger.Info("updating model rate", logger.Int64("id", rate.ID))
	return s.repo.Update(ctx, rate)
}

func (s *service) Delete(ctx context.Context, id int64) error {
	s.logger.Info("deleting model rate", logger.Int64("id", id))
	return s.repo.Delete(ctx, id)
}

func (s *service) GetByID(ctx context.Context, id int64) (*domain.ModelRate, error) {
	return s.repo.GetByID(ctx, id)
}

func (s *service) List(ctx context.Context) ([]domain.ModelRate, error) {
	return s.repo.List(ctx)
}

// GetRateForModel 返回基础报价，保留原有接口。
func (s *service) GetRateForModel(ctx context.Context, modelName string) (float64, float64, error) {
	rate, err := s.Resolve(ctx, modelName)
	return rate.PromptPrice, rate.CompletionPrice, err
}

// Resolve 先精确匹配，再选最长前缀。未设置费率的模型保持免费。
func (s *service) Resolve(ctx context.Context, modelName string) (domain.ModelRate, error) {
	rates, err := s.repo.GetAllEnabled(ctx)
	if err != nil {
		s.logger.Error("failed to get enabled rates", logger.Error(err))
		return domain.ModelRate{}, err
	}

	return Match(rates, modelName), nil
}

// Match 在同一批启用的规则中匹配，模型目录和单次计费共用优先级。
func Match(rates []domain.ModelRate, modelName string) domain.ModelRate {
	var bestMatch *domain.ModelRate
	matchToLen := -1

	for i := range rates {
		rate := &rates[i]
		pattern := rate.ModelPattern

		// 1. 精确匹配
		if pattern == modelName {
			return *rate
		}

		// 空前缀 * 仅在没有更具体的匹配时生效。
		prefix, wildcard := strings.CutSuffix(pattern, "*")
		if wildcard && len(prefix) > matchToLen && strings.HasPrefix(modelName, prefix) {
			matchToLen = len(prefix)
			bestMatch = rate
		}
	}

	if bestMatch != nil {
		return *bestMatch
	}

	return domain.ModelRate{}
}
