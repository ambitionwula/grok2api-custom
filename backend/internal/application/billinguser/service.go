package billinguser

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"net/url"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	clientkeyapp "github.com/chenyme/grok2api/backend/internal/application/clientkey"
	billinguserdomain "github.com/chenyme/grok2api/backend/internal/domain/billinguser"
	clientkeydomain "github.com/chenyme/grok2api/backend/internal/domain/clientkey"
	"github.com/chenyme/grok2api/backend/internal/infra/security"
	"github.com/chenyme/grok2api/backend/internal/pkg/epay"
	"github.com/chenyme/grok2api/backend/internal/repository"
)

var (
	ErrInvalidInput        = errors.New("用户参数无效")
	ErrNotFound            = errors.New("用户不存在")
	ErrConflict            = errors.New("用户名已存在")
	ErrCreditLimit         = errors.New("余额调整超出允许范围")
	ErrRechargeLimit       = errors.New("待支付充值订单已达到上限")
	ErrRechargeState       = errors.New("充值订单状态不允许当前操作")
	ErrRechargeUnavailable = errors.New("在线充值服务暂不可用")
	ErrPaymentNotify       = errors.New("支付回调校验失败")
)

const (
	MaxRechargeUSDTicks int64 = 1_000_000_000_000_000
	usdTicksPerUSD      int64 = 10_000_000_000
	minimumUSDStepTicks int64 = 100_000_000
)

type CreateInput struct {
	Username              string
	DisplayName           string
	Remark                string
	Password              string
	Enabled               bool
	InitialCreditUSDTicks int64
	RPMLimit              int
	MaxConcurrent         int
}

type UpdateInput struct {
	DisplayName *string
	Remark      *string
	Password    *string
	Enabled     *bool
}

type ListFilter struct {
	Status string
	Sort   repository.SortQuery
}

type RechargeListFilter struct {
	Status string
	Sort   repository.SortQuery
}

type View struct {
	User    billinguserdomain.User
	Billing billinguserdomain.BillingSnapshot
}

type Created struct {
	View   View
	Secret string
}

type Wallet struct {
	View      View
	Recharges []billinguserdomain.RechargeOrder
	Payment   PaymentView
}

type PaymentMethod struct {
	Name string
	Type string
}

type PaymentConfig struct {
	Enabled          bool
	GatewayURL       string
	MerchantID       string
	MerchantKey      string
	CallbackBaseURL  string
	ReturnURL        string
	Currency         string
	UnitPriceMinor   int64
	MinTopUpUSDTicks int64
	Methods          []PaymentMethod
}

type PaymentView struct {
	Enabled          bool
	Currency         string
	UnitPriceMinor   int64
	MinTopUpUSDTicks int64
	Methods          []PaymentMethod
}

type PaymentSubmission struct {
	Order      billinguserdomain.RechargeOrder
	GatewayURL string
	Form       map[string]string
}

type Service struct {
	users      repository.BillingUserRepository
	recharges  repository.BillingRechargeRepository
	clientKeys *clientkeyapp.Service
	paymentMu  sync.RWMutex
	payment    PaymentConfig
}

func NewService(users repository.BillingUserRepository, clientKeys *clientkeyapp.Service, payment ...PaymentConfig) *Service {
	recharges, _ := users.(repository.BillingRechargeRepository)
	var paymentConfig PaymentConfig
	if len(payment) > 0 {
		paymentConfig = payment[0]
	}
	service := &Service{users: users, recharges: recharges, clientKeys: clientKeys}
	service.UpdatePaymentConfig(paymentConfig)
	return service
}

func (s *Service) UpdatePaymentConfig(paymentConfig PaymentConfig) {
	paymentConfig.GatewayURL = strings.TrimSpace(paymentConfig.GatewayURL)
	paymentConfig.MerchantID = strings.TrimSpace(paymentConfig.MerchantID)
	paymentConfig.CallbackBaseURL = strings.TrimRight(strings.TrimSpace(paymentConfig.CallbackBaseURL), "/")
	paymentConfig.ReturnURL = strings.TrimSpace(paymentConfig.ReturnURL)
	paymentConfig.Currency = strings.TrimSpace(paymentConfig.Currency)
	paymentConfig.Methods = append([]PaymentMethod(nil), paymentConfig.Methods...)
	s.paymentMu.Lock()
	s.payment = paymentConfig
	s.paymentMu.Unlock()
}

