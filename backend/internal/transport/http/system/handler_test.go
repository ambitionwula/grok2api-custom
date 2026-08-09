package system

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	settingsapp "github.com/chenyme/grok2api/backend/internal/application/settings"
	updatecheckapp "github.com/chenyme/grok2api/backend/internal/application/updatecheck"
	updaterapp "github.com/chenyme/grok2api/backend/internal/application/updater"
	"github.com/gin-gonic/gin"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (function roundTripFunc) RoundTrip(request *http.Request) (*http.Response, error) {
	return function(request)
}

func TestHandlerReturnsOnlyPublicFrontendConfig(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	NewHandler(func() string { return "https://api.example.com/" }, updatecheckapp.NewService("v3.0.0", nil), nil, func() settingsapp.CreativeFeatures {
		return settingsapp.CreativeFeatures{ChatEnabled: false, ImageEnabled: true, VideoEnabled: false}
	}).Register(router.Group("/api/admin/v1"))
	request := httptest.NewRequest(http.MethodGet, "/api/admin/v1/system", nil)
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
	if payload.Data.PublicAPIBaseURL != "https://api.example.com" || payload.Data.CreativeFeatures.ChatEnabled || !payload.Data.CreativeFeatures.ImageEnabled || payload.Data.CreativeFeatures.VideoEnabled {
		t.Fatalf("data = %#v", payload.Data)
	}
}

func TestHandlerReturnsAndChecksVersion(t *testing.T) {
	gin.SetMode(gin.TestMode)
	client := &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{"tag_name":"v3.0.1","body":"Notes"}`))}, nil
	})}
	router := gin.New()
	updates := updatecheckapp.NewService("v3.0.0", client)
	NewHandler(nil, updates, nil).Register(router.Group("/api/admin/v1"))

	for _, test := range []struct {
		method string
		path   string
		status string
	}{
		{method: http.MethodGet, path: "/api/admin/v1/system/version", status: "unchecked"},
		{method: http.MethodPost, path: "/api/admin/v1/system/update/check", status: "update_available"},
	} {
		request := httptest.NewRequest(test.method, test.path, nil)
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, request)
		if recorder.Code != http.StatusOK {
			t.Fatalf("%s %s status = %d", test.method, test.path, recorder.Code)
		}
		var payload struct {
			Data struct {
				CurrentVersion string `json:"currentVersion"`
				Status         string `json:"status"`
			} `json:"data"`
		}
		if err := json.Unmarshal(recorder.Body.Bytes(), &payload); err != nil {
			t.Fatal(err)
		}
		if payload.Data.CurrentVersion != "v3.0.0" || payload.Data.Status != test.status {
			t.Fatalf("%s %s data = %#v", test.method, test.path, payload.Data)
		}
	}
}

func TestHandlerQueuesManagedUpdate(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	updater := updaterapp.NewService(t.TempDir())
	NewHandler(nil, nil, updater).Register(router.Group("/api/admin/v1"))

	for _, test := range []struct {
		method string
		path   string
		status int
		state  string
	}{
		{method: http.MethodGet, path: "/api/admin/v1/system/update/status", status: http.StatusOK, state: "idle"},
		{method: http.MethodPost, path: "/api/admin/v1/system/update/apply", status: http.StatusAccepted, state: "queued"},
		{method: http.MethodGet, path: "/api/admin/v1/system/update/status", status: http.StatusOK, state: "queued"},
	} {
		request := httptest.NewRequest(test.method, test.path, nil)
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, request)
		if recorder.Code != test.status {
			t.Fatalf("%s %s status = %d body=%s", test.method, test.path, recorder.Code, recorder.Body.String())
		}
		var payload struct {
			Data struct {
				Available bool   `json:"available"`
				State     string `json:"state"`
			} `json:"data"`
		}
		if err := json.Unmarshal(recorder.Body.Bytes(), &payload); err != nil {
			t.Fatal(err)
		}
		if !payload.Data.Available || payload.Data.State != test.state {
			t.Fatalf("data = %#v", payload.Data)
		}
	}
}
