package aftersales

import (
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
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// Handler serves idempotent refunds, returns (RMA), and electronic invoices.
type Handler struct {
	st *store.Store
}

func NewHandler(st *store.Store) *Handler {
	return &Handler{st: st}
}

func (h *Handler) RegisterRoutes(r chi.Router) {
	r.Route("/refunds", func(r chi.Router) {
		r.Post("/", h.createRefund)
		r.Get("/{id}", h.getRefund)
	})
	r.Route("/returns", func(r chi.Router) {
		r.Post("/", h.createReturn)
		r.Get("/{id}", h.getReturn)
	})
	r.Route("/invoices", func(r chi.Router) {
		r.Post("/", h.createInvoice)
		r.Get("/{orderID}", h.getInvoiceByOrder)
	})
}

func (h *Handler) createRefund(w http.ResponseWriter, r *http.Request) {
	var req struct {
		BuyerID        string `json:"buyer_id"`
		OrderID        string `json:"order_id"`
		Reason         string `json:"reason"`
		IdempotencyKey string `json:"idempotency_key"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		middleware.WriteJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
		return
	}
	idempKey := strings.TrimSpace(req.IdempotencyKey)
	if idempKey == "" {
		idempKey = strings.TrimSpace(r.Header.Get("X-Idempotency-Key"))
	}

	tx, err := h.st.Pool.Begin(r.Context())
	if err != nil {
		middleware.WriteJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	defer func() { _ = tx.Rollback(r.Context()) }()

	qtx := h.st.Q.WithTx(tx)

	if idempKey != "" {
		if existing, err := qtx.GetRefundByIdempotencyKey(r.Context(), pgtype.Text{String: idempKey, Valid: true}); err == nil {
			middleware.WriteJSON(w, http.StatusOK, model.RefundRecord{
				RefundID:  existing.RefundID,
				OrderID:   existing.OrderID,
				AmountCNY: existing.AmountCny,
				Reason:    existing.Reason,
				Status:    existing.Status,
				CreatedAt: existing.CreatedAt.Time,
			})
			return
		}
	}

	o, err := qtx.GetOrderForUpdate(r.Context(), strings.TrimSpace(req.OrderID))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			middleware.WriteJSON(w, http.StatusNotFound, map[string]string{"error": model.ErrOrderNotFound.Error()})
			return
		}
		middleware.WriteJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	if req.BuyerID != "" && o.BuyerExternalID != req.BuyerID {
		middleware.WriteJSON(w, http.StatusForbidden, map[string]string{"error": model.ErrOrderForbidden.Error()})
		return
	}
	if o.Status == "refunded" {
		middleware.WriteJSON(w, http.StatusConflict, map[string]string{"error": model.ErrOrderAlreadyRefunded.Error()})
		return
	}
	if o.DeliveredAt.Valid && time.Since(o.DeliveredAt.Time) > 7*24*time.Hour {
		middleware.WriteJSON(w, http.StatusUnprocessableEntity, map[string]string{"error": model.ErrWindowExceeded.Error()})
		return
	}

	refundID := fmt.Sprintf("RF-%s-%d", o.OrderID, time.Now().Unix()%100000)
	var nullableKey pgtype.Text
	if idempKey != "" {
		nullableKey = pgtype.Text{String: idempKey, Valid: true}
	}
	if err := qtx.CreateRefund(r.Context(), commercesqlc.CreateRefundParams{
		RefundID:        refundID,
		OrderID:         o.OrderID,
		BuyerExternalID: o.BuyerExternalID,
		AmountCny:       o.AmountCny,
		Reason:          req.Reason,
		IdempotencyKey:  nullableKey,
	}); err != nil {
		middleware.WriteJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	if err := qtx.MarkOrderRefunded(r.Context(), commercesqlc.MarkOrderRefundedParams{
		RefundID: refundID,
		OrderID:  o.OrderID,
	}); err != nil {
		middleware.WriteJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		middleware.WriteJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}

	middleware.WriteJSON(w, http.StatusCreated, model.RefundRecord{
		RefundID:  refundID,
		OrderID:   o.OrderID,
		AmountCNY: o.AmountCny,
		Reason:    req.Reason,
		Status:    "refunded",
		CreatedAt: time.Now(),
	})
}

func (h *Handler) getRefund(w http.ResponseWriter, r *http.Request) {
	row, err := h.st.Q.GetRefundByID(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			middleware.WriteJSON(w, http.StatusNotFound, map[string]string{"error": "refund not found"})
			return
		}
		middleware.WriteJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	middleware.WriteJSON(w, http.StatusOK, model.RefundRecord{
		RefundID:        row.RefundID,
		OrderID:         row.OrderID,
		BuyerExternalID: row.BuyerExternalID,
		AmountCNY:       row.AmountCny,
		Reason:          row.Reason,
		Status:          row.Status,
		CreatedAt:       row.CreatedAt.Time,
	})
}

func (h *Handler) createReturn(w http.ResponseWriter, r *http.Request) {
	var req struct {
		BuyerID string `json:"buyer_id"`
		OrderID string `json:"order_id"`
		Reason  string `json:"reason"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		middleware.WriteJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
		return
	}
	o, err := h.st.LoadOrder(r.Context(), req.OrderID)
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
	if o.DeliveredAt != nil && time.Since(*o.DeliveredAt) > 7*24*time.Hour {
		middleware.WriteJSON(w, http.StatusUnprocessableEntity, map[string]string{"error": model.ErrWindowExceeded.Error()})
		return
	}

	returnID := "RT-" + o.OrderID
	addr := "浙江省杭州市余杭区仓前售后仓 1 号门（收件人：Vera售后中心）"
	_ = h.st.Q.UpsertReturn(r.Context(), commercesqlc.UpsertReturnParams{
		ReturnID:        returnID,
		OrderID:         o.OrderID,
		BuyerExternalID: o.BuyerExternalID,
		Reason:          req.Reason,
		ReturnAddress:   addr,
	})
	_ = h.st.Q.MarkOrderReturnRequested(r.Context(), o.OrderID)

	middleware.WriteJSON(w, http.StatusCreated, model.ReturnRecord{
		ReturnID:      returnID,
		OrderID:       o.OrderID,
		Reason:        req.Reason,
		ReturnAddress: addr,
		Status:        "return_requested",
		CreatedAt:     time.Now(),
	})
}

func (h *Handler) getReturn(w http.ResponseWriter, r *http.Request) {
	row, err := h.st.Q.GetReturnByID(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			middleware.WriteJSON(w, http.StatusNotFound, map[string]string{"error": "return not found"})
			return
		}
		middleware.WriteJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	middleware.WriteJSON(w, http.StatusOK, model.ReturnRecord{
		ReturnID:        row.ReturnID,
		OrderID:         row.OrderID,
		BuyerExternalID: row.BuyerExternalID,
		Reason:          row.Reason,
		ReturnAddress:   row.ReturnAddress,
		Status:          row.Status,
		CreatedAt:       row.CreatedAt.Time,
	})
}

func (h *Handler) createInvoice(w http.ResponseWriter, r *http.Request) {
	var req struct {
		BuyerID     string `json:"buyer_id"`
		OrderID     string `json:"order_id"`
		Title       string `json:"title"`
		TaxID       string `json:"tax_id"`
		InvoiceType string `json:"invoice_type"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		middleware.WriteJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
		return
	}
	o, err := h.st.LoadOrder(r.Context(), req.OrderID)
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
	if strings.TrimSpace(req.Title) == "" {
		req.Title = "个人"
	}
	if strings.TrimSpace(req.InvoiceType) == "" {
		req.InvoiceType = "personal_electronic"
	}
	invID := "INV-" + o.OrderID
	err = h.st.Q.UpsertInvoice(r.Context(), commercesqlc.UpsertInvoiceParams{
		InvoiceID:       invID,
		OrderID:         o.OrderID,
		BuyerExternalID: o.BuyerExternalID,
		Title:           req.Title,
		TaxID:           req.TaxID,
		InvoiceType:     req.InvoiceType,
		AmountCny:       o.AmountCNY,
	})
	if err != nil {
		middleware.WriteJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	middleware.WriteJSON(w, http.StatusCreated, model.InvoiceRecord{
		InvoiceID:       invID,
		OrderID:         o.OrderID,
		BuyerExternalID: o.BuyerExternalID,
		Title:           req.Title,
		TaxID:           req.TaxID,
		InvoiceType:     req.InvoiceType,
		AmountCNY:       o.AmountCNY,
		Status:          "issued",
		CreatedAt:       time.Now(),
	})
}

func (h *Handler) getInvoiceByOrder(w http.ResponseWriter, r *http.Request) {
	row, err := h.st.Q.GetInvoiceByOrder(r.Context(), chi.URLParam(r, "orderID"))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			middleware.WriteJSON(w, http.StatusNotFound, map[string]string{"error": "invoice not found"})
			return
		}
		middleware.WriteJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	middleware.WriteJSON(w, http.StatusOK, model.InvoiceRecord{
		InvoiceID:       row.InvoiceID,
		OrderID:         row.OrderID,
		BuyerExternalID: row.BuyerExternalID,
		Title:           row.Title,
		TaxID:           row.TaxID,
		InvoiceType:     row.InvoiceType,
		AmountCNY:       row.AmountCny,
		Status:          row.Status,
		CreatedAt:       row.CreatedAt.Time,
	})
}
