package userportal

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	settingsapp "github.com/chenyme/grok2api/backend/internal/application/settings"
	clientkeydomain "github.com/chenyme/grok2api/backend/internal/domain/clientkey"
	"github.com/gin-gonic/gin"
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

func TestUserSystemReturnsCreativeFeatures(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	NewHandler(nil, nil, nil, func() string { return "https://api.example.com/" }, func() settingsapp.CreativeFeatures {
		return settingsapp.CreativeFeatures{ChatEnabled: true, ImageEnabled: false, VideoEnabled: true}
	}).Register(router.Group("/api/user/v1"))
	request := httptest.NewRequest(http.MethodGet, "/api/user/v1/system", nil)
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d", recorder.Code)
	}
	var payload struct {
		Data struct {
			PublicAPIBaseURL string                       `json:"publicApiBaseURL"`
			CreativeFeatures settingsapp.CreativeFeatures `json:"creativeFeatures"`
		} `json:"data"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Data.PublicAPIBaseURL != "https://api.example.com" || !payload.Data.CreativeFeatures.ChatEnabled || payload.Data.CreativeFeatures.ImageEnabled || !payload.Data.CreativeFeatures.VideoEnabled {
		t.Fatalf("data = %#v", payload.Data)
	}
}
