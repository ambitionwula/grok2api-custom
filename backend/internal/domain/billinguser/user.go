package billinguser

import "time"

const (
	MaxCreditUSDTicks int64 = 9_000_000_000_000_000
	MaxRemarkLength         = 500
)

// User represents a downstream customer account managed by an administrator.
// Each user owns exactly one client key, whose billing counters provide the
// authoritative usage and reservation totals.
type User struct {
	ID             uint64
	Username       string
	DisplayName    string
	Remark         string
	PasswordHash   string
	Enabled        bool
	ClientKeyID    uint64
	CreditUSDTicks int64
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

// Session represents a revocable refresh session for a downstream user.
type Session struct {
	ID               uint64
	UserID           uint64
	RefreshTokenHash string
	ExpiresAt        time.Time
	LastUsedAt       *time.Time
	CreatedAt        time.Time
}

type BillingSnapshot struct {
	ClientKeyID           uint64
	Prefix                string
	BilledUsageUSDTicks   int64
	ReservedUsageUSDTicks int64
	LastUsedAt            *time.Time
}

type RechargeStatus string

const (
	RechargeStatusPending RechargeStatus = "pending"
	RechargeStatusSuccess RechargeStatus = "success"
	RechargeStatusFailed  RechargeStatus = "failed"
)

// RechargeOrder records a third-party payment order. A successful provider
// callback credits the balance exactly once.
type RechargeOrder struct {
	ID                 uint64
	UserID             uint64
	Username           string
	UserDisplayName    string
	TradeNo            string
	CreditUSDTicks     int64
	PaymentAmountMinor int64
	Currency           string
	PaymentProvider    string
	PaymentMethod      string
	ProviderTradeNo    string
	Status             RechargeStatus
	CreatedAt          time.Time
	CompletedAt        *time.Time
}

func (s BillingSnapshot) RemainingUSDTicks(credit int64) int64 {
	remaining := credit - s.BilledUsageUSDTicks - s.ReservedUsageUSDTicks
	if remaining < 0 {
		return 0
	}
	return remaining
}