func (s *Service) UpdatePaymentUnitPrice(unitPriceMinor int64) {
	if unitPriceMinor <= 0 {
		return
	}
	s.paymentMu.Lock()
	s.payment.UnitPriceMinor = unitPriceMinor
	s.paymentMu.Unlock()
}

func (s *Service) paymentConfigSnapshot() PaymentConfig {
	s.paymentMu.RLock()
	value := s.payment
	value.Methods = append([]PaymentMethod(nil), s.payment.Methods...)
	s.paymentMu.RUnlock()
	return value
}

func (s *Service) List(ctx context.Context, page, pageSize int, search string, filter ListFilter) ([]View, int64, error) {
	page, pageSize = repository.NormalizePage(page, pageSize, repository.DefaultPageSize)
	if filter.Status != "" && filter.Status != "active" && filter.Status != "disabled" {
		return nil, 0, invalidInput("status 必须是 active 或 disabled")
	}
	if !repository.IsValidSort(filter.Sort, "username", "credit", "createdAt") {
		return nil, 0, invalidInput("排序参数无效")
	}
	values, total, err := s.users.List(ctx, repository.BillingUserListQuery{
		Page:   repository.PageQuery{Offset: (page - 1) * pageSize, Limit: pageSize, Search: search, Sort: filter.Sort},
		Filter: repository.BillingUserListFilter{Status: filter.Status},
	})
	if err != nil {
		return nil, 0, err
	}
	views := make([]View, 0, len(values))
	for _, value := range values {
		view, err := s.view(ctx, value)
		if err != nil {
			return nil, 0, err
		}
		views = append(views, view)
	}
	return views, total, nil
}

func (s *Service) Create(ctx context.Context, input CreateInput) (Created, error) {
	username := strings.TrimSpace(input.Username)
	displayName := strings.TrimSpace(input.DisplayName)
	remark := strings.TrimSpace(input.Remark)
	if username == "" || len(username) > 100 {
		return Created{}, invalidInput("用户名长度必须在 1 到 100 个字符之间")
	}
	if len(displayName) > 160 {
		return Created{}, invalidInput("显示名称不能超过 160 个字符")
	}
	if utf8.RuneCountInString(remark) > billinguserdomain.MaxRemarkLength {
		return Created{}, invalidInput("备注不能超过 500 个字符")
	}
	if len(input.Password) < 8 || len(input.Password) > 128 {
		return Created{}, invalidInput("密码长度必须在 8 到 128 个字符之间")
	}
	if input.InitialCreditUSDTicks < 0 || input.InitialCreditUSDTicks > billinguserdomain.MaxCreditUSDTicks {
		return Created{}, invalidInput("初始余额超出允许范围")
	}
	passwordHash, err := security.HashPassword(input.Password)
	if err != nil {
		return Created{}, err
	}
	keyCreated, err := s.clientKeys.Create(ctx, clientkeyapp.CreateInput{
		Name: "用户/" + username, Enabled: input.Enabled && input.InitialCreditUSDTicks > 0,
		RPMLimit: input.RPMLimit, MaxConcurrent: input.MaxConcurrent,
		BillingLimitUSDTicks: input.InitialCreditUSDTicks,
		ProviderScope:        clientkeydomain.ProviderScopeAll, TierScope: clientkeydomain.TierScopeAll,
	})
	if err != nil {
		return Created{}, err
	}
	value, err := s.users.Create(ctx, billinguserdomain.User{
		Username: username, DisplayName: displayName, Remark: remark, PasswordHash: passwordHash, Enabled: input.Enabled,
		ClientKeyID: keyCreated.Key.ID, CreditUSDTicks: input.InitialCreditUSDTicks,
	})
	if err != nil {
		_ = s.clientKeys.Delete(ctx, keyCreated.Key.ID)
		return Created{}, mapRepositoryError(err)
	}
	return Created{View: View{User: value, Billing: snapshotFromKey(keyCreated.Key)}, Secret: keyCreated.Secret}, nil
}

