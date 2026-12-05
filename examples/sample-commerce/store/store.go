package store

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/9Ashwin/vera/examples/sample-commerce/model"
	commercesqlc "github.com/9Ashwin/vera/examples/sample-commerce/sqlc"
	"github.com/9Ashwin/vera/internal/ecommerce"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Store wraps pgxpool and sqlc-generated typed queries for the independent commerce schema.
type Store struct {
	Pool *pgxpool.Pool
	Q    *commercesqlc.Queries
}

func New(pool *pgxpool.Pool) *Store {
	return &Store{
		Pool: pool,
		Q:    commercesqlc.New(pool),
	}
}

func (st *Store) Ping(ctx context.Context) error {
	return st.Pool.Ping(ctx)
}

func ToPGTimestamp(t *time.Time) pgtype.Timestamptz {
	if t == nil {
		return pgtype.Timestamptz{}
	}
	return pgtype.Timestamptz{Time: *t, Valid: true}
}

func FromPGTimestamp(ts pgtype.Timestamptz) *time.Time {
	if !ts.Valid {
		return nil
	}
	t := ts.Time
	return &t
}

func (st *Store) InitSchemaAndSeed(ctx context.Context, schemaDDL string) error {
	if _, err := st.Pool.Exec(ctx, schemaDDL); err != nil {
		return fmt.Errorf("init commerce schema: %w", err)
	}
	if _, err := st.Pool.Exec(ctx, `
		ALTER TABLE commerce.orders ADD COLUMN IF NOT EXISTS sku TEXT NOT NULL DEFAULT '';
		ALTER TABLE commerce.orders ADD COLUMN IF NOT EXISTS shipping_address TEXT NOT NULL DEFAULT '';
		ALTER TABLE commerce.orders ADD COLUMN IF NOT EXISTS subtotal_cny DOUBLE PRECISION NOT NULL DEFAULT 0;
		ALTER TABLE commerce.orders ADD COLUMN IF NOT EXISTS coupon_discount_cny DOUBLE PRECISION NOT NULL DEFAULT 0;
		ALTER TABLE commerce.orders ADD COLUMN IF NOT EXISTS balance_deducted_cny DOUBLE PRECISION NOT NULL DEFAULT 0;
		ALTER TABLE commerce.orders ADD COLUMN IF NOT EXISTS shipping_fee_cny DOUBLE PRECISION NOT NULL DEFAULT 0;
		ALTER TABLE commerce.orders ADD COLUMN IF NOT EXISTS cash_paid_cny DOUBLE PRECISION NOT NULL DEFAULT 0;
		ALTER TABLE commerce.orders ADD COLUMN IF NOT EXISTS item_snapshot_json JSONB NOT NULL DEFAULT '{}'::jsonb;
		ALTER TABLE commerce.orders ADD COLUMN IF NOT EXISTS fulfillment_state TEXT NOT NULL DEFAULT 'normal';
		ALTER TABLE commerce.shipment_events ADD COLUMN IF NOT EXISTS parcel_id TEXT NOT NULL DEFAULT '';
		CREATE INDEX IF NOT EXISTS idx_commerce_shipment_events_order_parcel ON commerce.shipment_events(order_id, parcel_id, occurred_at DESC);
		ALTER TABLE commerce.refunds ADD COLUMN IF NOT EXISTS refund_mode TEXT NOT NULL DEFAULT 'full';
		ALTER TABLE commerce.refunds ADD COLUMN IF NOT EXISTS refund_breakdown_json JSONB NOT NULL DEFAULT '{}'::jsonb;
		ALTER TABLE commerce.invoices ADD COLUMN IF NOT EXISTS email TEXT NOT NULL DEFAULT '';
		ALTER TABLE commerce.invoices ADD COLUMN IF NOT EXISTS red_status TEXT NOT NULL DEFAULT 'none';
		ALTER TABLE commerce.invoices ADD COLUMN IF NOT EXISTS pdf_url TEXT NOT NULL DEFAULT '';
		ALTER TABLE commerce.invoices ADD COLUMN IF NOT EXISTS updated_at TIMESTAMPTZ NOT NULL DEFAULT now();
		ALTER TABLE commerce.invoices DROP CONSTRAINT IF EXISTS invoices_order_id_key;
		CREATE UNIQUE INDEX IF NOT EXISTS idx_commerce_invoices_active_order ON commerce.invoices(order_id) WHERE status <> 'voided';
		ALTER TABLE commerce.inventory ADD COLUMN IF NOT EXISTS subtitle TEXT NOT NULL DEFAULT '';
		ALTER TABLE commerce.inventory ADD COLUMN IF NOT EXISTS description TEXT NOT NULL DEFAULT '';
		ALTER TABLE commerce.inventory ADD COLUMN IF NOT EXISTS category TEXT NOT NULL DEFAULT 'audio';
		ALTER TABLE commerce.inventory ADD COLUMN IF NOT EXISTS image_url TEXT NOT NULL DEFAULT '';
		ALTER TABLE commerce.inventory ADD COLUMN IF NOT EXISTS specs_json JSONB NOT NULL DEFAULT '[]'::jsonb;
		ALTER TABLE commerce.inventory ADD COLUMN IF NOT EXISTS warranty_policy TEXT NOT NULL DEFAULT '7天无理由退货 · 1年官方质保';
	`); err != nil {
		return fmt.Errorf("upgrade commerce columns: %w", err)
	}
	if err := st.seedInventory(ctx); err != nil {
		return err
	}
	if err := st.seedCustomers(ctx); err != nil {
		return err
	}
	if err := st.seedOrders(ctx); err != nil {
		return err
	}
	return st.seedShipmentEvents(ctx)
}

