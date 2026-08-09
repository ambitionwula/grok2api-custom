package userauth

import (
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"time"

	userauthapp "github.com/chenyme/grok2api/backend/internal/application/userauth"
	billinguserdomain "github.com/chenyme/grok2api/backend/internal/domain/billinguser"
	"github.com/chenyme/grok2api/backend/internal/shared/response"
	"github.com/chenyme/grok2api/backend/internal/transport/http/middleware"
	"github.com/gin-gonic/gin"
)

const refreshCookieName = "grok2api_user_refresh"

type Handler struct {
	service       *userauthapp.Service
	secureCookies bool
}

func NewHandler(service *userauthapp.Service, secureCookies bool) *Handler {
	return &Handler{service: service, secureCookies: secureCookies}
}

func (h *Handler) RegisterPublic(router *gin.RouterGroup) {
	router.POST("/auth/register", h.register)
	router.POST("/auth/login", h.login)
	router.POST("/auth/refresh", h.refresh)
	router.POST("/auth/logout", h.logout)
}

func (h *Handler) RegisterAuthenticated(router *gin.RouterGroup) {
	router.GET("/me", h.me)
	router.PUT("/me/password", h.changePassword)
}

type loginRequest struct {
	Username string `json:"username" binding:"required"`
	Password string `json:"password" binding:"required"`
}

type registerRequest struct {
	Username string `json:"username" binding:"required"`
	Password string `json:"password" binding:"required"`
}

type refreshRequest struct {
	RefreshToken string `json:"refreshToken"`
}

type changePasswordRequest struct {
	CurrentPassword string `json:"currentPassword" binding:"required"`
	NewPassword     string `json:"newPassword" binding:"required"`
}

type tokenResponse struct {
	AccessToken           string `json:"accessToken"`
	AccessTokenExpiresAt  string `json:"accessTokenExpiresAt"`
	RefreshTokenExpiresAt string `json:"refreshTokenExpiresAt"`
}

type userResponse struct {
	ID          uint64 `json:"id,string"`
	Username    string `json:"username"`
	DisplayName string `json:"displayName"`
	ClientKeyID uint64 `json:"clientKeyId,string"`
}

func (h *Handler) register(c *gin.Context) {
	var request registerRequest
	if c.ShouldBindJSON(&request) != nil {
		response.Error(c, http.StatusBadRequest, "invalidRequest", "请求参数无效")
		return
	}
	user, tokens, err := h.service.Register(c.Request.Context(), request.Username, request.Password, remoteAddress(c.Request))
	switch {
	case errors.Is(err, userauthapp.ErrRegistrationRateLimited):
		response.Error(c, http.StatusTooManyRequests, "registrationRateLimited", "注册尝试过于频繁，请稍后重试")
		return
	case errors.Is(err, userauthapp.ErrInvalidRegistration):
		response.Error(c, http.StatusBadRequest, "invalidRegistration", "用户名必须为 10 到 100 位英文字母、数字或下划线")
		return
	case errors.Is(err, userauthapp.ErrInvalidPassword):
		response.Error(c, http.StatusBadRequest, "invalidRegistrationPassword", "密码长度必须在 8 到 128 个字符之间")
		return
	case errors.Is(err, userauthapp.ErrRegistrationConflict):
		response.Error(c, http.StatusConflict, "usernameAlreadyExists", "用户名已存在")
		return
	case errors.Is(err, userauthapp.ErrRuntimeUnavailable):
		response.Error(c, http.StatusServiceUnavailable, "authRuntimeUnavailable", "用户注册服务暂不可用")
		return
	case err != nil:
		response.Error(c, http.StatusInternalServerError, "registrationFailed", "注册失败")
		return
	}
	h.setRefreshCookie(c, tokens)
	response.Success(c, http.StatusCreated, gin.H{"user": newUserResponse(user), "tokens": newTokenResponse(tokens)})
}

func (h *Handler) login(c *gin.Context) {
	var request loginRequest
	if c.ShouldBindJSON(&request) != nil {
		response.Error(c, http.StatusBadRequest, "invalidRequest", "请求参数无效")
		return
	}
	user, tokens, err := h.service.Login(c.Request.Context(), request.Username, request.Password, remoteAddress(c.Request))
	switch {
	case errors.Is(err, userauthapp.ErrLoginRateLimited):
		response.Error(c, http.StatusTooManyRequests, "loginRateLimited", "登录尝试过于频繁，请稍后重试")
		return
	case errors.Is(err, userauthapp.ErrRuntimeUnavailable):
		response.Error(c, http.StatusServiceUnavailable, "authRuntimeUnavailable", "用户认证服务暂不可用")
		return
	case errors.Is(err, userauthapp.ErrUserDisabled):
		response.Error(c, http.StatusForbidden, "userDisabled", "用户已被禁用")
		return
	case err != nil:
		response.Error(c, http.StatusUnauthorized, "invalidCredentials", "用户名或密码错误")
		return
	}
	h.setRefreshCookie(c, tokens)
	response.Success(c, http.StatusOK, gin.H{"user": newUserResponse(user), "tokens": newTokenResponse(tokens)})
}

