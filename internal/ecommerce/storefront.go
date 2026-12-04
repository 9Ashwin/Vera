package ecommerce

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"
)

// CatalogItem represents a purchasable product SKU and its real-time inventory state.
type CatalogItem struct {
	SKU            string    `json:"sku"`
	ItemName       string    `json:"item_name"`
	PriceCNY       float64   `json:"price_cny"`
	Available      int       `json:"available"`
	Warehouse      string    `json:"warehouse"`
	Subtitle       string    `json:"subtitle,omitempty"`
	Description    string    `json:"description,omitempty"`
	Category       string    `json:"category,omitempty"`
	ImageURL       string    `json:"image_url,omitempty"`
	Specs          []string  `json:"specs,omitempty"`
	WarrantyPolicy string    `json:"warranty_policy,omitempty"`
	UpdatedAt      time.Time `json:"updated_at,omitzero"`
}

// StorefrontCustomer represents a registered storefront customer account.
type StorefrontCustomer struct {
	CustomerID     string    `json:"customer_id"`
	Handle         string    `json:"handle"`
	DisplayName    string    `json:"display_name"`
	Phone          string    `json:"phone,omitempty"`
	DefaultAddress string    `json:"default_address,omitempty"`
	CreatedAt      time.Time `json:"created_at,omitzero"`
}

// RegisterCustomerInput captures fields to create a real storefront customer.
type RegisterCustomerInput struct {
	Handle         string `json:"handle"`
	DisplayName    string `json:"display_name"`
	Password       string `json:"password"`
	Phone          string `json:"phone,omitempty"`
	DefaultAddress string `json:"default_address,omitempty"`
}

// LoginCustomerInput authenticates an existing storefront customer.
type LoginCustomerInput struct {
	Handle   string `json:"handle"`
	Password string `json:"password"`
}

// CheckoutInput creates a real persisted order and decrements stock atomically.
type CheckoutInput struct {
	BuyerExternalID string `json:"buyer_external_id"`
	SKU             string `json:"sku"`
	Quantity        int    `json:"quantity"`
	ShippingAddress string `json:"shipping_address"`
	RecipientName   string `json:"recipient_name,omitempty"`
	Note            string `json:"note,omitempty"`
}

// StorefrontProvider extends Provider with catalog, real customer auth, checkout, and order lifecycle transitions.
type StorefrontProvider interface {
	ListCatalog(ctx context.Context) ([]CatalogItem, error)
	RegisterCustomer(ctx context.Context, in RegisterCustomerInput) (StorefrontCustomer, error)
	LoginCustomer(ctx context.Context, in LoginCustomerInput) (StorefrontCustomer, error)
	CheckoutOrder(ctx context.Context, in CheckoutInput) (Order, error)
	AdvanceOrder(ctx context.Context, buyerExternalID, orderID, targetStatus string) (Order, error)
	UpdateCustomerAddress(ctx context.Context, customerID, defaultAddress string) (StorefrontCustomer, error)
}

var (
	_ StorefrontProvider = (*HTTPClient)(nil)
	_ StorefrontProvider = (*Service)(nil)
)

type memCustomer struct {
	dto          StorefrontCustomer
	passwordHash []byte
}

func decodeStorefrontError(status int, raw []byte) error {
	var body struct {
		Error string `json:"error"`
	}
	_ = json.Unmarshal(raw, &body)
	msg := cmp.Or(strings.TrimSpace(body.Error), strings.TrimSpace(string(raw)))
	lower := strings.ToLower(msg)

	switch status {
	case http.StatusUnauthorized:
		return ErrInvalidCredentials
	case http.StatusForbidden:
		return ErrOrderForbidden
	case http.StatusNotFound:
		return fmt.Errorf("%w: %s", ErrOrderNotFound, msg)
	case http.StatusConflict:
		switch {
		case strings.Contains(lower, "stock") || strings.Contains(lower, "insufficient"):
			return ErrOutOfStock
		case strings.Contains(lower, "registered") || strings.Contains(lower, "exists"):
			return ErrCustomerExists
		case strings.Contains(lower, "refund"):
			return ErrAlreadyRefunded
		default:
			return ErrInvalidTransition
		}
	default:
		if status >= 500 {
			return ErrTransientUpstream
		}
		return fmt.Errorf("storefront validation (%d): %s", status, msg)
	}
}

