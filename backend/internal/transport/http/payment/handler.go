package payment

import (
	"errors"
	"net/http"

	billinguserapp "github.com/chenyme/grok2api/backend/internal/application/billinguser"
	"github.com/gin-gonic/gin"
)

type Handler struct {
	service *billinguserapp.Service
}

func NewHandler(service *billinguserapp.Service) *Handler {
	return &Handler{service: service}
}

func (h *Handler) Register(router *gin.Engine) {
	router.GET("/api/payment/epay/notify", h.epayNotify)
	router.POST("/api/payment/epay/notify", h.epayNotify)
}

func (h *Handler) epayNotify(c *gin.Context) {
	if err := c.Request.ParseForm(); err != nil {
		c.String(http.StatusBadRequest, "fail")
		return
	}
	values := make(map[string]string, len(c.Request.Form))
	for key, items := range c.Request.Form {
		if len(items) > 0 {
			values[key] = items[0]
		}
	}
	if err := h.service.HandleEPayNotify(c.Request.Context(), values); err != nil {
		if errors.Is(err, billinguserapp.ErrPaymentNotify) || errors.Is(err, billinguserapp.ErrRechargeUnavailable) {
			c.String(http.StatusBadRequest, "fail")
			return
		}
		c.String(http.StatusInternalServerError, "fail")
		return
	}
	c.String(http.StatusOK, "success")
}
