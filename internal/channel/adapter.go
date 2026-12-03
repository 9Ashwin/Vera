package channel

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	TypeFeishu   = "feishu"
	TypeWeCom    = "wecom"
	TypeWeComKF  = "wxwork_kf"
	TypeWeChatMP = "wechat_mp"
	TypeWebhook  = "webhook"
)

const (
	defaultHTTPTimeout    = 15 * time.Second
	defaultDialTimeout    = 5 * time.Second
	maxOutboundRespBytes  = 64 << 10 // 64 KiB
	maxOutboundRedirects  = 5
	defaultMaxErrorLength = 1024
)

var (
	// ErrInvalidVerificationToken indicates an inbound webhook failed token verification.
	ErrInvalidVerificationToken = errors.New("channel: invalid verification token")
	// ErrEmptyMessage indicates an inbound payload contained no deliverable message content.
	ErrEmptyMessage = errors.New("channel: empty message content")
	// ErrInvalidPayload indicates an inbound payload could not be parsed.
	ErrInvalidPayload = errors.New("channel: invalid webhook payload")
	// ErrAdapterNotFound indicates no channel adapter is registered for a given type.
	ErrAdapterNotFound = errors.New("channel: adapter not found")
)

// NonRetryableError marks a permanent delivery or configuration failure that should
// dead-letter immediately rather than consuming retry attempts.
type NonRetryableError struct {
	Reason     string
	StatusCode int
	Err        error
}

// NewNonRetryableError wraps an error as permanent (non-retryable).
func NewNonRetryableError(reason string, statusCode int, err error) *NonRetryableError {
	return &NonRetryableError{
		Reason:     strings.TrimSpace(reason),
		StatusCode: statusCode,
		Err:        err,
	}
}

func (e *NonRetryableError) Error() string {
	if e == nil {
		return ""
	}
	parts := make([]string, 0, 3)
	if e.Reason != "" {
		parts = append(parts, e.Reason)
	}
	if e.StatusCode > 0 {
		parts = append(parts, fmt.Sprintf("http %d", e.StatusCode))
	}
	if e.Err != nil {
		parts = append(parts, e.Err.Error())
	}
	if len(parts) == 0 {
		return "non-retryable channel error"
	}
	return strings.Join(parts, ": ")
}

func (e *NonRetryableError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}

// IsNonRetryable reports whether err (or any wrapped error in its chain) is a *NonRetryableError.
func IsNonRetryable(err error) bool {
	if err == nil {
		return false
	}
	_, ok := errors.AsType[*NonRetryableError](err)
	return ok
}

// ChannelConfig holds normalized credentials and endpoint settings parsed from sqlc.Channel.Config JSON.
type ChannelConfig struct {
	AppID             string         `json:"app_id,omitzero"`
	AppSecret         string         `json:"app_secret,omitzero"`
	EncryptKey        string         `json:"encrypt_key,omitzero"`
	VerificationToken string         `json:"verification_token,omitzero"`
	WebhookURL        string         `json:"webhook_url,omitzero"`
	OpenKfID          string         `json:"open_kf_id,omitzero"`
	CorpID            string         `json:"corp_id,omitzero"`
	Token             string         `json:"token,omitzero"`
	EncodingAESKey    string         `json:"encoding_aes_key,omitzero"`
	AccessToken       string         `json:"access_token,omitzero"`
	APIBaseURL        string         `json:"api_base_url,omitzero"`
	Extra             map[string]any `json:"extra,omitzero"`
}

var knownConfigKeys = map[string]struct{}{
	"app_id":             {},
	"app_secret":         {},
	"encrypt_key":        {},
	"verification_token": {},
	"verify_token":       {},
	"webhook_url":        {},
	"webhook":            {},
	"open_kf_id":         {},
	"open_kfid":          {},
	"corp_id":            {},
	"corpid":             {},
	"corp_secret":        {},
	"token":              {},
	"encoding_aes_key":   {},
	"access_token":       {},
	"api_base_url":       {},
	"extra":              {},
}

