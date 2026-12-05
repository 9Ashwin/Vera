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
	if err := st.seedOrders(ctx); err != nil {
		return err
	}
	return st.seedShipmentEvents(ctx)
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

func (st *Store) seedOrders(ctx context.Context) error {
	now := time.Now()
	d3 := now.Add(-72 * time.Hour)
	d2 := now.Add(-48 * time.Hour)
	d1 := now.Add(-24 * time.Hour)

	canonOrders := ecommerce.CanonicalDemoOrders(now)
	seeds := make([]model.Order, 0, len(canonOrders)+4)
	for _, o := range canonOrders {
		var delivered *time.Time
		if !o.DeliveredAt.IsZero() {
			t := o.DeliveredAt
			delivered = &t
		}
		seeds = append(seeds, model.Order{
			OrderID:         o.OrderID,
			BuyerExternalID: o.BuyerExternalID,
			SKU:             o.SKU,
			ItemName:        o.ItemName,
			AmountCNY:       o.AmountCNY,
			Status:          o.Status,
			DeliveredAt:     delivered,
			Carrier:         o.Carrier,
			TrackingNo:      o.TrackingNo,
			ShippingAddress: o.ShippingAddress,
			ShippingNote:    o.ShippingNote,
			RefundID:        o.RefundID,
		})
	}
	seeds = append(seeds,
		model.Order{
			OrderID: "GLB-10086", BuyerExternalID: "buyer-global-alice", SKU: "SKU-ANC-PRO",
			ItemName: "Wireless ANC Headphones Pro", AmountCNY: 199.00, Status: "delivered",
			DeliveredAt: &d3, Carrier: "DHL Express", TrackingNo: "DHL100860001",
			ShippingAddress: "742 Evergreen Terrace, San Francisco, CA",
			ShippingNote:    "Delivered & signed by recipient (3 days ago)",
		},
		model.Order{
			OrderID: "GLB-10087", BuyerExternalID: "buyer-global-alice", SKU: "SKU-WATCH-ULTRA",
			ItemName: "Flagship Smart Watch Ultra", AmountCNY: 1299.00, Status: "delivered",
			DeliveredAt: &d2, Carrier: "DHL Express", TrackingNo: "DHL100870002",
			ShippingAddress: "742 Evergreen Terrace, San Francisco, CA",
			ShippingNote:    "Delivered to front desk (2 days ago)",
		},
		model.Order{
			OrderID: "GLB-20001", BuyerExternalID: "buyer-global-bob", SKU: "SKU-KB-87",
			ItemName: "Mechanical Keyboard 87-Key", AmountCNY: 359.00, Status: "in_transit",
			Carrier: "FedEx Priority", TrackingNo: "FDX200010009",
			ShippingAddress: "350 Fifth Ave, New York, NY",
			ShippingNote:    "Arrived at regional hub, expected delivery tomorrow",
		},
		model.Order{
			OrderID: "GLB-40001", BuyerExternalID: "buyer-global-grace", SKU: "SKU-AROMA-BOX6",
			ItemName: "Artisan Aroma Gift Set (6-Pack)", AmountCNY: 399.00, Status: "delivered",
			DeliveredAt: &d1, Carrier: "UPS Worldwide", TrackingNo: "UPS400010088",
			ShippingAddress: "221B Baker St, London, UK",
			ShippingNote:    "Delivered yesterday",
		},
	)

	for _, o := range seeds {
		err := st.Q.SeedOrder(ctx, commercesqlc.SeedOrderParams{
			OrderID:         o.OrderID,
			BuyerExternalID: o.BuyerExternalID,
			Sku:             o.SKU,
			ItemName:        o.ItemName,
			AmountCny:       o.AmountCNY,
			Status:          o.Status,
			DeliveredAt:     ToPGTimestamp(o.DeliveredAt),
			Carrier:         o.Carrier,
			TrackingNo:      o.TrackingNo,
			ShippingAddress: o.ShippingAddress,
			ShippingNote:    o.ShippingNote,
			RefundID:        o.RefundID,
		})
		if err != nil {
			return fmt.Errorf("seed commerce order %s: %w", o.OrderID, err)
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
	count, err := st.Q.CountShipmentEvents(ctx)
	if err != nil {
		return err
	}
	if count > 0 {
		_ = st.Q.UpgradeStagnantOrderEventNote(ctx, commercesqlc.UpgradeStagnantOrderEventNoteParams{
			Detail:  ecommerce.CanonicalStagnantNote,
			OrderID: "ORD-20001",
		})
		return nil
	}
	now := time.Now()
	events := []model.ShipmentEvent{
		{OrderID: "ORD-10086", Location: "杭州分拨中心", Status: "picked_up", Detail: "顺丰速运已揽收包裹", OccurredAt: now.Add(-110 * time.Hour)},
		{OrderID: "ORD-10086", Location: "上海浦东网点", Status: "out_for_delivery", Detail: "快递员正在派件", OccurredAt: now.Add(-78 * time.Hour)},
		{OrderID: "ORD-10086", Location: "上海市浦东新区", Status: "delivered", Detail: "已由本人签收", OccurredAt: now.Add(-72 * time.Hour)},
		{OrderID: "ORD-20001", Location: "广州仓储中心", Status: "picked_up", Detail: "京东物流已完成打单揽收", OccurredAt: now.Add(-30 * time.Hour)},
		{OrderID: "ORD-20001", Location: "上海分拣中心", Status: "in_transit", Detail: ecommerce.CanonicalStagnantNote, OccurredAt: now.Add(-6 * time.Hour)},
	}
	for _, ev := range events {
		if err := st.Q.InsertShipmentEvent(ctx, commercesqlc.InsertShipmentEventParams{
			OrderID:    ev.OrderID,
			Location:   ev.Location,
			Status:     ev.Status,
			Detail:     ev.Detail,
			OccurredAt: pgtype.Timestamptz{Time: ev.OccurredAt, Valid: true},
		}); err != nil {
			return fmt.Errorf("seed shipment event %s: %w", ev.OrderID, err)
		}
	}
	return nil
}

func (st *Store) ListOrders(ctx context.Context, buyerID, tab string) ([]model.Order, error) {
	rows, err := st.Q.ListOrders(ctx, buyerID)
	if err != nil {
		return nil, err
	}
	out := make([]model.Order, 0, len(rows))
	for _, row := range rows {
		o := model.Order{
			OrderID:         row.OrderID,
			BuyerExternalID: row.BuyerExternalID,
			SKU:             row.Sku,
			ItemName:        row.ItemName,
			AmountCNY:       row.AmountCny,
			Status:          row.Status,
			DeliveredAt:     FromPGTimestamp(row.DeliveredAt),
			Carrier:         row.Carrier,
			TrackingNo:      row.TrackingNo,
			ShippingAddress: row.ShippingAddress,
			ShippingNote:    row.ShippingNote,
			RefundID:        row.RefundID,
		}
		switch tab {
		case "pending_shipment":
			if o.Status != "pending_shipment" && o.Status != "paid" {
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
	return model.Order{
		OrderID:         row.OrderID,
		BuyerExternalID: row.BuyerExternalID,
		SKU:             row.Sku,
		ItemName:        row.ItemName,
		AmountCNY:       row.AmountCny,
		Status:          row.Status,
		DeliveredAt:     FromPGTimestamp(row.DeliveredAt),
		Carrier:         row.Carrier,
		TrackingNo:      row.TrackingNo,
		ShippingAddress: row.ShippingAddress,
		ShippingNote:    row.ShippingNote,
		RefundID:        row.RefundID,
	}, nil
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
			Location:   row.Location,
			Status:     row.Status,
			Detail:     row.Detail,
			OccurredAt: row.OccurredAt.Time,
		})
	}
	return events, nil
}
