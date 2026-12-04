package channel

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

const (
	defaultWeComWSEndpoint = "wss://openws.work.weixin.qq.com"
	wecomWSHeartbeatPeriod = 30 * time.Second
	wecomWSReadTimeout     = 90 * time.Second
	wecomWSWriteTimeout    = 10 * time.Second
)

var (
	_ StreamSender   = (*WeComLongConnClient)(nil)
	_ FileDownloader = (*WeComLongConnClient)(nil)
)

// WeComLongConnOption customizes a WeComLongConnClient (primarily for unit tests).
type WeComLongConnOption func(*WeComLongConnClient)

// WithWeComWSDialer overrides the WebSocket dialer (used in unit tests against httptest servers).
func WithWeComWSDialer(dialer *websocket.Dialer) WeComLongConnOption {
	return func(c *WeComLongConnClient) {
		if dialer != nil {
			c.dialer = dialer
			c.enforceSSRF = false
		}
	}
}

// WithWeComWSHTTPClient overrides the HTTP client used to download WeCom media files.
func WithWeComWSHTTPClient(httpClient *http.Client) WeComLongConnOption {
	return func(c *WeComLongConnClient) {
		if httpClient != nil {
			c.http = newHTTPSender(httpClient)
		}
	}
}

// WeComLongConnClient manages a persistent WeCom AI Bot WebSocket connection
// (`aibot_subscribe`, `ping` heartbeat, `aibot_msg_callback`, and `aibot_respond_msg` streaming).
type WeComLongConnClient struct {
	cfg         ChannelConfig
	onMsg       func(context.Context, InboundMessage)
	dialer      *websocket.Dialer
	http        httpSender
	enforceSSRF bool

	connMu  sync.RWMutex
	writeMu sync.Mutex
	conn    *websocket.Conn
	cancel  context.CancelFunc
}

// NewWeComLongConnClient constructs a WeCom AI Bot WebSocket client.
func NewWeComLongConnClient(cfg ChannelConfig, onMessage func(context.Context, InboundMessage), opts ...WeComLongConnOption) (*WeComLongConnClient, error) {
	if strings.TrimSpace(cfg.BotID) == "" || strings.TrimSpace(cfg.BotSecret) == "" {
		return nil, NewNonRetryableError("missing_wecom_bot_credentials", 0, errors.New("wecom websocket requires bot_id and bot_secret"))
	}

	c := &WeComLongConnClient{
		cfg:         cfg,
		onMsg:       onMessage,
		dialer:      newSSRFSafeWSDialer(),
		http:        newHTTPSender(nil),
		enforceSSRF: true,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(c)
		}
	}
	return c, nil
}

func newSSRFSafeWSDialer() *websocket.Dialer {
	netDialer := &net.Dialer{Timeout: defaultDialTimeout}
	return &websocket.Dialer{
		HandshakeTimeout: 10 * time.Second,
		NetDialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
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
			return netDialer.DialContext(ctx, network, net.JoinHostPort(safeIP.String(), port))
		},
	}
}

