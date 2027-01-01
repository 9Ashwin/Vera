package channel

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/9Ashwin/vera/internal/coord"
	"github.com/9Ashwin/vera/internal/db/sqlc"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

const (
	imWorkerCount      = 5
	imQueueCapacity    = 50
	imRateLimitCount   = 10
	imRateLimitWindow  = 60 * time.Second
	imLeaderTTL        = 15 * time.Second
	imLeaderRenewEvery = 5 * time.Second
	imLeaderRetryEvery = 10 * time.Second
	imWSRecycleEvery   = 6 * time.Hour
	imStreamFlushEvery = 300 * time.Millisecond
)

// IMChannelRuntimeStatus captures live supervisor state for a configured channel.
type IMChannelRuntimeStatus struct {
	State       string     `json:"state"`
	LastError   string     `json:"last_error,omitzero"`
	ConnectedAt *time.Time `json:"connected_at,omitzero"`
}

// IMTurnRequest carries normalized inbound context and optional downloaded attachment bytes to the AI turn handler.
type IMTurnRequest struct {
	WorkspaceID    uuid.UUID
	ChannelID      uuid.UUID
	ChannelKind    string
	Config         ChannelConfig
	Message        InboundMessage
	AttachmentData []byte
	AttachmentName string
	AttachmentType string
	ConversationID uuid.UUID
	VisitorID      uuid.UUID
	DebounceMs     int
}

// WebhookTurnResult captures the synchronous outcome of processing an HTTP channel webhook via IMManager.
type WebhookTurnResult struct {
	ConversationID   string
	Reply            string
	RoutedToOperator bool
	Superseded       bool
	OutboxID         string
	TransferToHuman  bool
}

// IMTurnResult summarizes an executed AI turn from IMTurnHandler.
type IMTurnResult struct {
	TransferToHuman  bool
	Reply            string
	Superseded       bool
	RoutedToOperator bool
}

// IMTurnHandler bridges IMManager (inside core layer) to Vera's conversation, handoff, and assistant runtime
// without introducing reverse package dependencies into boot/handlers.
type IMTurnHandler interface {
	ResolveOrCreateConversation(
		ctx context.Context,
		wsID, channelID uuid.UUID,
		kind, extUserID, displayName, chatID, threadID, sessionMode string,
	) (convID, visitorID uuid.UUID, isHumanHandling bool, err error)
	ClearSession(ctx context.Context, wsID, channelID uuid.UUID, extUserID, chatID, threadID string) error
	StopActiveRun(ctx context.Context, convID uuid.UUID) bool
	EscalateToHuman(ctx context.Context, wsID, convID uuid.UUID, extUserID, reason string) error
	RunStream(ctx context.Context, req IMTurnRequest, onDelta func(delta string)) (IMTurnResult, error)
}

type imSupervisorEntry struct {
	cancel     context.CancelFunc
	clientMu   sync.Mutex
	closeFuncs []func()
	done       chan struct{}
}

type imQueuedJob struct {
	ch          sqlc.Channel
	cfg         ChannelConfig
	msg         InboundMessage
	sender      ReplySender
	allowOutbox bool
	streamer    StreamSender
	dl          FileDownloader
	session     imSessionScope
	wsID        uuid.UUID
	channelID   uuid.UUID
}

type imSessionScope struct {
	chatID      string
	threadID    string
	sessionMode string
}

// IMManager supervises WebSocket long connections for Feishu/Lark/WeCom channels,
// coordinates Redis HA leader election, runs bounded worker pools, enforces per-user
// rate limits, dispatches slash commands, and streams incremental replies.
type IMManager struct {
	queries    *sqlc.Queries
	registry   *Registry
	dedup      *DedupStore
	outbox     *OutboxService
	rdb        *redis.Client
	handler    IMTurnHandler
	logger     *slog.Logger
	instanceID string

	baseMu       sync.Mutex
	baseCtx      context.Context
	baseStop     context.CancelFunc
	workerWG     sync.WaitGroup
	jobQueue     chan imQueuedJob
	rateLimiter  *coord.Limiter
	kfSyncClient KFSyncClient
	kfSyncStore  kfSyncStore
	sceneParams  map[string]string

	supMu             sync.Mutex
	supervisors       map[uuid.UUID]*imSupervisorEntry
	statuses          map[uuid.UUID]IMChannelRuntimeStatus
	cardActionHandler FeishuCardActionHandler
}