// ParseChannelConfig unmarshals Vera sqlc.Channel.Config JSON into a structured ChannelConfig,
// preserving unrecognized keys inside Extra.
func ParseChannelConfig(raw json.RawMessage) (ChannelConfig, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return ChannelConfig{}, nil
	}

	var cfg ChannelConfig
	if err := json.Unmarshal(trimmed, &cfg); err != nil {
		return ChannelConfig{}, fmt.Errorf("parse channel config: %w", err)
	}

	var rawMap map[string]any
	if err := json.Unmarshal(trimmed, &rawMap); err != nil {
		return cfg, nil
	}

	// Support common alias keys from channel providers and legacy configs.
	cfg.VerificationToken = cmp.Or(strings.TrimSpace(cfg.VerificationToken), stringFromMap(rawMap, "verify_token"))
	cfg.WebhookURL = cmp.Or(strings.TrimSpace(cfg.WebhookURL), stringFromMap(rawMap, "webhook"))
	cfg.OpenKfID = cmp.Or(strings.TrimSpace(cfg.OpenKfID), stringFromMap(rawMap, "open_kfid"))
	cfg.CorpID = cmp.Or(strings.TrimSpace(cfg.CorpID), stringFromMap(rawMap, "corpid"))
	cfg.AppSecret = cmp.Or(strings.TrimSpace(cfg.AppSecret), stringFromMap(rawMap, "corp_secret"))
	cfg.AppID = strings.TrimSpace(cfg.AppID)
	cfg.EncryptKey = strings.TrimSpace(cfg.EncryptKey)
	cfg.Token = strings.TrimSpace(cfg.Token)
	cfg.EncodingAESKey = strings.TrimSpace(cfg.EncodingAESKey)
	cfg.AccessToken = strings.TrimSpace(cfg.AccessToken)
	cfg.APIBaseURL = strings.TrimSpace(cfg.APIBaseURL)

	var extra map[string]any
	if len(cfg.Extra) > 0 {
		extra = maps.Clone(cfg.Extra)
	}
	for k, v := range rawMap {
		if _, known := knownConfigKeys[k]; known {
			continue
		}
		if extra == nil {
			extra = make(map[string]any)
		}
		extra[k] = v
	}
	cfg.Extra = extra
	return cfg, nil
}

// InboundMessage is the normalized representation of a single customer message received from any channel.
type InboundMessage struct {
	ChannelType      string          `json:"channel_type"`
	ExternalEventID  string          `json:"external_event_id,omitzero"`
	ExternalUserID   string          `json:"external_user_id"`
	ExternalUserName string          `json:"external_user_name,omitzero"`
	Text             string          `json:"text"`
	MsgType          string          `json:"msg_type,omitzero"`
	RawPayload       json.RawMessage `json:"raw_payload,omitzero"`
	ReceivedAt       time.Time       `json:"received_at,omitzero"`
}

// ParseResult captures the normalized outcome of parsing a channel webhook callback.
type ParseResult struct {
	ChallengeResponse    []byte           `json:"challenge_response,omitzero"`
	ChallengeContentType string           `json:"challenge_content_type,omitzero"`
	Messages             []InboundMessage `json:"messages,omitzero"`
	SyncTrigger          bool             `json:"sync_trigger,omitzero"`
	SyncToken            string           `json:"sync_token,omitzero"`
	OpenKfID             string           `json:"open_kf_id,omitzero"`
}

// OutboundMessage is the normalized payload delivered to an external channel.
type OutboundMessage struct {
	ExternalUserID string         `json:"external_user_id"`
	Text           string         `json:"text"`
	ContentType    string         `json:"content_type,omitzero"`
	ReplyToEventID string         `json:"reply_to_event_id,omitzero"`
	Metadata       map[string]any `json:"metadata,omitzero"`
}

// Adapter defines the uniform inbound parsing and outbound delivery contract for each IM/webhook platform.
type Adapter interface {
	Type() string
	ParseWebhook(ctx context.Context, cfg ChannelConfig, headers http.Header, body []byte) (ParseResult, error)
	Send(ctx context.Context, cfg ChannelConfig, msg OutboundMessage) error
}

// Registry maps channel types to their registered Adapter implementations.
type Registry struct {
	mu       sync.RWMutex
	adapters map[string]Adapter
}

// NewRegistry creates a Registry pre-populated with Feishu, WeCom, WeCom KF, WeChat MP, and Generic Webhook adapters.
// If httpClient is nil, adapters use an SSRF-safe default HTTP client.
func NewRegistry(httpClient *http.Client) *Registry {
	r := &Registry{
		adapters: make(map[string]Adapter, 5),
	}
	r.Register(NewFeishuAdapter(httpClient))
	r.Register(NewWeComAdapter(httpClient))
	r.Register(NewWeComKFAdapter(httpClient))
	r.Register(NewWeChatMPAdapter(httpClient))
	r.Register(NewWebhookAdapter(httpClient))
	return r
}

