package userportal

import (
	"bytes"
	"encoding/json"
	"testing"

	clientkeydomain "github.com/chenyme/grok2api/backend/internal/domain/clientkey"
)

func TestUserKeyResponseOmitsAdministratorRemark(t *testing.T) {
	payload, err := json.Marshal(newKeyResponse(clientkeydomain.Key{Remark: "administrator only"}))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(payload, []byte(`"remark"`)) || bytes.Contains(payload, []byte("administrator only")) {
		t.Fatalf("user response exposed administrator remark: %s", payload)
	}
}