// NewIMManager constructs an IM long-connection and turn-execution supervisor.
func NewIMManager(
	queries *sqlc.Queries, registry *Registry, dedup *DedupStore,
	outbox *OutboxService, rdb *redis.Client, handler IMTurnHandler, logger *slog.Logger,
) *IMManager {
	if logger == nil {
		logger = slog.Default()
	}
	if registry == nil {
		registry = NewRegistry(nil)
	}
	return &IMManager{
		queries: queries, registry: registry, dedup: dedup, outbox: outbox, rdb: rdb,
		handler: handler, logger: logger, instanceID: "vera-im-" + randomHex(8),
		jobQueue: make(chan imQueuedJob, imQueueCapacity), rateLimiter: coord.NewLimiter(rdb),
		supervisors: make(map[uuid.UUID]*imSupervisorEntry), statuses: make(map[uuid.UUID]IMChannelRuntimeStatus),
	}
}

// Start launches the bounded worker pool and connects all active WebSocket-mode IM channels.
func (m *IMManager) Start(ctx context.Context) error {
	m.baseMu.Lock()
	if m.baseCtx != nil {
		m.baseMu.Unlock()
		return nil
	}
	runCtx, cancel := context.WithCancel(ctx)
	m.baseCtx = runCtx
	m.baseStop = cancel
	m.baseMu.Unlock()

	for range imWorkerCount {
		m.workerWG.Go(func() { m.runWorker(runCtx) })
	}

	if m.queries == nil {
		return nil
	}
	channels, err := m.queries.ListActiveChannelsByKinds(runCtx, []string{TypeFeishu, TypeLark, TypeWeCom})
	if err != nil {
		return fmt.Errorf("list active websocket channels: %w", err)
	}
	for _, ch := range channels {
		m.ReloadChannel(runCtx, ch)
	}
	return nil
}

// Stop shuts down all active channel WebSocket supervisors and waits for in-flight jobs to drain.
func (m *IMManager) Stop() {
	m.supMu.Lock()
	ids := make([]uuid.UUID, 0, len(m.supervisors))
	for id := range m.supervisors {
		ids = append(ids, id)
	}
	m.supMu.Unlock()

	for _, id := range ids {
		m.StopChannel(id)
	}

	m.baseMu.Lock()
	cancel := m.baseStop
	m.baseStop = nil
	m.baseCtx = nil
	m.baseMu.Unlock()
	if cancel != nil {
		cancel()
	}
	m.workerWG.Wait()
}

// ReloadChannel stops any existing supervisor for ch and starts a new one if ch is active and mode == "websocket".
func (m *IMManager) ReloadChannel(ctx context.Context, ch sqlc.Channel) {
	chID := uuid.UUID(ch.ID.Bytes)
	if chID == uuid.Nil {
		return
	}
	m.StopChannel(chID)

	if ch.Status != "active" {
		m.setStatus(chID, IMChannelRuntimeStatus{State: "stopped"})
		return
	}
	cfg, err := ParseChannelConfig(ch.Config)
	if err != nil {
		m.setStatus(chID, IMChannelRuntimeStatus{State: "error", LastError: err.Error()})
		return
	}
	if cfg.Mode != "websocket" {
		m.setStatus(chID, IMChannelRuntimeStatus{State: "webhook"})
		return
	}

	m.baseMu.Lock()
	baseCtx := m.baseCtx
	m.baseMu.Unlock()
	if baseCtx == nil {
		baseCtx = ctx
	}

	supCtx, cancel := context.WithCancel(baseCtx)
	entry := &imSupervisorEntry{
		cancel: cancel,
		done:   make(chan struct{}),
	}

	m.supMu.Lock()
	m.supervisors[chID] = entry
	m.statuses[chID] = IMChannelRuntimeStatus{State: "connecting"}
	m.supMu.Unlock()

	go m.runChannelSupervisor(supCtx, entry, ch, cfg)
}