func (s *Service) Update(ctx context.Context, id uint64, input UpdateInput) (View, error) {
	value, err := s.users.Get(ctx, id)
	if err != nil {
		return View{}, mapRepositoryError(err)
	}
	if input.DisplayName != nil {
		value.DisplayName = strings.TrimSpace(*input.DisplayName)
		if len(value.DisplayName) > 160 {
			return View{}, invalidInput("显示名称不能超过 160 个字符")
		}
	}
	if input.Remark != nil {
		value.Remark = strings.TrimSpace(*input.Remark)
		if utf8.RuneCountInString(value.Remark) > billinguserdomain.MaxRemarkLength {
			return View{}, invalidInput("备注不能超过 500 个字符")
		}
	}
	if input.Password != nil && *input.Password != "" {
		if len(*input.Password) < 8 || len(*input.Password) > 128 {
			return View{}, invalidInput("密码长度必须在 8 到 128 个字符之间")
		}
		value.PasswordHash, err = security.HashPassword(*input.Password)
		if err != nil {
			return View{}, err
		}
	} else {
		value.PasswordHash = ""
	}
	if input.Password != nil && *input.Password != "" {
		value, err = s.users.UpdateProfileAndRevokeSessions(ctx, value)
	} else {
		value, err = s.users.UpdateProfile(ctx, value)
	}
	if err != nil {
		return View{}, mapRepositoryError(err)
	}
	if input.Enabled != nil && value.Enabled != *input.Enabled {
		value, snapshot, err := s.users.SetEnabled(ctx, id, *input.Enabled)
		if err != nil {
			return View{}, mapRepositoryError(err)
		}
		s.invalidateClientKey(snapshot.ClientKeyID)
		return View{User: value, Billing: snapshot}, nil
	}
	return s.view(ctx, value)
}

func (s *Service) AdjustCredit(ctx context.Context, id uint64, deltaUSDTicks int64) (View, error) {
	if deltaUSDTicks == 0 {
		return View{}, invalidInput("余额调整值不能为零")
	}
	value, snapshot, err := s.users.AdjustCredit(ctx, id, deltaUSDTicks)
	if err != nil {
		return View{}, mapRepositoryError(err)
	}
	s.invalidateClientKey(snapshot.ClientKeyID)
	return View{User: value, Billing: snapshot}, nil
}

func (s *Service) Wallet(ctx context.Context, userID uint64) (Wallet, error) {
	value, err := s.users.Get(ctx, userID)
	if err != nil {
		return Wallet{}, mapRepositoryError(err)
	}
	view, err := s.view(ctx, value)
	if err != nil {
		return Wallet{}, err
	}
	if s.recharges == nil {
		return Wallet{View: view, Recharges: []billinguserdomain.RechargeOrder{}, Payment: s.paymentView()}, nil
	}
	orders, err := s.recharges.ListRechargeOrdersByUser(ctx, userID, 20)
	if err != nil {
		return Wallet{}, err
	}
	return Wallet{View: view, Recharges: orders, Payment: s.paymentView()}, nil
}

