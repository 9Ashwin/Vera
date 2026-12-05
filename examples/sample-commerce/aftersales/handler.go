package aftersales

import (
	"cmp"
	"context"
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
	"github.com/9Ashwin/vera/internal/ecommerce"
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
		r.Post("/{orderID}/red-flush", h.redFlushInvoice)
	})
	r.Get("/invoice-profiles", h.listInvoiceProfiles)
}

func toModelRefundBreakdown(in ecommerce.RefundBreakdown) *model.RefundBreakdown {
	return &model.RefundBreakdown{
		RefundMode:          in.RefundMode,
		CashRefundCNY:       in.CashRefundCNY,
		CashRefundStatus:    in.CashRefundStatus,
		BalanceRefundCNY:    in.BalanceRefundCNY,
		BalanceRefundStatus: in.BalanceRefundStatus,
		CouponRestoreStatus: in.CouponRestoreStatus,
		ShippingRefundCNY:   in.ShippingRefundCNY,
		ParcelID:            in.ParcelID,
	}
}

func parseRefundBreakdownJSON(raw []byte) *model.RefundBreakdown {
	if len(raw) <= 2 {
		return nil
	}
	var bd model.RefundBreakdown
	if json.Unmarshal(raw, &bd) != nil || bd.RefundMode == "" {
		return nil
	}
	return &bd
}

