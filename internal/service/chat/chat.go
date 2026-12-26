// Package chat 封装网关调用并下沉计费/用量逻辑。
package chat

import (
	"context"
	"errors"
	"net/http"
	"time"

	"ai-gateway/config"
	"ai-gateway/internal/domain"
	"ai-gateway/internal/errs"
	"ai-gateway/internal/pkg/logger"
	"ai-gateway/internal/pkg/metrics"
	"ai-gateway/internal/pkg/tracing"
	"ai-gateway/internal/repository"
	"ai-gateway/internal/service/gateway"
	"ai-gateway/internal/service/usage"
	"ai-gateway/internal/service/wallet"
)

// RequestMeta 表示本次请求的上下文信息（由 API 层采集）。
type RequestMeta struct {
	Limits            domain.ConcurrencyLimits `json:"-"`
	Group             *domain.ProviderGroup    `json:"-"`
	ThreadID          string                   `json:"-"`
	SessionID         string                   `json:"-"`
	AllowedModels     []string
	ClientProtocol    string
	StartedAt         time.Time
	APIKeyName        string
	APIKeyMasked      string
	UserID            int64
	APIKeyID          *int64
	ExecutionID       string
	UpstreamRequestID string
	RequestID         string
	ClientIP          string
	UserAgent         string
}

// Service 统一封装 Chat + 计费/用量记录。
//
//go:generate mockgen -source=./chat.go -destination=./mocks/chat.mock.go -package=chatmocks Service
type Service interface {
	ListResponseInputs(ctx context.Context, id string, query domain.InputItemQuery, meta RequestMeta) ([]byte, error)
	ManageResponse(ctx context.Context, id string, action domain.ResponseAction, meta RequestMeta) ([]byte, error)
	Chat(ctx context.Context, req *domain.ChatRequest, meta RequestMeta) (*domain.ChatResponse, error)
	ChatStream(ctx context.Context, req *domain.ChatRequest, meta RequestMeta) (<-chan domain.StreamDelta, string, error)
}

type service struct {
	responses config.ResponsesConfig
	refs      repository.ResponseRefRepository
	gw        gateway.GatewayService
	walletSvc wallet.Service
	usageSvc  Recorder
	logger    logger.Logger
}

func NewService(
	gw gateway.GatewayService,
	walletSvc wallet.Service,
	usageSvc usage.Service,
	l logger.Logger,
) Service {
	return &service{gw: gw, walletSvc: walletSvc, usageSvc: usageSvc, logger: l.With(logger.String("service", "chat"))}
}

func (meta RequestMeta) newLog(req *domain.ChatRequest, stream bool) *domain.UsageLog {
	if meta.StartedAt.IsZero() {
		meta.StartedAt = time.Now()
	}
	log := &domain.UsageLog{
		OutputTokensReported: new(bool),
		ClientProtocol:       meta.ClientProtocol,
		CreatedAt:            meta.StartedAt, UserID: meta.UserID, APIKeyID: meta.APIKeyID,
		APIKeyName: meta.APIKeyName, APIKeyMasked: meta.APIKeyMasked,
		ExecutionID: meta.ExecutionID, RequestID: meta.RequestID, ClientIP: meta.ClientIP, UserAgent: meta.UserAgent,
		Model: req.Model, IsStream: &stream, StatusCode: http.StatusOK,
	}
	if meta.Group != nil {
		log.ProviderGroupID = meta.Group.ID
		log.ProviderGroupName = meta.Group.Name
		multiplier := meta.Group.PriceMultiplier
		log.PriceMultiplier = &multiplier
	}
	// 只记录请求指定的档位和预算，绝不从思考正文推断。
	if len(req.ReasoningEffort) <= 32 {
		log.ReasoningEffort = req.ReasoningEffort
	}
	if req.Thinking != nil {
		if len(req.Thinking.Type) <= 16 {
			log.ThinkingMode = req.Thinking.Type
		}
		log.ThinkingBudget = req.Thinking.BudgetTokens
	}
	return log
}

func setRoute(log *domain.UsageLog, req *domain.ChatRequest) {
	log.ClaudePrefixStatus = req.ClaudePrefixStatus
	log.Pricing = req.Scheduling.Pricing
	log.SharedKey = req.Scheduling.SharedKey
	log.LocalReject = req.Scheduling.LocalReject
	log.SubscriptionKey = req.Scheduling.SubscriptionKey
	log.StickyHit, log.CapacitySkips = req.Scheduling.StickyHit, req.Scheduling.CapacitySkips
	log.Failovers, log.ScheduleMs = req.Scheduling.Failovers, req.Scheduling.ScheduleMs
	log.Model, log.Provider = req.Model, req.ChannelType
	log.ChannelID, log.ChannelName = req.ChannelID, req.ChannelName
}

