package handlers

import (
	"cmp"
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/9Ashwin/vera/internal/apperror"
	"github.com/9Ashwin/vera/internal/auth"
	"github.com/9Ashwin/vera/internal/db/sqlc"
	"github.com/9Ashwin/vera/internal/ecommerce"
	"github.com/9Ashwin/vera/internal/settings"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

// MaskPhone masks a buyer phone number while keeping country/prefix and last 4 digits.
func MaskPhone(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	runes := []rune(trimmed)
	n := len(runes)
	if n >= 7 {
		return string(runes[:3]) + "****" + string(runes[n-4:])
	}
	if n >= 3 {
		return string(runes[:1]) + "***" + string(runes[n-1:])
	}
	return "***"
}

// MaskShippingAddress masks detailed street, building, and room segments while keeping district/city context.
func MaskShippingAddress(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	// Strip optional "Recipient · Address" checkout prefix cleanly.
	if rec, addr, hasRec := strings.Cut(trimmed, " · "); hasRec {
		recRunes := []rune(strings.TrimSpace(rec))
		recMask := "*"
		if len(recRunes) > 0 {
			recMask = string(recRunes[:1]) + strings.Repeat("*", max(1, len(recRunes)-1))
		}
		return recMask + " · " + maskAddressCore(addr)
	}
	return maskAddressCore(trimmed)
}

func maskAddressCore(addr string) string {
	s := strings.TrimSpace(addr)
	if s == "" {
		return ""
	}
	// Chinese district boundary (e.g. "上海市浦东新区", "北京市朝阳区", "杭州市余杭区").
	for _, marker := range []string{"新区", "区", "县", "旗", "镇"} {
		if idx := strings.Index(s, marker); idx >= 0 {
			end := idx + len(marker)
			if end < len(s) {
				return s[:end] + "****"
			}
		}
	}
	// English comma-separated street + city/state (e.g. "742 Evergreen Terrace, San Francisco, CA").
	if comma := strings.Index(s, ","); comma > 0 && comma+1 < len(s) {
		return "****," + s[comma+1:]
	}
	n := utf8.RuneCountInString(s)
	if n <= 4 {
		return "****"
	}
	runes := []rune(s)
	return string(runes[:4]) + "****"
}

func maskOrderPII(orders []ecommerce.Order) []ecommerce.Order {
	masked := make([]ecommerce.Order, len(orders))
	for i, ord := range orders {
		ord.ShippingAddress = MaskShippingAddress(ord.ShippingAddress)
		masked[i] = ord
	}
	return masked
}

func visitorOrderTabs() []map[string]string {
	return []map[string]string{
		{"id": "all", "label": "全部订单"},
		{"id": "pending_shipment", "label": "待发货/核验"},
		{"id": "in_transit", "label": "运输中"},
		{"id": "delivered", "label": "已签收"},
		{"id": "after_sales", "label": "售后中"},
		{"id": "invoiceable", "label": "可开票"},
	}
}

func buildServiceHoursHint(ctx context.Context, settingsSvc *settings.Service, wsID uuid.UUID) map[string]any {
	hint := map[string]any{
		"enabled":   false,
		"is_online": true,
		"summary":   "09:00-18:00",
		"timezone":  "Asia/Shanghai",
	}
	if settingsSvc == nil {
		return hint
	}
	dto, err := settingsSvc.Get(ctx, wsID)
	if err != nil {
		return hint
	}
	cfg := settings.WorkingHoursConfig{
		Enabled:         dto.WorkingHoursEnabled,
		Timezone:        dto.WorkingTimezone,
		Schedule:        dto.WorkingHours,
		OffHoursMessage: dto.OffHoursMessage,
	}
	now := time.Now()
	isOnline := settings.IsWithinWorkingHours(cfg, now)
	summary := "09:00-18:00"
	if mon, ok := dto.WorkingHours["mon"]; ok && mon.Start != "" && mon.End != "" {
		summary = mon.Start + "-" + mon.End
	}
	hint["enabled"] = dto.WorkingHoursEnabled
	hint["is_online"] = isOnline
	hint["summary"] = summary
	hint["timezone"] = cmp.Or(dto.WorkingTimezone, "Asia/Shanghai")
	if strings.TrimSpace(dto.OffHoursMessage) != "" {
		hint["off_hours_message"] = dto.OffHoursMessage
	}
	return hint
}

func (h *OpsPhase2Handler) lookupMaskedBuyerPhone(ctx context.Context, externalID string) string {
	sp, ok := h.ecomSvc.(ecommerce.StorefrontProvider)
	if !ok {
		return ""
	}
	cust, err := sp.GetCustomer(ctx, externalID)
	if err != nil {
		return ""
	}
	return MaskPhone(cust.Phone)
}

// RevealCRMPII returns an unmasked phone or shipping_address on explicit Operator+ request
// and synchronously writes a non-plaintext crm.pii_revealed audit log record.
func (h *OpsPhase2Handler) RevealCRMPII(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	convID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_id", "invalid conversation id"))
		return
	}
	var req struct {
		Field   string `json:"field"`
		OrderID string `json:"order_id"`
		Reason  string `json:"reason"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_json", "invalid request body"))
		return
	}

	field := strings.TrimSpace(strings.ToLower(req.Field))
	orderID := strings.TrimSpace(req.OrderID)
	if field != "phone" && field != "shipping_address" {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_field", "field must be 'phone' or 'shipping_address'"))
		return
	}
	if field == "shipping_address" && orderID == "" {
		apperror.WriteHTTP(w, apperror.BadRequest("order_id_required", "order_id is required to reveal shipping_address"))
		return
	}

	conv, err := h.convSvc.Get(r.Context(), p.WorkspaceID, convID)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	visitorID := uuid.UUID(conv.VisitorID.Bytes)
	vis, err := h.queries.GetVisitorByID(r.Context(), sqlc.GetVisitorByIDParams{
		WorkspaceID: pgtype.UUID{Bytes: p.WorkspaceID, Valid: true},
		ID:          pgtype.UUID{Bytes: visitorID, Valid: true},
	})
	if err != nil {
		apperror.WriteHTTP(w, apperror.Internal("load visitor profile", err))
		return
	}

	var plaintext string
	switch field {
	case "phone":
		sp, ok := h.ecomSvc.(ecommerce.StorefrontProvider)
		if !ok {
			apperror.WriteHTTP(w, apperror.NotFound("phone_not_found", "buyer phone unavailable"))
			return
		}
		cust, cErr := sp.GetCustomer(r.Context(), vis.ExternalID)
		if cErr != nil || strings.TrimSpace(cust.Phone) == "" {
			apperror.WriteHTTP(w, apperror.NotFound("phone_not_found", "buyer phone unavailable"))
			return
		}
		plaintext = strings.TrimSpace(cust.Phone)
	case "shipping_address":
		ord, oErr := h.ecomSvc.QueryOrder(r.Context(), vis.ExternalID, orderID)
		if oErr != nil {
			apperror.WriteHTTP(w, apperror.NotFound("order_not_found", oErr.Error()))
			return
		}
		if strings.TrimSpace(ord.ShippingAddress) == "" {
			apperror.WriteHTTP(w, apperror.NotFound("address_not_found", "shipping address unavailable"))
			return
		}
		plaintext = strings.TrimSpace(ord.ShippingAddress)
	}

	if h.authSvc != nil {
		// Never store plaintext PII values inside audit_logs payload.
		auditPayload := map[string]any{
			"visitor_id": visitorID.String(),
			"field":      field,
			"reason":     cmp.Or(strings.TrimSpace(req.Reason), "operator_crm_inspection"),
			"actor_role": string(p.Role),
		}
		if orderID != "" {
			auditPayload["order_id"] = orderID
		}
		if aErr := h.authSvc.RecordAudit(
			r.Context(),
			p.WorkspaceID,
			"operator",
			p.SubjectID.String(),
			"crm.pii_revealed",
			"conversation",
			convID.String(),
			auditPayload,
		); aErr != nil {
			apperror.WriteHTTP(w, apperror.Internal("record pii audit", aErr))
			return
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"field":              field,
		"order_id":           orderID,
		"value":              plaintext,
		"expires_in_seconds": 60,
	})
}