func (c *WeComLongConnClient) resolveEndpoint(ctx context.Context) (string, error) {
	raw := cmp.Or(strings.TrimSpace(c.cfg.WSEndpoint), defaultWeComWSEndpoint)
	parsed, err := url.Parse(raw)
	if err != nil || !parsed.IsAbs() {
		return "", NewNonRetryableError("invalid_ws_endpoint", 0, errors.New("ws_endpoint must be an absolute ws(s) URL"))
	}
	scheme := strings.ToLower(parsed.Scheme)
	if scheme != "ws" && scheme != "wss" {
		return "", NewNonRetryableError("invalid_ws_scheme", 0, errors.New("ws_endpoint scheme must be ws or wss"))
	}
	host := strings.ToLower(strings.TrimSpace(parsed.Hostname()))
	if host == "" {
		return "", NewNonRetryableError("invalid_ws_host", 0, errors.New("ws_endpoint hostname is required"))
	}
	if c.enforceSSRF {
		if host == "localhost" || strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".internal") || strings.HasSuffix(host, ".localhost") {
			return "", NewNonRetryableError("ssrf_blocked", 0, errors.New("local ws hostnames are not allowed"))
		}
		if ip := net.ParseIP(host); ip != nil {
			if err := ValidatePublicIP(ip); err != nil {
				return "", NewNonRetryableError("ssrf_blocked", 0, err)
			}
		} else {
			ips, rErr := net.DefaultResolver.LookupIPAddr(ctx, host)
			if rErr != nil || len(ips) == 0 {
				return "", fmt.Errorf("resolve ws endpoint %s: %w", host, rErr)
			}
			for _, ipa := range ips {
				if err := ValidatePublicIP(ipa.IP); err != nil {
					return "", NewNonRetryableError("ssrf_blocked", 0, err)
				}
			}
		}
	}
	return parsed.String(), nil
}

type weComWSFrame struct {
	Cmd     string `json:"cmd,omitzero"`
	Headers struct {
		ReqID string `json:"req_id,omitzero"`
	} `json:"headers"`
	ErrCode int             `json:"errcode,omitzero"`
	ErrMsg  string          `json:"errmsg,omitzero"`
	Body    json.RawMessage `json:"body,omitzero"`
}

type weComWSMsgCallbackBody struct {
	MsgID    string `json:"msgid"`
	AIBotID  string `json:"aibotid"`
	ChatID   string `json:"chatid"`
	ChatType string `json:"chattype"`
	From     struct {
		UserID string `json:"userid"`
	} `json:"from"`
	MsgType string `json:"msgtype"`
	Text    struct {
		Content string `json:"content"`
	} `json:"text"`
	Voice struct {
		Content string `json:"content"`
	} `json:"voice"`
	Image struct {
		URL    string `json:"url"`
		AESKey string `json:"aeskey"`
	} `json:"image"`
	File struct {
		URL      string `json:"url"`
		AESKey   string `json:"aeskey"`
		FileName string `json:"filename"`
	} `json:"file"`
	Mixed struct {
		MsgItem []struct {
			MsgType string `json:"msgtype"`
			Text    struct {
				Content string `json:"content"`
			} `json:"text"`
			Image struct {
				URL    string `json:"url"`
				AESKey string `json:"aeskey"`
			} `json:"image"`
		} `json:"msg_item"`
	} `json:"mixed"`
	Quote *struct {
		MsgType string `json:"msgtype"`
		Text    struct {
			Content string `json:"content"`
		} `json:"text"`
	} `json:"quote"`
}

// SetOnMessage configures the inbound message callback invoked for decoded aibot_msg_callback frames.
func (c *WeComLongConnClient) SetOnMessage(fn func(context.Context, InboundMessage)) {
	c.connMu.Lock()
	c.onMsg = fn
	c.connMu.Unlock()
}

