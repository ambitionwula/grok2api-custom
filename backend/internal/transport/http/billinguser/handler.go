package billinguser

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	billinguserapp "github.com/chenyme/grok2api/backend/internal/application/billinguser"
	clientkeyapp "github.com/chenyme/grok2api/backend/internal/application/clientkey"
	billinguserdomain "github.com/chenyme/grok2api/backend/internal/domain/billinguser"
	"github.com/chenyme/grok2api/backend/internal/repository"
	"github.com/chenyme/grok2api/backend/internal/shared/response"
	"github.com/gin-gonic/gin"
)

type Handler struct{ service *billinguserapp.Service }

func NewHandler(service *billinguserapp.Service) *Handler { return &Handler{service: service} }

func (h *Handler) Register(router *gin.RouterGroup) {
	router.GET("/users", h.list)
	router.POST("/users", h.create)
	router.PATCH("/users/:id", h.update)
	router.POST("/users/:id/balance", h.adjustBalance)
	router.GET("/users/:id/secret", h.revealSecret)
	router.DELETE("/users/:id", h.delete)
	router.GET("/recharge-orders", h.listRecharges)
	router.POST("/recharge-orders/:id/complete", h.completeRecharge)
}

type createRequest struct {
	Username               string `json:"username" binding:"required"`
	DisplayName            string `json:"displayName"`
	Remark                 string `json:"remark"`
	Password               string `json:"password" binding:"required"`
	Enabled                *bool  `json:"enabled"`
	InitialBalanceUSDTicks int64  `json:"initialBalanceUsdTicks"`
	RPMLimit               int    `json:"rpmLimit"`
	MaxConcurrent          int    `json:"maxConcurrent"`
}

type updateRequest struct {
	DisplayName *string `json:"displayName"`
	Remark      *string `json:"remark"`
	Password    *string `json:"password"`
	Enabled     *bool   `json:"enabled"`
}

type balanceRequest struct {
	DeltaUSDTicks int64 `json:"deltaUsdTicks"`
}

type userResponse struct {
	ID                    uint64     `json:"id,string"`
	Username              string     `json:"username"`
	DisplayName           string     `json:"displayName"`
	Remark                string     `json:"remark"`
	Enabled               bool       `json:"enabled"`
	ClientKeyID           uint64     `json:"clientKeyId,string"`
	ClientKeyPrefix       string     `json:"clientKeyPrefix"`
	CreditUSDTicks        int64      `json:"creditUsdTicks"`
	BilledUsageUSDTicks   int64      `json:"billedUsageUsdTicks"`
	ReservedUsageUSDTicks int64      `json:"reservedUsageUsdTicks"`
	RemainingUSDTicks     int64      `json:"remainingUsdTicks"`
	LastUsedAt            *time.Time `json:"lastUsedAt,omitempty"`
	CreatedAt             time.Time  `json:"createdAt"`
	UpdatedAt             time.Time  `json:"updatedAt"`
}