func (st *Store) seedCustomers(ctx context.Context) error {
	for _, c := range ecommerce.CanonicalDemoCustomers() {
		if err := st.Q.SeedCustomer(ctx, commercesqlc.SeedCustomerParams{
			CustomerID:     c.CustomerID,
			Handle:         c.Handle,
			DisplayName:    c.DisplayName,
			PasswordHash:   "!",
			Phone:          c.Phone,
			DefaultAddress: c.DefaultAddress,
		}); err != nil {
			return fmt.Errorf("seed commerce customer %s: %w", c.CustomerID, err)
		}
	}
	return nil
}

func (st *Store) seedInventory(ctx context.Context) error {
	for _, it := range ecommerce.CanonicalCatalog() {
		specsRaw, _ := json.Marshal(it.Specs)
		if err := st.Q.SeedInventoryItem(ctx, commercesqlc.SeedInventoryItemParams{
			Sku:            it.SKU,
			ItemName:       it.ItemName,
			PriceCny:       it.PriceCNY,
			Available:      int32(it.Available),
			Warehouse:      it.Warehouse,
			Subtitle:       it.Subtitle,
			Description:    it.Description,
			Category:       it.Category,
			ImageUrl:       it.ImageURL,
			SpecsJson:      specsRaw,
			WarrantyPolicy: it.WarrantyPolicy,
		}); err != nil {
			return fmt.Errorf("seed inventory %s: %w", it.SKU, err)
		}
		if err := st.Q.UpsertInventoryMetadata(ctx, commercesqlc.UpsertInventoryMetadataParams{
			Subtitle:       it.Subtitle,
			Description:    it.Description,
			Column3:        it.Category,
			ImageUrl:       it.ImageURL,
			SpecsJson:      specsRaw,
			WarrantyPolicy: it.WarrantyPolicy,
			Sku:            it.SKU,
		}); err != nil {
			return fmt.Errorf("sync inventory metadata %s: %w", it.SKU, err)
		}
	}
	return nil
}

// ToInventoryItem converts a generated CommerceInventory row into an API-ready model.InventoryItem.
func ToInventoryItem(row commercesqlc.CommerceInventory) model.InventoryItem {
	var specs []string
	if len(row.SpecsJson) > 0 {
		_ = json.Unmarshal(row.SpecsJson, &specs)
	}
	return model.InventoryItem{
		SKU:            row.Sku,
		ItemName:       row.ItemName,
		PriceCNY:       row.PriceCny,
		Available:      int(row.Available),
		Warehouse:      row.Warehouse,
		Subtitle:       row.Subtitle,
		Description:    row.Description,
		Category:       cmp.Or(row.Category, "audio"),
		ImageURL:       row.ImageUrl,
		Specs:          specs,
		WarrantyPolicy: row.WarrantyPolicy,
		UpdatedAt:      row.UpdatedAt.Time,
	}
}

