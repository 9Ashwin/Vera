package handlers

import (
	"cmp"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strings"

	"github.com/9Ashwin/vera/internal/apperror"
	"github.com/9Ashwin/vera/internal/auth"
	"github.com/9Ashwin/vera/internal/ecommerce"
	"github.com/9Ashwin/vera/internal/settings"
	"github.com/go-chi/chi/v5"
)

var storefrontGuestIDRegexp = regexp.MustCompile(`^guest-[a-zA-Z0-9_-]{4,40}$`)

// StorefrontHandler serves real multi-user e-commerce storefront endpoints:
// public catalog, guest/customer auth, simulated checkout, order listing,
// live shipping tracking, and one-click order lifecycle transitions.
type StorefrontHandler struct {
	authSvc     *auth.Service
	ecomSvc     ecommerce.Provider
	settingsSvc *settings.Service
	wecomKFURL  string
}

// NewStorefrontHandler constructs a StorefrontHandler backed by auth.Service and ecommerce.Provider.
func NewStorefrontHandler(authSvc *auth.Service, ecomSvc ecommerce.Provider, wecomKFURL string) *StorefrontHandler {
	return &StorefrontHandler{
		authSvc:    authSvc,
		ecomSvc:    ecomSvc,
		wecomKFURL: strings.TrimSpace(wecomKFURL),
	}
}

// SetSettingsService attaches workspace settings lookup so storefront order listings surface human service hours.
func (h *StorefrontHandler) SetSettingsService(s *settings.Service) {
	h.settingsSvc = s
}

func isGuestExternalID(ext string) bool {
	trimmed := strings.TrimSpace(ext)
	return trimmed == "" || strings.HasPrefix(trimmed, "guest-") || strings.HasPrefix(trimmed, "anon-")
}

func (h *StorefrontHandler) storeProvider(w http.ResponseWriter) (ecommerce.StorefrontProvider, bool) {
	sp, ok := h.ecomSvc.(ecommerce.StorefrontProvider)
	if !ok {
		apperror.WriteHTTP(w, apperror.Internal("storefront commerce provider unavailable", errors.New("commerce provider does not implement StorefrontProvider")))
		return nil, false
	}
	return sp, true
}

func (h *StorefrontHandler) requireCustomer(w http.ResponseWriter, r *http.Request) (auth.Principal, ecommerce.StorefrontProvider, bool) {
	p, ok := auth.PrincipalFromContext(r.Context())
	if !ok || isGuestExternalID(p.ExternalID) {
		apperror.WriteHTTP(w, apperror.Unauthorized("customer_auth_required", "请先登录后再购买或查看个人订单"))
		return auth.Principal{}, nil, false
	}
	sp, ok := h.storeProvider(w)
	if !ok {
		return auth.Principal{}, nil, false
	}
	return p, sp, true
}

func writeCommerceError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ecommerce.ErrInvalidCredentials):
		apperror.WriteHTTP(w, apperror.Unauthorized("invalid_credentials", "账号或密码错误"))
	case errors.Is(err, ecommerce.ErrCustomerExists):
		apperror.WriteHTTP(w, apperror.Conflict("customer_exists", "该账号名已被注册，请直接登录或更换用户名"))
	case errors.Is(err, ecommerce.ErrOutOfStock):
		apperror.WriteHTTP(w, apperror.Conflict("out_of_stock", "该商品库存不足，无法完成下单"))
	case errors.Is(err, ecommerce.ErrInvalidTransition):
		apperror.WriteHTTP(w, apperror.Conflict("invalid_order_transition", "当前订单状态不支持此流转操作"))
	case errors.Is(err, ecommerce.ErrOrderForbidden):
		apperror.WriteHTTP(w, apperror.Forbidden("order_forbidden", "无权操作其他买家的订单"))
	case errors.Is(err, ecommerce.ErrOrderNotFound):
		apperror.WriteHTTP(w, apperror.NotFound("order_not_found", "未找到对应商品或订单"))
	default:
		apperror.WriteHTTP(w, apperror.BadRequest("storefront_error", err.Error()))
	}
}

