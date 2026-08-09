package relational

import (
	"context"
	"strings"
	"time"

	"github.com/chenyme/grok2api/backend/internal/domain/billinguser"
	"github.com/chenyme/grok2api/backend/internal/repository"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const maxPendingRechargeOrdersPerUser int64 = 10

func (r *BillingUserRepository) CreateRechargeOrder(ctx context.Context, value billinguser.RechargeOrder) (billinguser.RechargeOrder, error) {
	var row billingRechargeOrderModel
	err := r.db.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var user billingUserModel
		if err := tx.First(&user, value.UserID).Error; err != nil {
			return mapError(err)
		}
		var pending int64
		if err := tx.Model(&billingRechargeOrderModel{}).
			Where("user_id = ? AND status = ?", value.UserID, string(billinguser.RechargeStatusPending)).
			Count(&pending).Error; err != nil {
			return err
		}
		if pending >= maxPendingRechargeOrdersPerUser {
			return repository.ErrLimitExceeded
		}
		row = billingRechargeOrderModel{
			UserID: value.UserID, TradeNo: value.TradeNo, CreditUSDTicks: value.CreditUSDTicks,
			PaymentAmountMinor: value.PaymentAmountMinor, Currency: value.Currency,
			PaymentProvider: value.PaymentProvider, PaymentMethod: value.PaymentMethod,
			Status: string(billinguser.RechargeStatusPending), CreatedAt: time.Now().UTC(),
		}
		if err := tx.Create(&row).Error; err != nil {
			return err
		}
		row.User = &user
		return nil
	})
	if err != nil {
		return billinguser.RechargeOrder{}, mapError(err)
	}
	return toRechargeOrderDomain(row), nil
}

func (r *BillingUserRepository) GetRechargeOrderByTradeNo(ctx context.Context, tradeNo string) (billinguser.RechargeOrder, error) {
	var row billingRechargeOrderModel
	if err := r.db.db.WithContext(ctx).Preload("User").Where("trade_no = ?", tradeNo).First(&row).Error; err != nil {
		return billinguser.RechargeOrder{}, mapError(err)
	}
	return toRechargeOrderDomain(row), nil
}

func (r *BillingUserRepository) ListRechargeOrders(ctx context.Context, input repository.BillingRechargeListQuery) ([]billinguser.RechargeOrder, int64, error) {
	query := r.db.db.WithContext(ctx).Model(&billingRechargeOrderModel{}).
		Joins("JOIN billing_users ON billing_users.id = billing_recharge_orders.user_id")
	if search := strings.TrimSpace(input.Page.Search); search != "" {
		pattern := "%" + strings.ToLower(search) + "%"
		query = query.Where("LOWER(billing_users.username) LIKE ? OR LOWER(billing_users.display_name) LIKE ? OR LOWER(billing_recharge_orders.trade_no) LIKE ?", pattern, pattern, pattern)
	}
	if input.Status != "" {
		query = query.Where("billing_recharge_orders.status = ?", input.Status)
	}
	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	query = applyStableSort(query, input.Page.Sort, map[string]sortSpec{
		"amount":    {expression: "billing_recharge_orders.credit_usd_ticks", defaultDirection: repository.SortDescending},
		"createdAt": {expression: "billing_recharge_orders.created_at", defaultDirection: repository.SortDescending},
	}, sortSpec{expression: "billing_recharge_orders.created_at", defaultDirection: repository.SortDescending}, "billing_recharge_orders.id")
	var rows []billingRechargeOrderModel
	if err := query.Select("billing_recharge_orders.*").Preload("User").Offset(input.Page.Offset).Limit(input.Page.Limit).Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	values := make([]billinguser.RechargeOrder, 0, len(rows))
	for _, row := range rows {
		values = append(values, toRechargeOrderDomain(row))
	}
	return values, total, nil
}

