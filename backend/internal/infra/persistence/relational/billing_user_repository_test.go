package relational

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/chenyme/grok2api/backend/internal/domain/billinguser"
	"github.com/chenyme/grok2api/backend/internal/repository"
)

func TestBillingUserCreditAdjustmentKeepsClientKeyLimitInSync(t *testing.T) {
	ctx := context.Background()
	database, err := OpenSQLite(ctx, filepath.Join(t.TempDir(), "billing-users.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close() })
	if err := database.InitializeSchema(ctx); err != nil {
		t.Fatal(err)
	}

	key := clientKeyModel{
		Name: "user/alice", Prefix: "alice", SecretHash: strings.Repeat("a", 64), EncryptedSecret: "encrypted",
		Enabled: true, RPMLimit: 120, MaxConcurrent: 8, BillingLimitUSDTicks: 100,
		ProviderScopeMask: 7, TierScopeMask: 7,
	}
	if err := database.db.WithContext(ctx).Create(&key).Error; err != nil {
		t.Fatal(err)
	}
	repo := NewBillingUserRepository(database)
	created, err := repo.Create(ctx, billinguser.User{
		Username: "alice", DisplayName: "Alice", PasswordHash: "hash", Enabled: true,
		ClientKeyID: key.ID, CreditUSDTicks: 100,
	})
	if err != nil {
		t.Fatal(err)
	}

	updated, snapshot, err := repo.AdjustCredit(ctx, created.ID, 50)
	if err != nil {
		t.Fatal(err)
	}
	if updated.CreditUSDTicks != 150 || snapshot.ClientKeyID != key.ID {
		t.Fatalf("updated=%#v snapshot=%#v", updated, snapshot)
	}
	var updatedKey clientKeyModel
	if err := database.db.WithContext(ctx).First(&updatedKey, key.ID).Error; err != nil {
		t.Fatal(err)
	}
	if updatedKey.BillingLimitUSDTicks != 150 || !updatedKey.Enabled {
		t.Fatalf("key after top-up = %#v", updatedKey)
	}

	if err := database.db.WithContext(ctx).Model(&clientKeyModel{}).Where("id = ?", key.ID).Updates(map[string]any{
		"billed_usage_usd_ticks": 100, "reserved_usage_usd_ticks": 20,
	}).Error; err != nil {
		t.Fatal(err)
	}
	if _, _, err := repo.AdjustCredit(ctx, created.ID, -40); !errors.Is(err, repository.ErrLimitExceeded) {
		t.Fatalf("deduct below committed usage error = %v", err)
	}
	if err := database.db.WithContext(ctx).First(&updatedKey, key.ID).Error; err != nil {
		t.Fatal(err)
	}
	if updatedKey.BillingLimitUSDTicks != 150 {
		t.Fatalf("failed deduction changed key limit to %d", updatedKey.BillingLimitUSDTicks)
	}
}

func TestBillingUserDisableAlsoDisablesDedicatedKey(t *testing.T) {
	ctx := context.Background()
	database, err := OpenSQLite(ctx, filepath.Join(t.TempDir(), "billing-users-disable.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close() })
	if err := database.InitializeSchema(ctx); err != nil {
		t.Fatal(err)
	}
	key := clientKeyModel{
		Name: "user/bob", Prefix: "bob", SecretHash: strings.Repeat("b", 64), EncryptedSecret: "encrypted",
		Enabled: true, RPMLimit: 120, MaxConcurrent: 8, BillingLimitUSDTicks: 100,
		ProviderScopeMask: 7, TierScopeMask: 7,
	}
	if err := database.db.WithContext(ctx).Create(&key).Error; err != nil {
		t.Fatal(err)
	}
	repo := NewBillingUserRepository(database)
	created, err := repo.Create(ctx, billinguser.User{Username: "bob", PasswordHash: "hash", Enabled: true, ClientKeyID: key.ID, CreditUSDTicks: 100})
	if err != nil {
		t.Fatal(err)
	}
	sessions := NewBillingUserSessionRepository(database)
	session, err := sessions.Create(ctx, billinguser.Session{
		UserID: created.ID, RefreshTokenHash: strings.Repeat("c", 64), ExpiresAt: time.Now().UTC().Add(time.Hour),
	})
	if err != nil {
		t.Fatal(err)
	}
	updated, _, err := repo.SetEnabled(ctx, created.ID, false)
	if err != nil {
		t.Fatal(err)
	}
	if updated.Enabled {
		t.Fatal("user remained enabled")
	}
	var updatedKey clientKeyModel
	if err := database.db.WithContext(ctx).First(&updatedKey, key.ID).Error; err != nil {
		t.Fatal(err)
	}
	if updatedKey.Enabled {
		t.Fatal("dedicated key remained enabled")
	}
	if _, err := sessions.GetByID(ctx, session.ID); !errors.Is(err, repository.ErrNotFound) {
		t.Fatalf("disabled user's session error = %v, want not found", err)
	}
}

func TestBillingRechargePaymentCreditsBalanceExactlyOnce(t *testing.T) {
	ctx := context.Background()
	database, err := OpenSQLite(ctx, filepath.Join(t.TempDir(), "billing-recharge-approve.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close() })
	if err := database.InitializeSchema(ctx); err != nil {
		t.Fatal(err)
	}

	const usd = int64(10_000_000_000)
	key := clientKeyModel{
		Name: "user/carol", Prefix: "carol", SecretHash: strings.Repeat("d", 64), EncryptedSecret: "encrypted",
		Enabled: false, RPMLimit: 120, MaxConcurrent: 8, BillingLimitUSDTicks: 2 * usd,
		BilledUsageUSDTicks: usd, ReservedUsageUSDTicks: usd,
		ProviderScopeMask: 7, TierScopeMask: 7,
	}
	if err := database.db.WithContext(ctx).Create(&key).Error; err != nil {
		t.Fatal(err)
	}
	repo := NewBillingUserRepository(database)
	created, err := repo.Create(ctx, billinguser.User{
		Username: "carol", DisplayName: "Carol", PasswordHash: "hash", Enabled: true,
		ClientKeyID: key.ID, CreditUSDTicks: 2 * usd,
	})
	if err != nil {
		t.Fatal(err)
	}
	order, err := repo.CreateRechargeOrder(ctx, billinguser.RechargeOrder{
		UserID: created.ID, TradeNo: "GRK-CAROL-1", CreditUSDTicks: 3 * usd,
		PaymentAmountMinor: 2190, Currency: "CNY", PaymentProvider: "epay", PaymentMethod: "alipay",
	})
	if err != nil {
		t.Fatal(err)
	}
	if order.Status != billinguser.RechargeStatusPending {
		t.Fatalf("created recharge status = %q", order.Status)
	}

	resolved, snapshot, credited, err := repo.CompleteRechargeOrder(ctx, order.ID, 2190, "EPAY-1")
	if err != nil {
		t.Fatal(err)
	}
	if !credited || resolved.Status != billinguser.RechargeStatusSuccess || resolved.CompletedAt == nil || resolved.ProviderTradeNo != "EPAY-1" {
		t.Fatalf("resolved recharge = %#v", resolved)
	}
	updatedUser, err := repo.Get(ctx, created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if updatedUser.CreditUSDTicks != 5*usd {
		t.Fatalf("credit after payment = %d", updatedUser.CreditUSDTicks)
	}
	if snapshot.ClientKeyID != key.ID || snapshot.BilledUsageUSDTicks != usd || snapshot.ReservedUsageUSDTicks != usd {
		t.Fatalf("snapshot after payment = %#v", snapshot)
	}
	var updatedKey clientKeyModel
	if err := database.db.WithContext(ctx).First(&updatedKey, key.ID).Error; err != nil {
		t.Fatal(err)
	}
	if updatedKey.BillingLimitUSDTicks != 5*usd || !updatedKey.Enabled {
		t.Fatalf("key after payment = %#v", updatedKey)
	}

	repeated, _, credited, err := repo.CompleteRechargeOrder(ctx, order.ID, 2190, "EPAY-1")
	if err != nil {
		t.Fatal(err)
	}
	if credited || repeated.Status != billinguser.RechargeStatusSuccess {
		t.Fatalf("repeated completion = %#v, credited=%v", repeated, credited)
	}
	storedUser, err := repo.Get(ctx, created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if storedUser.CreditUSDTicks != 5*usd {
		t.Fatalf("repeated callback changed credit to %d", storedUser.CreditUSDTicks)
	}
}

func TestBillingRechargeAmountMismatchDoesNotChangeBalance(t *testing.T) {
	ctx := context.Background()
	database, err := OpenSQLite(ctx, filepath.Join(t.TempDir(), "billing-recharge-reject.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close() })
	if err := database.InitializeSchema(ctx); err != nil {
		t.Fatal(err)
	}

	const usd = int64(10_000_000_000)
	key := clientKeyModel{
		Name: "user/dave", Prefix: "dave", SecretHash: strings.Repeat("e", 64), EncryptedSecret: "encrypted",
		Enabled: true, RPMLimit: 120, MaxConcurrent: 8, BillingLimitUSDTicks: 2 * usd,
		ProviderScopeMask: 7, TierScopeMask: 7,
	}
	if err := database.db.WithContext(ctx).Create(&key).Error; err != nil {
		t.Fatal(err)
	}
	repo := NewBillingUserRepository(database)
	created, err := repo.Create(ctx, billinguser.User{
		Username: "dave", DisplayName: "Dave", PasswordHash: "hash", Enabled: true,
		ClientKeyID: key.ID, CreditUSDTicks: 2 * usd,
	})
	if err != nil {
		t.Fatal(err)
	}
	order, err := repo.CreateRechargeOrder(ctx, billinguser.RechargeOrder{
		UserID: created.ID, TradeNo: "GRK-DAVE-1", CreditUSDTicks: usd,
		PaymentAmountMinor: 730, Currency: "CNY", PaymentProvider: "epay", PaymentMethod: "wxpay",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := repo.CompleteRechargeOrder(ctx, order.ID, 731, "EPAY-BAD"); !errors.Is(err, repository.ErrConflict) {
		t.Fatalf("amount mismatch error = %v, want conflict", err)
	}
	updatedUser, err := repo.Get(ctx, created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if updatedUser.CreditUSDTicks != 2*usd {
		t.Fatalf("amount mismatch changed credit to %d", updatedUser.CreditUSDTicks)
	}
	var updatedKey clientKeyModel
	if err := database.db.WithContext(ctx).First(&updatedKey, key.ID).Error; err != nil {
		t.Fatal(err)
	}
	if updatedKey.BillingLimitUSDTicks != 2*usd || !updatedKey.Enabled {
		t.Fatalf("amount mismatch changed key = %#v", updatedKey)
	}
}

func TestBillingRechargePendingRequestLimit(t *testing.T) {
	ctx := context.Background()
	database, err := OpenSQLite(ctx, filepath.Join(t.TempDir(), "billing-recharge-limit.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close() })
	if err := database.InitializeSchema(ctx); err != nil {
		t.Fatal(err)
	}

	const usd = int64(10_000_000_000)
	key := clientKeyModel{
		Name: "user/erin", Prefix: "erin", SecretHash: strings.Repeat("f", 64), EncryptedSecret: "encrypted",
		Enabled: true, RPMLimit: 120, MaxConcurrent: 8, BillingLimitUSDTicks: usd,
		ProviderScopeMask: 7, TierScopeMask: 7,
	}
	if err := database.db.WithContext(ctx).Create(&key).Error; err != nil {
		t.Fatal(err)
	}
	repo := NewBillingUserRepository(database)
	created, err := repo.Create(ctx, billinguser.User{
		Username: "erin", DisplayName: "Erin", PasswordHash: "hash", Enabled: true,
		ClientKeyID: key.ID, CreditUSDTicks: usd,
	})
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < int(maxPendingRechargeOrdersPerUser); i++ {
		tradeNo := fmt.Sprintf("GRK-ERIN-%d", i)
		if _, err := repo.CreateRechargeOrder(ctx, billinguser.RechargeOrder{
			UserID: created.ID, TradeNo: tradeNo, CreditUSDTicks: usd, PaymentAmountMinor: 730,
			Currency: "CNY", PaymentProvider: "epay", PaymentMethod: "alipay",
		}); err != nil {
			t.Fatalf("create pending recharge %d: %v", i+1, err)
		}
	}
	if _, err := repo.CreateRechargeOrder(ctx, billinguser.RechargeOrder{
		UserID: created.ID, TradeNo: "GRK-ERIN-LIMIT", CreditUSDTicks: usd, PaymentAmountMinor: 730,
		Currency: "CNY", PaymentProvider: "epay", PaymentMethod: "alipay",
	}); !errors.Is(err, repository.ErrLimitExceeded) {
		t.Fatalf("excess pending recharge error = %v, want limit exceeded", err)
	}
}