// Register adds or replaces an adapter by its normalized Type().
func (r *Registry) Register(adapter Adapter) {
	if adapter == nil {
		return
	}
	key := strings.ToLower(strings.TrimSpace(adapter.Type()))
	if key == "" {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.adapters == nil {
		r.adapters = make(map[string]Adapter)
	}
	r.adapters[key] = adapter
}

// Get looks up an adapter by channel type (handling database kind aliases such as "wecom_kf" -> "wxwork_kf").
func (r *Registry) Get(channelType string) (Adapter, bool) {
	key := strings.ToLower(strings.TrimSpace(channelType))
	if key == "" {
		return nil, false
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	if a, ok := r.adapters[key]; ok {
		return a, true
	}
	if canonical := NormalizeChannelType(key); canonical != key {
		a, ok := r.adapters[canonical]
		return a, ok
	}
	return nil, false
}

// Types returns the sorted list of registered channel type identifiers.
func (r *Registry) Types() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return slices.Sorted(maps.Keys(r.adapters))
}

// NormalizeChannelType maps known channel kind aliases (such as DB kind "wecom_kf") to canonical adapter types.
func NormalizeChannelType(channelType string) string {
	t := strings.ToLower(strings.TrimSpace(channelType))
	switch t {
	case "wecom_kf":
		return TypeWeComKF
	default:
		return t
	}
}

var cgnatPrefix = netip.MustParsePrefix("100.64.0.0/10")

// ValidatePublicIP rejects loopback, private RFC1918, link-local (including cloud metadata 169.254.169.254),
// CGNAT, multicast, unspecified, and IPv6 ULA addresses to prevent SSRF attacks.
func ValidatePublicIP(ip net.IP) error {
	if ip == nil {
		return errors.New("empty IP address")
	}
	addr, ok := netip.AddrFromSlice(ip)
	if !ok {
		return errors.New("invalid IP address")
	}
	addr = addr.Unmap()
	if addr.IsLoopback() ||
		addr.IsPrivate() ||
		addr.IsLinkLocalUnicast() ||
		addr.IsLinkLocalMulticast() ||
		addr.IsMulticast() ||
		addr.IsUnspecified() ||
		addr.IsInterfaceLocalMulticast() {
		return fmt.Errorf("blocked non-public IP address: %s", addr.String())
	}
	if cgnatPrefix.Contains(addr) {
		return fmt.Errorf("blocked CGNAT IP address: %s", addr.String())
	}
	return nil
}

// ValidateOutboundURL verifies rawURL uses http(s), does not target local/internal hostnames,
// and resolves exclusively to public routable IP addresses.
func ValidateOutboundURL(ctx context.Context, rawURL string) (*url.URL, error) {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return nil, errors.New("target URL is required")
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || !parsed.IsAbs() {
		return nil, errors.New("target URL must be an absolute http(s) URL")
	}
	scheme := strings.ToLower(parsed.Scheme)
	if scheme != "http" && scheme != "https" {
		return nil, errors.New("only http and https URLs are supported")
	}
	host := strings.ToLower(strings.TrimSpace(parsed.Hostname()))
	if host == "" {
		return nil, errors.New("URL hostname is required")
	}
	if host == "localhost" || strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".internal") || strings.HasSuffix(host, ".localhost") {
		return nil, errors.New("local or internal hostnames are not allowed")
	}
	if ip := net.ParseIP(host); ip != nil {
		if err := ValidatePublicIP(ip); err != nil {
			return nil, err
		}
		return parsed, nil
	}
	ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil || len(ips) == 0 {
		return nil, fmt.Errorf("unable to resolve target hostname %q", host)
	}
	for _, ipa := range ips {
		if err := ValidatePublicIP(ipa.IP); err != nil {
			return nil, err
		}
	}
	return parsed, nil
}

// NewSSRFSafeHTTPClient builds an *http.Client that blocks loopback, RFC1918, link-local,
// CGNAT, and internal hostnames both on initial dial and across redirects.
func NewSSRFSafeHTTPClient(timeout time.Duration) *http.Client {
	if timeout <= 0 {
		timeout = defaultHTTPTimeout
	}
	dialer := &net.Dialer{Timeout: defaultDialTimeout}
	transport := &http.Transport{
		Proxy: nil,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, err
			}
			ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
			if err != nil || len(ips) == 0 {
				return nil, fmt.Errorf("resolve %s: %w", host, err)
			}
			var safeIP net.IP
			for _, ipa := range ips {
				if err := ValidatePublicIP(ipa.IP); err != nil {
					return nil, NewNonRetryableError("ssrf_blocked", 0, err)
				}
				if safeIP == nil {
					safeIP = ipa.IP
				}
			}
			return dialer.DialContext(ctx, network, net.JoinHostPort(safeIP.String(), port))
		},
	}
	return &http.Client{
		Timeout:   timeout,
		Transport: transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= maxOutboundRedirects {
				return NewNonRetryableError("too_many_redirects", 0, errors.New("too many redirects"))
			}
			if _, err := ValidateOutboundURL(req.Context(), req.URL.String()); err != nil {
				return NewNonRetryableError("ssrf_blocked", 0, err)
			}
			return nil
		},
	}
}

