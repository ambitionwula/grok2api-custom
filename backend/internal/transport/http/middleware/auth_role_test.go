package middleware

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	adminauthapp "github.com/chenyme/grok2api/backend/internal/application/adminauth"
	userauthapp "github.com/chenyme/grok2api/backend/internal/application/userauth"
	"github.com/chenyme/grok2api/backend/internal/domain/billinguser"
	clientkeydomain "github.com/chenyme/grok2api/backend/internal/domain/clientkey"
	"github.com/chenyme/grok2api/backend/internal/infra/persistence/relational"
	"github.com/chenyme/grok2api/backend/internal/infra/security"
	"github.com/gin-gonic/gin"
)

func TestAdminAndUserMiddlewareRejectCrossRoleTokens(t *testing.T) {
	gin.SetMode(gin.TestMode)
	ctx := context.Background()
	database, err := relational.OpenSQLite(ctx, filepath.Join(t.TempDir(), "auth-roles.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close() })
	if err := database.InitializeSchema(ctx); err != nil {
		t.Fatal(err)
	}
	tokens := security.NewTokenService("12345678901234567890123456789012")
	adminService := adminauthapp.NewService(relational.NewAdminRepository(database), relational.NewAdminSessionRepository(database), tokens, 15*time.Minute, time.Hour)
	if err := adminService.Bootstrap(ctx, "admin", "password123"); err != nil {
		t.Fatal(err)
	}
	_, adminTokens, err := adminService.Login(ctx, "admin", "password123", "127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	key, err := relational.NewClientKeyRepository(database).Create(ctx, clientkeydomain.Key{
		Name: "user/role", Prefix: "role01", SecretHash: strings.Repeat("c", 64), EncryptedSecret: "encrypted",
		Enabled: true, RPMLimit: 60, MaxConcurrent: 4, BillingLimitUSDTicks: 100,
		ProviderScope: clientkeydomain.ProviderScopeAll, TierScope: clientkeydomain.TierScopeAll,
	})
	if err != nil {
		t.Fatal(err)
	}
	passwordHash, err := security.HashPassword("password123")
	if err != nil {
		t.Fatal(err)
	}
	users := relational.NewBillingUserRepository(database)
	if _, err := users.Create(ctx, billinguser.User{Username: "role-user", PasswordHash: passwordHash, Enabled: true, ClientKeyID: key.ID, CreditUSDTicks: 100}); err != nil {
		t.Fatal(err)
	}
	userService := userauthapp.NewService(users, relational.NewBillingUserSessionRepository(database), tokens, 15*time.Minute, time.Hour)
	_, userTokens, err := userService.Login(ctx, "role-user", "password123", "127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}

	router := gin.New()
	router.GET("/admin", AdminAuth(adminService), func(c *gin.Context) { c.Status(http.StatusNoContent) })
	router.GET("/user", UserAuth(userService), func(c *gin.Context) { c.Status(http.StatusNoContent) })
	for _, test := range []struct {
		name, path, token string
		want              int
	}{
		{name: "admin own token", path: "/admin", token: adminTokens.AccessToken, want: http.StatusNoContent},
		{name: "user own token", path: "/user", token: userTokens.AccessToken, want: http.StatusNoContent},
		{name: "user token on admin", path: "/admin", token: userTokens.AccessToken, want: http.StatusUnauthorized},
		{name: "admin token on user", path: "/user", token: adminTokens.AccessToken, want: http.StatusUnauthorized},
	} {
		t.Run(test.name, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			request := httptest.NewRequest(http.MethodGet, test.path, nil)
			request.Header.Set("Authorization", "Bearer "+test.token)
			router.ServeHTTP(recorder, request)
			if recorder.Code != test.want {
				t.Fatalf("status = %d, want %d, body = %s", recorder.Code, test.want, recorder.Body.String())
			}
		})
	}
}
