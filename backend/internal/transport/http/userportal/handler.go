package userportal

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	billinguserapp "github.com/chenyme/grok2api/backend/internal/application/billinguser"
	clientkeyapp "github.com/chenyme/grok2api/backend/internal/application/clientkey"
	modelapp "github.com/chenyme/grok2api/backend/internal/application/model"
	settingsapp "github.com/chenyme/grok2api/backend/internal/application/settings"
	"github.com/chenyme/grok2api/backend/internal/domain/billinguser"
	"github.com/chenyme/grok2api/backend/internal/domain/clientkey"
	modeldomain "github.com/chenyme/grok2api/backend/internal/domain/model"
	"github.com/chenyme/grok2api/backend/internal/repository"
	"github.com/chenyme/grok2api/backend/internal/shared/response"
	"github.com/chenyme/grok2api/backend/internal/transport/http/middleware"
	"github.com/gin-gonic/gin"
)

type Handler struct {
	clientKeys       *clientkeyapp.Service
	models           *modelapp.Service
	billingUsers     *billinguserapp.Service
	publicAPIBaseURL func() string
	creativeFeatures func() settingsapp.CreativeFeatures
}

func NewHandler(clientKeys *clientkeyapp.Service, models *modelapp.Service, billingUsers *billinguserapp.Service, publicAPIBaseURL func() string, creativeFeatureProviders ...func() settingsapp.CreativeFeatures) *Handler {
	if publicAPIBaseURL == nil {
		publicAPIBaseURL = func() string { return "" }
	}
	creativeFeatures := defaultCreativeFeatures
	if len(creativeFeatureProviders) > 0 && creativeFeatureProviders[0] != nil {
		creativeFeatures = creativeFeatureProviders[0]
	}
	return &Handler{clientKeys: clientKeys, models: models, billingUsers: billingUsers, publicAPIBaseURL: publicAPIBaseURL, creativeFeatures: creativeFeatures}
}

func defaultCreativeFeatures() settingsapp.CreativeFeatures {
	return settingsapp.CreativeFeatures{ChatEnabled: true, ImageEnabled: true, VideoEnabled: true}
}

func (h *Handler) Register(router *gin.RouterGroup) {
	router.GET("/client-keys", h.clientKey)
	router.GET("/client-keys/:id/secret", h.clientKeySecret)
	router.GET("/models", h.listModels)
	router.GET("/system", h.system)
	router.GET("/wallet", h.wallet)
	router.POST("/wallet/payments", h.createPayment)
}

func currentUser(c *gin.Context) (billinguser.User, bool) {
	value, ok := c.Get(middleware.UserKey)
	user, valid := value.(billinguser.User)
	return user, ok && valid
}

type keyResponse struct {
	ID                   uint64     `json:"id,string"`
	Name                 string     `json:"name"`
	Prefix               string     `json:"prefix"`
	Enabled              bool       `json:"enabled"`
	ExpiresAt            *time.Time `json:"expiresAt,omitempty"`
	RPMLimit             int        `json:"rpmLimit"`
	MaxConcurrent        int        `json:"maxConcurrent"`
	BillingLimitUSDTicks int64      `json:"billingLimitUsdTicks"`
	BilledUsageUSDTicks  int64      `json:"billedUsageUsdTicks"`
	AllowModelAliases    bool       `json:"allowModelAliases"`
	AllowedModelIDs      []string   `json:"allowedModelIds"`
	ProviderScope        []string   `json:"providerScope"`
	TierScope            []string   `json:"tierScope"`
	LastUsedAt           *time.Time `json:"lastUsedAt,omitempty"`
}

func (h *Handler) clientKey(c *gin.Context) {
	user, ok := currentUser(c)
	if !ok {
		response.Error(c, http.StatusUnauthorized, "userUnauthorized", "用户登录已失效")
		return
	}
	value, err := h.clientKeys.Get(c.Request.Context(), user.ClientKeyID)
	if err != nil {
		response.Error(c, http.StatusInternalServerError, "clientKeyListFailed", "读取用户密钥失败")
		return
	}
	response.Success(c, http.StatusOK, gin.H{"items": []keyResponse{newKeyResponse(value)}, "page": 1, "pageSize": 20, "total": 1})
}

func (h *Handler) clientKeySecret(c *gin.Context) {
	user, ok := currentUser(c)
	if !ok {
		response.Error(c, http.StatusUnauthorized, "userUnauthorized", "用户登录已失效")
		return
	}
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || id != user.ClientKeyID {
		response.Error(c, http.StatusNotFound, "clientKeyNotFound", "客户端密钥不存在")
		return
	}
	secret, err := h.clientKeys.RevealSecret(c.Request.Context(), id)
	if errors.Is(err, clientkeyapp.ErrSecretUnavailable) {
		response.Error(c, http.StatusConflict, "clientKeySecretUnavailable", err.Error())
		return
	}
	if err != nil {
		response.Error(c, http.StatusInternalServerError, "clientKeySecretReadFailed", "读取用户密钥失败")
		return
	}
	c.Header("Cache-Control", "no-store")
	c.Header("Pragma", "no-cache")
	response.Success(c, http.StatusOK, gin.H{"secret": secret})
}