// StopChannel terminates the WebSocket supervisor for channelID if running.
func (m *IMManager) StopChannel(channelID uuid.UUID) {
	m.supMu.Lock()
	entry, ok := m.supervisors[channelID]
	if ok {
		delete(m.supervisors, channelID)
	}
	m.supMu.Unlock()

	if !ok {
		return
	}
	entry.cancel()
	entry.clientMu.Lock()
	closers := entry.closeFuncs
	entry.closeFuncs = nil
	entry.clientMu.Unlock()
	for _, fn := range closers {
		if fn != nil {
			fn()
		}
	}
	<-entry.done
}

// Status returns the current runtime state snapshot for channelID.
func (m *IMManager) Status(channelID uuid.UUID) IMChannelRuntimeStatus {
	m.supMu.Lock()
	defer m.supMu.Unlock()
	if st, ok := m.statuses[channelID]; ok {
		return st
	}
	return IMChannelRuntimeStatus{State: "webhook"}
}

func (m *IMManager) setStatus(channelID uuid.UUID, st IMChannelRuntimeStatus) {
	m.supMu.Lock()
	m.statuses[channelID] = st
	m.supMu.Unlock()
}

func (m *IMManager) runChannelSupervisor(supCtx context.Context, entry *imSupervisorEntry, ch sqlc.Channel, cfg ChannelConfig) {
	defer close(entry.done)
	chID := uuid.UUID(ch.ID.Bytes)

	for supCtx.Err() == nil {
		if m.rdb != nil {
			if !m.tryAcquireLeader(supCtx, chID) {
				m.setStatus(chID, IMChannelRuntimeStatus{State: "standby"})
				select {
				case <-supCtx.Done():
					return
				case <-time.After(imLeaderRetryEvery):
					continue
				}
			}
		}
		m.runAsLeader(supCtx, entry, ch, cfg)
		if supCtx.Err() != nil {
			return
		}
	}
}

func (m *IMManager) tryAcquireLeader(ctx context.Context, chID uuid.UUID) bool {
	if m.rdb == nil {
		return true
	}
	lockKey := "vera:im:ws:leader:" + chID.String()
	ok, err := m.rdb.SetNX(ctx, lockKey, m.instanceID, imLeaderTTL).Result()
	if err != nil {
		m.logger.Warn("im ws leader acquisition error", "channel_id", chID, "error", err)
		return false
	}
	return ok
}

