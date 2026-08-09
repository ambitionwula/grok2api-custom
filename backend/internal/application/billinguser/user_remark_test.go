package billinguser

import (
	"context"
	"encoding/base64"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	clientkeyapp "github.com/chenyme/grok2api/backend/internal/application/clientkey"
	billinguserdomain "github.com/chenyme/grok2api/backend/internal/domain/billinguser"
	"github.com/chenyme/grok2api/backend/internal/infra/persistence/relational"
	"github.com/chenyme/grok2api/backend/internal/infra/security"
)

func TestAdministratorUserRemarkPersistsAndValidates(t *testing.T) {
	ctx := context.Background()
	database, err := relational.OpenSQLite(ctx, filepath.Join(t.TempDir(), "billing-user-remark.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close() })
	if err := database.InitializeSchema(ctx); err != nil {
		t.Fatal(err)
	}
	cipher, err := security.NewCipher(base64.StdEncoding.EncodeToString(make([]byte, 32)))
	if err != nil {
		t.Fatal(err)
	}
	service := NewService(relational.NewBillingUserRepository(database), clientkeyapp.NewService(relational.NewClientKeyRepository(database), nil, nil, 60, 5, cipher))
	created, err := service.Create(ctx, CreateInput{Username: "remark-user", Remark: "  administrator note  ", Password: "password123", Enabled: true, InitialCreditUSDTicks: 100})
	if err != nil {
		t.Fatal(err)
	}
	if created.View.User.Remark != "administrator note" {
		t.Fatalf("created remark = %q", created.View.User.Remark)
	}
	values, total, err := service.List(ctx, 1, 20, "administrator note", ListFilter{})
	if err != nil || total != 1 || len(values) != 1 || values[0].User.ID != created.View.User.ID {
		t.Fatalf("remark search values = %#v, total = %d, err = %v", values, total, err)
	}
	updatedRemark := "  updated user information  "
	updated, err := service.Update(ctx, created.View.User.ID, UpdateInput{Remark: &updatedRemark})
	if err != nil || updated.User.Remark != "updated user information" {
		t.Fatalf("updated remark = %q, err = %v", updated.User.Remark, err)
	}
	tooLong := strings.Repeat("备", billinguserdomain.MaxRemarkLength+1)
	if _, err := service.Create(ctx, CreateInput{Username: "long-remark", Remark: tooLong, Password: "password123", Enabled: true}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("long create remark error = %v", err)
	}
	if _, err := service.Update(ctx, created.View.User.ID, UpdateInput{Remark: &tooLong}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("long update remark error = %v", err)
	}
}