func (c *HTTPClient) ListCatalog(ctx context.Context) ([]CatalogItem, error) {
	raw, status, err := c.doSigned(ctx, http.MethodGet, "/v1/inventory", nil, "")
	if err != nil {
		return nil, ErrTransientUpstream
	}
	if status != http.StatusOK {
		return nil, decodeStorefrontError(status, raw)
	}
	var resp struct {
		Items []CatalogItem `json:"items"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, fmt.Errorf("decode catalog: %w", err)
	}
	return resp.Items, nil
}

func (c *HTTPClient) RegisterCustomer(ctx context.Context, in RegisterCustomerInput) (StorefrontCustomer, error) {
	raw, status, err := c.doSigned(ctx, http.MethodPost, "/v1/customers/register", in, "")
	if err != nil {
		return StorefrontCustomer{}, ErrTransientUpstream
	}
	if status != http.StatusCreated && status != http.StatusOK {
		return StorefrontCustomer{}, decodeStorefrontError(status, raw)
	}
	var cust StorefrontCustomer
	if err := json.Unmarshal(raw, &cust); err != nil {
		return StorefrontCustomer{}, fmt.Errorf("decode customer: %w", err)
	}
	return cust, nil
}

func (c *HTTPClient) LoginCustomer(ctx context.Context, in LoginCustomerInput) (StorefrontCustomer, error) {
	raw, status, err := c.doSigned(ctx, http.MethodPost, "/v1/customers/login", in, "")
	if err != nil {
		return StorefrontCustomer{}, ErrTransientUpstream
	}
	if status != http.StatusOK {
		return StorefrontCustomer{}, decodeStorefrontError(status, raw)
	}
	var cust StorefrontCustomer
	if err := json.Unmarshal(raw, &cust); err != nil {
		return StorefrontCustomer{}, fmt.Errorf("decode customer: %w", err)
	}
	return cust, nil
}

func (c *HTTPClient) CheckoutOrder(ctx context.Context, in CheckoutInput) (Order, error) {
	raw, status, err := c.doSigned(ctx, http.MethodPost, "/v1/orders/checkout", in, "")
	if err != nil {
		return Order{}, ErrTransientUpstream
	}
	if status != http.StatusCreated && status != http.StatusOK {
		return Order{}, decodeStorefrontError(status, raw)
	}
	var ord Order
	if err := json.Unmarshal(raw, &ord); err != nil {
		return Order{}, fmt.Errorf("decode order: %w", err)
	}
	return ord, nil
}

func (c *HTTPClient) AdvanceOrder(ctx context.Context, buyerExternalID, orderID, targetStatus string) (Order, error) {
	path := "/v1/orders/" + url.PathEscape(strings.TrimSpace(orderID)) + "/advance"
	raw, status, err := c.doSigned(ctx, http.MethodPost, path, map[string]string{
		"buyer_id":      buyerExternalID,
		"target_status": targetStatus,
	}, "")
	if err != nil {
		return Order{}, ErrTransientUpstream
	}
	if status != http.StatusOK {
		return Order{}, decodeStorefrontError(status, raw)
	}
	var ord Order
	if err := json.Unmarshal(raw, &ord); err != nil {
		return Order{}, fmt.Errorf("decode order: %w", err)
	}
	return ord, nil
}

func (c *HTTPClient) UpdateCustomerAddress(ctx context.Context, customerID, defaultAddress string) (StorefrontCustomer, error) {
	path := "/v1/customers/" + url.PathEscape(strings.TrimSpace(customerID)) + "/address"
	raw, status, err := c.doSigned(ctx, http.MethodPatch, path, map[string]string{
		"default_address": strings.TrimSpace(defaultAddress),
	}, "")
	if err != nil {
		return StorefrontCustomer{}, ErrTransientUpstream
	}
	if status != http.StatusOK {
		return StorefrontCustomer{}, decodeStorefrontError(status, raw)
	}
	var cust StorefrontCustomer
	if err := json.Unmarshal(raw, &cust); err != nil {
		return StorefrontCustomer{}, fmt.Errorf("decode customer: %w", err)
	}
	return cust, nil
}

func (s *Service) ensureStorefrontSeedLocked() {
	if s.catalog == nil {
		s.catalog = []CatalogItem{
			{
				SKU: "SKU-ANC-PRO", ItemName: "无线降噪耳机 Pro", PriceCNY: 199.00, Available: 42, Warehouse: "华东主仓",
				Subtitle: "42dB 混合主动降噪 · 48 小时续航", Category: "audio", ImageURL: "/products/sku-anc-pro.jpg",
				Specs:          []string{"42dB 混合降噪", "48h 综合续航", "蓝牙 5.4 双连"},
				WarrantyPolicy: "支持 7 天无理由退货 · 1 年官方只换不修质保",
			},
			{
				SKU: "SKU-WATCH-ULTRA", ItemName: "旗舰智能手表 Ultra", PriceCNY: 1299.00, Available: 15, Warehouse: "华东主仓",
				Subtitle: "钛金属表壳 · 蓝宝石镜面 · 双频 GPS", Category: "audio", ImageURL: "/products/sku-watch-ultra.jpg",
				Specs:          []string{"航空钛金属机身", "14 天长续航", "100m 专业防水"},
				WarrantyPolicy: "支持 7 天无理由退货 · 2 年官方延保与顺丰上门取件",
			},
			{
				SKU: "SKU-KB-87", ItemName: "机械键盘 87 键", PriceCNY: 359.00, Available: 28, Warehouse: "华北仓",
				Subtitle: "CNC 铝坨坨 · Gasket 结构 · 三模热插拔", Category: "desk", ImageURL: "/products/sku-kb-87.jpg",
				Specs:          []string{"CNC 阳极铝机身", "全键热插拔", "有线 / 2.4G / 蓝牙 5.1"},
				WarrantyPolicy: "支持 7 天无理由退货 · 1 年轴体与 PCB 官方质保",
			},
			{
				SKU: "SKU-COFFEE-MINI", ItemName: "便携咖啡机", PriceCNY: 289.00, Available: 9, Warehouse: "华南仓",
				Subtitle: "20 Bar 黄金萃取 · 无线冷热双萃", Category: "living", ImageURL: "/products/sku-coffee-mini.jpg",
				Specs:          []string{"20 Bar 高压萃取", "冷水 3 分钟加热", "580g 轻量便携"},
				WarrantyPolicy: "支持 7 天无理由退货 · 1 年泵体只换不修",
			},
			{
				SKU: "SKU-AROMA-BOX6", ItemName: "限定香薰礼盒套装（6 件装）", PriceCNY: 399.00, Available: 6, Warehouse: "华东主仓",
				Subtitle: "冷杉 / 乌木 / 白茶等 6 款调香 · 磨砂玻璃瓶器", Category: "living", ImageURL: "/products/sku-aroma-box6.jpg",
				Specs:          []string{"6×50ml 独立瓶装", "天然植物精油基底", "单瓶扩香约 45 天"},
				WarrantyPolicy: "未拆塑封支持 7 天无理由退货 · 运输破损 48h 极速补发",
			},
		}
	}
	if s.customers == nil {
		s.customers = make(map[string]*memCustomer)
	}
}

func (s *Service) ListCatalog(_ context.Context) ([]CatalogItem, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureStorefrontSeedLocked()
	out := make([]CatalogItem, len(s.catalog))
	for i, it := range s.catalog {
		it.Specs = slices.Clone(it.Specs)
		out[i] = it
	}
	return out, nil
}

func (s *Service) RegisterCustomer(_ context.Context, in RegisterCustomerInput) (StorefrontCustomer, error) {
	handle := strings.ToLower(strings.TrimSpace(in.Handle))
	if len(handle) < 3 || len(in.Password) < 4 {
		return StorefrontCustomer{}, fmt.Errorf("invalid handle or password")
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(in.Password), bcrypt.MinCost)
	if err != nil {
		return StorefrontCustomer{}, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureStorefrontSeedLocked()
	if _, exists := s.customers[handle]; exists {
		return StorefrontCustomer{}, ErrCustomerExists
	}
	dto := StorefrontCustomer{
		CustomerID:     "user-" + handle,
		Handle:         handle,
		DisplayName:    cmp.Or(strings.TrimSpace(in.DisplayName), handle),
		Phone:          strings.TrimSpace(in.Phone),
		DefaultAddress: strings.TrimSpace(in.DefaultAddress),
		CreatedAt:      time.Now().UTC(),
	}
	s.customers[handle] = &memCustomer{dto: dto, passwordHash: hash}
	return dto, nil
}

func (s *Service) LoginCustomer(_ context.Context, in LoginCustomerInput) (StorefrontCustomer, error) {
	handle := strings.ToLower(strings.TrimSpace(in.Handle))
	s.mu.RLock()
	rec := s.customers[handle]
	s.mu.RUnlock()
	if rec == nil {
		return StorefrontCustomer{}, ErrInvalidCredentials
	}
	if err := bcrypt.CompareHashAndPassword(rec.passwordHash, []byte(in.Password)); err != nil {
		return StorefrontCustomer{}, ErrInvalidCredentials
	}
	return rec.dto, nil
}

func (s *Service) UpdateCustomerAddress(_ context.Context, customerID, defaultAddress string) (StorefrontCustomer, error) {
	addr := strings.TrimSpace(defaultAddress)
	if addr == "" {
		return StorefrontCustomer{}, fmt.Errorf("default_address is required")
	}
	cid := strings.TrimSpace(customerID)
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, rec := range s.customers {
		if rec.dto.CustomerID == cid {
			rec.dto.DefaultAddress = addr
			return rec.dto, nil
		}
	}
	return StorefrontCustomer{}, ErrOrderNotFound
}

func (s *Service) CheckoutOrder(_ context.Context, in CheckoutInput) (Order, error) {
	qty := in.Quantity
	if qty == 0 {
		qty = 1
	}
	if strings.TrimSpace(in.BuyerExternalID) == "" || strings.TrimSpace(in.SKU) == "" || strings.TrimSpace(in.ShippingAddress) == "" || qty < 1 || qty > 10 {
		return Order{}, fmt.Errorf("invalid checkout input")
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureStorefrontSeedLocked()
	idx := slices.IndexFunc(s.catalog, func(c CatalogItem) bool { return c.SKU == strings.TrimSpace(in.SKU) })
	if idx < 0 {
		return Order{}, ErrOrderNotFound
	}
	if s.catalog[idx].Available < qty {
		return Order{}, ErrOutOfStock
	}
	s.catalog[idx].Available -= qty

	var rnd [2]byte
	_, _ = rand.Read(rnd[:])
	suffix := strings.ToUpper(hex.EncodeToString(rnd[:]))
	now := time.Now()
	orderID := fmt.Sprintf("ORD-%s-%s", now.Format("060102"), suffix)
	addr := strings.TrimSpace(in.ShippingAddress)
	if rec := strings.TrimSpace(in.RecipientName); rec != "" {
		addr = rec + " · " + addr
	}
	itemName := s.catalog[idx].ItemName
	if qty > 1 {
		itemName = fmt.Sprintf("%s ×%d", itemName, qty)
	}
	ord := &Order{
		OrderID:         orderID,
		BuyerExternalID: strings.TrimSpace(in.BuyerExternalID),
		SKU:             s.catalog[idx].SKU,
		ItemName:        itemName,
		AmountCNY:       s.catalog[idx].PriceCNY * float64(qty),
		Status:          "pending_shipment",
		Carrier:         "顺丰速运",
		TrackingNo:      fmt.Sprintf("SF%s%s", now.Format("150405"), suffix),
		ShippingAddress: addr,
		ShippingNote:    "模拟支付已确认，仓库待发货（发货前可联系客服改地址）",
	}
	s.orders[orderID] = ord
	return *ord, nil
}

func (s *Service) AdvanceOrder(_ context.Context, buyerExternalID, orderID, targetStatus string) (Order, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ord, ok := s.orders[strings.TrimSpace(orderID)]
	if !ok {
		return Order{}, ErrOrderNotFound
	}
	if buyerExternalID != "" && ord.BuyerExternalID != buyerExternalID {
		return Order{}, ErrOrderForbidden
	}
	switch ord.Status {
	case "pending_shipment", "paid":
		if targetStatus != "" && targetStatus != "in_transit" {
			return Order{}, ErrInvalidTransition
		}
		ord.Status = "in_transit"
		ord.ShippingNote = "快件已由顺丰速运揽收，正在发往目的地分拨中心，预计明日送达"
	case "in_transit":
		if targetStatus != "" && targetStatus != "delivered" {
			return Order{}, ErrInvalidTransition
		}
		ord.Status = "delivered"
		ord.DeliveredAt = time.Now()
		ord.ShippingNote = "包裹已由本人签收（支持 7 天无理由退货/退款）"
	default:
		return Order{}, ErrInvalidTransition
	}
	return *ord, nil
}