func (m *IMManager) runAsLeader(supCtx context.Context, entry *imSupervisorEntry, ch sqlc.Channel, cfg ChannelConfig) {
	chID := uuid.UUID(ch.ID.Bytes)
	lockKey := "vera:im:ws:leader:" + chID.String()

	leaderCtx, cancelLeader := context.WithCancel(supCtx)
	defer func() {
		cancelLeader()
		if m.rdb != nil {
			relCtx, relCancel := context.WithTimeout(context.Background(), 2*time.Second)
			_, _ = coord.ReleaseLock(relCtx, m.rdb, lockKey, m.instanceID)
			relCancel()
		}
	}()

	if m.rdb != nil {
		go func() {
			ticker := time.NewTicker(imLeaderRenewEvery)
			defer ticker.Stop()
			for {
				select {
				case <-leaderCtx.Done():
					return
				case <-ticker.C:
					rCtx, rCancel := context.WithTimeout(leaderCtx, 3*time.Second)
					ok, rErr := coord.RenewLock(rCtx, m.rdb, lockKey, m.instanceID, imLeaderTTL)
					rCancel()
					if rErr != nil || !ok {
						m.logger.Warn("im ws leader lease lost", "channel_id", chID, "error", rErr)
						cancelLeader()
						return
					}
				}
			}
		}()
	}

	backoff := time.Second
	for leaderCtx.Err() == nil {
		m.setStatus(chID, IMChannelRuntimeStatus{State: "connecting"})
		attemptCtx, cancelAttempt := context.WithTimeout(leaderCtx, imWSRecycleEvery)
		startAt := time.Now()
		err := m.runSingleWSAttempt(attemptCtx, entry, ch, cfg)
		elapsed := time.Since(startAt)
		cancelAttempt()

		if supCtx.Err() != nil || leaderCtx.Err() != nil {
			return
		}
		if errors.Is(attemptCtx.Err(), context.DeadlineExceeded) && elapsed >= imWSRecycleEvery-time.Minute {
			m.logger.Info("im ws proactive 6h recycle", "channel_id", chID, "kind", ch.Kind)
			backoff = time.Second
			continue
		}

		if err != nil {
			m.setStatus(chID, IMChannelRuntimeStatus{State: "error", LastError: truncateError(err.Error())})
			m.logger.Warn("im ws disconnected", "channel_id", chID, "kind", ch.Kind, "error", err)
			if IsNonRetryable(err) {
				backoff = 2 * time.Minute
			}
		}
		if elapsed > time.Minute && !IsNonRetryable(err) {
			backoff = time.Second
		}

		timer := time.NewTimer(backoff)
		select {
		case <-leaderCtx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
		backoff = min(backoff*2, 30*time.Second)
	}
}

func (m *IMManager) runSingleWSAttempt(ctx context.Context, entry *imSupervisorEntry, ch sqlc.Channel, cfg ChannelConfig) error {
	chID := uuid.UUID(ch.ID.Bytes)
	baseAdapter, _ := m.registry.Get(ch.Kind)

	var (
		closeFn      func()
		startFn      func(context.Context) error
		streamSender StreamSender
		fileDL       FileDownloader
		replyAdapter = baseAdapter
	)

	if fa, ok := baseAdapter.(*FeishuAdapter); ok {
		if dl, ok := baseAdapter.(FileDownloader); ok {
			fileDL = dl
		}
		if ss, ok := baseAdapter.(StreamSender); ok {
			streamSender = ss
		}
		wsClient, err := NewFeishuLongConnClient(fa, cfg, func(inCtx context.Context, msg InboundMessage) {
			m.enqueueInbound(inCtx, ch, cfg, msg, replyAdapter, streamSender, fileDL, true)
		})
		if err != nil {
			return err
		}
		wsClient.SetCardActionHandler(m.makeFeishuCardActionAdapter(ch, cfg))
		wsClient.SetOnReady(func() {
			now := time.Now().UTC()
			m.setStatus(chID, IMChannelRuntimeStatus{State: "connected", ConnectedAt: &now})
		})
		closeFn = wsClient.Close
		startFn = wsClient.Start
	} else if strings.EqualFold(ch.Kind, TypeWeCom) {
		wsClient, err := NewWeComLongConnClient(cfg, nil)
		if err != nil {
			return err
		}
		wsClient.SetOnMessage(func(inCtx context.Context, msg InboundMessage) {
			m.enqueueInbound(inCtx, ch, cfg, msg, wsClient, wsClient, wsClient, false)
		})
		now := time.Now().UTC()
		m.setStatus(chID, IMChannelRuntimeStatus{State: "connected", ConnectedAt: &now})
		closeFn = wsClient.Close
		startFn = wsClient.Start
	} else {
		return NewNonRetryableError("unsupported_ws_kind", 0, fmt.Errorf("channel kind %q does not support websocket mode", ch.Kind))
	}

	entry.clientMu.Lock()
	entry.closeFuncs = append(entry.closeFuncs, closeFn)
	entry.clientMu.Unlock()
	defer func() {
		closeFn()
	}()

	return startFn(ctx)
}