func setUsage(log *domain.UsageLog, u *domain.TokenUsage) {
	reported := !u.PartialOutput
	log.OutputTokensReported = &reported
	log.ReasoningTokens = nil
	if n := u.ReasoningTokens; reported && n != nil && *n >= 0 && *n <= u.CompletionTokens {
		log.ReasoningTokens = n
	}
	log.ToolCalls = u.ToolCalls
	log.InputTokens, log.OutputTokens = u.PromptTokens, u.CompletionTokens
	log.CachedTokens, log.CacheWriteTokens = u.CachedTokens, u.CacheWriteTokens
	log.CacheWrite5mTokens, log.CacheWrite1hTokens = u.CacheWrite5mTokens, u.CacheWrite1hTokens
}

func (s *service) recordFailure(ctx context.Context, log *domain.UsageLog, err error) {
	observeFailure(ctx, err)
	status := http.StatusInternalServerError
	var appErr *errs.AppError
	if errors.Is(err, context.Canceled) {
		status = httpStatusClientClosed
	} else if errors.As(err, &appErr) {
		status = appErr.HTTPStatus()
	}
	log.StatusCode = status
	log.ErrorMessage = http.StatusText(status)
	switch errs.GetCode(err) {
	case errs.CodeUserConcurrencyLimit:
		log.ErrorMessage = "用户总并发已达上限"
	case errs.CodeKeyConcurrencyLimit:
		log.ErrorMessage = "密钥并发已达上限"
	case errs.CodeGroupConcurrencyLimit:
		log.ErrorMessage = "供应商分组并发已达上限"
	case errs.CodeConcurrencyLimit:
		log.ErrorMessage = "网关并发名额已满"
	case errs.CodeSubscriptionQuotaExhausted:
		log.ErrorMessage = "上游订阅额度已耗尽"
	case errs.CodeSchedulerUnavailable:
		log.ErrorMessage = "网关调度服务不可用"
	}
	var paused *errs.QuotaPause
	if errors.As(err, &paused) && paused.ModelOnly {
		log.ErrorMessage = "上游模型专属额度已耗尽"
	}
	var upstream *errs.UpstreamError
	if errors.As(err, &upstream) {
		log.ErrorMessage = upstream.Error()
	}
	if status == httpStatusClientClosed {
		log.ErrorMessage = "客户端断开连接"
	}
	_ = s.record(ctx, log)
}

func (s *service) Chat(ctx context.Context, req *domain.ChatRequest, meta RequestMeta) (*domain.ChatResponse, error) {
	ctx, x := observeStart(ctx, req, meta, false)
	meta.ExecutionID = metrics.Current(ctx).ID()
	log := meta.newLog(req, false)
	model := req.Model
	if err := s.prepare(ctx, req, meta); err != nil {
		s.recordFailure(ctx, log, err)
		return nil, err
	}
	resp, err := s.gw.Chat(ctx, req)
	setRoute(log, req)
	meta.UpstreamRequestID = x.UpstreamID()
	log.UpstreamRequestID = meta.UpstreamRequestID
	if err != nil {
		s.recordFailure(ctx, log, err)
		return nil, err
	}
	log.Provider = resp.Provider
	if resp.Usage != nil {
		setUsage(log, resp.Usage)
	}
	if x != nil && !req.Background {
		if resp.Usage != nil {
			tracing.Tokens(ctx, log.InputTokens, log.OutputTokens)
		}
		observeUsage(ctx, log, resp.Usage != nil)
	}
	if req.StoreResponse {
		ref := responseRef(req, meta, model, resp.ID, req.Background)
		if err := s.saveResponse(ctx, ref); err != nil {
			s.recordFailure(ctx, log, err)
			return nil, err
		}
		if req.Background {
			if !pending(resp.Status) {
				if err := s.settle(context.WithoutCancel(ctx), *ref, resp); err != nil {
					x.Outcome("failed", "settlement")
					return nil, err
				}
			}
			x.Outcome("accepted", "accepted")
			return resp, nil
		}
	}
	markStatus(log, resp.Status)
	if err := s.record(ctx, log); err != nil {
		x.Outcome("failed", "billing_persist")
		return nil, err
	}
	x.Outcome(responseResult(resp.Status))
	return resp, nil
}

