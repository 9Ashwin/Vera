package samplecommerce

import (
	"context"
	_ "embed"
	"net/http"
	"strings"

	"github.com/9Ashwin/vera/examples/sample-commerce/aftersales"
	"github.com/9Ashwin/vera/examples/sample-commerce/catalog"
	"github.com/9Ashwin/vera/examples/sample-commerce/customers"
	"github.com/9Ashwin/vera/examples/sample-commerce/middleware"
	"github.com/9Ashwin/vera/examples/sample-commerce/model"
	"github.com/9Ashwin/vera/examples/sample-commerce/orders"
	"github.com/9Ashwin/vera/examples/sample-commerce/store"
	"github.com/go-chi/chi/v5"
	chimw "github.com/go-chi/chi/v5/middleware"
	"github.com/jackc/pgx/v5/pgxpool"
)

//go:embed db/schema.sql
var commerceSchemaDDL string

// Type aliases preserve clean imports for callers of package samplecommerce.
type (
	Order             = model.Order
	OrderParcel       = model.OrderParcel
	PaymentBreakdown  = model.PaymentBreakdown
	RefundBreakdown   = model.RefundBreakdown
	OrderItemSnapshot = model.OrderItemSnapshot
	ShipmentEvent     = model.ShipmentEvent
	ShippingDetail    = model.ShippingDetail
	RefundRecord      = model.RefundRecord
	ReturnRecord      = model.ReturnRecord
	InventoryItem     = model.InventoryItem
	InvoiceRecord     = model.InvoiceRecord
	InvoiceProfile    = model.InvoiceProfile
)

// Server is an independent, PostgreSQL-backed e-commerce microservice that Vera calls over HMAC-signed HTTP.
type Server struct {
	store      *store.Store
	hmacSecret string
	ordersH    *orders.Handler
	afterH     *aftersales.Handler
	catalogH   *catalog.Handler
	customersH *customers.Handler
}

// NewServer initializes the independent commerce schema, seeds initial demo data idempotently, and returns the Server.
func NewServer(ctx context.Context, pool *pgxpool.Pool, hmacSecret string) (*Server, error) {
	st := store.New(pool)
	if err := st.InitSchemaAndSeed(ctx, commerceSchemaDDL); err != nil {
		return nil, err
	}
	return &Server{
		store:      st,
		hmacSecret: strings.TrimSpace(hmacSecret),
		ordersH:    orders.NewHandler(st),
		afterH:     aftersales.NewHandler(st),
		catalogH:   catalog.NewHandler(st),
		customersH: customers.NewHandler(st),
	}, nil
}

// Router returns the chi HTTP handler for the standalone commerce service.
func (s *Server) Router() http.Handler {
	r := chi.NewRouter()
	r.Use(chimw.RequestID)
	r.Use(chimw.Recoverer)

	r.Get("/healthz", func(w http.ResponseWriter, r *http.Request) {
		middleware.WriteJSON(w, http.StatusOK, map[string]string{"status": "ok", "service": "sample-commerce"})
	})
	r.Get("/readyz", func(w http.ResponseWriter, r *http.Request) {
		if err := s.store.Ping(r.Context()); err != nil {
			middleware.WriteJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "degraded", "error": err.Error()})
			return
		}
		middleware.WriteJSON(w, http.StatusOK, map[string]string{"status": "ready", "service": "sample-commerce"})
	})

	r.Route("/v1", func(r chi.Router) {
		r.Use(middleware.VerifyHMAC(s.hmacSecret))
		s.ordersH.RegisterRoutes(r)
		s.afterH.RegisterRoutes(r)
		s.catalogH.RegisterRoutes(r)
		s.customersH.RegisterRoutes(r)
	})

	return r
}