func (h *Handler) refresh(c *gin.Context) {
	var request refreshRequest
	if err := c.ShouldBindJSON(&request); err != nil && !errors.Is(err, io.EOF) {
		response.Error(c, http.StatusBadRequest, "invalidRequest", "请求参数无效")
		return
	}
	if request.RefreshToken == "" {
		request.RefreshToken, _ = c.Cookie(refreshCookieName)
	}
	if request.RefreshToken == "" {
		response.Error(c, http.StatusUnauthorized, "invalidRefreshToken", "刷新会话无效")
		return
	}
	tokens, err := h.service.Refresh(c.Request.Context(), request.RefreshToken)
	if err != nil {
		if errors.Is(err, userauthapp.ErrRuntimeUnavailable) {
			response.Error(c, http.StatusServiceUnavailable, "authRuntimeUnavailable", "用户认证服务暂不可用")
			return
		}
		response.Error(c, http.StatusUnauthorized, "invalidRefreshToken", "刷新会话无效")
		return
	}
	h.setRefreshCookie(c, tokens)
	response.Success(c, http.StatusOK, newTokenResponse(tokens))
}

func (h *Handler) logout(c *gin.Context) {
	var request refreshRequest
	if err := c.ShouldBindJSON(&request); err != nil && !errors.Is(err, io.EOF) {
		response.Error(c, http.StatusBadRequest, "invalidRequest", "请求参数无效")
		return
	}
	if request.RefreshToken == "" {
		request.RefreshToken, _ = c.Cookie(refreshCookieName)
	}
	if err := h.service.Logout(c.Request.Context(), request.RefreshToken); err != nil {
		response.Error(c, http.StatusServiceUnavailable, "authRuntimeUnavailable", "用户认证服务暂不可用")
		return
	}
	c.SetSameSite(http.SameSiteStrictMode)
	c.SetCookie(refreshCookieName, "", -1, "/api/user/v1/auth", "", h.secureCookies || c.Request.TLS != nil, true)
	response.Success(c, http.StatusOK, gin.H{"loggedOut": true})
}

func (h *Handler) me(c *gin.Context) {
	value, ok := c.Get(middleware.UserKey)
	user, valid := value.(billinguserdomain.User)
	if !ok || !valid {
		response.Error(c, http.StatusUnauthorized, "userUnauthorized", "用户登录已失效")
		return
	}
	response.Success(c, http.StatusOK, newUserResponse(user))
}

func (h *Handler) changePassword(c *gin.Context) {
	var request changePasswordRequest
	if c.ShouldBindJSON(&request) != nil {
		response.Error(c, http.StatusBadRequest, "invalidRequest", "请求参数无效")
		return
	}
	value, ok := c.Get(middleware.UserKey)
	user, valid := value.(billinguserdomain.User)
	if !ok || !valid {
		response.Error(c, http.StatusUnauthorized, "userUnauthorized", "用户登录已失效")
		return
	}
	if err := h.service.ChangePassword(c.Request.Context(), user.ID, request.CurrentPassword, request.NewPassword); err != nil {
		if errors.Is(err, userauthapp.ErrInvalidCredentials) || errors.Is(err, userauthapp.ErrInvalidPassword) {
			response.Error(c, http.StatusBadRequest, "passwordChangeFailed", err.Error())
			return
		}
		response.Error(c, http.StatusInternalServerError, "passwordChangeFailed", "修改用户密码失败")
		return
	}
	response.Success(c, http.StatusOK, gin.H{"passwordChanged": true})
}

func remoteAddress(request *http.Request) string {
	value := strings.TrimSpace(request.RemoteAddr)
	host, _, err := net.SplitHostPort(value)
	if err == nil && host != "" {
		return host
	}
	return value
}

func newUserResponse(value billinguserdomain.User) userResponse {
	return userResponse{ID: value.ID, Username: value.Username, DisplayName: value.DisplayName, ClientKeyID: value.ClientKeyID}
}

func newTokenResponse(value userauthapp.Tokens) tokenResponse {
	return tokenResponse{AccessToken: value.AccessToken, AccessTokenExpiresAt: value.AccessTokenExpiresAt.Format(time.RFC3339), RefreshTokenExpiresAt: value.RefreshTokenExpiresAt.Format(time.RFC3339)}
}

func (h *Handler) setRefreshCookie(c *gin.Context, value userauthapp.Tokens) {
	maxAge := int(time.Until(value.RefreshTokenExpiresAt).Seconds())
	if maxAge < 0 {
		maxAge = 0
	}
	c.SetSameSite(http.SameSiteStrictMode)
	c.SetCookie(refreshCookieName, value.RefreshToken, maxAge, "/api/user/v1/auth", "", h.secureCookies || c.Request.TLS != nil, true)
}