// Start connects to the WeCom AI Bot WebSocket endpoint, authenticates with aibot_subscribe,
// maintains 30s heartbeats, and dispatches inbound aibot_msg_callback events until disconnected.
func (c *WeComLongConnClient) Start(ctx context.Context) error {
	endpoint, err := c.resolveEndpoint(ctx)
	if err != nil {
		return err
	}

	runCtx, cancel := context.WithCancel(ctx)
	c.connMu.Lock()
	c.cancel = cancel
	c.connMu.Unlock()
	defer cancel()

	conn, _, err := c.dialer.DialContext(runCtx, endpoint, nil)
	if err != nil {
		return fmt.Errorf("wecom ws dial: %w", err)
	}
	c.connMu.Lock()
	c.conn = conn
	c.connMu.Unlock()
	defer c.closeConn()

	// Subscribe with bot_id and secret.
	subReqID := "sub_" + randomHex(8)
	if err := c.writeJSONFrame(conn, map[string]any{
		"cmd": "aibot_subscribe",
		"headers": map[string]string{
			"req_id": subReqID,
		},
		"body": map[string]string{
			"bot_id": c.cfg.BotID,
			"secret": c.cfg.BotSecret,
		},
	}); err != nil {
		return fmt.Errorf("wecom ws send subscribe: %w", err)
	}

	_ = conn.SetReadDeadline(time.Now().Add(wecomWSReadTimeout))
	var ack weComWSFrame
	if err := conn.ReadJSON(&ack); err != nil {
		return fmt.Errorf("wecom ws subscribe ack: %w", err)
	}
	if ack.ErrCode != 0 {
		baseErr := fmt.Errorf("wecom ws subscribe rejected (errcode=%d): %s", ack.ErrCode, strings.TrimSpace(ack.ErrMsg))
		if ack.ErrCode >= 40000 && ack.ErrCode < 50000 {
			return NewNonRetryableError("wecom_ws_auth_failed", 0, baseErr)
		}
		return baseErr
	}

	// Watch context cancellation so blocking reads unblock immediately on shutdown.
	stopDone := make(chan struct{})
	defer close(stopDone)
	go func() {
		select {
		case <-runCtx.Done():
			c.closeConn()
		case <-stopDone:
		}
	}()

	// 30s ping heartbeat loop.
	go func() {
		ticker := time.NewTicker(wecomWSHeartbeatPeriod)
		defer ticker.Stop()
		for {
			select {
			case <-runCtx.Done():
				return
			case <-stopDone:
				return
			case <-ticker.C:
				if wErr := c.writeJSONFrame(conn, map[string]any{
					"cmd": "ping",
					"headers": map[string]string{
						"req_id": "ping_" + randomHex(6),
					},
				}); wErr != nil {
					c.closeConn()
					return
				}
			}
		}
	}()

	for {
		_ = conn.SetReadDeadline(time.Now().Add(wecomWSReadTimeout))
		_, raw, rErr := conn.ReadMessage()
		if rErr != nil {
			if runCtx.Err() != nil {
				return runCtx.Err()
			}
			return fmt.Errorf("wecom ws read: %w", rErr)
		}

		var frame weComWSFrame
		if err := json.Unmarshal(raw, &frame); err != nil {
			continue
		}
		if frame.Cmd == "" || strings.EqualFold(frame.Cmd, "pong") {
			continue
		}
		if frame.Cmd == "aibot_msg_callback" {
			c.connMu.RLock()
			cb := c.onMsg
			c.connMu.RUnlock()
			if msg, ok := c.parseCallbackFrame(frame, raw); ok && cb != nil {
				cb(runCtx, msg)
			}
		}
	}
}

// Close closes the active WebSocket connection and cancels the run loop.
func (c *WeComLongConnClient) Close() {
	c.connMu.Lock()
	cancel := c.cancel
	c.connMu.Unlock()
	if cancel != nil {
		cancel()
	}
	c.closeConn()
}

func (c *WeComLongConnClient) closeConn() {
	c.connMu.Lock()
	conn := c.conn
	c.conn = nil
	c.connMu.Unlock()
	if conn != nil {
		_ = conn.Close()
	}
}

func (c *WeComLongConnClient) writeJSONFrame(conn *websocket.Conn, payload any) error {
	if conn == nil {
		return errors.New("wecom ws not connected")
	}
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	_ = conn.SetWriteDeadline(time.Now().Add(wecomWSWriteTimeout))
	return conn.WriteJSON(payload)
}

