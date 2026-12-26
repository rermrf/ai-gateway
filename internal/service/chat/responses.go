package chat

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"time"

	"ai-gateway/config"
	"ai-gateway/internal/converter"
	"ai-gateway/internal/domain"
	"ai-gateway/internal/errs"
	"ai-gateway/internal/pkg/logger"
	"ai-gateway/internal/pkg/metrics"
	"ai-gateway/internal/pkg/tracing"
	"ai-gateway/internal/repository"
	"ai-gateway/internal/service/gateway"
	"ai-gateway/internal/service/wallet"
)

// PersistentService 向维护任务提供单次操作，HTTP 层只依赖 Service。
type PersistentService interface {
	Service
	PollPendingResponses(ctx context.Context) error
	CleanupExpiredResponses(ctx context.Context) error
}

type Recorder interface {
	LogRequest(context.Context, *domain.UsageLog) error
}

func NewPersistentService(
	gw gateway.GatewayService, w wallet.Service, u Recorder, l logger.Logger,
	refs repository.ResponseRefRepository, settings config.ResponsesConfig,
) PersistentService {
	return &service{
		gw: gw, walletSvc: w, usageSvc: u, logger: l.With(logger.String("service", "chat")),
		refs: refs, responses: settings,
	}
}

func (s *service) ownedResponse(ctx context.Context, id string, meta RequestMeta) (*domain.ResponseRef, error) {
	if s.refs == nil || !domain.ValidResponseID(id) || meta.APIKeyID == nil || meta.UserID <= 0 {
		return nil, errs.ErrNotFound
	}
	ref, err := s.refs.Get(ctx, id, meta.UserID, *meta.APIKeyID)
	if err != nil {
		return nil, errs.Wrap(errs.CodeInternalError, "Cannot read response metadata", err)
	}
	if ref == nil || (!ref.CreatedAt.IsZero() && time.Since(ref.CreatedAt) > s.responses.Retention) {
		return nil, errs.ErrNotFound
	}
	if meta.Group != nil && (meta.Group.ID != ref.ProviderGroupID || !meta.Group.Contains(ref.ChannelID) || !meta.Group.AllowsModel(ref.Model)) {
		return nil, errs.ErrForbidden
	}
	if len(meta.AllowedModels) > 0 && !slices.Contains(meta.AllowedModels, ref.Model) {
		return nil, errs.ErrForbidden
	}
	return ref, nil
}

func (s *service) prepare(ctx context.Context, req *domain.ChatRequest, meta RequestMeta) error {
	req.Scheduling = domain.ScheduleMeta{Limits: meta.Limits, Group: meta.Group, UserID: meta.UserID, Protocol: meta.ClientProtocol, SessionID: meta.SessionID, ThreadID: meta.ThreadID}
	if meta.ClientProtocol == domain.ProtocolAnthropic && req.Scheduling.SessionID == "" && req.Inbound != nil {
		req.Scheduling.SessionID = converter.ClaudeSessionID(req.Inbound.Fields["metadata"])
	}
	if meta.APIKeyID != nil {
		req.Scheduling.APIKeyID = *meta.APIKeyID
	}
	if req.StoreResponse && (s.refs == nil || meta.APIKeyID == nil || meta.UserID <= 0) {
		return errs.New(errs.CodeInvalidRequest, "Response storage is unavailable")
	}
	if req.PreviousResponseID != "" {
		ref, err := s.ownedResponse(ctx, req.PreviousResponseID, meta)
		if err != nil {
			return err
		}
		if req.Model == "" && req.ResponseOperation == domain.CountResponseTokens {
			req.Model = ref.Model
		}
		if ref.Pending || req.Model != ref.Model {
			return errs.New(errs.CodeInvalidRequest, "The previous response must be finished and use the same model")
		}
		req.Previous = ref
	}
	// 输入计数不执行推理，也不扣除余额。
	if req.ResponseOperation == domain.CountResponseTokens {
		return nil
	}
	return s.preflight(ctx, meta.UserID)
}

