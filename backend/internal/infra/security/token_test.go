package security

import (
	"testing"
	"time"
)

func TestClientKeyFormat(t *testing.T) {
	raw := FormatClientKey("abc123", "secret_value")
	if raw != "g2a_abc123_secret_value" {
		t.Fatalf("formatted key = %q", raw)
	}
	prefix, ok := SplitClientKey(raw)
	if !ok || prefix != "abc123" {
		t.Fatalf("SplitClientKey(%q) = %q, %v", raw, prefix, ok)
	}
	for _, value := range []string{"", "g2a_", "g2a__secret", "other_abc123_secret", "gbp_abc123_old_secret"} {
		if _, ok := SplitClientKey(value); ok {
			t.Fatalf("SplitClientKey(%q) unexpectedly succeeded", value)
		}
	}
}

func TestAdminAndUserAccessTokensAreNotInterchangeable(t *testing.T) {
	service := NewTokenService("12345678901234567890123456789012")
	adminToken, _, err := service.CreateAccessToken(1, 2, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	userToken, _, err := service.CreateUserAccessToken(3, 4, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.ParseAccessToken(adminToken); err != nil {
		t.Fatalf("parse admin token: %v", err)
	}
	if _, err := service.ParseUserAccessToken(userToken); err != nil {
		t.Fatalf("parse user token: %v", err)
	}
	if _, err := service.ParseAccessToken(userToken); err == nil {
		t.Fatal("user token was accepted as an administrator token")
	}
	if _, err := service.ParseUserAccessToken(adminToken); err == nil {
		t.Fatal("administrator token was accepted as a user token")
	}
}
