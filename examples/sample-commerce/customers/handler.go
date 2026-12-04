package customers

import (
	"cmp"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/9Ashwin/vera/examples/sample-commerce/middleware"
	"github.com/9Ashwin/vera/examples/sample-commerce/model"
	commercesqlc "github.com/9Ashwin/vera/examples/sample-commerce/sqlc"
	"github.com/9Ashwin/vera/examples/sample-commerce/store"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"golang.org/x/crypto/bcrypt"
)

var handlePattern = regexp.MustCompile(`^[a-zA-Z0-9._-]{3,32}$`)

// Handler serves real storefront customer registration, credential verification, and saved shipping profiles.
type Handler struct {
	st *store.Store
}

func NewHandler(st *store.Store) *Handler {
	return &Handler{st: st}
}

func (h *Handler) RegisterRoutes(r chi.Router) {
	r.Route("/customers", func(r chi.Router) {
		r.Post("/register", h.register)
		r.Post("/login", h.login)
		r.Get("/{id}", h.getCustomer)
		r.Patch("/{id}/address", h.updateAddress)
	})
}

func (h *Handler) register(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Handle         string `json:"handle"`
		DisplayName    string `json:"display_name"`
		Password       string `json:"password"`
		Phone          string `json:"phone"`
		DefaultAddress string `json:"default_address"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		middleware.WriteJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
		return
	}
	handle := strings.ToLower(strings.TrimSpace(req.Handle))
	if !handlePattern.MatchString(handle) {
		middleware.WriteJSON(w, http.StatusBadRequest, map[string]string{"error": "handle must be 3-32 chars of [a-zA-Z0-9._-]"})
		return
	}
	displayName := cmp.Or(strings.TrimSpace(req.DisplayName), handle)
	if n := utf8.RuneCountInString(displayName); n < 1 || n > 32 {
		middleware.WriteJSON(w, http.StatusBadRequest, map[string]string{"error": "display_name must be 1-32 characters"})
		return
	}
	if len(req.Password) < 4 || len(req.Password) > 72 {
		middleware.WriteJSON(w, http.StatusBadRequest, map[string]string{"error": "password must be 4-72 characters"})
		return
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.DefaultCost)
	if err != nil {
		middleware.WriteJSON(w, http.StatusInternalServerError, map[string]string{"error": "hash password"})
		return
	}

	row, err := h.st.Q.CreateCustomer(r.Context(), commercesqlc.CreateCustomerParams{
		CustomerID:     "user-" + handle,
		Handle:         handle,
		DisplayName:    displayName,
		PasswordHash:   string(hash),
		Phone:          strings.TrimSpace(req.Phone),
		DefaultAddress: strings.TrimSpace(req.DefaultAddress),
	})
	if err != nil {
		if pgErr, ok := errors.AsType[*pgconn.PgError](err); ok && pgErr.Code == "23505" {
			middleware.WriteJSON(w, http.StatusConflict, map[string]string{"error": model.ErrCustomerExists.Error()})
			return
		}
		middleware.WriteJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	middleware.WriteJSON(w, http.StatusCreated, toCustomerDTO(row))
}

func (h *Handler) login(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Handle   string `json:"handle"`
		Password string `json:"password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		middleware.WriteJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
		return
	}
	handle := strings.ToLower(strings.TrimSpace(req.Handle))
	if handle == "" || req.Password == "" {
		middleware.WriteJSON(w, http.StatusBadRequest, map[string]string{"error": "handle and password are required"})
		return
	}

	row, err := h.st.Q.GetCustomerByHandle(r.Context(), handle)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			middleware.WriteJSON(w, http.StatusUnauthorized, map[string]string{"error": model.ErrInvalidCredentials.Error()})
			return
		}
		middleware.WriteJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	if err := bcrypt.CompareHashAndPassword([]byte(row.PasswordHash), []byte(req.Password)); err != nil {
		middleware.WriteJSON(w, http.StatusUnauthorized, map[string]string{"error": model.ErrInvalidCredentials.Error()})
		return
	}
	middleware.WriteJSON(w, http.StatusOK, toCustomerDTO(row))
}

func (h *Handler) getCustomer(w http.ResponseWriter, r *http.Request) {
	row, err := h.st.Q.GetCustomerByID(r.Context(), strings.TrimSpace(chi.URLParam(r, "id")))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			middleware.WriteJSON(w, http.StatusNotFound, map[string]string{"error": "customer not found"})
			return
		}
		middleware.WriteJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	middleware.WriteJSON(w, http.StatusOK, toCustomerDTO(row))
}

func (h *Handler) updateAddress(w http.ResponseWriter, r *http.Request) {
	var req struct {
		DefaultAddress string `json:"default_address"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		middleware.WriteJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
		return
	}
	row, err := h.st.Q.UpdateCustomerAddress(r.Context(), commercesqlc.UpdateCustomerAddressParams{
		DefaultAddress: strings.TrimSpace(req.DefaultAddress),
		CustomerID:     strings.TrimSpace(chi.URLParam(r, "id")),
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			middleware.WriteJSON(w, http.StatusNotFound, map[string]string{"error": "customer not found"})
			return
		}
		middleware.WriteJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	middleware.WriteJSON(w, http.StatusOK, toCustomerDTO(row))
}

func toCustomerDTO(row commercesqlc.CommerceCustomer) model.Customer {
	return model.Customer{
		CustomerID:     row.CustomerID,
		Handle:         row.Handle,
		DisplayName:    row.DisplayName,
		Phone:          row.Phone,
		DefaultAddress: row.DefaultAddress,
		CreatedAt:      row.CreatedAt.Time,
	}
}