type rechargeResponse struct {
	ID                 uint64     `json:"id,string"`
	UserID             uint64     `json:"userId,string"`
	Username           string     `json:"username"`
	UserDisplayName    string     `json:"userDisplayName"`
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

func (h *Handler) list(c *gin.Context) {
	page, pageSize := pagination(c)
	values, total, err := h.service.List(c.Request.Context(), page, pageSize, c.Query("search"), billinguserapp.ListFilter{
		Status: c.Query("status"), Sort: repository.SortQuery{Field: c.Query("sortBy"), Direction: repository.SortDirection(c.Query("sortOrder"))},
	})
	if err != nil {
		h.writeError(c, "userListFailed", err)
		return
	}
	items := make([]userResponse, 0, len(values))
	for _, value := range values {
		items = append(items, newUserResponse(value))
	}
	response.Success(c, http.StatusOK, gin.H{"items": items, "page": page, "pageSize": pageSize, "total": total})
}

func (h *Handler) create(c *gin.Context) {
	var request createRequest
	if c.ShouldBindJSON(&request) != nil {
		response.Error(c, http.StatusBadRequest, "invalidRequest", "请求参数无效")
		return
	}
	enabled := true
	if request.Enabled != nil {
		enabled = *request.Enabled
	}
	created, err := h.service.Create(c.Request.Context(), billinguserapp.CreateInput{
		Username: request.Username, DisplayName: request.DisplayName, Remark: request.Remark, Password: request.Password, Enabled: enabled,
		InitialCreditUSDTicks: request.InitialBalanceUSDTicks, RPMLimit: request.RPMLimit, MaxConcurrent: request.MaxConcurrent,
	})
	if err != nil {
		h.writeError(c, "userCreateFailed", err)
		return
	}
	c.Header("Cache-Control", "no-store")
	response.Success(c, http.StatusCreated, gin.H{"user": newUserResponse(created.View), "secret": created.Secret})
}

func (h *Handler) update(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	var request updateRequest
	if c.ShouldBindJSON(&request) != nil {
		response.Error(c, http.StatusBadRequest, "invalidRequest", "请求参数无效")
		return
	}
	value, err := h.service.Update(c.Request.Context(), id, billinguserapp.UpdateInput{DisplayName: request.DisplayName, Remark: request.Remark, Password: request.Password, Enabled: request.Enabled})
	if err != nil {
		h.writeError(c, "userUpdateFailed", err)
		return
	}
	response.Success(c, http.StatusOK, newUserResponse(value))
}

func (h *Handler) adjustBalance(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	var request balanceRequest
	if c.ShouldBindJSON(&request) != nil {
		response.Error(c, http.StatusBadRequest, "invalidRequest", "请求参数无效")
		return
	}
	value, err := h.service.AdjustCredit(c.Request.Context(), id, request.DeltaUSDTicks)
	if err != nil {
		h.writeError(c, "userBalanceUpdateFailed", err)
		return
	}
	response.Success(c, http.StatusOK, newUserResponse(value))
}

func (h *Handler) revealSecret(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	secret, err := h.service.RevealSecret(c.Request.Context(), id)
	if err != nil {
		h.writeError(c, "userSecretReadFailed", err)
		return
	}
	c.Header("Cache-Control", "no-store")
	c.Header("Pragma", "no-cache")
	response.Success(c, http.StatusOK, gin.H{"secret": secret})
}

func (h *Handler) delete(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	if err := h.service.Delete(c.Request.Context(), id); err != nil {
		h.writeError(c, "userDeleteFailed", err)
		return
	}
	response.Success(c, http.StatusOK, gin.H{"deleted": true})
}

func (h *Handler) listRecharges(c *gin.Context) {
	page, pageSize := pagination(c)
	values, total, err := h.service.ListRechargeOrders(c.Request.Context(), page, pageSize, c.Query("search"), billinguserapp.RechargeListFilter{
		Status: c.Query("status"), Sort: repository.SortQuery{Field: c.Query("sortBy"), Direction: repository.SortDirection(c.Query("sortOrder"))},
	})
	if err != nil {
		h.writeError(c, "rechargeListFailed", err)
		return
	}
	items := make([]rechargeResponse, 0, len(values))
	for _, value := range values {
		items = append(items, newRechargeResponse(value))
	}
	response.Success(c, http.StatusOK, gin.H{"items": items, "page": page, "pageSize": pageSize, "total": total})
}

func (h *Handler) completeRecharge(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	value, err := h.service.CompleteRechargeOrder(c.Request.Context(), id)
	if err != nil {
		h.writeError(c, "rechargeResolveFailed", err)
		return
	}
	response.Success(c, http.StatusOK, newRechargeResponse(value))
}

func (h *Handler) writeError(c *gin.Context, code string, err error) {
	switch {
	case errors.Is(err, billinguserapp.ErrInvalidInput), errors.Is(err, billinguserapp.ErrCreditLimit):
		response.Error(c, http.StatusBadRequest, code, err.Error())
	case errors.Is(err, billinguserapp.ErrNotFound):
		response.Error(c, http.StatusNotFound, "userNotFound", err.Error())
	case errors.Is(err, billinguserapp.ErrConflict), errors.Is(err, billinguserapp.ErrRechargeState), errors.Is(err, billinguserapp.ErrRechargeLimit):
		response.Error(c, http.StatusConflict, "userConflict", err.Error())
	case errors.Is(err, clientkeyapp.ErrSecretUnavailable):
		response.Error(c, http.StatusConflict, "userSecretUnavailable", err.Error())
	default:
		response.Error(c, http.StatusInternalServerError, code, "用户操作失败")
	}
}

func newUserResponse(value billinguserapp.View) userResponse {
	return userResponse{
		ID: value.User.ID, Username: value.User.Username, DisplayName: value.User.DisplayName, Remark: value.User.Remark, Enabled: value.User.Enabled,
		ClientKeyID: value.User.ClientKeyID, ClientKeyPrefix: value.Billing.Prefix, CreditUSDTicks: value.User.CreditUSDTicks,
		BilledUsageUSDTicks: value.Billing.BilledUsageUSDTicks, ReservedUsageUSDTicks: value.Billing.ReservedUsageUSDTicks,
		RemainingUSDTicks: value.Billing.RemainingUSDTicks(value.User.CreditUSDTicks), LastUsedAt: value.Billing.LastUsedAt,
		CreatedAt: value.User.CreatedAt, UpdatedAt: value.User.UpdatedAt,
	}
}

func newRechargeResponse(value billinguserdomain.RechargeOrder) rechargeResponse {
	return rechargeResponse{
		ID: value.ID, UserID: value.UserID, Username: value.Username, UserDisplayName: value.UserDisplayName,
		TradeNo: value.TradeNo, CreditUSDTicks: value.CreditUSDTicks, PaymentAmountMinor: value.PaymentAmountMinor,
		Currency: value.Currency, PaymentProvider: value.PaymentProvider, PaymentMethod: value.PaymentMethod,
		ProviderTradeNo: value.ProviderTradeNo, Status: string(value.Status), CreatedAt: value.CreatedAt, CompletedAt: value.CompletedAt,
	}
}

func pagination(c *gin.Context) (int, int) {
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	pageSize, _ := strconv.Atoi(c.DefaultQuery("pageSize", "20"))
	return repository.NormalizePage(page, pageSize, repository.DefaultPageSize)
}

func pathID(c *gin.Context) (uint64, bool) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || id == 0 {
		response.Error(c, http.StatusBadRequest, "invalidId", "ID 无效")
		return 0, false
	}
	return id, true
}
