package system

import (
	"errors"
	"net/http"
	"strings"

	settingsapp "github.com/chenyme/grok2api/backend/internal/application/settings"
	updatecheckapp "github.com/chenyme/grok2api/backend/internal/application/updatecheck"
	updaterapp "github.com/chenyme/grok2api/backend/internal/application/updater"
	"github.com/chenyme/grok2api/backend/internal/shared/response"
	"github.com/gin-gonic/gin"
)

type Handler struct {
	publicAPIBaseURL func() string
	creativeFeatures func() settingsapp.CreativeFeatures
	updates          *updatecheckapp.Service
	updater          *updaterapp.Service
}

func NewHandler(publicAPIBaseURL func() string, updates *updatecheckapp.Service, updater *updaterapp.Service, creativeFeatureProviders ...func() settingsapp.CreativeFeatures) *Handler {
	if publicAPIBaseURL == nil {
		publicAPIBaseURL = func() string { return "" }
	}
	creativeFeatures := defaultCreativeFeatures
	if len(creativeFeatureProviders) > 0 && creativeFeatureProviders[0] != nil {
		creativeFeatures = creativeFeatureProviders[0]
	}
	if updates == nil {
		updates = updatecheckapp.NewService("dev", nil)
	}
	if updater == nil {
		updater = updaterapp.NewService("")
	}
	return &Handler{publicAPIBaseURL: publicAPIBaseURL, creativeFeatures: creativeFeatures, updates: updates, updater: updater}
}

func defaultCreativeFeatures() settingsapp.CreativeFeatures {
	return settingsapp.CreativeFeatures{ChatEnabled: true, ImageEnabled: true, VideoEnabled: true}
}

func (h *Handler) Register(router *gin.RouterGroup) {
	router.GET("/system", h.get)
	router.GET("/system/version", h.version)
	router.POST("/system/update/check", h.checkUpdate)
	router.GET("/system/update/status", h.updateStatus)
	router.POST("/system/update/apply", h.applyUpdate)
}

func (h *Handler) version(c *gin.Context) {
	response.Success(c, http.StatusOK, h.updates.Snapshot())
}

func (h *Handler) checkUpdate(c *gin.Context) {
	response.Success(c, http.StatusOK, h.updates.Check(c.Request.Context()))
}

func (h *Handler) updateStatus(c *gin.Context) {
	response.Success(c, http.StatusOK, h.updater.Status())
}

func (h *Handler) applyUpdate(c *gin.Context) {
	status, err := h.updater.Request(c.Request.Context())
	if errors.Is(err, updaterapp.ErrUnavailable) {
		response.Error(c, http.StatusServiceUnavailable, "webUpdaterUnavailable", err.Error())
		return
	}
	if errors.Is(err, updaterapp.ErrInProgress) {
		response.Error(c, http.StatusConflict, "webUpdateInProgress", err.Error())
		return
	}
	if err != nil {
		response.Error(c, http.StatusInternalServerError, "webUpdateRequestFailed", "提交项目更新请求失败")
		return
	}
	response.Success(c, http.StatusAccepted, status)
}

func (h *Handler) get(c *gin.Context) {
	response.Success(c, http.StatusOK, gin.H{
		"publicApiBaseURL": strings.TrimRight(strings.TrimSpace(h.publicAPIBaseURL()), "/"),
		"creativeFeatures": h.creativeFeatures(),
	})
}