func (h *Handler) createRefund(w http.ResponseWriter, r *http.Request) {
	var req struct {
		BuyerID        string `json:"buyer_id"`
		OrderID        string `json:"order_id"`
		Reason         string `json:"reason"`
		RefundMode     string `json:"refund_mode"`
		ParcelID       string `json:"parcel_id"`
		ItemCount      int    `json:"item_count"`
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
				RefundID:        existing.RefundID,
				OrderID:         existing.OrderID,
				BuyerExternalID: existing.BuyerExternalID,
				AmountCNY:       existing.AmountCny,
				RefundBreakdown: parseRefundBreakdownJSON(existing.RefundBreakdownJson),
				Reason:          existing.Reason,
				Status:          existing.Status,
				CreatedAt:       existing.CreatedAt.Time,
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
	if o.FulfillmentState == "fulfillment_uncertain" || o.FulfillmentState == "fulfillment_pending" {
		middleware.WriteJSON(w, http.StatusConflict, map[string]string{"error": model.ErrFulfillmentUncertain.Error()})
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

	parcelRows, _ := qtx.ListOrderParcelsByOrder(r.Context(), o.OrderID)
	parcels := make([]ecommerce.OrderParcel, 0, len(parcelRows))
	for _, p := range parcelRows {
		parcels = append(parcels, ecommerce.OrderParcel{ParcelID: p.ParcelID, Status: p.Status})
	}
	ecomOrder := ecommerce.Order{
		OrderID:   o.OrderID,
		AmountCNY: o.AmountCny,
		PaymentBreakdown: &ecommerce.PaymentBreakdown{
			SubtotalCNY:        o.SubtotalCny,
			CouponDiscountCNY:  o.CouponDiscountCny,
			BalanceDeductedCNY: o.BalanceDeductedCny,
			ShippingFeeCNY:     o.ShippingFeeCny,
			CashPaidCNY:        o.CashPaidCny,
		},
		Parcels: parcels,
	}
	totalRefund, bd := ecommerce.ComputeRefundBreakdown(ecomOrder, req.RefundMode, req.ParcelID, req.ItemCount)
	bdRaw, _ := json.Marshal(bd)

	refundID := fmt.Sprintf("RF-%s-%d", o.OrderID, time.Now().Unix()%100000)
	var nullableKey pgtype.Text
	if idempKey != "" {
		nullableKey = pgtype.Text{String: idempKey, Valid: true}
	}
	if err := qtx.CreateRefund(r.Context(), commercesqlc.CreateRefundParams{
		RefundID:            refundID,
		OrderID:             o.OrderID,
		BuyerExternalID:     o.BuyerExternalID,
		AmountCny:           totalRefund,
		Reason:              req.Reason,
		RefundMode:          bd.RefundMode,
		RefundBreakdownJson: bdRaw,
		IdempotencyKey:      nullableKey,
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
		RefundID:        refundID,
		OrderID:         o.OrderID,
		BuyerExternalID: o.BuyerExternalID,
		AmountCNY:       totalRefund,
		RefundBreakdown: toModelRefundBreakdown(bd),
		Reason:          req.Reason,
		Status:          "refunded",
		CreatedAt:       time.Now(),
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
		RefundBreakdown: parseRefundBreakdownJSON(row.RefundBreakdownJson),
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
	if o.FulfillmentState == "fulfillment_uncertain" || o.FulfillmentState == "fulfillment_pending" {
		middleware.WriteJSON(w, http.StatusConflict, map[string]string{"error": model.ErrFulfillmentUncertain.Error()})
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

func invoiceAmountCNY(o model.Order) float64 {
	if o.PaymentBreakdown != nil && (o.PaymentBreakdown.CashPaidCNY > 0 || o.PaymentBreakdown.BalanceDeductedCny > 0) {
		return o.PaymentBreakdown.CashPaidCNY + o.PaymentBreakdown.BalanceDeductedCny
	}
	return o.AmountCNY
}

func orderDeliveredAt(o model.Order) (*time.Time, bool) {
	if o.Status == "delivered" {
		return o.DeliveredAt, true
	}
	for _, p := range o.Parcels {
		if p.Status == "delivered" {
			return p.DeliveredAt, true
		}
	}
	return nil, false
}

func saveDefaultInvoiceProfile(ctx context.Context, q *commercesqlc.Queries, buyerID, title, taxID, invType, email string) {
	titleType := "personal"
	if strings.Contains(invType, "corporate") || strings.TrimSpace(taxID) != "" {
		titleType = "corporate"
	}
	_ = q.ClearDefaultInvoiceProfiles(ctx, buyerID)
	profID := fmt.Sprintf("PROF-%s-%s", buyerID, titleType)
	_ = q.UpsertInvoiceProfile(ctx, commercesqlc.UpsertInvoiceProfileParams{
		ProfileID:       profID,
		BuyerExternalID: buyerID,
		TitleType:       titleType,
		Title:           title,
		TaxID:           taxID,
		Email:           email,
		IsDefault:       true,
	})
}

func (h *Handler) createInvoice(w http.ResponseWriter, r *http.Request) {
	var req struct {
		BuyerID     string `json:"buyer_id"`
		OrderID     string `json:"order_id"`
		Title       string `json:"title"`
		TaxID       string `json:"tax_id"`
		InvoiceType string `json:"invoice_type"`
		Email       string `json:"email"`
		SaveProfile bool   `json:"save_profile"`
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
	if o.FulfillmentState == "fulfillment_uncertain" || o.FulfillmentState == "fulfillment_pending" {
		middleware.WriteJSON(w, http.StatusConflict, map[string]string{"error": model.ErrFulfillmentUncertain.Error()})
		return
	}
	if o.Status == "refunded" {
		middleware.WriteJSON(w, http.StatusConflict, map[string]string{"error": model.ErrOrderAlreadyRefunded.Error()})
		return
	}
	delivAt, hasDelivered := orderDeliveredAt(o)
	if !hasDelivered {
		middleware.WriteJSON(w, http.StatusUnprocessableEntity, map[string]string{"error": model.ErrInvoiceOrderNotReady.Error()})
		return
	}
	if delivAt != nil && time.Since(*delivAt) > 30*24*time.Hour {
		middleware.WriteJSON(w, http.StatusUnprocessableEntity, map[string]string{"error": model.ErrInvoiceWindowExceeded.Error()})
		return
	}
	if _, err := h.st.Q.GetActiveInvoiceByOrder(r.Context(), o.OrderID); err == nil {
		middleware.WriteJSON(w, http.StatusConflict, map[string]string{"error": model.ErrInvoiceAlreadyIssued.Error()})
		return
	}

	title := cmp.Or(strings.TrimSpace(req.Title), "个人")
	taxID := strings.TrimSpace(req.TaxID)
	invType := cmp.Or(strings.TrimSpace(req.InvoiceType), "personal_electronic")
	email := strings.TrimSpace(req.Email)
	status := "issued"
	if invType == "corporate_vat_special" {
		status = "pending"
	}
	invID := fmt.Sprintf("INV-%s-%d", o.OrderID, time.Now().UnixNano()%100000)
	pdfURL := fmt.Sprintf("/api/v1/commerce/invoices/%s.pdf", invID)
	invAmt := invoiceAmountCNY(o)

	if err := h.st.Q.InsertInvoice(r.Context(), commercesqlc.InsertInvoiceParams{
		InvoiceID:       invID,
		OrderID:         o.OrderID,
		BuyerExternalID: o.BuyerExternalID,
		Title:           title,
		TaxID:           taxID,
		InvoiceType:     invType,
		Email:           email,
		AmountCny:       invAmt,
		Status:          status,
		RedStatus:       "none",
		PdfUrl:          pdfURL,
	}); err != nil {
		middleware.WriteJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	if req.SaveProfile {
		saveDefaultInvoiceProfile(r.Context(), h.st.Q, o.BuyerExternalID, title, taxID, invType, email)
	}
	now := time.Now().UTC()
	middleware.WriteJSON(w, http.StatusCreated, model.InvoiceRecord{
		InvoiceID:       invID,
		OrderID:         o.OrderID,
		BuyerExternalID: o.BuyerExternalID,
		Title:           title,
		TaxID:           taxID,
		InvoiceType:     invType,
		Email:           email,
		AmountCNY:       invAmt,
		Status:          status,
		RedStatus:       "none",
		PDFURL:          pdfURL,
		CreatedAt:       now,
		UpdatedAt:       now,
	})
}

func (h *Handler) redFlushInvoice(w http.ResponseWriter, r *http.Request) {
	var req struct {
		BuyerID     string `json:"buyer_id"`
		Title       string `json:"title"`
		TaxID       string `json:"tax_id"`
		InvoiceType string `json:"invoice_type"`
		Email       string `json:"email"`
		SaveProfile bool   `json:"save_profile"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		middleware.WriteJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
		return
	}
	orderID := strings.TrimSpace(chi.URLParam(r, "orderID"))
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

	tx, err := h.st.Pool.Begin(r.Context())
	if err != nil {
		middleware.WriteJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	defer func() { _ = tx.Rollback(r.Context()) }()
	qtx := h.st.Q.WithTx(tx)

	prev, err := qtx.GetActiveInvoiceByOrder(r.Context(), o.OrderID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			middleware.WriteJSON(w, http.StatusNotFound, map[string]string{"error": model.ErrInvoiceNotFound.Error()})
			return
		}
		middleware.WriteJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	if err := qtx.VoidActiveInvoiceByOrder(r.Context(), o.OrderID); err != nil {
		middleware.WriteJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}

	title := cmp.Or(strings.TrimSpace(req.Title), prev.Title)
	taxID := cmp.Or(strings.TrimSpace(req.TaxID), prev.TaxID)
	invType := cmp.Or(strings.TrimSpace(req.InvoiceType), prev.InvoiceType)
	email := cmp.Or(strings.TrimSpace(req.Email), prev.Email)
	status := "issued"
	if invType == "corporate_vat_special" {
		status = "pending"
	}
	invID := fmt.Sprintf("INV-%s-%d", o.OrderID, time.Now().UnixNano()%100000)
	pdfURL := fmt.Sprintf("/api/v1/commerce/invoices/%s.pdf", invID)
	invAmt := invoiceAmountCNY(o)

	if err := qtx.InsertInvoice(r.Context(), commercesqlc.InsertInvoiceParams{
		InvoiceID:       invID,
		OrderID:         o.OrderID,
		BuyerExternalID: o.BuyerExternalID,
		Title:           title,
		TaxID:           taxID,
		InvoiceType:     invType,
		Email:           email,
		AmountCny:       invAmt,
		Status:          status,
		RedStatus:       "red_issued",
		PdfUrl:          pdfURL,
	}); err != nil {
		middleware.WriteJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	if req.SaveProfile {
		saveDefaultInvoiceProfile(r.Context(), qtx, o.BuyerExternalID, title, taxID, invType, email)
	}
	if err := tx.Commit(r.Context()); err != nil {
		middleware.WriteJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	now := time.Now().UTC()
	middleware.WriteJSON(w, http.StatusOK, model.InvoiceRecord{
		InvoiceID:       invID,
		OrderID:         o.OrderID,
		BuyerExternalID: o.BuyerExternalID,
		Title:           title,
		TaxID:           taxID,
		InvoiceType:     invType,
		Email:           email,
		AmountCNY:       invAmt,
		Status:          status,
		RedStatus:       "red_issued",
		PDFURL:          pdfURL,
		CreatedAt:       now,
		UpdatedAt:       now,
	})
}

func (h *Handler) getInvoiceByOrder(w http.ResponseWriter, r *http.Request) {
	orderID := strings.TrimSpace(chi.URLParam(r, "orderID"))
	buyerID := strings.TrimSpace(r.URL.Query().Get("buyer_id"))
	if buyerID != "" {
		o, err := h.st.LoadOrder(r.Context(), orderID)
		if err != nil {
			if errors.Is(err, model.ErrOrderNotFound) {
				middleware.WriteJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
				return
			}
			middleware.WriteJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		if o.BuyerExternalID != buyerID {
			middleware.WriteJSON(w, http.StatusForbidden, map[string]string{"error": model.ErrOrderForbidden.Error()})
			return
		}
	}
	row, err := h.st.Q.GetActiveInvoiceByOrder(r.Context(), orderID)
	if errors.Is(err, pgx.ErrNoRows) {
		row, err = h.st.Q.GetLatestInvoiceByOrder(r.Context(), orderID)
	}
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
		Email:           row.Email,
		AmountCNY:       row.AmountCny,
		Status:          row.Status,
		RedStatus:       row.RedStatus,
		PDFURL:          row.PdfUrl,
		CreatedAt:       row.CreatedAt.Time,
		UpdatedAt:       row.UpdatedAt.Time,
	})
}

func (h *Handler) listInvoiceProfiles(w http.ResponseWriter, r *http.Request) {
	buyerID := strings.TrimSpace(r.URL.Query().Get("buyer_id"))
	if buyerID == "" {
		middleware.WriteJSON(w, http.StatusOK, map[string]any{"profiles": []model.InvoiceProfile{}})
		return
	}
	rows, err := h.st.Q.ListInvoiceProfilesByBuyer(r.Context(), buyerID)
	if err != nil {
		middleware.WriteJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	out := make([]model.InvoiceProfile, 0, len(rows))
	for _, row := range rows {
		out = append(out, model.InvoiceProfile{
			ProfileID:       row.ProfileID,
			BuyerExternalID: row.BuyerExternalID,
			TitleType:       row.TitleType,
			Title:           row.Title,
			TaxID:           row.TaxID,
			Email:           row.Email,
			IsDefault:       row.IsDefault,
			CreatedAt:       row.CreatedAt.Time,
		})
	}
	middleware.WriteJSON(w, http.StatusOK, map[string]any{"profiles": out})
}