func toModelPayment(in *ecommerce.PaymentBreakdown, fallbackAmt float64) *model.PaymentBreakdown {
	if in != nil {
		return &model.PaymentBreakdown{
			SubtotalCNY:        in.SubtotalCNY,
			CouponDiscountCNY:  in.CouponDiscountCNY,
			BalanceDeductedCny: in.BalanceDeductedCNY,
			ShippingFeeCNY:     in.ShippingFeeCNY,
			CashPaidCNY:        in.CashPaidCNY,
		}
	}
	return &model.PaymentBreakdown{SubtotalCNY: fallbackAmt, CashPaidCNY: fallbackAmt}
}

func toModelSnapshot(in *ecommerce.OrderItemSnapshot) *model.OrderItemSnapshot {
	if in == nil {
		return nil
	}
	return &model.OrderItemSnapshot{
		SKU:            in.SKU,
		ItemName:       in.ItemName,
		Specs:          in.Specs,
		UnitPriceCNY:   in.UnitPriceCNY,
		Quantity:       in.Quantity,
		ImageURL:       in.ImageURL,
		WarrantyPolicy: in.WarrantyPolicy,
		CapturedAt:     in.CapturedAt,
	}
}

func (st *Store) seedOrders(ctx context.Context) error {
	now := time.Now()
	d3 := now.Add(-72 * time.Hour)
	d2 := now.Add(-48 * time.Hour)
	d1 := now.Add(-24 * time.Hour)

	canonOrders := ecommerce.CanonicalDemoOrders(now)
	seeds := make([]model.Order, 0, len(canonOrders)+4)
	var parcelSeeds []ecommerce.OrderParcel
	for _, o := range canonOrders {
		var delivered *time.Time
		if !o.DeliveredAt.IsZero() {
			t := o.DeliveredAt
			delivered = &t
		}
		parcelSeeds = append(parcelSeeds, o.Parcels...)
		seeds = append(seeds, model.Order{
			OrderID:          o.OrderID,
			BuyerExternalID:  o.BuyerExternalID,
			SKU:              o.SKU,
			ItemName:         o.ItemName,
			AmountCNY:        o.AmountCNY,
			PaymentBreakdown: toModelPayment(o.PaymentBreakdown, o.AmountCNY),
			ItemSnapshot:     toModelSnapshot(o.ItemSnapshot),
			FulfillmentState: cmp.Or(o.FulfillmentState, "normal"),
			Status:           o.Status,
			DeliveredAt:      delivered,
			Carrier:          o.Carrier,
			TrackingNo:       o.TrackingNo,
			ShippingAddress:  o.ShippingAddress,
			ShippingNote:     o.ShippingNote,
			RefundID:         o.RefundID,
		})
	}
	seeds = append(seeds,
		model.Order{
			OrderID: "GLB-10086", BuyerExternalID: "buyer-global-alice", SKU: "SKU-ANC-PRO",
			ItemName: "Wireless ANC Headphones Pro", AmountCNY: 199.00, Status: "delivered",
			PaymentBreakdown: &model.PaymentBreakdown{SubtotalCNY: 199.00, CashPaidCNY: 199.00}, FulfillmentState: "normal",
			DeliveredAt: &d3, Carrier: "DHL Express", TrackingNo: "DHL100860001",
			ShippingAddress: "742 Evergreen Terrace, San Francisco, CA",
			ShippingNote:    "Delivered & signed by recipient (3 days ago)",
		},
		model.Order{
			OrderID: "GLB-10087", BuyerExternalID: "buyer-global-alice", SKU: "SKU-WATCH-ULTRA",
			ItemName: "Flagship Smart Watch Ultra", AmountCNY: 1299.00, Status: "delivered",
			PaymentBreakdown: &model.PaymentBreakdown{SubtotalCNY: 1299.00, CashPaidCNY: 1299.00}, FulfillmentState: "normal",
			DeliveredAt: &d2, Carrier: "DHL Express", TrackingNo: "DHL100870002",
			ShippingAddress: "742 Evergreen Terrace, San Francisco, CA",
			ShippingNote:    "Delivered to front desk (2 days ago)",
		},
		model.Order{
			OrderID: "GLB-20001", BuyerExternalID: "buyer-global-bob", SKU: "SKU-KB-87",
			ItemName: "Mechanical Keyboard 87-Key", AmountCNY: 359.00, Status: "in_transit",
			PaymentBreakdown: &model.PaymentBreakdown{SubtotalCNY: 359.00, CashPaidCNY: 359.00}, FulfillmentState: "normal",
			Carrier: "FedEx Priority", TrackingNo: "FDX200010009",
			ShippingAddress: "350 Fifth Ave, New York, NY",
			ShippingNote:    "Arrived at regional hub, expected delivery tomorrow",
		},
		model.Order{
			OrderID: "GLB-40001", BuyerExternalID: "buyer-global-grace", SKU: "SKU-AROMA-BOX6",
			ItemName: "Artisan Aroma Gift Set (6-Pack)", AmountCNY: 399.00, Status: "delivered",
			PaymentBreakdown: &model.PaymentBreakdown{SubtotalCNY: 399.00, CashPaidCNY: 399.00}, FulfillmentState: "normal",
			DeliveredAt: &d1, Carrier: "UPS Worldwide", TrackingNo: "UPS400010088",
			ShippingAddress: "221B Baker St, London, UK",
			ShippingNote:    "Delivered yesterday",
		},
	)

	for _, o := range seeds {
		pb := model.PaymentBreakdown{SubtotalCNY: o.AmountCNY, CashPaidCNY: o.AmountCNY}
		if o.PaymentBreakdown != nil {
			pb = *o.PaymentBreakdown
		}
		snapRaw := []byte("{}")
		if o.ItemSnapshot != nil {
			if encoded, err := json.Marshal(o.ItemSnapshot); err == nil {
				snapRaw = encoded
			}
		}
		err := st.Q.SeedOrder(ctx, commercesqlc.SeedOrderParams{
			OrderID:            o.OrderID,
			BuyerExternalID:    o.BuyerExternalID,
			Sku:                o.SKU,
			ItemName:           o.ItemName,
			AmountCny:          o.AmountCNY,
			SubtotalCny:        pb.SubtotalCNY,
			CouponDiscountCny:  pb.CouponDiscountCNY,
			BalanceDeductedCny: pb.BalanceDeductedCny,
			ShippingFeeCny:     pb.ShippingFeeCNY,
			CashPaidCny:        pb.CashPaidCNY,
			ItemSnapshotJson:   snapRaw,
			FulfillmentState:   cmp.Or(o.FulfillmentState, "normal"),
			Status:             o.Status,
			DeliveredAt:        ToPGTimestamp(o.DeliveredAt),
			Carrier:            o.Carrier,
			TrackingNo:         o.TrackingNo,
			ShippingAddress:    o.ShippingAddress,
			ShippingNote:       o.ShippingNote,
			RefundID:           o.RefundID,
		})
		if err != nil {
			return fmt.Errorf("seed commerce order %s: %w", o.OrderID, err)
		}
		if err := st.Q.BackfillOrderSeedMetadata(ctx, commercesqlc.BackfillOrderSeedMetadataParams{
			SubtotalCny:        pb.SubtotalCNY,
			CouponDiscountCny:  pb.CouponDiscountCNY,
			BalanceDeductedCny: pb.BalanceDeductedCny,
			ShippingFeeCny:     pb.ShippingFeeCNY,
			CashPaidCny:        pb.CashPaidCNY,
			ItemSnapshotJson:   snapRaw,
			Column7:            cmp.Or(o.FulfillmentState, "normal"),
			OrderID:            o.OrderID,
		}); err != nil {
			return fmt.Errorf("backfill commerce order metadata %s: %w", o.OrderID, err)
		}
	}
	for _, p := range parcelSeeds {
		if err := st.Q.SeedOrderParcel(ctx, commercesqlc.SeedOrderParcelParams{
			ParcelID:     p.ParcelID,
			OrderID:      p.OrderID,
			Warehouse:    p.Warehouse,
			Carrier:      p.Carrier,
			TrackingNo:   p.TrackingNo,
			ItemsSummary: p.ItemsSummary,
			Status:       p.Status,
			ShippingNote: p.ShippingNote,
			DeliveredAt:  ToPGTimestamp(p.DeliveredAt),
		}); err != nil {
			return fmt.Errorf("seed order parcel %s: %w", p.ParcelID, err)
		}
	}
	// Migrate any legacy stale ETA note on ORD-20001 to match CanonicalStagnantNote.
	if cur, err := st.Q.GetOrder(ctx, "ORD-20001"); err == nil && strings.Contains(cur.ShippingNote, "预计明日派送") {
		_, _ = st.Q.UpdateOrderShipping(ctx, commercesqlc.UpdateOrderShippingParams{
			Column2: ecommerce.CanonicalStagnantNote,
			OrderID: "ORD-20001",
		})
	}
	return nil
}

