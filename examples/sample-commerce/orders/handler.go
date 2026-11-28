package orders

import (
	"encoding/json"
	"errors"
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
		r.Get("/{id}", h.getOrder)
		r.Get("/{id}/shipping", h.getShipping)
		r.Patch("/{id}/shipping", h.updateShipping)
		r.Patch("/{id}/address", h.updateAddress)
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
	err := h.st.Q.CreateOrder(r.Context(), commercesqlc.CreateOrderParams{
		OrderID:         in.OrderID,
		BuyerExternalID: in.BuyerExternalID,
		Sku:             in.SKU,
		ItemName:        in.ItemName,
		AmountCny:       in.AmountCNY,
		Status:          in.Status,
		DeliveredAt:     store.ToPGTimestamp(in.DeliveredAt),
		Carrier:         in.Carrier,
		TrackingNo:      in.TrackingNo,
		ShippingAddress: in.ShippingAddress,
		ShippingNote:    in.ShippingNote,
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
	middleware.WriteJSON(w, http.StatusOK, model.ShippingDetail{
		OrderID:         o.OrderID,
		Carrier:         o.Carrier,
		TrackingNo:      o.TrackingNo,
		Status:          o.Status,
		ShippingAddress: o.ShippingAddress,
		ShippingNote:    o.ShippingNote,
		Events:          events,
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