func newKeyResponse(value clientkey.Key) keyResponse {
	ids := make([]string, 0, len(value.AllowedModels))
	for _, id := range value.AllowedModels {
		ids = append(ids, strconv.FormatUint(id, 10))
	}
	return keyResponse{ID: value.ID, Name: value.Name, Prefix: value.Prefix, Enabled: value.Enabled, ExpiresAt: value.ExpiresAt, RPMLimit: value.RPMLimit, MaxConcurrent: value.MaxConcurrent, BillingLimitUSDTicks: value.BillingLimitUSDTicks, BilledUsageUSDTicks: value.BilledUsageUSDTicks, AllowModelAliases: value.AllowModelAliases, AllowedModelIDs: ids, ProviderScope: value.ProviderScope.Values(), TierScope: value.TierScope.Values(), LastUsedAt: value.LastUsedAt}
}

type modelResponse struct {
	ID                uint64     `json:"id,string"`
	PublicID          string     `json:"publicId"`
	Provider          string     `json:"provider"`
	UpstreamModel     string     `json:"upstreamModel"`
	Capability        string     `json:"capability"`
	Enabled           bool       `json:"enabled"`
	Origin            string     `json:"origin"`
	AccountIDs        []string   `json:"accountIds"`
	BindingMode       bool       `json:"bindingMode"`
	SupportedAccounts int        `json:"supportedAccounts"`
	SyncedAccounts    int        `json:"syncedAccounts"`
	TotalAccounts     int        `json:"totalAccounts"`
	CapabilityKnown   bool       `json:"capabilityKnown"`
	Available         bool       `json:"available"`
	LastSyncedAt      *time.Time `json:"lastSyncedAt,omitempty"`
}

func (h *Handler) listModels(c *gin.Context) {
	user, ok := currentUser(c)
	if !ok {
		response.Error(c, http.StatusUnauthorized, "userUnauthorized", "用户登录已失效")
		return
	}
	key, err := h.clientKeys.Get(c.Request.Context(), user.ClientKeyID)
	if err != nil {
		response.Error(c, http.StatusInternalServerError, "modelListFailed", "读取可用模型失败")
		return
	}
	values, err := h.models.ListEnabledForClientKey(c.Request.Context(), key)
	if err != nil {
		response.Error(c, http.StatusInternalServerError, "modelListFailed", "读取可用模型失败")
		return
	}
	search := strings.ToLower(strings.TrimSpace(c.Query("search")))
	filtered := make([]modeldomain.Route, 0, len(values))
	for _, value := range values {
		if !h.clientKeys.CanUseModel(key, value.ID) {
			continue
		}
		if search != "" && !strings.Contains(strings.ToLower(modeldomain.ExternalPublicID(value.Provider, value.PublicID)), search) {
			continue
		}
		filtered = append(filtered, value)
	}
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	pageSize, _ := strconv.Atoi(c.DefaultQuery("pageSize", "20"))
	page, pageSize = repository.NormalizePage(page, pageSize, repository.DefaultPageSize)
	start := (page - 1) * pageSize
	if start > len(filtered) {
		start = len(filtered)
	}
	end := min(start+pageSize, len(filtered))
	items := make([]modelResponse, 0, end-start)
	for _, value := range filtered[start:end] {
		items = append(items, newUserModelResponse(value))
	}
	response.Success(c, http.StatusOK, gin.H{"items": items, "page": page, "pageSize": pageSize, "total": len(filtered)})
}

func newUserModelResponse(value modeldomain.Route) modelResponse {
	manualBinding := len(value.BoundAccountIDs) > 0
	capabilityKnown := manualBinding || value.SyncedAccounts > 0
	available := value.TotalAccounts > 0 && (value.SupportedAccounts > 0 || (!manualBinding && value.SyncedAccounts < value.TotalAccounts))
	return modelResponse{
		ID: value.ID, PublicID: modeldomain.ExternalPublicID(value.Provider, value.PublicID), Provider: string(value.Provider),
		UpstreamModel: "", Capability: string(value.Capability), Enabled: value.Enabled, Origin: string(value.Origin),
		AccountIDs: []string{}, BindingMode: false, SupportedAccounts: 0, SyncedAccounts: 0, TotalAccounts: 0,
		CapabilityKnown: capabilityKnown, Available: available,
	}
}

func (h *Handler) system(c *gin.Context) {
	response.Success(c, http.StatusOK, gin.H{
		"publicApiBaseURL": strings.TrimRight(strings.TrimSpace(h.publicAPIBaseURL()), "/"),
		"creativeFeatures": h.creativeFeatures(),
	})
}

type rechargeResponse struct {
	ID                 uint64     `json:"id,string"`
	TradeNo            string     `json:"tradeNo"`
	CreditUSDTicks     int64      `json:"creditUsdTicks"`
	PaymentAmountMinor int64      `json:"paymentAmountMinor"`
	Currency           string     `json:"currency"`
	PaymentProvider    string     `json:"paymentProvider"`
	PaymentMethod      string     `json:"paymentMethod"`
	ProviderTradeNo    string     `json:"providerTradeNo,omitempty"`
	Status             string     `json:"status"`
	CreatedAt          time.Time  `json:"createdAt"`
	CompletedAt        *time.Time `json:"completedAt,omitempty"`
}

