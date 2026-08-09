package userauth

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	billinguserapp "github.com/chenyme/grok2api/backend/internal/application/billinguser"
	clientkeyapp "github.com/chenyme/grok2api/backend/internal/application/clientkey"
	userauthapp "github.com/chenyme/grok2api/backend/internal/application/userauth"
	"github.com/chenyme/grok2api/backend/internal/domain/billinguser"
	clientkeydomain "github.com/chenyme/grok2api/backend/internal/domain/clientkey"
	"github.com/chenyme/grok2api/backend/internal/infra/persistence/relational"
	"github.com/chenyme/grok2api/backend/internal/infra/security"
	"github.com/gin-gonic/gin"
)

func TestUserAuthenticationResponseOmitsAdministratorRemark(t *testing.T) {
	payload, err := json.Marshal(newUserResponse(billinguser.User{Remark: "administrator only"}))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(payload, []byte(`"remark"`)) || bytes.Contains(payload, []byte("administrator only")) {
		t.Fatalf("user authentication response exposed administrator remark: %s", payload)
	}
}

func TestUserRegistrationValidationAndLogin(t *testing.T) {
	gin.SetMode(gin.TestMode)
	ctx := context.Background()
	database, err := relational.OpenSQLite(ctx, filepath.Join(t.TempDir(), "user-registration.db"))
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
	users := relational.NewBillingUserRepository(database)
	keys := relational.NewClientKeyRepository(database)
	registrationService := billinguserapp.NewService(users, clientkeyapp.NewService(keys, nil, nil, 60, 5, cipher))
	authService := userauthapp.NewService(users, relational.NewBillingUserSessionRepository(database), security.NewTokenService("12345678901234567890123456789012"), 15*time.Minute, time.Hour)
	authService.SetRegistrationService(registrationService)
	router := gin.New()
	NewHandler(authService, false).RegisterPublic(router.Group("/api/user/v1"))

	for _, test := range []struct {
		name string
		body string
	}{
		{name: "short username", body: `{"username":"shortname","password":"password123"}`},
		{name: "Chinese username", body: `{"username":"中文username123","password":"password123"}`},
		{name: "short password", body: `{"username":"valid_user_10","password":"short"}`},
	} {
		t.Run(test.name, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			request := httptest.NewRequest(http.MethodPost, "/api/user/v1/auth/register", strings.NewReader(test.body))
			request.Header.Set("Content-Type", "application/json")
			router.ServeHTTP(recorder, request)
			if recorder.Code != http.StatusBadRequest {
				t.Fatalf("registration status = %d, body = %s", recorder.Code, recorder.Body.String())
			}
		})
	}

	register := httptest.NewRecorder()
	registerRequest := httptest.NewRequest(http.MethodPost, "/api/user/v1/auth/register", strings.NewReader(`{"username":"valid_user_10","password":"password123"}`))
	registerRequest.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(register, registerRequest)
	if register.Code != http.StatusCreated {
		t.Fatalf("registration status = %d, body = %s", register.Code, register.Body.String())
	}
	if strings.Contains(register.Body.String(), `"refreshToken":`) {
		t.Fatalf("registration response exposed refresh token: %s", register.Body.String())
	}
	registered, err := users.GetByUsername(ctx, "valid_user_10")
	if err != nil {
		t.Fatal(err)
	}
	key, err := keys.Get(ctx, registered.ClientKeyID)
	if err != nil {
		t.Fatal(err)
	}
	if !registered.Enabled || registered.CreditUSDTicks != 0 || key.Enabled || key.BillingLimitUSDTicks != 0 {
		t.Fatalf("unexpected registration defaults: user=%#v key=%#v", registered, key)
	}

	duplicate := httptest.NewRecorder()
	duplicateRequest := httptest.NewRequest(http.MethodPost, "/api/user/v1/auth/register", strings.NewReader(`{"username":"valid_user_10","password":"password123"}`))
	duplicateRequest.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(duplicate, duplicateRequest)
	if duplicate.Code != http.StatusConflict {
		t.Fatalf("duplicate registration status = %d, body = %s", duplicate.Code, duplicate.Body.String())
	}

	login := httptest.NewRecorder()
	loginRequest := httptest.NewRequest(http.MethodPost, "/api/user/v1/auth/login", strings.NewReader(`{"username":"valid_user_10","password":"password123"}`))
	loginRequest.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(login, loginRequest)
	if login.Code != http.StatusOK {
		t.Fatalf("registered user login status = %d, body = %s", login.Code, login.Body.String())
	}
}

