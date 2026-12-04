package channel

import (
	"context"
	"errors"
	"strings"
	"sync"

	larkcore "github.com/larksuite/oapi-sdk-go/v3/core"
	"github.com/larksuite/oapi-sdk-go/v3/event/dispatcher"
	"github.com/larksuite/oapi-sdk-go/v3/event/dispatcher/callback"
	larkim "github.com/larksuite/oapi-sdk-go/v3/service/im/v1"
	larkws "github.com/larksuite/oapi-sdk-go/v3/ws"
)

// FeishuLongConnClient manages a Feishu/Lark Open Platform WebSocket long connection
// using the official SDK and forwards normalized im.message.receive_v1 events.
type FeishuLongConnClient struct {
	adapter      *FeishuAdapter
	cfg          ChannelConfig
	client       *larkws.Client
	startClient  func(context.Context) error
	onMsg        func(context.Context, InboundMessage)
	onCardAction func(context.Context, *callback.CardActionTriggerEvent) (*callback.CardActionTriggerResponse, error)

	mu      sync.Mutex
	closeMu sync.Mutex
	closed  bool
	cancel  context.CancelFunc
}

// NewFeishuLongConnClient constructs a WebSocket client for Feishu or Lark.
func NewFeishuLongConnClient(adapter *FeishuAdapter, cfg ChannelConfig, onMessage func(context.Context, InboundMessage)) (*FeishuLongConnClient, error) {
	if adapter == nil {
		return nil, errors.New("feishu ws requires adapter")
	}
	if strings.TrimSpace(cfg.AppID) == "" || strings.TrimSpace(cfg.AppSecret) == "" {
		return nil, NewNonRetryableError("missing_feishu_credentials", 0, errors.New("feishu websocket requires app_id and app_secret"))
	}

	c := &FeishuLongConnClient{
		adapter: adapter,
		cfg:     cfg,
		onMsg:   onMessage,
	}

	disp := dispatcher.NewEventDispatcher(cfg.VerificationToken, cfg.EncryptKey).
		OnP2MessageReceiveV1(func(ctx context.Context, event *larkim.P2MessageReceiveV1) error {
			return c.handleSDKEvent(ctx, event)
		}).
		OnP2MessageReadV1(func(context.Context, *larkim.P2MessageReadV1) error {
			return nil
		}).
		OnP2ChatMemberBotAddedV1(func(context.Context, *larkim.P2ChatMemberBotAddedV1) error {
			return nil
		}).
		OnP2ChatAccessEventBotP2pChatEnteredV1(func(context.Context, *larkim.P2ChatAccessEventBotP2pChatEnteredV1) error {
			return nil
		}).
		OnP2CardActionTrigger(c.handleCardAction)

	c.client = larkws.NewClient(
		cfg.AppID,
		cfg.AppSecret,
		larkws.WithEventHandler(disp),
		larkws.WithDomain(adapter.resolveAPIBaseURL(cfg)),
		larkws.WithAutoReconnect(false),
		larkws.WithLogLevel(larkcore.LogLevelError),
	)
	c.startClient = c.client.Start
	return c, nil
}

// Start runs the SDK WebSocket loop until ctx is canceled, Close is called, or an error occurs.
func (c *FeishuLongConnClient) Start(ctx context.Context) error {
	runCtx, cancel := context.WithCancel(ctx)
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		cancel()
		return context.Canceled
	}
	c.cancel = cancel
	runner := c.startClient
	if runner == nil && c.client != nil {
		runner = c.client.Start
	}
	c.mu.Unlock()
	defer cancel()

	if runner == nil {
		return errors.New("feishu ws client is unconfigured")
	}

	errCh := make(chan error, 1)
	go func() {
		errCh <- runner(runCtx)
	}()

	select {
	case err := <-errCh:
		return err
	case <-runCtx.Done():
		c.closeClient()
		return runCtx.Err()
	}
}

// Close terminates the active WebSocket connection and stops receiving events.
func (c *FeishuLongConnClient) Close() {
	c.mu.Lock()
	c.closed = true
	cancel := c.cancel
	c.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	c.closeClient()
}