func (s *service) ChatStream(ctx context.Context, req *domain.ChatRequest, meta RequestMeta) (<-chan domain.StreamDelta, string, error) {
	ctx, x := observeStart(ctx, req, meta, true)
	meta.ExecutionID = metrics.Current(ctx).ID()
	log := meta.newLog(req, true)
	model := req.Model
	if err := s.prepare(ctx, req, meta); err != nil {
		s.recordFailure(ctx, log, err)
		return nil, "", err
	}
	in, provider, err := s.gw.ChatStream(ctx, req)
	setRoute(log, req)
	meta.UpstreamRequestID = x.UpstreamID()
	log.UpstreamRequestID = meta.UpstreamRequestID
	if err != nil {
		s.recordFailure(ctx, log, err)
		return nil, "", err
	}
	log.Provider = provider
	responses := provider == domain.ProtocolResponses || meta.ClientProtocol == domain.ProtocolResponses
	out := make(chan domain.StreamDelta, 16)
	go func() {
		defer close(out)
		var tracked *domain.ResponseRef
		recorded := false
		var latestUsage *domain.TokenUsage
		var output streamOutput
		defer func() {
			if x != nil && tracked == nil && !req.Background {
				observeUsage(ctx, log, latestUsage != nil)
			}
		}()
		defer func() {
			if tracked == nil && !recorded {
				// 客户端断开时仍结算已到达缓冲区的最终用量，不等待新的上游数据。
				if log.StatusCode == httpStatusClientClosed {
					for range len(in) {
						if d := <-in; d.Usage != nil {
							latestUsage = d.Usage
							setUsage(log, d.Usage)
						}
					}
				}
				_ = s.record(ctx, log)
			}
		}()
		for {
			select {
			case <-ctx.Done():
				log.StatusCode = httpStatusClientClosed
				return
			case delta, ok := <-in:
				if !ok {
					if ctx.Err() != nil {
						log.StatusCode = httpStatusClientClosed
					} else {
						log.StatusCode = http.StatusBadGateway
						log.ErrorMessage = "上游流提前结束"
					}
					return
				}
				text := delta.Content != nil && (delta.Content.Text != "" || delta.Content.Thinking != "")
				if output.observe(&delta) {
					// 新输出使之前的累计用量失效。仍按原逻辑结算，但等待新的上报再计算速度。
					*log.OutputTokensReported = false
					log.ReasoningTokens = nil
					if log.FirstTokenMs == nil {
						first := int(output.all.first.Sub(log.CreatedAt).Milliseconds())
						log.FirstTokenMs = &first
						x.First()
					}
				}
				if req.StoreResponse {
					var err error
					tracked, err = s.trackStream(ctx, req, meta, model, tracked, delta)
					if err != nil {
						delta = domain.StreamDelta{Type: "error", FailureReason: "response_storage", Usage: delta.Usage}
					}
				}
				if delta.Usage != nil {
					latestUsage = delta.Usage
					setUsage(log, delta.Usage)
					if !req.Background {
						tracing.Tokens(ctx, log.InputTokens, log.OutputTokens)
					}
				} else if text && !responses {
					log.OutputTokens++
				}
				// 普通流必须先持久化最终用量，再向下游交付结束事件。
				if delta.Type == "done" && !req.Background && *log.OutputTokensReported {
					log.DecodeTokensPerSecond = output.speed(x, latestUsage)
				}
				if delta.Type == "done" && tracked == nil {
					recorded = true
					if err := s.record(ctx, log); err != nil {
						delta = domain.StreamDelta{Type: "error", FailureReason: "billing_persist"}
					}
				}
				select {
				case <-ctx.Done():
					log.StatusCode = httpStatusClientClosed
					return
				case out <- delta:
				}
				if delta.Type == "error" {
					log.StatusCode = http.StatusBadGateway
					log.ErrorMessage = "上游流式请求失败"
					if delta.FailureReason == "early_eof" {
						log.ErrorMessage = "上游流提前结束"
					}
					if delta.LeaseLost {
						log.StatusCode = http.StatusServiceUnavailable
						log.ErrorMessage = "渠道并发租约已失效"
					}
					if delta.TimedOut {
						log.StatusCode = http.StatusGatewayTimeout
						log.ErrorMessage = "上游等待输出超时"
					}
					return
				}
				if delta.Type == "done" {
					return
				}
			}
		}
	}()
	return out, provider, nil
}

func (s *service) preflight(ctx context.Context, userID int64) error {
	if userID <= 0 {
		return nil
	}
	if s.walletSvc == nil {
		return nil
	}
	ctx, span := tracing.Start(ctx, "gateway.balance")
	has, err := s.walletSvc.HasBalance(ctx, userID)
	tracing.Finish(span, err)
	if err != nil {
		return errs.Wrap(errs.CodeInternalError, "Failed to check balance", err)
	}
	if !has {
		return errs.New(errs.CodeInsufficientBalance, "Insufficient balance. Please top up your wallet.")
	}
	return nil
}

const httpStatusClientClosed = 499

func (s *service) record(parent context.Context, log *domain.UsageLog) error {
	if log.UserID <= 0 {
		return nil
	}
	log.LatencyMs = int(time.Since(log.CreatedAt).Milliseconds())
	if log.StatusCode == httpStatusClientClosed {
		log.ErrorMessage = "客户端断开连接"
	}
	write := func(log *domain.UsageLog) error {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(parent), 10*time.Second)
		defer cancel()
		if err := s.usageSvc.LogRequest(ctx, log); err != nil {
			s.logger.Error("failed to settle request", logger.String("execution_id", log.ExecutionID), logger.String("request_id", log.RequestID),
				logger.Int64("userId", log.UserID), logger.Int64("providerGroupId", log.ProviderGroupID),
				logger.String("model", log.Model), logger.Error(err))
			return errs.New(errs.CodeInternalError, "无法保存计费任务")
		}
		return nil
	}
	if log.Billable() {
		return write(log)
	}
	// 无可计费用量的审计记录沿用异步写入。
	snapshot := *log
	go func() {
		if err := write(&snapshot); err != nil {
			s.logger.Error("failed to write asynchronous audit log", logger.Error(err))
		}
	}()
	return nil
}