func (st *Store) seedShipmentEvents(ctx context.Context) error {
	_ = st.Q.UpgradeStagnantOrderEventNote(ctx, commercesqlc.UpgradeStagnantOrderEventNoteParams{
		Detail:  ecommerce.CanonicalStagnantNote,
		OrderID: "ORD-20001",
	})

	now := time.Now()
	seedByOrder := map[string][]model.ShipmentEvent{
		"ORD-10086": {
			{OrderID: "ORD-10086", Location: "杭州分拨中心", Status: "picked_up", Detail: "顺丰速运已揽收包裹", OccurredAt: now.Add(-110 * time.Hour)},
			{OrderID: "ORD-10086", Location: "上海浦东网点", Status: "out_for_delivery", Detail: "快递员正在派件", OccurredAt: now.Add(-78 * time.Hour)},
			{OrderID: "ORD-10086", Location: "上海市浦东新区", Status: "delivered", Detail: "已由本人签收", OccurredAt: now.Add(-72 * time.Hour)},
		},
		"ORD-20001": {
			{OrderID: "ORD-20001", Location: "广州仓储中心", Status: "picked_up", Detail: "京东物流已完成打单揽收", OccurredAt: now.Add(-30 * time.Hour)},
			{OrderID: "ORD-20001", Location: "上海分拣中心", Status: "in_transit", Detail: ecommerce.CanonicalStagnantNote, OccurredAt: now.Add(-6 * time.Hour)},
		},
		"ORD-50001": {
			{OrderID: "ORD-50001", ParcelID: "PKG-50001-A", Location: "华东主仓", Status: "picked_up", Detail: "顺丰速运已揽收包裹1（机械键盘 87 键）", OccurredAt: now.Add(-80 * time.Hour)},
			{OrderID: "ORD-50001", ParcelID: "PKG-50001-A", Location: "上海市浦东新区", Status: "delivered", Detail: "包裹1 已由本人签收", OccurredAt: now.Add(-48 * time.Hour)},
			{OrderID: "ORD-50001", ParcelID: "PKG-50001-B", Location: "华南仓", Status: "picked_up", Detail: "京东物流已揽收包裹2（便携咖啡机）", OccurredAt: now.Add(-72 * time.Hour)},
			{OrderID: "ORD-50001", ParcelID: "PKG-50001-B", Location: "广州分拨中心", Status: "exception", Detail: "包裹在广州分拨中心中转延误异常，暂无预计送达时间", OccurredAt: now.Add(-12 * time.Hour)},
		},
		"ORD-50002": {
			{OrderID: "ORD-50002", Location: "支付与仓储网关", Status: "paid", Detail: "支付网关已确认扣款 ¥399.00，仓库出库回执确认超时待核实", OccurredAt: now.Add(-20 * time.Minute)},
		},
	}

	for orderID, events := range seedByOrder {
		cnt, err := st.Q.CountShipmentEventsByOrder(ctx, orderID)
		if err != nil {
			return err
		}
		if cnt > 0 {
			continue
		}
		for _, ev := range events {
			if err := st.Q.InsertShipmentEvent(ctx, commercesqlc.InsertShipmentEventParams{
				OrderID:    ev.OrderID,
				ParcelID:   ev.ParcelID,
				Location:   ev.Location,
				Status:     ev.Status,
				Detail:     ev.Detail,
				OccurredAt: pgtype.Timestamptz{Time: ev.OccurredAt, Valid: true},
			}); err != nil {
				return fmt.Errorf("seed shipment event %s: %w", ev.OrderID, err)
			}
		}
	}
	return nil
}

