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
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	TypeFeishu   = "feishu"
	TypeLark     = "lark"
	TypeWeCom    = "wecom"
	TypeWeComKF  = "wecom_kf"
	TypeWeChatMP = "wechat_mp"
	TypeWebhook  = "webhook"
)

const (
	defaultHTTPTimeout    = 15 * time.Second
	defaultDialTimeout    = 5 * time.Second
	maxOutboundRespBytes  = 64 << 10 // 64 KiB
	maxDownloadFileBytes  = 20 << 20 // 20 MiB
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
	Mode              string         `json:"mode,omitzero"`
	OutputMode        string         `json:"output_mode,omitzero"`
	SessionMode       string         `json:"session_mode,omitzero"`
	BotID             string         `json:"bot_id,omitzero"`
	BotSecret         string         `json:"bot_secret,omitzero"`
	WSEndpoint        string         `json:"ws_endpoint,omitzero"`
	BotName           string         `json:"bot_name,omitzero"`
	AgentID           int64          `json:"agent_id,omitzero"`
	Locale            string         `json:"locale,omitzero"`
	AgentProfileID    string         `json:"agent_profile_id,omitzero"`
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
	"mode":               {},
	"output_mode":        {},
	"session_mode":       {},
	"bot_id":             {},
	"bot_secret":         {},
	"ws_endpoint":        {},
	"bot_name":           {},
	"agent_id":           {},
	"locale":             {},
	"agent_profile_id":   {},
	"extra":              {},
}

// ParseChannelConfig unmarshals Vera sqlc.Channel.Config JSON into a structured ChannelConfig,
// preserving unrecognized keys inside Extra.
func ParseChannelConfig(raw json.RawMessage) (ChannelConfig, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return ChannelConfig{}, nil
	}

	type channelConfigUnmarshal struct {
		AppID             string         `json:"app_id"`
		AppSecret         string         `json:"app_secret"`
		EncryptKey        string         `json:"encrypt_key"`
		VerificationToken string         `json:"verification_token"`
		WebhookURL        string         `json:"webhook_url"`
		OpenKfID          string         `json:"open_kf_id"`
		CorpID            string         `json:"corp_id"`
		Token             string         `json:"token"`
		EncodingAESKey    string         `json:"encoding_aes_key"`
		AccessToken       string         `json:"access_token"`
		APIBaseURL        string         `json:"api_base_url"`
		Mode              string         `json:"mode"`
		OutputMode        string         `json:"output_mode"`
		SessionMode       string         `json:"session_mode"`
		BotID             string         `json:"bot_id"`
		BotSecret         string         `json:"bot_secret"`
		WSEndpoint        string         `json:"ws_endpoint"`
		BotName           string         `json:"bot_name"`
		AgentID           any            `json:"agent_id"`
		Locale            string         `json:"locale"`
		AgentProfileID    string         `json:"agent_profile_id"`
		Extra             map[string]any `json:"extra"`
	}

	var parsed channelConfigUnmarshal
	if err := json.Unmarshal(trimmed, &parsed); err != nil {
		return ChannelConfig{}, fmt.Errorf("parse channel config: %w", err)
	}

	cfg := ChannelConfig{
		AppID:             parsed.AppID,
		AppSecret:         parsed.AppSecret,
		EncryptKey:        parsed.EncryptKey,
		VerificationToken: parsed.VerificationToken,
		WebhookURL:        parsed.WebhookURL,
		OpenKfID:          parsed.OpenKfID,
		CorpID:            parsed.CorpID,
		Token:             parsed.Token,
		EncodingAESKey:    parsed.EncodingAESKey,
		AccessToken:       parsed.AccessToken,
		APIBaseURL:        parsed.APIBaseURL,
		Mode:              parsed.Mode,
		OutputMode:        parsed.OutputMode,
		SessionMode:       parsed.SessionMode,
		BotID:             parsed.BotID,
		BotSecret:         parsed.BotSecret,
		WSEndpoint:        parsed.WSEndpoint,
		BotName:           parsed.BotName,
		AgentID:           parseInt64Any(parsed.AgentID),
		Locale:            parsed.Locale,
		AgentProfileID:    parsed.AgentProfileID,
		Extra:             parsed.Extra,
	}

	var rawMap map[string]any
	if err := json.Unmarshal(trimmed, &rawMap); err != nil {
		return cfg, nil
	}

	// Normalize common provider config key variations.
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
	cfg.Mode = strings.ToLower(strings.TrimSpace(cfg.Mode))
	cfg.OutputMode = strings.ToLower(strings.TrimSpace(cfg.OutputMode))
	cfg.SessionMode = strings.ToLower(strings.TrimSpace(cfg.SessionMode))
	cfg.BotID = strings.TrimSpace(cfg.BotID)
	cfg.BotSecret = strings.TrimSpace(cfg.BotSecret)
	cfg.WSEndpoint = strings.TrimSpace(cfg.WSEndpoint)
	cfg.BotName = strings.TrimSpace(cfg.BotName)
	cfg.Locale = strings.TrimSpace(cfg.Locale)
	cfg.AgentProfileID = strings.TrimSpace(cfg.AgentProfileID)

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

func parseInt64Any(raw any) int64 {
	switch v := raw.(type) {
	case float64:
		return int64(v)
	case int:
		return int64(v)
	case int64:
		return v
	case string:
		if n, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64); err == nil {
			return n
		}
	}
	return 0
}

