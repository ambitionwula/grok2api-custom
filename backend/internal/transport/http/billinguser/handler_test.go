package billinguser

import (
	"bytes"
	"encoding/json"
	"testing"

	billinguserapp "github.com/chenyme/grok2api/backend/internal/application/billinguser"
	billinguserdomain "github.com/chenyme/grok2api/backend/internal/domain/billinguser"
)

func TestAdministratorUserResponseIncludesRemark(t *testing.T) {
	payload, err := json.Marshal(newUserResponse(billinguserapp.View{User: billinguserdomain.User{Remark: "administrator only"}}))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(payload, []byte(`"remark":"administrator only"`)) {
		t.Fatalf("administrator response omitted remark: %s", payload)
	}
}
