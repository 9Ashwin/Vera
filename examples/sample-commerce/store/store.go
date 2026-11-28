package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/9Ashwin/vera/examples/sample-commerce/model"
	commercesqlc "github.com/9Ashwin/vera/examples/sample-commerce/sqlc"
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
	items := []commercesqlc.SeedInventoryItemParams{
		{Sku: "SKU-ANC-PRO", ItemName: "无线降噪耳机 Pro", PriceCny: 199.00, Available: 42, Warehouse: "华东主仓"},
		{Sku: "SKU-WATCH-ULTRA", ItemName: "旗舰智能手表 Ultra", PriceCny: 1299.00, Available: 15, Warehouse: "华东主仓"},
		{Sku: "SKU-KB-87", ItemName: "机械键盘 87 键", PriceCny: 359.00, Available: 28, Warehouse: "华北仓"},
		{Sku: "SKU-COFFEE-MINI", ItemName: "便携咖啡机", PriceCny: 289.00, Available: 9, Warehouse: "华南仓"},
		{Sku: "SKU-AROMA-BOX6", ItemName: "限定香薰礼盒套装（6 件装）", PriceCny: 399.00, Available: 6, Warehouse: "华东主仓"},
	}
	for _, it := range items {
		if err := st.Q.SeedInventoryItem(ctx, it); err != nil {
			return fmt.Errorf("seed inventory %s: %w", it.Sku, err)
		}
	}
	return nil
}

func (st *Store) seedOrders(ctx context.Context) error {
	now := time.Now()
	d3 := now.Add(-72 * time.Hour)
	d2 := now.Add(-48 * time.Hour)
	d12 := now.Add(-12 * 24 * time.Hour)
	d1 := now.Add(-24 * time.Hour)

	seeds := []model.Order{
		{
			OrderID: "ORD-10086", BuyerExternalID: "buyer-alice", SKU: "SKU-ANC-PRO",
			ItemName: "无线降噪耳机 Pro", AmountCNY: 199.00, Status: "delivered",
			DeliveredAt: &d3, Carrier: "顺丰速运", TrackingNo: "SF100860001",
			ShippingAddress: "上海市浦东新区张江高科园区 88 号",
			ShippingNote:    "已由本人签收（3天前）",
		},
		{
			OrderID: "ORD-10087", BuyerExternalID: "buyer-alice", SKU: "SKU-WATCH-ULTRA",
			ItemName: "旗舰智能手表 Ultra", AmountCNY: 1299.00, Status: "delivered",
			DeliveredAt: &d2, Carrier: "顺丰速运", TrackingNo: "SF100870002",
			ShippingAddress: "上海市浦东新区张江高科园区 88 号",
			ShippingNote:    "已由前台代签（2天前）",
		},
		{
			OrderID: "ORD-20001", BuyerExternalID: "buyer-bob", SKU: "SKU-KB-87",
			ItemName: "机械键盘 87 键", AmountCNY: 359.00, Status: "in_transit",
			Carrier: "京东物流", TrackingNo: "JD200010009",
			ShippingAddress: "北京市朝阳区望京 SOHO T2",
			ShippingNote:    "包裹已到达上海分拣中心，预计明日派送",
		},
		{
			OrderID: "ORD-30001", BuyerExternalID: "buyer-alice", SKU: "SKU-COFFEE-MINI",
			ItemName: "便携咖啡机", AmountCNY: 289.00, Status: "delivered",
			DeliveredAt: &d12, Carrier: "中通快递", TrackingNo: "ZT300010005",
			ShippingAddress: "上海市浦东新区张江高科园区 88 号",
			ShippingNote:    "已签收 12 天（超出 7 天无理由退货期）",
		},
		{
			OrderID: "ORD-40001", BuyerExternalID: "buyer-chen", SKU: "SKU-AROMA-BOX6",
			ItemName: "限定香薰礼盒套装（6 件装）", AmountCNY: 399.00, Status: "delivered",
			DeliveredAt: &d1, Carrier: "顺丰速运", TrackingNo: "SF400010088",
			ShippingAddress: "杭州市余杭区未来科技城 16 号",
			ShippingNote:    "已由本人签收（1天前）",
		},
		// English Global Flagship Store demo orders
		{
			OrderID: "GLB-10086", BuyerExternalID: "buyer-global-alice", SKU: "SKU-ANC-PRO",
			ItemName: "Wireless ANC Headphones Pro", AmountCNY: 199.00, Status: "delivered",
			DeliveredAt: &d3, Carrier: "DHL Express", TrackingNo: "DHL100860001",
			ShippingAddress: "742 Evergreen Terrace, San Francisco, CA",
			ShippingNote:    "Delivered & signed by recipient (3 days ago)",
		},
		{
			OrderID: "GLB-10087", BuyerExternalID: "buyer-global-alice", SKU: "SKU-WATCH-ULTRA",
			ItemName: "Flagship Smart Watch Ultra", AmountCNY: 1299.00, Status: "delivered",
			DeliveredAt: &d2, Carrier: "DHL Express", TrackingNo: "DHL100870002",
			ShippingAddress: "742 Evergreen Terrace, San Francisco, CA",
			ShippingNote:    "Delivered to front desk (2 days ago)",
		},
		{
			OrderID: "GLB-20001", BuyerExternalID: "buyer-global-bob", SKU: "SKU-KB-87",
			ItemName: "Mechanical Keyboard 87-Key", AmountCNY: 359.00, Status: "in_transit",
			Carrier: "FedEx Priority", TrackingNo: "FDX200010009",
			ShippingAddress: "350 Fifth Ave, New York, NY",
			ShippingNote:    "Arrived at regional hub, expected delivery tomorrow",
		},
		{
			OrderID: "GLB-40001", BuyerExternalID: "buyer-global-grace", SKU: "SKU-AROMA-BOX6",
			ItemName: "Artisan Aroma Gift Set (6-Pack)", AmountCNY: 399.00, Status: "delivered",
			DeliveredAt: &d1, Carrier: "UPS Worldwide", TrackingNo: "UPS400010088",
			ShippingAddress: "221B Baker St, London, UK",
			ShippingNote:    "Delivered yesterday",
		},
	}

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
	return nil
}

func (st *Store) seedShipmentEvents(ctx context.Context) error {
	count, err := st.Q.CountShipmentEvents(ctx)
	if err != nil {
		return err
	}
	if count > 0 {
		return nil
	}
	now := time.Now()
	events := []model.ShipmentEvent{
		{OrderID: "ORD-10086", Location: "杭州分拨中心", Status: "picked_up", Detail: "顺丰速运已揽收包裹", OccurredAt: now.Add(-110 * time.Hour)},
		{OrderID: "ORD-10086", Location: "上海浦东网点", Status: "out_for_delivery", Detail: "快递员正在派件", OccurredAt: now.Add(-78 * time.Hour)},
		{OrderID: "ORD-10086", Location: "上海市浦东新区", Status: "delivered", Detail: "已由本人签收", OccurredAt: now.Add(-72 * time.Hour)},
		{OrderID: "ORD-20001", Location: "广州仓储中心", Status: "picked_up", Detail: "京东物流已完成打单揽收", OccurredAt: now.Add(-30 * time.Hour)},
		{OrderID: "ORD-20001", Location: "上海分拣中心", Status: "in_transit", Detail: "包裹已到达上海分拣中心，预计明日派送", OccurredAt: now.Add(-6 * time.Hour)},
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