// InboundMessage is the normalized representation of a single customer message received from any channel.
type InboundMessage struct {
	ChannelType      string            `json:"channel_type"`
	ExternalEventID  string            `json:"external_event_id,omitzero"`
	ExternalUserID   string            `json:"external_user_id"`
	ExternalUserName string            `json:"external_user_name,omitzero"`
	Text             string            `json:"text"`
	MsgType          string            `json:"msg_type,omitzero"`
	ChatID           string            `json:"chat_id,omitzero"`
	ChatType         string            `json:"chat_type,omitzero"`
	MessageID        string            `json:"message_id,omitzero"`
	RootID           string            `json:"root_id,omitzero"`
	ThreadID         string            `json:"thread_id,omitzero"`
	FileKey          string            `json:"file_key,omitzero"`
	FileName         string            `json:"file_name,omitzero"`
	QuotedText       string            `json:"quoted_text,omitzero"`
	Extra            map[string]string `json:"extra,omitzero"`
	RawPayload       json.RawMessage   `json:"raw_payload,omitzero"`
	ReceivedAt       time.Time         `json:"received_at,omitzero"`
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

// ReplySender is the minimal outbound delivery interface satisfied by both
// HTTP Adapters and stateful WebSocket long-connection clients.
type ReplySender interface {
	Send(ctx context.Context, cfg ChannelConfig, msg OutboundMessage) error
}

// Adapter defines the uniform inbound parsing and outbound delivery contract for each IM/webhook platform.
type Adapter interface {
	ReplySender
	Type() string
	ParseWebhook(ctx context.Context, cfg ChannelConfig, headers http.Header, body []byte) (ParseResult, error)
}

// StreamSender is an optional capability implemented by adapters or long-connection transports
// that support real-time incremental streaming updates (e.g., Feishu CardKit, WeCom stream frames).
type StreamSender interface {
	StartStream(ctx context.Context, cfg ChannelConfig, target OutboundMessage) (streamID string, err error)
	SendStreamChunk(ctx context.Context, cfg ChannelConfig, target OutboundMessage, streamID, content string) error
	EndStream(ctx context.Context, cfg ChannelConfig, target OutboundMessage, streamID, finalContent string) error
}

// FileDownloader is an optional capability implemented by adapters or transports that can
// download inbound image/file attachments referenced by InboundMessage.
type FileDownloader interface {
	DownloadFile(ctx context.Context, cfg ChannelConfig, msg InboundMessage) (data []byte, filename string, contentType string, err error)
}

// Registry maps channel types to their registered Adapter implementations.
type Registry struct {
	mu       sync.RWMutex
	adapters map[string]Adapter
}

// NewRegistry creates a Registry pre-populated with Feishu, Lark, WeCom, WeCom KF, WeChat MP, and Generic Webhook adapters.
// If httpClient is nil, adapters use an SSRF-safe default HTTP client.
func NewRegistry(httpClient *http.Client) *Registry {
	r := &Registry{
		adapters: make(map[string]Adapter, 6),
	}
	r.Register(NewFeishuAdapter(httpClient))
	r.Register(NewLarkAdapter(httpClient))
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

// Get looks up an adapter by normalized channel type.
func (r *Registry) Get(channelType string) (Adapter, bool) {
	key := NormalizeChannelType(channelType)
	if key == "" {
		return nil, false
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	a, ok := r.adapters[key]
	return a, ok
}

// Types returns the sorted list of registered channel type identifiers.
func (r *Registry) Types() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return slices.Sorted(maps.Keys(r.adapters))
}

// NormalizeChannelType canonicalizes a channel type identifier.
func NormalizeChannelType(channelType string) string {
	return strings.ToLower(strings.TrimSpace(channelType))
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
	return s.doJSON(ctx, http.MethodPost, rawURL, headers, payload, action)
}

func (s httpSender) doJSON(ctx context.Context, method, rawURL string, headers map[string]string, payload any, action string) ([]byte, error) {
	targetURL, err := s.validateTargetURL(ctx, rawURL)
	if err != nil {
		return nil, err
	}
	var bodyReader io.Reader
	if payload != nil {
		bodyBytes, err := json.Marshal(payload)
		if err != nil {
			return nil, NewNonRetryableError("marshal_payload", 0, err)
		}
		bodyReader = bytes.NewReader(bodyBytes)
	}
	req, err := http.NewRequestWithContext(ctx, method, targetURL, bodyReader)
	if err != nil {
		return nil, NewNonRetryableError("build_request", 0, err)
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json; charset=utf-8")
	}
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
	return s.doJSON(ctx, http.MethodGet, rawURL, nil, nil, action)
}

func (s httpSender) getRaw(ctx context.Context, rawURL string, headers map[string]string, maxBytes int64, action string) ([]byte, string, string, error) {
	targetURL, err := s.validateTargetURL(ctx, rawURL)
	if err != nil {
		return nil, "", "", err
	}
	if maxBytes <= 0 {
		maxBytes = maxDownloadFileBytes
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return nil, "", "", NewNonRetryableError("build_request", 0, err)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return nil, "", "", fmt.Errorf("%s: %w", action, err)
	}
	defer resp.Body.Close()

	respBody, readErr := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if readErr != nil {
		return nil, "", "", fmt.Errorf("%s read response: %w", action, readErr)
	}
	if int64(len(respBody)) > maxBytes {
		return nil, "", "", NewNonRetryableError("file_too_large", http.StatusRequestEntityTooLarge, fmt.Errorf("%s exceeded %d bytes", action, maxBytes))
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return respBody, "", "", classifyHTTPError(resp.StatusCode, respBody, action)
	}
	return respBody, resp.Header.Get("Content-Type"), resp.Header.Get("Content-Disposition"), nil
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