// httpSender encapsulates outbound HTTP calls with SSRF validation enabled whenever using the default client.
type httpSender struct {
	client      *http.Client
	enforceSSRF bool
}

func newHTTPSender(client *http.Client) httpSender {
	if client != nil {
		return httpSender{
			client:      client,
			enforceSSRF: false,
		}
	}
	return httpSender{
		client:      NewSSRFSafeHTTPClient(defaultHTTPTimeout),
		enforceSSRF: true,
	}
}

func (s httpSender) validateTargetURL(ctx context.Context, rawURL string) (string, error) {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return "", NewNonRetryableError("missing_url", 0, errors.New("target URL is required"))
	}
	if s.enforceSSRF {
		parsed, err := ValidateOutboundURL(ctx, trimmed)
		if err != nil {
			return "", NewNonRetryableError("ssrf_blocked", 0, err)
		}
		return parsed.String(), nil
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || !parsed.IsAbs() {
		return "", NewNonRetryableError("invalid_url", 0, errors.New("target URL must be absolute http(s)"))
	}
	scheme := strings.ToLower(parsed.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", NewNonRetryableError("invalid_scheme", 0, errors.New("target URL scheme must be http or https"))
	}
	if strings.TrimSpace(parsed.Hostname()) == "" {
		return "", NewNonRetryableError("invalid_host", 0, errors.New("target URL host is required"))
	}
	return parsed.String(), nil
}

func (s httpSender) postJSON(ctx context.Context, rawURL string, headers map[string]string, payload any, action string) ([]byte, error) {
	targetURL, err := s.validateTargetURL(ctx, rawURL)
	if err != nil {
		return nil, err
	}
	bodyBytes, err := json.Marshal(payload)
	if err != nil {
		return nil, NewNonRetryableError("marshal_payload", 0, err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, targetURL, bytes.NewReader(bodyBytes))
	if err != nil {
		return nil, NewNonRetryableError("build_request", 0, err)
	}
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", action, err)
	}
	defer resp.Body.Close()

	respBody, readErr := io.ReadAll(io.LimitReader(resp.Body, maxOutboundRespBytes))
	if readErr != nil {
		return nil, fmt.Errorf("%s read response: %w", action, readErr)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return respBody, classifyHTTPError(resp.StatusCode, respBody, action)
	}
	return respBody, nil
}

func (s httpSender) getJSON(ctx context.Context, rawURL string, action string) ([]byte, error) {
	targetURL, err := s.validateTargetURL(ctx, rawURL)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return nil, NewNonRetryableError("build_request", 0, err)
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", action, err)
	}
	defer resp.Body.Close()

	respBody, readErr := io.ReadAll(io.LimitReader(resp.Body, maxOutboundRespBytes))
	if readErr != nil {
		return nil, fmt.Errorf("%s read response: %w", action, readErr)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return respBody, classifyHTTPError(resp.StatusCode, respBody, action)
	}
	return respBody, nil
}

// classifyHTTPError turns permanent 4xx statuses (except 408/429) into *NonRetryableError
// while leaving 408, 429, and 5xx as retryable errors.
func classifyHTTPError(statusCode int, body []byte, action string) error {
	snippet := strings.TrimSpace(string(body))
	if len(snippet) > 300 {
		snippet = snippet[:300]
	}
	baseErr := fmt.Errorf("%s returned status %d: %s", action, statusCode, snippet)
	switch statusCode {
	case http.StatusBadRequest,
		http.StatusUnauthorized,
		http.StatusForbidden,
		http.StatusNotFound,
		http.StatusMethodNotAllowed,
		http.StatusGone,
		http.StatusUnprocessableEntity:
		return NewNonRetryableError(action, statusCode, baseErr)
	default:
		return baseErr
	}
}

func stringFromMap(m map[string]any, keys ...string) string {
	if len(m) == 0 {
		return ""
	}
	for _, k := range keys {
		raw, ok := m[k]
		if !ok || raw == nil {
			continue
		}
		if s, ok := raw.(string); ok {
			if trimmed := strings.TrimSpace(s); trimmed != "" {
				return trimmed
			}
		}
	}
	return ""
}

func cloneRawPayload(body []byte) json.RawMessage {
	if len(body) == 0 {
		return nil
	}
	return slices.Clone(body)
}

func truncateError(msg string) string {
	trimmed := strings.TrimSpace(msg)
	if len(trimmed) <= defaultMaxErrorLength {
		return trimmed
	}
	return trimmed[:defaultMaxErrorLength]
}
