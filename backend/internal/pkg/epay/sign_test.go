package epay

import "testing"

func TestSignUsesSortedNonEmptyFields(t *testing.T) {
	values := map[string]string{
		"type":         "alipay",
		"pid":          "1001",
		"money":        "73.00",
		"empty":        "",
		"sign":         "ignored",
		"sign_type":    "MD5",
		"out_trade_no": "GRK123",
	}
	const key = "merchant-secret"
	got := Sign(values, key)
	const want = "b015eea5f05f6704cf5e1f15eba3db63"
	if got != want {
		t.Fatalf("Sign() = %q, want %q", got, want)
	}
	values["sign"] = got
	if !Verify(values, key) {
		t.Fatal("Verify() rejected a valid signature")
	}
	values["money"] = "74.00"
	if Verify(values, key) {
		t.Fatal("Verify() accepted modified values")
	}
}