type paymentMethodResponse struct {
	Name string `json:"name"`
	Type string `json:"type"`
}

type paymentConfigResponse struct {
	Enabled          bool                    `json:"enabled"`
	Currency         string                  `json:"currency"`
	UnitPriceMinor   int64                   `json:"unitPriceMinor"`
	MinTopUpUSDTicks int64                   `json:"minTopUpUsdTicks"`
	Methods          []paymentMethodResponse `json:"methods"`
}

type walletResponse struct {
	CreditUSDTicks        int64                 `json:"creditUsdTicks"`
	BilledUsageUSDTicks   int64                 `json:"billedUsageUsdTicks"`
	ReservedUsageUSDTicks int64                 `json:"reservedUsageUsdTicks"`
	RemainingUSDTicks     int64                 `json:"remainingUsdTicks"`
	Recharges             []rechargeResponse    `json:"recharges"`
	Payment               paymentConfigResponse `json:"payment"`
}

func (h *Handler) wallet(c *gin.Context) {
	user, ok := currentUser(c)
	if !ok {
		response.Error(c, http.StatusUnauthorized, "userUnauthorized", "用户登录已失效")
		return
	}
	value, err := h.billingUsers.Wallet(c.Request.Context(), user.ID)
	if err != nil {
		response.Error(c, http.StatusInternalServerError, "walletReadFailed", "读取钱包失败")
		return
	}
	recharges := make([]rechargeResponse, 0, len(value.Recharges))
	for _, order := range value.Recharges {
		recharges = append(recharges, newRechargeResponse(order))
	}
	methods := make([]paymentMethodResponse, 0, len(value.Payment.Methods))
	for _, method := range value.Payment.Methods {
		methods = append(methods, paymentMethodResponse{Name: method.Name, Type: method.Type})
	}
	c.Header("Cache-Control", "no-store")
	c.Header("Pragma", "no-cache")
	response.Success(c, http.StatusOK, walletResponse{
		CreditUSDTicks: value.View.User.CreditUSDTicks, BilledUsageUSDTicks: value.View.Billing.BilledUsageUSDTicks,
		ReservedUsageUSDTicks: value.View.Billing.ReservedUsageUSDTicks,
		RemainingUSDTicks:     value.View.Billing.RemainingUSDTicks(value.View.User.CreditUSDTicks), Recharges: recharges,
		Payment: paymentConfigResponse{
			Enabled: value.Payment.Enabled, Currency: value.Payment.Currency, UnitPriceMinor: value.Payment.UnitPriceMinor,
			MinTopUpUSDTicks: value.Payment.MinTopUpUSDTicks, Methods: methods,
		},
	})
}

type createPaymentRequest struct {
	AmountUSDTicks int64  `json:"amountUsdTicks" binding:"required"`
	Method         string `json:"method" binding:"required"`
}

func (h *Handler) createPayment(c *gin.Context) {
	user, ok := currentUser(c)
	if !ok {
		response.Error(c, http.StatusUnauthorized, "userUnauthorized", "用户登录已失效")
		return
	}
	var request createPaymentRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		response.Error(c, http.StatusBadRequest, "invalidRequest", "支付参数无效")
		return
	}
	created, err := h.billingUsers.CreatePayment(c.Request.Context(), user.ID, request.AmountUSDTicks, request.Method)
	switch {
	case errors.Is(err, billinguserapp.ErrInvalidInput):
		response.Error(c, http.StatusBadRequest, "rechargeInvalid", err.Error())
		return
	case errors.Is(err, billinguserapp.ErrRechargeLimit):
		response.Error(c, http.StatusConflict, "rechargeLimit", err.Error())
		return
	case errors.Is(err, billinguserapp.ErrRechargeUnavailable):
		response.Error(c, http.StatusServiceUnavailable, "rechargeUnavailable", err.Error())
		return
	case err != nil:
		response.Error(c, http.StatusInternalServerError, "rechargeCreateFailed", "创建支付订单失败")
		return
	}
	c.Header("Cache-Control", "no-store")
	response.Success(c, http.StatusCreated, gin.H{
		"order": newRechargeResponse(created.Order), "gatewayUrl": created.GatewayURL, "form": created.Form,
	})
}

func newRechargeResponse(value billinguser.RechargeOrder) rechargeResponse {
	return rechargeResponse{
		ID: value.ID, TradeNo: value.TradeNo, CreditUSDTicks: value.CreditUSDTicks,
		PaymentAmountMinor: value.PaymentAmountMinor, Currency: value.Currency,
		PaymentProvider: value.PaymentProvider, PaymentMethod: value.PaymentMethod,
		ProviderTradeNo: value.ProviderTradeNo, Status: string(value.Status),
		CreatedAt: value.CreatedAt, CompletedAt: value.CompletedAt,
	}
}