// SetOnReady registers a callback invoked when the WebSocket handshake succeeds,
// tearing down late connections automatically if Close already ran.
func (c *FeishuLongConnClient) SetOnReady(fn func()) {
	if c == nil || c.client == nil {
		return
	}
	c.client.SetOnReady(func() {
		if c.isClosed() {
			c.closeClient()
			return
		}
		if fn != nil {
			fn()
		}
	})
}

func (c *FeishuLongConnClient) isClosed() bool {
	c.mu.Lock()
	closed := c.closed
	c.mu.Unlock()
	return closed
}

func (c *FeishuLongConnClient) closeClient() {
	c.closeMu.Lock()
	defer c.closeMu.Unlock()
	if c.client != nil {
		c.client.Close()
	}
}

// SetCardActionHandler registers a callback invoked on interactive card button actions (card.action.trigger).
func (c *FeishuLongConnClient) SetCardActionHandler(fn func(context.Context, *callback.CardActionTriggerEvent) (*callback.CardActionTriggerResponse, error)) {
	c.mu.Lock()
	c.onCardAction = fn
	c.mu.Unlock()
}

func (c *FeishuLongConnClient) handleCardAction(ctx context.Context, event *callback.CardActionTriggerEvent) (*callback.CardActionTriggerResponse, error) {
	c.mu.Lock()
	fn := c.onCardAction
	c.mu.Unlock()
	if fn == nil {
		return &callback.CardActionTriggerResponse{}, nil
	}
	return fn(ctx, event)
}

func (c *FeishuLongConnClient) handleSDKEvent(ctx context.Context, event *larkim.P2MessageReceiveV1) error {
	if event == nil || event.Event == nil || event.Event.Message == nil {
		return nil
	}
	var rawBody []byte
	if event.EventReq != nil {
		rawBody = event.EventReq.Body
	}

	in := feishuEventInput{
		EventType: "im.message.receive_v1",
	}
	if event.EventV2Base != nil && event.EventV2Base.Header != nil {
		in.EventID = event.EventV2Base.Header.EventID
		if event.EventV2Base.Header.EventType != "" {
			in.EventType = event.EventV2Base.Header.EventType
		}
		in.CreateTime = event.EventV2Base.Header.CreateTime
	}
	if event.Event.Sender != nil {
		in.SenderType = derefStr(event.Event.Sender.SenderType)
		if event.Event.Sender.SenderId != nil {
			in.OpenID = derefStr(event.Event.Sender.SenderId.OpenId)
			in.UserID = derefStr(event.Event.Sender.SenderId.UserId)
			in.UnionID = derefStr(event.Event.Sender.SenderId.UnionId)
		}
	}
	m := event.Event.Message
	in.MessageID = derefStr(m.MessageId)
	in.RootID = derefStr(m.RootId)
	in.ParentID = derefStr(m.ParentId)
	in.ThreadID = derefStr(m.ThreadId)
	in.ChatID = derefStr(m.ChatId)
	in.ChatType = derefStr(m.ChatType)
	in.MsgType = derefStr(m.MessageType)
	in.Content = derefStr(m.Content)
	in.MsgTime = derefStr(m.CreateTime)

	if len(m.Mentions) > 0 {
		in.Mentions = make([]feishuMention, 0, len(m.Mentions))
		for _, mt := range m.Mentions {
			if mt == nil {
				continue
			}
			fm := feishuMention{
				Key:  derefStr(mt.Key),
				Name: derefStr(mt.Name),
			}
			if mt.Id != nil {
				fm.ID.OpenID = derefStr(mt.Id.OpenId)
				fm.ID.UserID = derefStr(mt.Id.UserId)
				fm.ID.UnionID = derefStr(mt.Id.UnionId)
			}
			in.Mentions = append(in.Mentions, fm)
		}
	}

	msg, accepted, err := c.adapter.convertV2Event(ctx, c.cfg, in, rawBody)
	if err != nil {
		if errors.Is(err, ErrEmptyMessage) {
			return nil
		}
		return err
	}
	if accepted && c.onMsg != nil {
		c.onMsg(ctx, msg)
	}
	return nil
}

func derefStr(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}