func hydrateOrderFields(
	orderID, buyerID, sku, itemName string,
	amountCny, subtotalCny, couponCny, balanceCny, shipFeeCny, cashPaidCny float64,
	snapJSON []byte, fulfillmentState, status string, deliveredAt pgtype.Timestamptz,
	carrier, trackingNo, shippingAddr, shippingNote, refundID string,
) model.Order {
	pb := &model.PaymentBreakdown{
		SubtotalCNY:        subtotalCny,
		CouponDiscountCNY:  couponCny,
		BalanceDeductedCny: balanceCny,
		ShippingFeeCNY:     shipFeeCny,
		CashPaidCNY:        cashPaidCny,
	}
	if pb.SubtotalCNY == 0 && pb.CashPaidCNY == 0 && pb.BalanceDeductedCny == 0 && amountCny > 0 {
		pb.SubtotalCNY = amountCny
		pb.CashPaidCNY = amountCny
	}
	var snap *model.OrderItemSnapshot
	if len(snapJSON) > 2 {
		var parsed model.OrderItemSnapshot
		if json.Unmarshal(snapJSON, &parsed) == nil && (parsed.ItemName != "" || parsed.SKU != "") {
			snap = &parsed
		}
	}
	return model.Order{
		OrderID:          orderID,
		BuyerExternalID:  buyerID,
		SKU:              sku,
		ItemName:         itemName,
		AmountCNY:        amountCny,
		PaymentBreakdown: pb,
		ItemSnapshot:     snap,
		FulfillmentState: cmp.Or(fulfillmentState, "normal"),
		Status:           status,
		DeliveredAt:      FromPGTimestamp(deliveredAt),
		Carrier:          carrier,
		TrackingNo:       trackingNo,
		ShippingAddress:  shippingAddr,
		ShippingNote:     shippingNote,
		RefundID:         refundID,
	}
}

