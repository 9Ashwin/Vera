package orders

import (
	"cmp"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/9Ashwin/vera/examples/sample-commerce/middleware"
	"github.com/9Ashwin/vera/examples/sample-commerce/model"
	commercesqlc "github.com/9Ashwin/vera/examples/sample-commerce/sqlc"
	"github.com/9Ashwin/vera/examples/sample-commerce/store"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// Handler serves order lookup, creation, shipment tracking, and address updates.
type Handler struct {
	st *store.Store
}

func NewHandler(st *store.Store) *Handler {
	return &Handler{st: st}
}

func (h *Handler) RegisterRoutes(r chi.Router) {
	r.Route("/orders", func(r chi.Router) {
		r.Get("/", h.listOrders)
		r.Post("/", h.createOrder)
		r.Post("/checkout", h.checkoutOrder)
		r.Get("/{id}", h.getOrder)
		r.Get("/{id}/shipping", h.getShipping)
		r.Patch("/{id}/shipping", h.updateShipping)
		r.Patch("/{id}/address", h.updateAddress)
		r.Post("/{id}/advance", h.advanceOrder)
	})
}

func (h *Handler) listOrders(w http.ResponseWriter, r *http.Request) {
	buyerID := strings.TrimSpace(r.URL.Query().Get("buyer_id"))
	tab := strings.TrimSpace(r.URL.Query().Get("tab"))

	items, err := h.st.ListOrders(r.Context(), buyerID, tab)
	if err != nil {
		middleware.WriteJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	middleware.WriteJSON(w, http.StatusOK, map[string]any{"orders": items})
}

func (h *Handler) createOrder(w http.ResponseWriter, r *http.Request) {
	var in model.Order
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		middleware.WriteJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
		return
	}
	if strings.TrimSpace(in.OrderID) == "" || strings.TrimSpace(in.BuyerExternalID) == "" || strings.TrimSpace(in.ItemName) == "" {
		middleware.WriteJSON(w, http.StatusBadRequest, map[string]string{"error": "order_id, buyer_external_id, and item_name are required"})
		return
	}
	if in.Status == "" {
		in.Status = "delivered"
	}
	if in.Status == "delivered" && in.DeliveredAt == nil {
		now := time.Now()
		in.DeliveredAt = &now
	}
	if in.Carrier == "" {
		in.Carrier = "顺丰速运"
	}
	pb := model.PaymentBreakdown{SubtotalCNY: in.AmountCNY, CashPaidCNY: in.AmountCNY}
	if in.PaymentBreakdown != nil {
		pb = *in.PaymentBreakdown
	}
	snapRaw := []byte("{}")
	if in.ItemSnapshot != nil {
		if encoded, err := json.Marshal(in.ItemSnapshot); err == nil {
			snapRaw = encoded
		}
	}
	err := h.st.Q.CreateOrder(r.Context(), commercesqlc.CreateOrderParams{
		OrderID:            in.OrderID,
		BuyerExternalID:    in.BuyerExternalID,
		Sku:                in.SKU,
		ItemName:           in.ItemName,
		AmountCny:          in.AmountCNY,
		SubtotalCny:        pb.SubtotalCNY,
		CouponDiscountCny:  pb.CouponDiscountCNY,
		BalanceDeductedCny: pb.BalanceDeductedCny,
		ShippingFeeCny:     pb.ShippingFeeCNY,
		CashPaidCny:        pb.CashPaidCNY,
		ItemSnapshotJson:   snapRaw,
		FulfillmentState:   cmp.Or(in.FulfillmentState, "normal"),
		Status:             in.Status,
		DeliveredAt:        store.ToPGTimestamp(in.DeliveredAt),
		Carrier:            in.Carrier,
		TrackingNo:         in.TrackingNo,
		ShippingAddress:    in.ShippingAddress,
		ShippingNote:       in.ShippingNote,
	})
	if err != nil {
		middleware.WriteJSON(w, http.StatusConflict, map[string]string{"error": err.Error()})
		return
	}
	middleware.WriteJSON(w, http.StatusCreated, in)
}

func (h *Handler) getOrder(w http.ResponseWriter, r *http.Request) {
	o, err := h.st.LoadOrder(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		if errors.Is(err, model.ErrOrderNotFound) {
			middleware.WriteJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
			return
		}
		middleware.WriteJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	buyerID := strings.TrimSpace(r.URL.Query().Get("buyer_id"))
	if buyerID != "" && o.BuyerExternalID != buyerID {
		middleware.WriteJSON(w, http.StatusForbidden, map[string]string{"error": model.ErrOrderForbidden.Error()})
		return
	}
	middleware.WriteJSON(w, http.StatusOK, o)
}

func (h *Handler) getShipping(w http.ResponseWriter, r *http.Request) {
	o, err := h.st.LoadOrder(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		if errors.Is(err, model.ErrOrderNotFound) {
			middleware.WriteJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
			return
		}
		middleware.WriteJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	buyerID := strings.TrimSpace(r.URL.Query().Get("buyer_id"))
	if buyerID != "" && o.BuyerExternalID != buyerID {
		middleware.WriteJSON(w, http.StatusForbidden, map[string]string{"error": model.ErrOrderForbidden.Error()})
		return
	}
	events, _ := h.st.ListShipmentEvents(r.Context(), o.OrderID)
	parcels := make([]model.OrderParcel, len(o.Parcels))
	copy(parcels, o.Parcels)
	if len(parcels) > 0 && len(events) > 0 {
		eventsByParcel := make(map[string][]model.ShipmentEvent, len(parcels))
		for _, ev := range events {
			if ev.ParcelID != "" {
				eventsByParcel[ev.ParcelID] = append(eventsByParcel[ev.ParcelID], ev)
			}
		}
		for i := range parcels {
			parcels[i].Events = eventsByParcel[parcels[i].ParcelID]
		}
	}
	middleware.WriteJSON(w, http.StatusOK, model.ShippingDetail{
		OrderID:          o.OrderID,
		Carrier:          o.Carrier,
		TrackingNo:       o.TrackingNo,
		Status:           o.Status,
		FulfillmentState: o.FulfillmentState,
		ShippingAddress:  o.ShippingAddress,
		ShippingNote:     o.ShippingNote,
		Parcels:          parcels,
		Events:           events,
	})
}

func (h *Handler) updateShipping(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Status       string `json:"status"`
		Location     string `json:"location"`
		ShippingNote string `json:"shipping_note"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		middleware.WriteJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
		return
	}
	orderID := chi.URLParam(r, "id")
	affected, err := h.st.Q.UpdateOrderShipping(r.Context(), commercesqlc.UpdateOrderShippingParams{
		Column1: req.Status,
		Column2: req.ShippingNote,
		OrderID: orderID,
	})
	if err != nil {
		middleware.WriteJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	if affected == 0 {
		middleware.WriteJSON(w, http.StatusNotFound, map[string]string{"error": model.ErrOrderNotFound.Error()})
		return
	}
	if strings.TrimSpace(req.ShippingNote) != "" {
		st := req.Status
		if st == "" {
			st = "in_transit"
		}
		_ = h.st.Q.InsertShipmentEvent(r.Context(), commercesqlc.InsertShipmentEventParams{
			OrderID:    orderID,
			Location:   strings.TrimSpace(req.Location),
			Status:     st,
			Detail:     strings.TrimSpace(req.ShippingNote),
			OccurredAt: pgtype.Timestamptz{Time: time.Now(), Valid: true},
		})
	}
	middleware.WriteJSON(w, http.StatusOK, map[string]string{"status": "updated"})
}

func (h *Handler) updateAddress(w http.ResponseWriter, r *http.Request) {
	var req struct {
		BuyerID string `json:"buyer_id"`
		Address string `json:"shipping_address"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		middleware.WriteJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
		return
	}
	if strings.TrimSpace(req.Address) == "" {
		middleware.WriteJSON(w, http.StatusBadRequest, map[string]string{"error": "shipping_address is required"})
		return
	}
	o, err := h.st.LoadOrder(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		if errors.Is(err, model.ErrOrderNotFound) {
			middleware.WriteJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
			return
		}
		middleware.WriteJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	if req.BuyerID != "" && o.BuyerExternalID != req.BuyerID {
		middleware.WriteJSON(w, http.StatusForbidden, map[string]string{"error": model.ErrOrderForbidden.Error()})
		return
	}
	if o.Status != "pending_shipment" && o.Status != "paid" {
		middleware.WriteJSON(w, http.StatusConflict, map[string]string{"error": model.ErrAddressLocked.Error()})
		return
	}
	err = h.st.Q.UpdateOrderAddress(r.Context(), commercesqlc.UpdateOrderAddressParams{
		ShippingAddress: strings.TrimSpace(req.Address),
		OrderID:         o.OrderID,
	})
	if err != nil {
		middleware.WriteJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	middleware.WriteJSON(w, http.StatusOK, map[string]string{
		"order_id":         o.OrderID,
		"shipping_address": strings.TrimSpace(req.Address),
		"status":           "address_updated",
	})
}

func (h *Handler) checkoutOrder(w http.ResponseWriter, r *http.Request) {
	var req struct {
		BuyerExternalID string `json:"buyer_external_id"`
		SKU             string `json:"sku"`
		Quantity        int    `json:"quantity"`
		ShippingAddress string `json:"shipping_address"`
		RecipientName   string `json:"recipient_name"`
		Note            string `json:"note"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		middleware.WriteJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
		return
	}
	buyerID := strings.TrimSpace(req.BuyerExternalID)
	sku := strings.TrimSpace(req.SKU)
	addr := strings.TrimSpace(req.ShippingAddress)
	qty := req.Quantity
	if qty == 0 {
		qty = 1
	}
	if buyerID == "" || sku == "" || addr == "" || qty < 1 || qty > 10 {
		middleware.WriteJSON(w, http.StatusBadRequest, map[string]string{"error": "buyer_external_id, sku, shipping_address, and quantity (1-10) are required"})
		return
	}
	if rec := strings.TrimSpace(req.RecipientName); rec != "" {
		addr = rec + " · " + addr
	}

	tx, err := h.st.Pool.Begin(r.Context())
	if err != nil {
		middleware.WriteJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	defer func() { _ = tx.Rollback(r.Context()) }()

	qtx := h.st.Q.WithTx(tx)
	inv, err := qtx.GetInventoryForUpdate(r.Context(), sku)
	if err != nil {
		if strings.Contains(err.Error(), "no rows") {
			middleware.WriteJSON(w, http.StatusNotFound, map[string]string{"error": "sku not found"})
			return
		}
		middleware.WriteJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	if int(inv.Available) < qty {
		middleware.WriteJSON(w, http.StatusConflict, map[string]string{"error": model.ErrOutOfStock.Error()})
		return
	}
	if err := qtx.DecrementInventoryStock(r.Context(), commercesqlc.DecrementInventoryStockParams{
		Available: int32(qty),
		Sku:       sku,
	}); err != nil {
		middleware.WriteJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}

	now := time.Now()
	suffix := randomUpperHex(2)
	orderID := fmt.Sprintf("ORD-%s-%s", now.Format("060102"), suffix)
	trackingNo := fmt.Sprintf("SF%s%s", now.Format("150405"), suffix)
	itemName := inv.ItemName
	if qty > 1 {
		itemName = fmt.Sprintf("%s ×%d", inv.ItemName, qty)
	}
	shippingNote := "模拟支付已确认，仓库待发货（发货前可联系客服改地址）"
	if n := strings.TrimSpace(req.Note); n != "" {
		shippingNote += " · 备注：" + n
	}

	var specs []string
	if len(inv.SpecsJson) > 0 {
		_ = json.Unmarshal(inv.SpecsJson, &specs)
	}
	snapRaw, _ := json.Marshal(model.OrderItemSnapshot{
		SKU:            sku,
		ItemName:       inv.ItemName,
		Specs:          specs,
		UnitPriceCNY:   inv.PriceCny,
		Quantity:       qty,
		ImageURL:       inv.ImageUrl,
		WarrantyPolicy: inv.WarrantyPolicy,
		CapturedAt:     now.Format("2006-01-02 15:04"),
	})
	totalCNY := inv.PriceCny * float64(qty)

	if err := qtx.CreateOrder(r.Context(), commercesqlc.CreateOrderParams{
		OrderID:          orderID,
		BuyerExternalID:  buyerID,
		Sku:              sku,
		ItemName:         itemName,
		AmountCny:        totalCNY,
		SubtotalCny:      totalCNY,
		CashPaidCny:      totalCNY,
		ItemSnapshotJson: snapRaw,
		FulfillmentState: "normal",
		Status:           "pending_shipment",
		Carrier:          "顺丰速运",
		TrackingNo:       trackingNo,
		ShippingAddress:  addr,
		ShippingNote:     shippingNote,
	}); err != nil {
		middleware.WriteJSON(w, http.StatusConflict, map[string]string{"error": err.Error()})
		return
	}
	_ = qtx.InsertShipmentEvent(r.Context(), commercesqlc.InsertShipmentEventParams{
		OrderID:    orderID,
		Location:   cmp.Or(inv.Warehouse, "华东主仓"),
		Status:     "pending_shipment",
		Detail:     "订单已创建并确认模拟付款，仓库正在拣货配货",
		OccurredAt: pgtype.Timestamptz{Time: now, Valid: true},
	})
	if err := tx.Commit(r.Context()); err != nil {
		middleware.WriteJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}

	created, err := h.st.LoadOrder(r.Context(), orderID)
	if err != nil {
		middleware.WriteJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	middleware.WriteJSON(w, http.StatusCreated, created)
}

func (h *Handler) advanceOrder(w http.ResponseWriter, r *http.Request) {
	var req struct {
		BuyerID      string `json:"buyer_id"`
		TargetStatus string `json:"target_status"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&req)
	}
	orderID := strings.TrimSpace(chi.URLParam(r, "id"))
	o, err := h.st.LoadOrder(r.Context(), orderID)
	if err != nil {
		if errors.Is(err, model.ErrOrderNotFound) {
			middleware.WriteJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
			return
		}
		middleware.WriteJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	if req.BuyerID != "" && o.BuyerExternalID != req.BuyerID {
		middleware.WriteJSON(w, http.StatusForbidden, map[string]string{"error": model.ErrOrderForbidden.Error()})
		return
	}

	target := strings.TrimSpace(req.TargetStatus)
	now := time.Now()
	switch o.Status {
	case "pending_shipment", "paid":
		if target != "" && target != "in_transit" {
			middleware.WriteJSON(w, http.StatusConflict, map[string]string{"error": model.ErrInvalidTransition.Error()})
			return
		}
		note := "快件已由顺丰速运揽收，正在发往目的地分拨中心，预计明日送达"
		if _, err := h.st.Q.UpdateOrderShipping(r.Context(), commercesqlc.UpdateOrderShippingParams{
			Column1: "in_transit",
			Column2: note,
			OrderID: o.OrderID,
		}); err != nil {
			middleware.WriteJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		_ = h.st.Q.InsertShipmentEvent(r.Context(), commercesqlc.InsertShipmentEventParams{
			OrderID:    o.OrderID,
			Location:   "华东主仓",
			Status:     "picked_up",
			Detail:     fmt.Sprintf("%s 已完成出库揽收（运单 %s）", o.Carrier, o.TrackingNo),
			OccurredAt: pgtype.Timestamptz{Time: now.Add(-15 * time.Minute), Valid: true},
		})
		_ = h.st.Q.InsertShipmentEvent(r.Context(), commercesqlc.InsertShipmentEventParams{
			OrderID:    o.OrderID,
			Location:   "干线转运中心",
			Status:     "in_transit",
			Detail:     note,
			OccurredAt: pgtype.Timestamptz{Time: now, Valid: true},
		})
	case "in_transit":
		if target != "" && target != "delivered" {
			middleware.WriteJSON(w, http.StatusConflict, map[string]string{"error": model.ErrInvalidTransition.Error()})
			return
		}
		note := "包裹已由本人签收（支持 7 天无理由退货/退款）"
		if err := h.st.Q.MarkOrderDelivered(r.Context(), commercesqlc.MarkOrderDeliveredParams{
			ShippingNote: note,
			OrderID:      o.OrderID,
		}); err != nil {
			middleware.WriteJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		_ = h.st.Q.InsertShipmentEvent(r.Context(), commercesqlc.InsertShipmentEventParams{
			OrderID:    o.OrderID,
			Location:   cmp.Or(o.ShippingAddress, "收货地址"),
			Status:     "delivered",
			Detail:     note,
			OccurredAt: pgtype.Timestamptz{Time: now, Valid: true},
		})
	default:
		middleware.WriteJSON(w, http.StatusConflict, map[string]string{"error": model.ErrInvalidTransition.Error()})
		return
	}

	updated, err := h.st.LoadOrder(r.Context(), o.OrderID)
	if err != nil {
		middleware.WriteJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	middleware.WriteJSON(w, http.StatusOK, updated)
}

func randomUpperHex(nBytes int) string {
	b := make([]byte, nBytes)
	_, _ = rand.Read(b)
	return strings.ToUpper(hex.EncodeToString(b))
}
