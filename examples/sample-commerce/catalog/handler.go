package catalog

import (
	"errors"
	"net/http"
	"strings"

	"github.com/9Ashwin/vera/examples/sample-commerce/middleware"
	"github.com/9Ashwin/vera/examples/sample-commerce/model"
	"github.com/9Ashwin/vera/examples/sample-commerce/store"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
)

// Handler serves SKU catalog and warehouse stock availability queries.
type Handler struct {
	st *store.Store
}

func NewHandler(st *store.Store) *Handler {
	return &Handler{st: st}
}

func (h *Handler) RegisterRoutes(r chi.Router) {
	r.Route("/inventory", func(r chi.Router) {
		r.Get("/", h.listInventory)
		r.Get("/{sku}", h.getInventory)
	})
}

func (h *Handler) listInventory(w http.ResponseWriter, r *http.Request) {
	rows, err := h.st.Q.ListInventory(r.Context())
	if err != nil {
		middleware.WriteJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}

	items := make([]model.InventoryItem, 0, len(rows))
	for _, row := range rows {
		items = append(items, model.InventoryItem{
			SKU:       row.Sku,
			ItemName:  row.ItemName,
			PriceCNY:  row.PriceCny,
			Available: int(row.Available),
			Warehouse: row.Warehouse,
			UpdatedAt: row.UpdatedAt.Time,
		})
	}
	middleware.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (h *Handler) getInventory(w http.ResponseWriter, r *http.Request) {
	sku := strings.TrimSpace(chi.URLParam(r, "sku"))
	row, err := h.st.Q.GetInventoryBySKU(r.Context(), sku)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			middleware.WriteJSON(w, http.StatusNotFound, map[string]string{"error": "sku not found"})
			return
		}
		middleware.WriteJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	middleware.WriteJSON(w, http.StatusOK, model.InventoryItem{
		SKU:       row.Sku,
		ItemName:  row.ItemName,
		PriceCNY:  row.PriceCny,
		Available: int(row.Available),
		Warehouse: row.Warehouse,
		UpdatedAt: row.UpdatedAt.Time,
	})
}
