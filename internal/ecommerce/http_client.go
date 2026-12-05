package ecommerce

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// HTTPClient connects Vera to an independent real HTTP commerce backend with HMAC-SHA256 anti-replay signing.
type HTTPClient struct {
	baseURL    string
	hmacSecret string
	client     *http.Client
}

// NewHTTPClient builds a production HTTP adapter for an external commerce service.
func NewHTTPClient(baseURL, hmacSecret string) *HTTPClient {
	return &HTTPClient{
		baseURL:    strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		hmacSecret: strings.TrimSpace(hmacSecret),
		client:     &http.Client{Timeout: 8 * time.Second},
	}
}

// SignPayload computes HMAC-SHA256(secret, timestamp + "\n" + body) as lowercase hex.
func SignPayload(secret, timestamp string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(timestamp))
	mac.Write([]byte("\n"))
	mac.Write(body)
	return hex.EncodeToString(mac.Sum(nil))
}

func (c *HTTPClient) doSigned(ctx context.Context, method, path string, bodyObj any, idempotencyKey string) ([]byte, int, error) {
	var bodyBytes []byte
	if bodyObj != nil {
		var err error
		bodyBytes, err = json.Marshal(bodyObj)
		if err != nil {
			return nil, 0, fmt.Errorf("marshal commerce request: %w", err)
		}
	}

	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, bytes.NewReader(bodyBytes))
	if err != nil {
		return nil, 0, err
	}
	if len(bodyBytes) > 0 {
		req.Header.Set("Content-Type", "application/json")
	}
	if idempotencyKey != "" {
		req.Header.Set("X-Idempotency-Key", idempotencyKey)
	}
	if c.hmacSecret != "" {
		ts := strconv.FormatInt(time.Now().Unix(), 10)
		req.Header.Set("X-Vera-Timestamp", ts)
		req.Header.Set("X-Vera-Signature", SignPayload(c.hmacSecret, ts, bodyBytes))
	}

	resp, err := c.client.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, resp.StatusCode, err
	}
	return raw, resp.StatusCode, nil
}

func mapHTTPError(status int, raw []byte, isWrite bool) error {
	switch status {
	case http.StatusNotFound:
		return ErrOrderNotFound
	case http.StatusForbidden:
		return ErrOrderForbidden
	case http.StatusConflict:
		return ErrAlreadyRefunded
	case http.StatusUnprocessableEntity:
		return ErrReturnWindowExpired
	case http.StatusGatewayTimeout:
		if isWrite {
			return ErrTimeoutAfterCommit
		}
		return ErrTransientUpstream
	default:
		if status >= 500 {
			return ErrTransientUpstream
		}
		return fmt.Errorf("commerce upstream error (%d): %s", status, strings.TrimSpace(string(raw)))
	}
}

func (c *HTTPClient) QueryOrder(ctx context.Context, buyerExternalID, orderID string) (Order, error) {
	q := url.Values{}
	if buyerExternalID != "" {
		q.Set("buyer_id", buyerExternalID)
	}
	path := "/v1/orders/" + url.PathEscape(strings.TrimSpace(orderID))
	if enc := q.Encode(); enc != "" {
		path += "?" + enc
	}
	raw, status, err := c.doSigned(ctx, http.MethodGet, path, nil, "")
	if err != nil {
		return Order{}, ErrTransientUpstream
	}
	if status != http.StatusOK {
		return Order{}, mapHTTPError(status, raw, false)
	}
	var ord Order
	if err := json.Unmarshal(raw, &ord); err != nil {
		return Order{}, fmt.Errorf("decode order: %w", err)
	}
	return ord, nil
}

func (c *HTTPClient) QueryShipping(ctx context.Context, buyerExternalID, orderID string) (map[string]any, error) {
	q := url.Values{}
	if buyerExternalID != "" {
		q.Set("buyer_id", buyerExternalID)
	}
	path := "/v1/orders/" + url.PathEscape(strings.TrimSpace(orderID)) + "/shipping"
	if enc := q.Encode(); enc != "" {
		path += "?" + enc
	}
	raw, status, err := c.doSigned(ctx, http.MethodGet, path, nil, "")
	if err != nil {
		return nil, ErrTransientUpstream
	}
	if status != http.StatusOK {
		return nil, mapHTTPError(status, raw, false)
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("decode shipping: %w", err)
	}
	return out, nil
}

func (c *HTTPClient) ListOrdersByBuyer(buyerExternalID, tab string) []Order {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	q := url.Values{}
	if buyerExternalID != "" {
		q.Set("buyer_id", buyerExternalID)
	}
	if tab != "" {
		q.Set("tab", tab)
	}
	path := "/v1/orders"
	if enc := q.Encode(); enc != "" {
		path += "?" + enc
	}
	raw, status, err := c.doSigned(ctx, http.MethodGet, path, nil, "")
	if err != nil || status != http.StatusOK {
		return nil
	}
	var resp struct {
		Orders []Order `json:"orders"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil
	}
	return resp.Orders
}

func (c *HTTPClient) BuildProactivePrompts(buyerExternalID string) ProactivePromptsResponse {
	return BuildProactivePromptsFromOrders(c.ListOrdersByBuyer(buyerExternalID, "all"))
}

func (c *HTTPClient) CreateRefund(ctx context.Context, buyerExternalID, orderID, reason, idempotencyKey string) (RefundResult, error) {
	return c.CreateRefundWithOptions(ctx, buyerExternalID, orderID, reason, idempotencyKey, RefundOptions{})
}

func (c *HTTPClient) CreateRefundWithOptions(ctx context.Context, buyerExternalID, orderID, reason, idempotencyKey string, opts RefundOptions) (RefundResult, error) {
	body := map[string]any{
		"buyer_id":        buyerExternalID,
		"order_id":        orderID,
		"reason":          reason,
		"idempotency_key": idempotencyKey,
	}
	if opts.RefundMode != "" {
		body["refund_mode"] = opts.RefundMode
	}
	if opts.ParcelID != "" {
		body["parcel_id"] = opts.ParcelID
	}
	if opts.ItemCount > 0 {
		body["item_count"] = opts.ItemCount
	}
	raw, status, err := c.doSigned(ctx, http.MethodPost, "/v1/refunds", body, idempotencyKey)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return RefundResult{}, ErrTimeoutAfterCommit
		}
		return RefundResult{}, ErrTransientUpstream
	}
	if status != http.StatusOK && status != http.StatusCreated {
		return RefundResult{}, mapHTTPError(status, raw, true)
	}
	var res RefundResult
	if err := json.Unmarshal(raw, &res); err != nil {
		return RefundResult{}, fmt.Errorf("decode refund result: %w", err)
	}
	return res, nil
}

func (c *HTTPClient) CreateReturn(ctx context.Context, buyerExternalID, orderID, reason string) (ReturnResult, error) {
	raw, status, err := c.doSigned(ctx, http.MethodPost, "/v1/returns", map[string]any{
		"buyer_id": buyerExternalID,
		"order_id": orderID,
		"reason":   reason,
	}, "")
	if err != nil {
		return ReturnResult{}, ErrTransientUpstream
	}
	if status != http.StatusOK && status != http.StatusCreated {
		return ReturnResult{}, mapHTTPError(status, raw, true)
	}
	var res ReturnResult
	if err := json.Unmarshal(raw, &res); err != nil {
		return ReturnResult{}, fmt.Errorf("decode return result: %w", err)
	}
	return res, nil
}
