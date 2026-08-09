package billinguser

import (
	"testing"

	billinguserdomain "github.com/chenyme/grok2api/backend/internal/domain/billinguser"
	"github.com/chenyme/grok2api/backend/internal/pkg/epay"
)

func TestCalculatePaymentAmountMinor(t *testing.T) {
	got, err := calculatePaymentAmountMinor(10*usdTicksPerUSD, 730)
	if err != nil {
		t.Fatal(err)
	}
	if got != 7300 {
		t.Fatalf("payment amount = %d, want 7300", got)
	}
	got, err = calculatePaymentAmountMinor(101_000_000, 730)
	if err != nil {
		t.Fatal(err)
	}
	if got != 7 {
		t.Fatalf("rounded payment amount = %d, want 7", got)
	}
}

func TestPaymentFormUsesEPaySignature(t *testing.T) {
	service := &Service{payment: PaymentConfig{
		GatewayURL: "https://pay.example.com", MerchantID: "1001", MerchantKey: "merchant-secret",
		CallbackBaseURL: "https://api.example.com", ReturnURL: "https://app.example.com/wallet",
	}}
	form := service.paymentForm(service.payment, billinguserdomain.RechargeOrder{
		TradeNo: "GRK123", CreditUSDTicks: 10 * usdTicksPerUSD, PaymentAmountMinor: 7300, PaymentMethod: "alipay",
	})
	if form["money"] != "73.00" || form["notify_url"] != "https://api.example.com/api/payment/epay/notify" || form["device"] != "pc" {
		t.Fatalf("payment form = %#v", form)
	}
	if got := epayPurchaseURL(service.payment.GatewayURL); got != "https://pay.example.com/submit.php" {
		t.Fatalf("gateway URL = %q", got)
	}
	if got := epayPurchaseURL("https://pay.example.com/submit.php"); got != "https://pay.example.com/submit.php" {
		t.Fatalf("explicit submit URL = %q", got)
	}
	if !epay.Verify(form, service.payment.MerchantKey) {
		t.Fatal("payment form signature is invalid")
	}
}

func TestParseMoneyMinorRejectsExtraPrecision(t *testing.T) {
	if value, err := parseMoneyMinor("73.00"); err != nil || value != 7300 {
		t.Fatalf("parse valid money = %d, %v", value, err)
	}
	if _, err := parseMoneyMinor("73.001"); err == nil {
		t.Fatal("extra precision was accepted")
	}
}

func TestUpdatePaymentUnitPrice(t *testing.T) {
	service := NewService(nil, nil, PaymentConfig{UnitPriceMinor: 730})
	service.UpdatePaymentUnitPrice(850)
	if got := service.paymentConfigSnapshot().UnitPriceMinor; got != 850 {
		t.Fatalf("unit price = %d, want 850", got)
	}
}
