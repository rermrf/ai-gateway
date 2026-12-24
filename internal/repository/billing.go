package repository

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"ai-gateway/config"
	"ai-gateway/internal/domain"
	"ai-gateway/internal/errs"
	"ai-gateway/internal/pkg/tracing"
	"ai-gateway/internal/repository/dao"
)

type BillingRepository interface {
	Enqueue(ctx context.Context, id string, log *domain.UsageLog) (bool, error)
	Recover(ctx context.Context, limit int) error
	Due(ctx context.Context, now time.Time, limit int) ([]string, error)
	Settle(ctx context.Context, id string, manual bool, record func(context.Context, *domain.UsageLog) error) (int, error)
	Failed(ctx context.Context, id string, attempts int, next *time.Time, reason string) error
	List(ctx context.Context, offset, limit int) ([]domain.BillingTask, int64, error)
}

type billingRepository struct {
	*dao.BillingDAO
	dir string
}

func NewBillingRepository(d *dao.BillingDAO, cfg *config.Config) BillingRepository {
	return &billingRepository{BillingDAO: d, dir: billingDirectory(cfg)}
}

func billingDirectory(cfg *config.Config) string {
	dir := cfg.BillingSpoolDir
	if dir == "" {
		dir = "data/billing"
	}
	return dir
}

// 内部报价和共享账号标识不会随公开的 UsageLog 序列化，补偿必须单独保存。
type billingSnapshot struct {
	TraceParent string                `json:"traceParent,omitempty"`
	Log         domain.UsageLog       `json:"log"`
	Pricing     *domain.PriceSnapshot `json:"pricing"`
	SharedKey   string                `json:"sharedKey"`
}

func (r *billingRepository) insert(ctx context.Context, id string, log *domain.UsageLog, raw []byte) error {
	now := time.Now().Truncate(time.Millisecond)
	return r.Insert(ctx, &dao.BillingTask{ID: id, UserID: log.UserID, ExecutionID: log.ExecutionID, RequestID: log.RequestID, Model: log.Model,
		CreatedAt: now, NextAttemptAt: &now, Payload: string(raw)})
}

// Enqueue 返回是否已写入 MySQL。数据库提交结果未知时，兜底文件也使用同一个结算 ID。
func (r *billingRepository) Enqueue(ctx context.Context, id string, log *domain.UsageLog) (bool, error) {
	if len(id) != 36 || uuid.Validate(id) != nil || log.Pricing == nil || !log.Billable() {
		return false, errs.ErrInvalidParameter
	}
	raw, err := json.Marshal(billingSnapshot{TraceParent: tracing.Parent(ctx), Log: *log, Pricing: log.Pricing, SharedKey: log.SharedKey})
	if err != nil {
		return false, err
	}
	if err = r.insert(ctx, id, log, raw); err == nil {
		return true, nil
	}
	if diskErr := r.spool(id, raw); diskErr != nil {
		return false, errors.Join(err, diskErr)
	}
	return false, nil
}

func (r *billingRepository) spool(id string, raw []byte) error {
	if err := os.MkdirAll(r.dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(r.dir, ".pending-")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(f.Name()) }()
	if _, err = f.Write(raw); err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil || closeErr != nil {
		return errors.Join(err, closeErr)
	}
	if err = os.Rename(f.Name(), filepath.Join(r.dir, id+".json")); err != nil {
		return err
	}
	dir, err := os.Open(r.dir)
	if err != nil {
		return err
	}
	defer func() { _ = dir.Close() }()
	return dir.Sync()
}

func (r *billingRepository) Recover(ctx context.Context, limit int) error {
	entries, err := os.ReadDir(r.dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var invalid error
	for _, entry := range entries {
		if limit <= 0 {
			break
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		id, ok := strings.CutSuffix(entry.Name(), ".json")
		if !ok || !entry.Type().IsRegular() || len(id) != 36 || uuid.Validate(id) != nil {
			continue
		}
		path := filepath.Join(r.dir, entry.Name())
		raw, err := os.ReadFile(path)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		var snap billingSnapshot
		if err != nil || json.Unmarshal(raw, &snap) != nil || !snap.Log.Billable() || snap.Pricing == nil {
			invalid = fmt.Errorf("cannot restore billing snapshot %s", id)
			continue
		}
		if err := r.insert(ctx, id, &snap.Log, raw); err != nil {
			return err
		}
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		limit--
	}
	return invalid
}

func (r *billingRepository) Settle(ctx context.Context, id string, manual bool, record func(context.Context, *domain.UsageLog) error) (int, error) {
	attempts, err := r.BillingDAO.Settle(ctx, id, manual, func(tx context.Context, raw string) error {
		var snap billingSnapshot
		if err := json.Unmarshal([]byte(raw), &snap); err != nil {
			return err
		}
		if snap.Pricing == nil || !snap.Log.Billable() {
			return errors.New("invalid billing snapshot")
		}
		tracing.Link(tx, snap.TraceParent)
		snap.Log.SettlementID = &id
		snap.Log.Pricing = snap.Pricing
		snap.Log.SharedKey = snap.SharedKey
		return record(tx, &snap.Log)
	})
	if attempts < 0 && errors.Is(err, gorm.ErrRecordNotFound) {
		return attempts, errs.ErrNotFound
	}
	return attempts, err
}

func (r *billingRepository) List(ctx context.Context, offset, limit int) ([]domain.BillingTask, int64, error) {
	rows, total, err := r.BillingDAO.List(ctx, offset, limit)
	if err != nil {
		return nil, 0, err
	}
	out := make([]domain.BillingTask, len(rows))
	for i, row := range rows {
		out[i] = domain.BillingTask{ID: row.ID, UserID: row.UserID, ExecutionID: row.ExecutionID, RequestID: row.RequestID, Model: row.Model,
			Attempts: row.Attempts, LastError: row.LastError, NextAttemptAt: row.NextAttemptAt, CreatedAt: row.CreatedAt}
	}
	return out, total, nil
}