// ListCatalog returns live storefront SKUs, pricing, specs, warehouse inventory, and WeCom KF link.
func (h *StorefrontHandler) ListCatalog(w http.ResponseWriter, r *http.Request) {
	sp, ok := h.storeProvider(w)
	if !ok {
		return
	}
	items, err := sp.ListCatalog(ecommerce.WithoutFaultInjection(r.Context()))
	if err != nil {
		apperror.WriteHTTP(w, apperror.Internal("load storefront catalog", err))
		return
	}
	category := strings.TrimSpace(strings.ToLower(r.URL.Query().Get("category")))
	if category != "" && category != "all" {
		filtered := make([]ecommerce.CatalogItem, 0, len(items))
		for _, it := range items {
			if strings.EqualFold(it.Category, category) {
				filtered = append(filtered, it)
			}
		}
		items = filtered
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"items":        items,
		"wecom_kf_url": h.wecomKFURL,
	})
}

// AuthGuest issues an anonymous Visitor Token strictly prefixed with "guest-" so guests
// can ask pre-sales questions without impersonating any real customer account.
func (h *StorefrontHandler) AuthGuest(w http.ResponseWriter, r *http.Request) {
	var req struct {
		GuestID   string `json:"guest_id"`
		Workspace string `json:"workspace"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req)
	}
	guestExt := strings.TrimSpace(req.GuestID)
	if !storefrontGuestIDRegexp.MatchString(guestExt) {
		var rnd [5]byte
		_, _ = rand.Read(rnd[:])
		guestExt = "guest-" + hex.EncodeToString(rnd[:])
	}
	issued, err := h.authSvc.IssueVisitorToken(r.Context(), req.Workspace, guestExt, "访客用户")
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"mode":       "guest",
		"token":      issued.Token,
		"expires_at": issued.ExpiresAt,
		"visitor":    issued.Visitor,
	})
}

// Register creates a real customer record in sample-commerce PostgreSQL and issues a customer-bound Visitor Token.
func (h *StorefrontHandler) Register(w http.ResponseWriter, r *http.Request) {
	sp, ok := h.storeProvider(w)
	if !ok {
		return
	}
	var req struct {
		Handle         string `json:"handle"`
		DisplayName    string `json:"display_name"`
		Password       string `json:"password"`
		Phone          string `json:"phone"`
		DefaultAddress string `json:"default_address"`
		Workspace      string `json:"workspace"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_json", "请求格式无效"))
		return
	}
	cust, err := sp.RegisterCustomer(r.Context(), ecommerce.RegisterCustomerInput{
		Handle:         req.Handle,
		DisplayName:    req.DisplayName,
		Password:       req.Password,
		Phone:          req.Phone,
		DefaultAddress: req.DefaultAddress,
	})
	if err != nil {
		writeCommerceError(w, err)
		return
	}
	issued, err := h.authSvc.IssueVisitorToken(r.Context(), req.Workspace, cust.CustomerID, cust.DisplayName)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"mode":       "customer",
		"customer":   cust,
		"token":      issued.Token,
		"expires_at": issued.ExpiresAt,
		"visitor":    issued.Visitor,
	})
}