func (st *Store) ListOrders(ctx context.Context, buyerID, tab string) ([]model.Order, error) {
	rows, err := st.Q.ListOrders(ctx, buyerID)
	if err != nil {
		return nil, err
	}
	parcelRows, _ := st.Q.ListOrderParcelsByBuyer(ctx, buyerID)
	parcelsByOrder := make(map[string][]model.OrderParcel)
	for _, p := range parcelRows {
		parcelsByOrder[p.OrderID] = append(parcelsByOrder[p.OrderID], model.OrderParcel{
			ParcelID:     p.ParcelID,
			OrderID:      p.OrderID,
			Warehouse:    p.Warehouse,
			Carrier:      p.Carrier,
			TrackingNo:   p.TrackingNo,
			ItemsSummary: p.ItemsSummary,
			Status:       p.Status,
			ShippingNote: p.ShippingNote,
			DeliveredAt:  FromPGTimestamp(p.DeliveredAt),
		})
	}
	invRows, _ := st.Q.ListActiveInvoicesByBuyer(ctx, buyerID)
	invStatusByOrder := make(map[string]string, len(invRows))
	for _, inv := range invRows {
		invStatusByOrder[inv.OrderID] = inv.Status
	}
	rfRows, _ := st.Q.ListRefundsByBuyer(ctx, buyerID)
	rfByID := make(map[string]*model.RefundBreakdown, len(rfRows))
	for _, rf := range rfRows {
		if len(rf.RefundBreakdownJson) > 2 {
			var bd model.RefundBreakdown
			if json.Unmarshal(rf.RefundBreakdownJson, &bd) == nil && bd.RefundMode != "" {
				rfByID[rf.RefundID] = &bd
			}
		}
	}

	out := make([]model.Order, 0, len(rows))
	for _, row := range rows {
		o := hydrateOrderFields(
			row.OrderID, row.BuyerExternalID, row.Sku, row.ItemName,
			row.AmountCny, row.SubtotalCny, row.CouponDiscountCny, row.BalanceDeductedCny, row.ShippingFeeCny, row.CashPaidCny,
			row.ItemSnapshotJson, row.FulfillmentState, row.Status, row.DeliveredAt,
			row.Carrier, row.TrackingNo, row.ShippingAddress, row.ShippingNote, row.RefundID,
		)
		if ps := parcelsByOrder[o.OrderID]; len(ps) > 0 {
			o.Parcels = ps
		}
		if ist := invStatusByOrder[o.OrderID]; ist != "" {
			o.InvoiceStatus = ist
		}
		if o.RefundID != "" {
			o.RefundBreakdown = rfByID[o.RefundID]
		}
		hasDeliveredParcel := o.Status == "delivered"
		for _, p := range o.Parcels {
			if p.Status == "delivered" {
				hasDeliveredParcel = true
				break
			}
		}
		switch tab {
		case "pending_shipment":
			if o.Status != "pending_shipment" && o.Status != "paid" && o.FulfillmentState != "fulfillment_uncertain" {
				continue
			}
		case "in_transit":
			if o.Status != "in_transit" {
				continue
			}
		case "delivered":
			if o.Status != "delivered" {
				continue
			}
		case "after_sales":
			if o.Status != "refunded" && o.Status != "return_requested" {
				continue
			}
		case "invoiceable":
			if o.Status == "refunded" || o.FulfillmentState == "fulfillment_uncertain" || (!hasDeliveredParcel && o.InvoiceStatus == "") {
				continue
			}
		}
		out = append(out, o)
	}
	return out, nil
}

