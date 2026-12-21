package chat

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"sync"
	"time"

	"ai-gateway/internal/domain"
	"ai-gateway/internal/errs"
	"ai-gateway/internal/pkg/logger"
	"ai-gateway/internal/repository"
	"ai-gateway/internal/service/gateway"
	"ai-gateway/internal/service/usage"
	"ai-gateway/internal/service/wallet"
)

func NewPersistentService(gw gateway.GatewayService, w wallet.Service, u usage.Service, l logger.Logger, refs repository.ResponseRefRepository) Service {
	return &service{gw: gw, walletSvc: w, usageSvc: u, logger: l.With(logger.String("service", "chat")), refs: refs}
}

func (s *service) ownedResponse(ctx context.Context, id string, meta RequestMeta) (*domain.ResponseRef, error) {
	if s.refs == nil || !domain.ValidResponseID(id) || meta.APIKeyID == nil || meta.UserID <= 0 {
		return nil, errs.ErrNotFound
	}
	ref, err := s.refs.Get(ctx, id, meta.UserID, *meta.APIKeyID)
	if err != nil {
		return nil, errs.Wrap(errs.CodeInternalError, "Cannot read response metadata", err)
	}
	if ref == nil || (!ref.CreatedAt.IsZero() && time.Since(ref.CreatedAt) > 30*24*time.Hour) {
		return nil, errs.ErrNotFound
	}
	if len(meta.AllowedModels) > 0 && !slices.Contains(meta.AllowedModels, ref.Model) {
		return nil, errs.ErrForbidden
	}
	return ref, nil
}

func (s *service) prepare(ctx context.Context, req *domain.ChatRequest, meta RequestMeta) error {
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
	return &domain.ResponseRef{
		ResponseID: id, UserID: meta.UserID, APIKeyID: *meta.APIKeyID, Model: model, ActualModel: req.Model,
		ChannelFingerprint: req.ChannelFingerprint, ChannelID: req.ChannelID, ChannelName: req.ChannelName, RequestID: meta.RequestID,
		Pending: pending, NextPoll: now.Add(5 * time.Second), CreatedAt: now, IsStream: req.Stream,
	}
}

func (s *service) saveResponse(ctx context.Context, ref *domain.ResponseRef) error {
	if !domain.ValidResponseID(ref.ResponseID) || ref.ChannelID <= 0 {
		return errs.ErrProviderError
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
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
		return ref, s.settle(ctx, *ref, &domain.ChatResponse{Status: "completed", Usage: d.Usage})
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
	resp, err := s.fetchResponse(ctx, *ref, action)
	if err != nil {
		return nil, err
	}
	return resp.ResponsesBody, nil
}

func (s *service) fetchResponse(ctx context.Context, ref domain.ResponseRef, action domain.ResponseAction) (*domain.ChatResponse, error) {
	resp, err := s.gw.ResponseAction(ctx, ref, action)
	if err != nil {
		if errors.Is(err, errs.ErrNotFound) && ref.Pending {
			if err := s.settle(ctx, ref, &domain.ChatResponse{Status: "failed"}); err != nil {
				return nil, err
			}
		}
		return nil, err
	}
	if action == domain.DeleteResponse {
		if err := s.refs.Delete(ctx, ref.ResponseID); err != nil {
			return nil, errs.Wrap(errs.CodeInternalError, "Cannot delete response metadata", err)
		}
	} else if ref.Pending && !pending(resp.Status) {
		if err := s.settle(ctx, ref, resp); err != nil {
			return nil, err
		}
	}
	return resp, nil
}

// 查询、取消与轮询可能同时看到终态。只有成功更新 pending 的请求提交用量。
func (s *service) settle(ctx context.Context, ref domain.ResponseRef, resp *domain.ChatResponse) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	log := &domain.UsageLog{
		UserID: ref.UserID, APIKeyID: &ref.APIKeyID, Model: ref.ActualModel, ChannelID: ref.ChannelID, ChannelName: ref.ChannelName,
		ClientProtocol: domain.ProtocolResponses, Provider: domain.ProtocolResponses, StatusCode: http.StatusOK, RequestID: ref.RequestID,
		CreatedAt: ref.CreatedAt, LatencyMs: int(time.Since(ref.CreatedAt).Milliseconds()), IsStream: &ref.IsStream,
	}
	if resp.Usage != nil {
		setUsage(log, resp.Usage)
	}
	markStatus(log, resp.Status)
	log.Background = true
	if err := s.refs.Finish(ctx, ref.ResponseID, func(txCtx context.Context) error {
		return s.usageSvc.LogRequest(txCtx, log)
	}); err != nil {
		s.logger.Error("failed to record background usage", logger.String("response_id", ref.ResponseID), logger.Error(err))
		return errs.Wrap(errs.CodeInternalError, "Cannot record background usage", err)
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

// RunBackground 按数据库租约恢复未完成任务，客户端无需保持在线。
func (s *service) RunBackground(ctx context.Context) {
	if s.refs == nil {
		return
	}
	poll := time.NewTicker(5 * time.Second)
	prune := time.NewTicker(time.Hour)
	defer poll.Stop()
	defer prune.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-prune.C:
			if err := s.refs.Prune(ctx, now.Add(-30*24*time.Hour)); err != nil {
				s.logger.Warn("failed to remove expired response metadata", logger.Error(err))
			}
		case now := <-poll.C:
			s.poll(ctx, now)
		}
	}
}

func (s *service) poll(ctx context.Context, now time.Time) {
	refs, err := s.refs.Lease(ctx, now)
	if err != nil {
		s.logger.Warn("failed to lease background responses", logger.Error(err))
		return
	}
	var wg sync.WaitGroup
	for _, ref := range refs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
			defer cancel()
			if _, err := s.fetchResponse(ctx, ref, domain.RetrieveResponse); err != nil {
				s.logger.Warn("background response poll failed", logger.String("response_id", ref.ResponseID), logger.Error(err))
			}
		}()
	}
	wg.Wait()
}

// ListResponseInputs 只读历史输入，不能触发后台任务结算或改变响应状态。
func (s *service) ListResponseInputs(ctx context.Context, id string, query domain.InputItemQuery, meta RequestMeta) ([]byte, error) {
	ref, err := s.ownedResponse(ctx, id, meta)
	if err != nil {
		return nil, err
	}
	return s.gw.ListResponseInputs(ctx, *ref, query)
}
