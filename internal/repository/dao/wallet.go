package dao

import (
	"context"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"ai-gateway/internal/domain"
)

// Wallet 钱包数据库模型
type Wallet struct {
	ID        int64     `gorm:"primaryKey;autoIncrement" json:"id"`
	UserID    int64     `gorm:"uniqueIndex;not null" json:"userId"`
	Balance   float64   `gorm:"type:decimal(20,8);default:0" json:"balance"`
	CreatedAt time.Time `gorm:"autoCreateTime" json:"createdAt"`
	UpdatedAt time.Time `gorm:"autoUpdateTime" json:"updatedAt"`
}

func (Wallet) TableName() string {
	return "wallets"
}

// WalletTransaction 钱包交易记录数据库模型
type WalletTransaction struct {
	ID            int64     `gorm:"primaryKey;autoIncrement" json:"id"`
	WalletID      int64     `gorm:"index;not null" json:"walletId"`
	Type          string    `gorm:"size:32;not null" json:"type"`
	Amount        float64   `gorm:"type:decimal(20,8);not null" json:"amount"`
	BalanceBefore float64   `gorm:"type:decimal(20,8);not null" json:"balanceBefore"`
	BalanceAfter  float64   `gorm:"type:decimal(20,8);not null" json:"balanceAfter"`
	ReferenceID   string    `gorm:"size:128" json:"referenceId"`
	Description   string    `gorm:"size:255" json:"description"`
	CreatedAt     time.Time `gorm:"autoCreateTime" json:"createdAt"`
}

func (WalletTransaction) TableName() string {
	return "wallet_transactions"
}

type WalletSummary struct {
	Balance     float64
	UsedBalance float64
}

// WalletDAO 钱包 DAO 接口
type WalletDAO interface {
	Summary(ctx context.Context, userID *int64) (*WalletSummary, error)
	GetByUserID(ctx context.Context, userID int64) (*Wallet, error)
	Create(ctx context.Context, wallet *Wallet) error
	UpdateBalance(ctx context.Context, walletID int64, amount float64) error
	CreateTransaction(ctx context.Context, tx *WalletTransaction) error
	GetTransactions(ctx context.Context, walletID int64, limit, offset int) ([]WalletTransaction, int64, error)
	// Transaction 支持事务
	Transaction(ctx context.Context, fn func(ctx context.Context) error) error
}

// GormWalletDAO GORM 实现
type GormWalletDAO struct {
	db *gorm.DB
}

func NewGormWalletDAO(db *gorm.DB) WalletDAO {
	return &GormWalletDAO{db: db}
}

// Summary 在同一条 SQL 中分别汇总余额与流水，避免一对多关联重复计算余额。
// userID 为 nil 时汇总全平台，否则只查询对应用户的钱包。
func (d *GormWalletDAO) Summary(ctx context.Context, userID *int64) (*WalletSummary, error) {
	db := d.db.WithContext(ctx)
	balances := db.Model(&Wallet{}).Select("COALESCE(SUM(balance), 0)")
	// 扣费为负，退款为正，充值不计入消费。
	spending := db.Model(&WalletTransaction{}).Select("COALESCE(-SUM(amount), 0)").
		Where("type IN ?", []domain.TransactionType{domain.TransactionTypeDeduct, domain.TransactionTypeRefund})
	if userID != nil {
		balances = balances.Where("user_id = ?", *userID)
		walletIDs := db.Model(&Wallet{}).Select("id").Where("user_id = ?", *userID)
		spending = spending.Where("wallet_id IN (?)", walletIDs)
	}
	var result WalletSummary
	err := db.Raw("SELECT (?) AS balance, (?) AS used_balance", balances, spending).Scan(&result).Error
	if err != nil {
		return nil, err
	}
	return &result, nil
}

func (d *GormWalletDAO) GetByUserID(ctx context.Context, userID int64) (*Wallet, error) {
	var wallet Wallet
	db := settlementDB(ctx, d.db)
	if ctx.Value(settlementKey{}) != nil {
		db = db.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	err := db.Where("user_id = ?", userID).First(&wallet).Error
	if err != nil {
		return nil, err
	}
	return &wallet, nil
}

func (d *GormWalletDAO) Create(ctx context.Context, wallet *Wallet) error {
	return d.db.WithContext(ctx).Create(wallet).Error
}

func (d *GormWalletDAO) UpdateBalance(ctx context.Context, walletID int64, amount float64) error {
	// 使用 GORM 的 update 语句原子更新
	return settlementDB(ctx, d.db).Model(&Wallet{}).Where("id = ?", walletID).
		UpdateColumn("balance", gorm.Expr("balance + CAST(? AS DECIMAL(20,8))", moneyString(amount))).Error
}

func (d *GormWalletDAO) CreateTransaction(ctx context.Context, tx *WalletTransaction) error {
	tx.ReferenceID = auditText(tx.ReferenceID, 128)
	tx.Description = auditText(tx.Description, 255)
	return settlementDB(ctx, d.db).Create(tx).Error
}

func (d *GormWalletDAO) GetTransactions(ctx context.Context, walletID int64, limit, offset int) ([]WalletTransaction, int64, error) {
	var txs []WalletTransaction
	var total int64
	db := d.db.WithContext(ctx).Model(&WalletTransaction{}).Where("wallet_id = ?", walletID)

	if err := db.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	err := db.Order("created_at desc").Limit(limit).Offset(offset).Find(&txs).Error
	return txs, total, err
}

func (d *GormWalletDAO) Transaction(ctx context.Context, fn func(context.Context) error) error {
	return inSettlement(ctx, d.db, fn)
}
