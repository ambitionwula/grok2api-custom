package repository

import (
	"context"
	"time"

	"github.com/chenyme/grok2api/backend/internal/domain/billinguser"
)

type BillingUserListFilter struct {
	Status string
}

type BillingUserListQuery struct {
	Page   PageQuery
	Filter BillingUserListFilter
}

type BillingRechargeListQuery struct {
	Page   PageQuery
	Status string
}

type BillingUserRepository interface {
	List(ctx context.Context, query BillingUserListQuery) ([]billinguser.User, int64, error)
	Create(ctx context.Context, value billinguser.User) (billinguser.User, error)
	Get(ctx context.Context, id uint64) (billinguser.User, error)
	GetByUsername(ctx context.Context, username string) (billinguser.User, error)
	UpdateProfile(ctx context.Context, value billinguser.User) (billinguser.User, error)
	UpdateProfileAndRevokeSessions(ctx context.Context, value billinguser.User) (billinguser.User, error)
	SetEnabled(ctx context.Context, id uint64, enabled bool) (billinguser.User, billinguser.BillingSnapshot, error)
	AdjustCredit(ctx context.Context, id uint64, deltaUSDTicks int64) (billinguser.User, billinguser.BillingSnapshot, error)
	Delete(ctx context.Context, id uint64) error
}

type BillingRechargeRepository interface {
	CreateRechargeOrder(ctx context.Context, value billinguser.RechargeOrder) (billinguser.RechargeOrder, error)
	GetRechargeOrderByTradeNo(ctx context.Context, tradeNo string) (billinguser.RechargeOrder, error)
	ListRechargeOrders(ctx context.Context, query BillingRechargeListQuery) ([]billinguser.RechargeOrder, int64, error)
	ListRechargeOrdersByUser(ctx context.Context, userID uint64, limit int) ([]billinguser.RechargeOrder, error)
	CompleteRechargeOrder(ctx context.Context, id uint64, expectedAmountMinor int64, providerTradeNo string) (billinguser.RechargeOrder, billinguser.BillingSnapshot, bool, error)
}

type BillingUserSessionRepository interface {
	Create(ctx context.Context, value billinguser.Session) (billinguser.Session, error)
	GetByID(ctx context.Context, id uint64) (billinguser.Session, error)
	GetByTokenHash(ctx context.Context, tokenHash string) (billinguser.Session, error)
	Rotate(ctx context.Context, id uint64, expectedTokenHash, newTokenHash string, expiresAt time.Time) error
	Revoke(ctx context.Context, id uint64) error
	RevokeAllByUser(ctx context.Context, userID uint64) error
}