func (st *Store) LoadOrder(ctx context.Context, orderID string) (model.Order, error) {
	row, err := st.Q.GetOrder(ctx, strings.TrimSpace(orderID))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return model.Order{}, model.ErrOrderNotFound
		}
		return model.Order{}, err
	}
	o := hydrateOrderFields(
		row.OrderID, row.BuyerExternalID, row.Sku, row.ItemName,
		row.AmountCny, row.SubtotalCny, row.CouponDiscountCny, row.BalanceDeductedCny, row.ShippingFeeCny, row.CashPaidCny,
		row.ItemSnapshotJson, row.FulfillmentState, row.Status, row.DeliveredAt,
		row.Carrier, row.TrackingNo, row.ShippingAddress, row.ShippingNote, row.RefundID,
	)
	if parcelRows, pErr := st.Q.ListOrderParcelsByOrder(ctx, o.OrderID); pErr == nil && len(parcelRows) > 0 {
		o.Parcels = make([]model.OrderParcel, 0, len(parcelRows))
		for _, p := range parcelRows {
			o.Parcels = append(o.Parcels, model.OrderParcel{
				ParcelID:     p.ParcelID,
				OrderID:      p.OrderID,
				Warehouse:    p.Warehouse,
				Carrier:      p.Carrier,
				TrackingNo:   p.TrackingNo,
				ItemsSummary: p.ItemsSummary,
				Status:       p.Status,
				ShippingNote: p.ShippingNote,
				DeliveredAt:  FromPGTimestamp(p.DeliveredAt),
			})
		}
	}
	if inv, iErr := st.Q.GetActiveInvoiceByOrder(ctx, o.OrderID); iErr == nil {
		o.InvoiceStatus = inv.Status
	}
	if o.RefundID != "" {
		if rf, rErr := st.Q.GetRefundByID(ctx, o.RefundID); rErr == nil && len(rf.RefundBreakdownJson) > 2 {
			var bd model.RefundBreakdown
			if json.Unmarshal(rf.RefundBreakdownJson, &bd) == nil && bd.RefundMode != "" {
				o.RefundBreakdown = &bd
			}
		}
	}
	return o, nil
}

func (st *Store) ListShipmentEvents(ctx context.Context, orderID string) ([]model.ShipmentEvent, error) {
	rows, err := st.Q.ListShipmentEventsByOrder(ctx, strings.TrimSpace(orderID))
	if err != nil {
		return nil, err
	}
	events := make([]model.ShipmentEvent, 0, len(rows))
	for _, row := range rows {
		events = append(events, model.ShipmentEvent{
			ID:         row.ID,
			OrderID:    row.OrderID,
			ParcelID:   row.ParcelID,
			Location:   row.Location,
			Status:     row.Status,
			Detail:     row.Detail,
			OccurredAt: row.OccurredAt.Time,
		})
	}
	return events, nil
}