func (s *Service) CreatePayment(ctx context.Context, userID uint64, amountUSDTicks int64, method string) (PaymentSubmission, error) {
	paymentConfig := s.paymentConfigSnapshot()
	if !paymentConfig.Enabled || s.recharges == nil {
		return PaymentSubmission{}, ErrRechargeUnavailable
	}
	if amountUSDTicks < paymentConfig.MinTopUpUSDTicks || amountUSDTicks > MaxRechargeUSDTicks || amountUSDTicks%minimumUSDStepTicks != 0 {
		return PaymentSubmission{}, invalidInput("充值金额超出允许范围，且最多支持两位小数")
	}
	method = strings.TrimSpace(method)
	if method == "wxpay" {
		return PaymentSubmission{}, invalidInput("微信支付暂不可用，敬请期待")
	}
	if !supportsPaymentMethod(paymentConfig, method) {
		return PaymentSubmission{}, invalidInput("不支持所选支付方式")
	}
	value, err := s.users.Get(ctx, userID)
	if err != nil {
		return PaymentSubmission{}, mapRepositoryError(err)
	}
	if !value.Enabled {
		return PaymentSubmission{}, invalidInput("当前用户已停用，不能创建充值订单")
	}
	paymentAmountMinor, err := calculatePaymentAmountMinor(amountUSDTicks, paymentConfig.UnitPriceMinor)
	if err != nil {
		return PaymentSubmission{}, invalidInput("充值金额无法换算为实际支付金额")
	}
	tradeNo, err := newTradeNo()
	if err != nil {
		return PaymentSubmission{}, err
	}
	order, err := s.recharges.CreateRechargeOrder(ctx, billinguserdomain.RechargeOrder{
		UserID: userID, TradeNo: tradeNo, CreditUSDTicks: amountUSDTicks,
		PaymentAmountMinor: paymentAmountMinor, Currency: paymentConfig.Currency,
		PaymentProvider: "epay", PaymentMethod: method,
	})
	if errors.Is(err, repository.ErrLimitExceeded) {
		return PaymentSubmission{}, ErrRechargeLimit
	}
	if err != nil {
		return PaymentSubmission{}, err
	}
	return PaymentSubmission{Order: order, GatewayURL: epayPurchaseURL(paymentConfig.GatewayURL), Form: s.paymentForm(paymentConfig, order)}, nil
}

func (s *Service) ListRechargeOrders(ctx context.Context, page, pageSize int, search string, filter RechargeListFilter) ([]billinguserdomain.RechargeOrder, int64, error) {
	if s.recharges == nil {
		return nil, 0, ErrRechargeUnavailable
	}
	if filter.Status != "" && filter.Status != string(billinguserdomain.RechargeStatusPending) && filter.Status != string(billinguserdomain.RechargeStatusSuccess) && filter.Status != string(billinguserdomain.RechargeStatusFailed) {
		return nil, 0, invalidInput("充值状态无效")
	}
	if !repository.IsValidSort(filter.Sort, "amount", "createdAt") {
		return nil, 0, invalidInput("排序参数无效")
	}
	page, pageSize = repository.NormalizePage(page, pageSize, repository.DefaultPageSize)
	return s.recharges.ListRechargeOrders(ctx, repository.BillingRechargeListQuery{
		Page:   repository.PageQuery{Offset: (page - 1) * pageSize, Limit: pageSize, Search: search, Sort: filter.Sort},
		Status: filter.Status,
	})
}

func (s *Service) CompleteRechargeOrder(ctx context.Context, id uint64) (billinguserdomain.RechargeOrder, error) {
	if s.recharges == nil {
		return billinguserdomain.RechargeOrder{}, ErrRechargeUnavailable
	}
	order, snapshot, credited, err := s.recharges.CompleteRechargeOrder(ctx, id, 0, "manual:"+strconv.FormatInt(time.Now().UTC().Unix(), 10))
	if errors.Is(err, repository.ErrConflict) {
		return billinguserdomain.RechargeOrder{}, ErrRechargeState
	}
	if errors.Is(err, repository.ErrNotFound) {
		return billinguserdomain.RechargeOrder{}, ErrNotFound
	}
	if errors.Is(err, repository.ErrLimitExceeded) {
		return billinguserdomain.RechargeOrder{}, ErrCreditLimit
	}
	if err != nil {
		return billinguserdomain.RechargeOrder{}, err
	}
	if credited {
		s.invalidateClientKey(snapshot.ClientKeyID)
	}
	return order, nil
}