func (c *WeComLongConnClient) parseCallbackFrame(frame weComWSFrame, raw []byte) (InboundMessage, bool) {
	if len(frame.Body) == 0 {
		return InboundMessage{}, false
	}
	var body weComWSMsgCallbackBody
	if err := json.Unmarshal(frame.Body, &body); err != nil {
		return InboundMessage{}, false
	}
	userID := strings.TrimSpace(body.From.UserID)
	if userID == "" {
		return InboundMessage{}, false
	}

	msgType := strings.ToLower(strings.TrimSpace(body.MsgType))
	var text, fileURL, aesKey, fileName string

	switch msgType {
	case "text":
		text = strings.TrimSpace(body.Text.Content)
	case "voice":
		text = strings.TrimSpace(body.Voice.Content)
	case "image":
		fileURL = strings.TrimSpace(body.Image.URL)
		aesKey = strings.TrimSpace(body.Image.AESKey)
		if fileURL != "" {
			text = "[图片]"
		}
	case "file":
		fileURL = strings.TrimSpace(body.File.URL)
		aesKey = strings.TrimSpace(body.File.AESKey)
		fileName = strings.TrimSpace(body.File.FileName)
		if fileURL != "" || fileName != "" {
			text = "[文件: " + cmp.Or(fileName, "attachment") + "]"
		}
	case "mixed":
		var parts []string
		for _, item := range body.Mixed.MsgItem {
			switch strings.ToLower(strings.TrimSpace(item.MsgType)) {
			case "text":
				if t := strings.TrimSpace(item.Text.Content); t != "" {
					parts = append(parts, t)
				}
			case "image":
				if fileURL == "" && strings.TrimSpace(item.Image.URL) != "" {
					fileURL = strings.TrimSpace(item.Image.URL)
					aesKey = strings.TrimSpace(item.Image.AESKey)
				}
			}
		}
		text = strings.TrimSpace(strings.Join(parts, "\n"))
		if text == "" && fileURL != "" {
			text = "[图文消息]"
		}
	}

	chatType := strings.ToLower(strings.TrimSpace(body.ChatType))
	if chatType == "group" && strings.TrimSpace(c.cfg.BotName) != "" && text != "" {
		mention := "@" + strings.TrimSpace(c.cfg.BotName)
		text = strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(text, mention+" ", ""), mention, ""))
	}

	var quotedText string
	if body.Quote != nil {
		quotedText = strings.TrimSpace(body.Quote.Text.Content)
	}
	if text == "" && fileURL == "" {
		return InboundMessage{}, false
	}

	extra := map[string]string{}
	if reqID := strings.TrimSpace(frame.Headers.ReqID); reqID != "" {
		extra["req_id"] = reqID
	}
	if chatID := strings.TrimSpace(body.ChatID); chatID != "" {
		extra["chatid"] = chatID
	}
	if chatType != "" {
		extra["chattype"] = chatType
	}
	if fileURL != "" {
		extra["file_url"] = fileURL
	}
	if aesKey != "" {
		extra["aes_key"] = aesKey
	}

	msgID := strings.TrimSpace(body.MsgID)
	return InboundMessage{
		ChannelType:     TypeWeCom,
		ExternalEventID: msgID,
		ExternalUserID:  userID,
		Text:            text,
		MsgType:         cmp.Or(msgType, "text"),
		ChatID:          strings.TrimSpace(body.ChatID),
		ChatType:        chatType,
		MessageID:       msgID,
		FileKey:         msgID,
		FileName:        fileName,
		QuotedText:      quotedText,
		Extra:           extra,
		RawPayload:      cloneRawPayload(raw),
		ReceivedAt:      time.Now().UTC(),
	}, true
}

func (c *WeComLongConnClient) resolveConnAndReqID(target OutboundMessage) (*websocket.Conn, string, error) {
	c.connMu.RLock()
	conn := c.conn
	c.connMu.RUnlock()
	if conn == nil {
		return nil, "", errors.New("wecom ws connection is not active")
	}
	reqID := cmp.Or(stringFromMap(target.Metadata, "req_id"), strings.TrimSpace(target.ReplyToEventID))
	if reqID == "" {
		return nil, "", NewNonRetryableError("missing_req_id", 0, errors.New("wecom ws respond requires req_id"))
	}
	return conn, reqID, nil
}