func (r *BillingUserRepository) ListRechargeOrdersByUser(ctx context.Context, userID uint64, limit int) ([]billinguser.RechargeOrder, error) {
	if limit < 1 || limit > 100 {
		limit = 20
	}
	var rows []billingRechargeOrderModel
	if err := r.db.db.WithContext(ctx).Where("user_id = ?", userID).Order("created_at DESC, id DESC").Limit(limit).Find(&rows).Error; err != nil {
		return nil, err
	}
	values := make([]billinguser.RechargeOrder, 0, len(rows))
	for _, row := range rows {
		values = append(values, toRechargeOrderDomain(row))
	}
	return values, nil
}

func (r *BillingUserRepository) CompleteRechargeOrder(ctx context.Context, id uint64, expectedAmountMinor int64, providerTradeNo string) (billinguser.RechargeOrder, billinguser.BillingSnapshot, bool, error) {
	var order billingRechargeOrderModel
	var user billingUserModel
	var key clientKeyModel
	credited := false
	err := r.db.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&order, id).Error; err != nil {
			return mapError(err)
		}
		if order.Status == string(billinguser.RechargeStatusSuccess) {
			return nil
		}
		if order.Status != string(billinguser.RechargeStatusPending) || (expectedAmountMinor > 0 && order.PaymentAmountMinor != expectedAmountMinor) {
			return repository.ErrConflict
		}
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&user, order.UserID).Error; err != nil {
			return mapError(err)
		}
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&key, user.ClientKeyID).Error; err != nil {
			return mapError(err)
		}
		if order.CreditUSDTicks <= 0 || user.CreditUSDTicks > billinguser.MaxCreditUSDTicks-order.CreditUSDTicks {
			return repository.ErrLimitExceeded
		}
		now := time.Now().UTC()
		result := tx.Model(&billingRechargeOrderModel{}).
			Where("id = ? AND status = ?", order.ID, string(billinguser.RechargeStatusPending)).
			Updates(map[string]any{
				"status": string(billinguser.RechargeStatusSuccess), "provider_trade_no": providerTradeNo, "completed_at": now,
			})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return repository.ErrConflict
		}
		newCredit := user.CreditUSDTicks + order.CreditUSDTicks
		committed := key.BilledUsageUSDTicks + key.ReservedUsageUSDTicks
		keyEnabled := user.Enabled && newCredit > committed
		if err := tx.Model(&billingUserModel{}).Where("id = ?", user.ID).
			Updates(map[string]any{"credit_usd_ticks": newCredit, "updated_at": now}).Error; err != nil {
			return err
		}
		if err := tx.Model(&clientKeyModel{}).Where("id = ?", key.ID).
			Updates(map[string]any{"billing_limit_usd_ticks": newCredit, "enabled": keyEnabled, "updated_at": now}).Error; err != nil {
			return err
		}
		user.CreditUSDTicks = newCredit
		user.UpdatedAt = now
		key.BillingLimitUSDTicks = newCredit
		key.Enabled = keyEnabled
		order.Status = string(billinguser.RechargeStatusSuccess)
		order.ProviderTradeNo = providerTradeNo
		order.CompletedAt = &now
		order.User = &user
		credited = true
		return nil
	})
	if err != nil {
		return billinguser.RechargeOrder{}, billinguser.BillingSnapshot{}, false, mapError(err)
	}
	return toRechargeOrderDomain(order), toBillingSnapshot(key), credited, nil
}

func toRechargeOrderDomain(value billingRechargeOrderModel) billinguser.RechargeOrder {
	result := billinguser.RechargeOrder{
		ID: value.ID, UserID: value.UserID, TradeNo: value.TradeNo,
		CreditUSDTicks: value.CreditUSDTicks, PaymentAmountMinor: value.PaymentAmountMinor,
		Currency: value.Currency, PaymentProvider: value.PaymentProvider, PaymentMethod: value.PaymentMethod,
		ProviderTradeNo: value.ProviderTradeNo, Status: billinguser.RechargeStatus(value.Status),
		CreatedAt: value.CreatedAt, CompletedAt: value.CompletedAt,
	}
	if value.User != nil {
		result.Username = value.User.Username
		result.UserDisplayName = value.User.DisplayName
	}
	return result
}