func responseRef(req *domain.ChatRequest, meta RequestMeta, model, id string, pending bool) *domain.ResponseRef {
	now := time.Now()
	ref := &domain.ResponseRef{
		Pricing:   req.Scheduling.Pricing,
		SharedKey: req.Scheduling.SharedKey, StickyHit: req.Scheduling.StickyHit,
		CapacitySkips: req.Scheduling.CapacitySkips, Failovers: req.Scheduling.Failovers, ScheduleMs: req.Scheduling.ScheduleMs,
		ResponseID: id, UserID: meta.UserID, APIKeyID: *meta.APIKeyID, Model: model, ActualModel: req.Model,
		ChannelFingerprint: req.ChannelFingerprint, ChannelID: req.ChannelID, ChannelName: req.ChannelName, ExecutionID: meta.ExecutionID, UpstreamRequestID: meta.UpstreamRequestID, RequestID: meta.RequestID,
		Pending: pending, NextPoll: now, CreatedAt: now, IsStream: req.Stream,
	}
	if meta.Group != nil {
		ref.ProviderGroupID = meta.Group.ID
		ref.ProviderGroupName = meta.Group.Name
	}
	return ref
}

func (s *service) saveResponse(ctx context.Context, ref *domain.ResponseRef) error {
	if !domain.ValidResponseID(ref.ResponseID) || ref.ChannelID <= 0 {
		return errs.ErrProviderError
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if ref.Pending {
		ref.TraceParent = tracing.Parent(ctx)
	}
	if err := s.refs.Create(ctx, ref); err != nil {
		s.logger.Error("failed to persist response ownership", logger.Error(err))
		return errs.New(errs.CodeInternalError, "Cannot save response metadata")
	}
	return nil
}

// 首个携带后台任务 ID 的事件发往客户端之前先持久化，断线后由轮询器接手。
func (s *service) trackStream(ctx context.Context, req *domain.ChatRequest, meta RequestMeta, model string, ref *domain.ResponseRef, d domain.StreamDelta) (*domain.ResponseRef, error) {
	if !req.Background {
		if d.Type != "done" {
			return nil, nil
		}
		return nil, s.saveResponse(ctx, responseRef(req, meta, model, d.ResponseID, false))
	}
	if d.ResponseID != "" {
		if ref == nil {
			ref = responseRef(req, meta, model, d.ResponseID, true)
			if err := s.saveResponse(ctx, ref); err != nil {
				return nil, err
			}
		} else if ref.ResponseID != d.ResponseID {
			return ref, errs.ErrProviderError
		}
	}
	if d.Type == "done" {
		if ref == nil {
			return nil, errs.ErrProviderError
		}
		status := "completed"
		if d.EventType == "response.incomplete" {
			status = "incomplete"
		}
		return ref, s.settle(context.WithoutCancel(ctx), *ref, &domain.ChatResponse{Status: status, Usage: d.Usage})
	}
	return ref, nil
}

func pending(status string) bool { return status == "queued" || status == "in_progress" }

func (s *service) ManageResponse(ctx context.Context, id string, action domain.ResponseAction, meta RequestMeta) ([]byte, error) {
	ref, err := s.ownedResponse(ctx, id, meta)
	if err != nil {
		return nil, err
	}
	if action == domain.DeleteResponse && ref.Pending {
		return nil, errs.New(errs.CodeInvalidRequest, "Cancel or retrieve the pending response before deleting it")
	}
	resp, err := s.gw.ResponseAction(ctx, *ref, action)
	// 已发出的 HTTP 请求即使客户端断开也要完成结算。轮询则受整批任务的超时约束。
	if err := s.reconcileResponse(context.WithoutCancel(ctx), *ref, resp, err); err != nil {
		return nil, err
	}
	if action == domain.DeleteResponse {
		if err := s.refs.Delete(ctx, ref.ResponseID); err != nil {
			return nil, errs.Wrap(errs.CodeInternalError, "Cannot delete response metadata", err)
		}
	}
	return resp.NativeBody, nil
}

// reconcileResponse 统一处理主动查询、取消和定时轮询的结果。
// 上游已找不到响应时按失败结算，其他查询错误保留 pending 状态，等待租约到期后重试。
func (s *service) reconcileResponse(ctx context.Context, ref domain.ResponseRef, resp *domain.ChatResponse, err error) error {
	if !ref.Pending {
		return err
	}
	if err != nil {
		if errors.Is(err, errs.ErrNotFound) {
			if settleErr := s.settle(ctx, ref, &domain.ChatResponse{Status: "failed"}); settleErr != nil {
				return settleErr
			}
		}
		return err
	}
	if pending(resp.Status) {
		return nil
	}
	return s.settle(ctx, ref, resp)
}

// 查询、取消与轮询可能同时看到终态。只有成功更新 pending 的请求提交用量。
func (s *service) settle(ctx context.Context, ref domain.ResponseRef, resp *domain.ChatResponse) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	log := &domain.UsageLog{
		Pricing:         ref.Pricing,
		ProviderGroupID: ref.ProviderGroupID, ProviderGroupName: ref.ProviderGroupName,
		SharedKey: ref.SharedKey, StickyHit: ref.StickyHit, CapacitySkips: ref.CapacitySkips,
		Failovers: ref.Failovers, ScheduleMs: ref.ScheduleMs,
		UserID: ref.UserID, APIKeyID: &ref.APIKeyID, Model: ref.ActualModel, ChannelID: ref.ChannelID, ChannelName: ref.ChannelName,
		ClientProtocol: domain.ProtocolResponses, Provider: domain.ProtocolResponses, StatusCode: http.StatusOK, ExecutionID: ref.ExecutionID, UpstreamRequestID: ref.UpstreamRequestID, RequestID: ref.RequestID,
		CreatedAt: ref.CreatedAt, LatencyMs: int(time.Since(ref.CreatedAt).Milliseconds()), IsStream: &ref.IsStream,
	}
	if resp.Usage != nil {
		setUsage(log, resp.Usage)
	}
	markStatus(log, resp.Status)
	log.Background = true
	recorded := false
	m := metrics.From(ctx)
	ctx, span := tracing.Start(ctx, "responses.settle")
	tracing.Link(ctx, ref.TraceParent)
	err := s.refs.Finish(ctx, ref.ResponseID, func(txCtx context.Context) error {
		recorded = true
		return s.usageSvc.LogRequest(txCtx, log)
	})
	if err == nil && recorded && resp.Usage != nil {
		tracing.Tokens(ctx, log.InputTokens, log.OutputTokens)
	}
	tracing.Finish(span, err)
	l := s.logger.With(logger.String("execution_id", ref.ExecutionID), logger.String("request_id", ref.RequestID), logger.String("response_id", ref.ResponseID))
	l = tracing.Logger(ctx, l)
	if err != nil {
		m.Settled("background", "failed")
		l.Error("failed to record background usage", logger.Error(err))
		return errs.Wrap(errs.CodeInternalError, "Cannot record background usage", err)
	}
	if recorded {
		m.Settled("background", "committed")
		result, _ := responseResult(resp.Status)
		m.Response(result)
		observeUsage(ctx, log, resp.Usage != nil)
		l.Info("background response settled", logger.String("result", result))
	} else {
		m.Settled("background", "skipped")
	}
	return nil
}

func markStatus(log *domain.UsageLog, status string) {
	switch status {
	case "failed":
		log.StatusCode = http.StatusBadGateway
		log.ErrorMessage = "上游任务失败"
	case "cancelled":
		log.ErrorMessage = "后台任务已取消"
	}
}

// ListResponseInputs 只读历史输入，不能触发后台任务结算或改变响应状态。
func (s *service) ListResponseInputs(ctx context.Context, id string, query domain.InputItemQuery, meta RequestMeta) ([]byte, error) {
	ref, err := s.ownedResponse(ctx, id, meta)
	if err != nil {
		return nil, err
	}
	return s.gw.ListResponseInputs(ctx, *ref, query)
}