// Send delivers a complete non-streaming reply via WeCom AI Bot WS aibot_respond_msg.
func (c *WeComLongConnClient) Send(_ context.Context, _ ChannelConfig, msg OutboundMessage) error {
	text := strings.TrimSpace(msg.Text)
	if text == "" {
		return NewNonRetryableError("empty_message", 0, ErrEmptyMessage)
	}
	conn, reqID, err := c.resolveConnAndReqID(msg)
	if err != nil {
		return err
	}
	return c.writeRespondStream(conn, reqID, "stream_"+randomHex(8), true, text)
}

// StartStream initializes a WeCom AI Bot streaming reply and returns its stream ID.
func (c *WeComLongConnClient) StartStream(_ context.Context, cfg ChannelConfig, target OutboundMessage) (string, error) {
	conn, reqID, err := c.resolveConnAndReqID(target)
	if err != nil {
		return "", err
	}
	streamID := "stream_" + randomHex(8)
	placeholder := cmp.Or(strings.TrimSpace(target.Text), "Thinking...")
	if strings.HasPrefix(strings.ToLower(cfg.Locale), "zh") && strings.TrimSpace(target.Text) == "" {
		placeholder = "正在思考..."
	}
	if err := c.writeRespondStream(conn, reqID, streamID, false, placeholder); err != nil {
		return "", err
	}
	return streamID, nil
}

// SendStreamChunk updates the WeCom AI Bot streaming reply using cumulative replacement semantics.
func (c *WeComLongConnClient) SendStreamChunk(_ context.Context, _ ChannelConfig, target OutboundMessage, streamID, content string) error {
	conn, reqID, err := c.resolveConnAndReqID(target)
	if err != nil {
		return err
	}
	return c.writeRespondStream(conn, reqID, streamID, false, content)
}

// EndStream finalizes the WeCom AI Bot streaming reply (`finish: true`).
func (c *WeComLongConnClient) EndStream(_ context.Context, _ ChannelConfig, target OutboundMessage, streamID, finalContent string) error {
	conn, reqID, err := c.resolveConnAndReqID(target)
	if err != nil {
		return err
	}
	return c.writeRespondStream(conn, reqID, streamID, true, finalContent)
}

func (c *WeComLongConnClient) writeRespondStream(conn *websocket.Conn, reqID, streamID string, finish bool, content string) error {
	return c.writeJSONFrame(conn, map[string]any{
		"cmd": "aibot_respond_msg",
		"headers": map[string]string{
			"req_id": reqID,
		},
		"body": map[string]any{
			"msgtype": "stream",
			"stream": map[string]any{
				"id":      streamID,
				"finish":  finish,
				"content": content,
			},
		},
	})
}

// DownloadFile downloads and AES-256-CBC decrypts a media URL attached to a WeCom WS message.
func (c *WeComLongConnClient) DownloadFile(ctx context.Context, _ ChannelConfig, msg InboundMessage) ([]byte, string, string, error) {
	if msg.Extra == nil || strings.TrimSpace(msg.Extra["file_url"]) == "" {
		return nil, "", "", NewNonRetryableError("missing_file_url", 0, errors.New("wecom ws message has no file_url"))
	}
	fileURL := strings.TrimSpace(msg.Extra["file_url"])
	raw, ct, cd, err := c.http.getRaw(ctx, fileURL, nil, maxDownloadFileBytes, "wecom ws download media")
	if err != nil {
		return nil, "", "", err
	}
	if aesKey := strings.TrimSpace(msg.Extra["aes_key"]); aesKey != "" {
		decrypted, dErr := decryptWeComMediaAES(raw, aesKey)
		if dErr != nil {
			return nil, "", "", fmt.Errorf("wecom ws decrypt media: %w", dErr)
		}
		raw = decrypted
	}
	name := cmp.Or(extractDispositionFilename(cd), strings.TrimSpace(msg.FileName), "wecom-attachment")
	return raw, filepath.Base(name), ct, nil
}

func randomHex(nBytes int) string {
	b := make([]byte, nBytes)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