// Login verifies customer credentials against sample-commerce and issues a customer-bound Visitor Token.
func (h *StorefrontHandler) Login(w http.ResponseWriter, r *http.Request) {
	sp, ok := h.storeProvider(w)
	if !ok {
		return
	}
	var req struct {
		Handle    string `json:"handle"`
		Password  string `json:"password"`
		Workspace string `json:"workspace"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_json", "请求格式无效"))
		return
	}
	cust, err := sp.LoginCustomer(r.Context(), ecommerce.LoginCustomerInput{
		Handle:   req.Handle,
		Password: req.Password,
	})
	if err != nil {
		writeCommerceError(w, err)
		return
	}
	issued, err := h.authSvc.IssueVisitorToken(r.Context(), req.Workspace, cust.CustomerID, cust.DisplayName)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"mode":       "customer",
		"customer":   cust,
		"token":      issued.Token,
		"expires_at": issued.ExpiresAt,
		"visitor":    issued.Visitor,
	})
}

// ListOrders returns persisted orders belonging strictly to the authenticated customer.
func (h *StorefrontHandler) ListOrders(w http.ResponseWriter, r *http.Request) {
	p, _, ok := h.requireCustomer(w, r)
	if !ok {
		return
	}
	tab := strings.TrimSpace(r.URL.Query().Get("tab"))
	orders := h.ecomSvc.ListOrdersByBuyer(p.ExternalID, tab)
	if orders == nil {
		orders = []ecommerce.Order{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"orders":        orders,
		"tab":           cmp.Or(tab, "all"),
		"tabs":          visitorOrderTabs(),
		"service_hours": buildServiceHoursHint(r.Context(), h.settingsSvc, p.WorkspaceID),
	})
}

// GetShipping returns carrier tracking milestones for an order owned by the authenticated customer.
func (h *StorefrontHandler) GetShipping(w http.ResponseWriter, r *http.Request) {
	p, _, ok := h.requireCustomer(w, r)
	if !ok {
		return
	}
	orderID := strings.TrimSpace(chi.URLParam(r, "id"))
	detail, err := h.ecomSvc.QueryShipping(r.Context(), p.ExternalID, orderID)
	if err != nil {
		writeCommerceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

// CheckoutOrder places a simulated-payment order bound to the authenticated customer's ExternalID.
func (h *StorefrontHandler) CheckoutOrder(w http.ResponseWriter, r *http.Request) {
	p, sp, ok := h.requireCustomer(w, r)
	if !ok {
		return
	}
	var req struct {
		SKU             string `json:"sku"`
		Quantity        int    `json:"quantity"`
		ShippingAddress string `json:"shipping_address"`
		RecipientName   string `json:"recipient_name"`
		Note            string `json:"note"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_json", "请求格式无效"))
		return
	}
	qty := req.Quantity
	if qty == 0 {
		qty = 1
	}
	if strings.TrimSpace(req.SKU) == "" || strings.TrimSpace(req.ShippingAddress) == "" || qty < 1 || qty > 10 {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_checkout", "请填写商品 SKU、收货地址并选择 1-10 件数量"))
		return
	}
	ord, err := sp.CheckoutOrder(r.Context(), ecommerce.CheckoutInput{
		BuyerExternalID: p.ExternalID,
		SKU:             strings.TrimSpace(req.SKU),
		Quantity:        qty,
		ShippingAddress: strings.TrimSpace(req.ShippingAddress),
		RecipientName:   cmp.Or(strings.TrimSpace(req.RecipientName), p.Name),
		Note:            strings.TrimSpace(req.Note),
	})
	if err != nil {
		writeCommerceError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, ord)
}

// AdvanceOrder simulates fulfillment progression (pending_shipment -> in_transit -> delivered).
func (h *StorefrontHandler) AdvanceOrder(w http.ResponseWriter, r *http.Request) {
	p, sp, ok := h.requireCustomer(w, r)
	if !ok {
		return
	}
	var req struct {
		TargetStatus string `json:"target_status"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req)
	}
	orderID := strings.TrimSpace(chi.URLParam(r, "id"))
	ord, err := sp.AdvanceOrder(r.Context(), p.ExternalID, orderID, strings.TrimSpace(req.TargetStatus))
	if err != nil {
		writeCommerceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, ord)
}

// UpdateProfileAddress persists the authenticated customer's default shipping address.
func (h *StorefrontHandler) UpdateProfileAddress(w http.ResponseWriter, r *http.Request) {
	p, sp, ok := h.requireCustomer(w, r)
	if !ok {
		return
	}
	var req struct {
		DefaultAddress string `json:"default_address"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_json", "请求格式无效"))
		return
	}
	addr := strings.TrimSpace(req.DefaultAddress)
	if addr == "" || len([]rune(addr)) > 200 {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_address", "请填写 1-200 字的有效收货地址"))
		return
	}
	cust, err := sp.UpdateCustomerAddress(r.Context(), p.ExternalID, addr)
	if err != nil {
		writeCommerceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, cust)
}