func (s *Service) HandleEPayNotify(ctx context.Context, values map[string]string) error {
	paymentConfig := s.paymentConfigSnapshot()
	if !paymentConfig.Enabled || s.recharges == nil {
		return ErrRechargeUnavailable
	}
	if signType := strings.TrimSpace(values["sign_type"]); signType != "" && !strings.EqualFold(signType, "MD5") {
		return ErrPaymentNotify
	}
	if !epay.Verify(values, paymentConfig.MerchantKey) ||
		values["pid"] != paymentConfig.MerchantID ||
		values["trade_status"] != "TRADE_SUCCESS" {
		return ErrPaymentNotify
	}
	tradeNo := strings.TrimSpace(values["out_trade_no"])
	method := strings.TrimSpace(values["type"])
	providerTradeNo := strings.TrimSpace(values["trade_no"])
	if tradeNo == "" || method == "" || providerTradeNo == "" || len(providerTradeNo) > 128 {
		return ErrPaymentNotify
	}
	order, err := s.recharges.GetRechargeOrderByTradeNo(ctx, tradeNo)
	if err != nil {
		return ErrPaymentNotify
	}
	amountMinor, err := parseMoneyMinor(values["money"])
	if err != nil ||
		order.PaymentProvider != "epay" ||
		order.PaymentMethod != method ||
		order.Currency != paymentConfig.Currency ||
		order.PaymentAmountMinor != amountMinor {
		return ErrPaymentNotify
	}
	_, snapshot, credited, err := s.recharges.CompleteRechargeOrder(ctx, order.ID, amountMinor, providerTradeNo)
	if errors.Is(err, repository.ErrConflict) || errors.Is(err, repository.ErrLimitExceeded) || errors.Is(err, repository.ErrNotFound) {
		return ErrPaymentNotify
	}
	if err != nil {
		return err
	}
	if credited {
		s.invalidateClientKey(snapshot.ClientKeyID)
	}
	return nil
}

func (s *Service) paymentView() PaymentView {
	paymentConfig := s.paymentConfigSnapshot()
	return PaymentView{
		Enabled: paymentConfig.Enabled && s.recharges != nil, Currency: paymentConfig.Currency,
		UnitPriceMinor: paymentConfig.UnitPriceMinor, MinTopUpUSDTicks: paymentConfig.MinTopUpUSDTicks, Methods: paymentConfig.Methods,
	}
}

func supportsPaymentMethod(paymentConfig PaymentConfig, method string) bool {
	for _, candidate := range paymentConfig.Methods {
		if candidate.Type == method {
			return true
		}
	}
	return false
}

func (s *Service) paymentForm(paymentConfig PaymentConfig, order billinguserdomain.RechargeOrder) map[string]string {
	returnURL := paymentConfig.ReturnURL
	if returnURL == "" {
		returnURL = paymentConfig.CallbackBaseURL + "/wallet"
	}
	form := map[string]string{
		"pid": paymentConfig.MerchantID, "type": order.PaymentMethod, "out_trade_no": order.TradeNo,
		"notify_url": paymentConfig.CallbackBaseURL + "/api/payment/epay/notify", "return_url": returnURL,
		"name":  fmt.Sprintf("Grok2API balance top-up %.2f USD", float64(order.CreditUSDTicks)/float64(usdTicksPerUSD)),
		"money": formatMoneyMinor(order.PaymentAmountMinor), "device": "pc", "sign_type": "MD5",
	}
	form["sign"] = epay.Sign(form, paymentConfig.MerchantKey)
	return form
}

func epayPurchaseURL(raw string) string {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return strings.TrimSpace(raw)
	}
	cleanPath := strings.TrimRight(parsed.Path, "/")
	if !strings.EqualFold(path.Base(cleanPath), "submit.php") {
		parsed.Path = path.Join(parsed.Path, "submit.php")
	}
	return parsed.String()
}