func TestUserLoginRefreshAndPasswordChange(t *testing.T) {
	gin.SetMode(gin.TestMode)
	ctx := context.Background()
	database, err := relational.OpenSQLite(ctx, filepath.Join(t.TempDir(), "user-auth.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close() })
	if err := database.InitializeSchema(ctx); err != nil {
		t.Fatal(err)
	}

	key, err := relational.NewClientKeyRepository(database).Create(ctx, clientkeydomain.Key{
		Name: "user/alice", Prefix: "alice01", SecretHash: strings.Repeat("a", 64), EncryptedSecret: "encrypted",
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
	user, err := users.Create(ctx, billinguser.User{
		Username: "alice", DisplayName: "Alice", PasswordHash: passwordHash, Enabled: true,
		ClientKeyID: key.ID, CreditUSDTicks: 100,
	})
	if err != nil {
		t.Fatal(err)
	}
	service := userauthapp.NewService(users, relational.NewBillingUserSessionRepository(database), security.NewTokenService("12345678901234567890123456789012"), 15*time.Minute, 30*24*time.Hour)
	router := gin.New()
	handler := NewHandler(service, true)
	handler.RegisterPublic(router.Group("/api/user/v1"))

	login := httptest.NewRecorder()
	loginRequest := httptest.NewRequest(http.MethodPost, "/api/user/v1/auth/login", strings.NewReader(`{"username":"alice","password":"password123"}`))
	loginRequest.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(login, loginRequest)
	if login.Code != http.StatusOK {
		t.Fatalf("login status = %d, body = %s", login.Code, login.Body.String())
	}
	if strings.Contains(login.Body.String(), `"refreshToken":`) {
		t.Fatalf("login response exposed refresh token: %s", login.Body.String())
	}
	cookies := login.Result().Cookies()
	if len(cookies) != 1 || cookies[0].Name != refreshCookieName || cookies[0].Path != "/api/user/v1/auth" || !cookies[0].HttpOnly || !cookies[0].Secure {
		t.Fatalf("unexpected refresh cookie: %#v", cookies)
	}

	refresh := httptest.NewRecorder()
	refreshRequest := httptest.NewRequest(http.MethodPost, "/api/user/v1/auth/refresh", strings.NewReader(`{}`))
	refreshRequest.Header.Set("Content-Type", "application/json")
	refreshRequest.AddCookie(cookies[0])
	router.ServeHTTP(refresh, refreshRequest)
	if refresh.Code != http.StatusOK || strings.Contains(refresh.Body.String(), `"refreshToken":`) {
		t.Fatalf("refresh status = %d, body = %s", refresh.Code, refresh.Body.String())
	}

	_, tokens, err := service.Login(ctx, "alice", "password123", "127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.AuthenticateAccess(ctx, tokens.AccessToken); err != nil {
		t.Fatalf("authenticate access token: %v", err)
	}
	if err := service.ChangePassword(ctx, user.ID, "password123", "new-password123"); err != nil {
		t.Fatal(err)
	}
	if _, err := service.AuthenticateAccess(ctx, tokens.AccessToken); err == nil {
		t.Fatal("access token remained valid after password change")
	}
	if _, _, err := service.Login(ctx, "alice", "password123", "127.0.0.1"); err == nil {
		t.Fatal("old password remained valid")
	}
	if _, _, err := service.Login(ctx, "alice", "new-password123", "127.0.0.1"); err != nil {
		t.Fatalf("new password login: %v", err)
	}
}

func TestDisabledUserCannotLogin(t *testing.T) {
	gin.SetMode(gin.TestMode)
	ctx := context.Background()
	database, err := relational.OpenSQLite(ctx, filepath.Join(t.TempDir(), "disabled-user-auth.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close() })
	if err := database.InitializeSchema(ctx); err != nil {
		t.Fatal(err)
	}
	key, err := relational.NewClientKeyRepository(database).Create(ctx, clientkeydomain.Key{
		Name: "user/disabled", Prefix: "disabled01", SecretHash: strings.Repeat("b", 64), EncryptedSecret: "encrypted",
		Enabled: false, RPMLimit: 60, MaxConcurrent: 4, ProviderScope: clientkeydomain.ProviderScopeAll, TierScope: clientkeydomain.TierScopeAll,
	})
	if err != nil {
		t.Fatal(err)
	}
	passwordHash, err := security.HashPassword("password123")
	if err != nil {
		t.Fatal(err)
	}
	users := relational.NewBillingUserRepository(database)
	if _, err := users.Create(ctx, billinguser.User{Username: "disabled", PasswordHash: passwordHash, Enabled: false, ClientKeyID: key.ID}); err != nil {
		t.Fatal(err)
	}
	service := userauthapp.NewService(users, relational.NewBillingUserSessionRepository(database), security.NewTokenService("12345678901234567890123456789012"), 15*time.Minute, time.Hour)
	router := gin.New()
	NewHandler(service, false).RegisterPublic(router.Group("/api/user/v1"))
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/api/user/v1/auth/login", strings.NewReader(`{"username":"disabled","password":"password123"}`))
	request.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusForbidden {
		t.Fatalf("disabled login status = %d, body = %s", recorder.Code, recorder.Body.String())
	}
}