func calculatePaymentAmountMinor(amountUSDTicks, unitPriceMinor int64) (int64, error) {
	if amountUSDTicks <= 0 || unitPriceMinor <= 0 {
		return 0, errors.New("invalid payment amount")
	}
	product := new(big.Int).Mul(big.NewInt(amountUSDTicks), big.NewInt(unitPriceMinor))
	product.Add(product, big.NewInt(usdTicksPerUSD/2))
	product.Quo(product, big.NewInt(usdTicksPerUSD))
	if !product.IsInt64() || product.Int64() <= 0 {
		return 0, errors.New("payment amount overflow")
	}
	return product.Int64(), nil
}

func formatMoneyMinor(value int64) string {
	return fmt.Sprintf("%d.%02d", value/100, value%100)
}

func parseMoneyMinor(value string) (int64, error) {
	value = strings.TrimSpace(value)
	if value == "" || strings.HasPrefix(value, "-") || strings.HasPrefix(value, "+") {
		return 0, errors.New("invalid money")
	}
	parts := strings.Split(value, ".")
	if len(parts) > 2 || parts[0] == "" {
		return 0, errors.New("invalid money")
	}
	whole, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil {
		return 0, err
	}
	fraction := ""
	if len(parts) == 2 {
		fraction = parts[1]
	}
	if len(fraction) > 2 {
		return 0, errors.New("invalid money precision")
	}
	fraction += strings.Repeat("0", 2-len(fraction))
	cents, err := strconv.ParseInt(fraction, 10, 64)
	if err != nil {
		return 0, err
	}
	if whole > (int64(^uint64(0)>>1)-cents)/100 {
		return 0, errors.New("money overflow")
	}
	return whole*100 + cents, nil
}

func newTradeNo() (string, error) {
	random := make([]byte, 8)
	if _, err := rand.Read(random); err != nil {
		return "", err
	}
	return "GRK" + time.Now().UTC().Format("20060102150405") + strings.ToUpper(hex.EncodeToString(random)), nil
}

func (s *Service) RevealSecret(ctx context.Context, id uint64) (string, error) {
	value, err := s.users.Get(ctx, id)
	if err != nil {
		return "", mapRepositoryError(err)
	}
	return s.clientKeys.RevealSecret(ctx, value.ClientKeyID)
}

func (s *Service) Delete(ctx context.Context, id uint64) error {
	value, err := s.users.Get(ctx, id)
	if err != nil {
		return mapRepositoryError(err)
	}
	if err := s.users.Delete(ctx, id); err != nil {
		return mapRepositoryError(err)
	}
	if err := s.clientKeys.Delete(ctx, value.ClientKeyID); err != nil && !errors.Is(err, clientkeyapp.ErrNotFound) {
		return fmt.Errorf("删除用户专属 Key: %w", err)
	}
	return nil
}

func (s *Service) view(ctx context.Context, value billinguserdomain.User) (View, error) {
	key, err := s.clientKeys.Get(ctx, value.ClientKeyID)
	if err != nil {
		return View{}, err
	}
	return View{User: value, Billing: snapshotFromKey(key)}, nil
}

func snapshotFromKey(value clientkeydomain.Key) billinguserdomain.BillingSnapshot {
	return billinguserdomain.BillingSnapshot{
		ClientKeyID: value.ID, Prefix: value.Prefix, BilledUsageUSDTicks: value.BilledUsageUSDTicks,
		ReservedUsageUSDTicks: value.ReservedUsageUSDTicks, LastUsedAt: value.LastUsedAt,
	}
}

func (s *Service) invalidateClientKey(id uint64) {
	s.clientKeys.ApplyInvalidation(repository.InvalidationEvent{Kind: repository.InvalidationClientKeyChanged, ClientKeyID: id})
}

func invalidInput(message string) error {
	return fmt.Errorf("%w: %s", ErrInvalidInput, message)
}

func mapRepositoryError(err error) error {
	switch {
	case errors.Is(err, repository.ErrNotFound):
		return ErrNotFound
	case errors.Is(err, repository.ErrConflict):
		return ErrConflict
	case errors.Is(err, repository.ErrLimitExceeded):
		return ErrCreditLimit
	default:
		return err
	}
}
