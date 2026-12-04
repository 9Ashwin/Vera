package handlers

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/9Ashwin/vera/internal/apperror"
	"github.com/9Ashwin/vera/internal/assistant"
	"github.com/9Ashwin/vera/internal/attachments"
	"github.com/9Ashwin/vera/internal/auth"
	"github.com/9Ashwin/vera/internal/automation"
	"github.com/9Ashwin/vera/internal/channel"
	"github.com/9Ashwin/vera/internal/conversation"
	"github.com/9Ashwin/vera/internal/db/sqlc"
	"github.com/9Ashwin/vera/internal/fallback"
	"github.com/9Ashwin/vera/internal/knowledge"
	"github.com/9Ashwin/vera/internal/memory"
	"github.com/9Ashwin/vera/internal/realtime"
	"github.com/9Ashwin/vera/internal/settings"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// Phase4Handler exposes multimodal attachments, embed widget SDK, settings center,
// multi-channel webhook adapter, visitor long-term memories, automations, and multi-workspace switching.
type Phase4Handler struct {
	queries          *sqlc.Queries
	authSvc          *auth.Service
	attachSvc        *attachments.Service
	settingsSvc      *settings.Service
	memorySvc        *memory.Service
	automationSvc    *automation.Service
	knowledgeSvc     *knowledge.Service
	fallbackSvc      *fallback.Service
	convSvc          *conversation.Service
	engine           *assistant.Engine
	broker           *realtime.Broker
	runRegistry      *realtime.RunRegistry
	channelRegistry  *channel.Registry
	dedupStore       *channel.DedupStore
	outboxSvc        *channel.OutboxService
	imManager        *channel.IMManager
	visitorAppURL    string
	onOperatorOnline func(workspaceID uuid.UUID)
}

// ConfigureChannels wires the Vera 2.0 channel adapter registry, inbound deduplicator, and durable outbox.
func (h *Phase4Handler) ConfigureChannels(reg *channel.Registry, dedup *channel.DedupStore, outbox *channel.OutboxService) {
	h.channelRegistry = reg
	h.dedupStore = dedup
	h.outboxSvc = outbox
}

// ConfigureIMManager wires the live WebSocket supervisor manager so Desk channel views display status and hot-reload on config changes.
func (h *Phase4Handler) ConfigureIMManager(m *channel.IMManager) {
	h.imManager = m
}

// SetOperatorOnlineHook registers an ACD queue-drain callback invoked when an operator becomes online.
func (h *Phase4Handler) SetOperatorOnlineHook(fn func(workspaceID uuid.UUID)) {
	h.onOperatorOnline = fn
}

// ConfigureRunRegistry wires active AI run tracking so external IM webhooks (e.g. Feishu)
// preempt stale in-flight runs cleanly when visitors send burst follow-up messages.
func (h *Phase4Handler) ConfigureRunRegistry(reg *realtime.RunRegistry) {
	h.runRegistry = reg
}

func NewPhase4Handler(
	queries *sqlc.Queries,
	authSvc *auth.Service,
	attachSvc *attachments.Service,
	settingsSvc *settings.Service,
	memorySvc *memory.Service,
	automationSvc *automation.Service,
	knowledgeSvc *knowledge.Service,
	fallbackSvc *fallback.Service,
	convSvc *conversation.Service,
	engine *assistant.Engine,
	broker *realtime.Broker,
	visitorAppURL string,
) *Phase4Handler {
	return &Phase4Handler{
		queries:       queries,
		authSvc:       authSvc,
		attachSvc:     attachSvc,
		settingsSvc:   settingsSvc,
		memorySvc:     memorySvc,
		automationSvc: automationSvc,
		knowledgeSvc:  knowledgeSvc,
		fallbackSvc:   fallbackSvc,
		convSvc:       convSvc,
		engine:        engine,
		broker:        broker,
		visitorAppURL: strings.TrimRight(cmp.Or(visitorAppURL, "http://127.0.0.1:5173"), "/"),
	}
}

// --- 1. Multimodal Image Attachments ---

func (h *Phase4Handler) UploadVisitorAttachment(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	if err := r.ParseMultipartForm(attachments.MaxUploadBytes + (1 << 20)); err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_multipart", "上传表单解析失败"))
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("missing_file", "请选择图片文件"))
		return
	}
	defer file.Close()

	raw, err := io.ReadAll(io.LimitReader(file, attachments.MaxUploadBytes+1))
	if err != nil {
		apperror.WriteHTTP(w, apperror.Internal("read image", err))
		return
	}

	var convPtr *uuid.UUID
	if cid := strings.TrimSpace(r.FormValue("conversation_id")); cid != "" {
		if parsed, err := uuid.Parse(cid); err == nil {
			convPtr = &parsed
		}
	}

	var visionOverride *attachments.VisionConfig
	if wsRaw, err := h.settingsSvc.GetRaw(r.Context(), p.WorkspaceID); err == nil {
		visionOverride = &attachments.VisionConfig{
			BaseURL: wsRaw.LlmBaseUrl,
			APIKey:  wsRaw.LlmApiKey,
			Model:   cmp.Or(wsRaw.VisionModel, wsRaw.PrimaryModel),
		}
	}

	uploaded, err := h.attachSvc.UploadImage(r.Context(), p.WorkspaceID, convPtr, "visitor", p.SubjectID.String(), header.Filename, raw, visionOverride)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, uploaded)
}

func (h *Phase4Handler) ServeAttachment(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_id", "附件编号无效"))
		return
	}
	row, raw, err := h.attachSvc.GetFile(r.Context(), id)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	w.Header().Set("Content-Type", row.MimeType)
	w.Header().Set("Cache-Control", "public, max-age=86400")
	_, _ = w.Write(raw)
}

// --- 2. Public Embed Widget Config & SDK Script (/widget.js) ---

func (h *Phase4Handler) GetPublicWidgetConfig(w http.ResponseWriter, r *http.Request) {
	slug := r.URL.Query().Get("workspace")
	cfg, resolvedSlug, err := h.settingsSvc.GetByWorkspaceSlug(r.Context(), slug)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"workspace":       resolvedSlug,
		"brand_name":      cfg.BrandName,
		"primary_color":   cfg.PrimaryColor,
		"welcome_message": cfg.WelcomeMessage,
		"quick_prompts":   cfg.QuickPrompts,
		"widget_enabled":  cfg.WidgetEnabled,
		"widget_position": cfg.WidgetPosition,
		"bot_avatar_url":  cfg.BotAvatarURL,
		"visitor_app_url": h.visitorAppURL,
	})
}

// ServeWidgetJS outputs a self-contained floating customer-support widget + window.Vera JS SDK.
// Supports both legacy workspace query mode (/widget.js?workspace=...) and strict-origin
// Embed Channel mode (/vera-widget.js with data-channel + data-token-endpoint / Vera.init).
func (h *Phase4Handler) ServeWidgetJS(w http.ResponseWriter, r *http.Request) {
	chParam := strings.TrimSpace(r.URL.Query().Get("channel"))
	rawWS := strings.TrimSpace(r.URL.Query().Get("workspace"))
	slug := cmp.Or(rawWS, "default")
	cfg, resolvedSlug, _ := h.settingsSvc.GetByWorkspaceSlug(r.Context(), slug)
	color := cmp.Or(cfg.PrimaryColor, "#4355E8")
	title := cmp.Or(cfg.BrandName, "Vera 智能客服")
	pos := "bottom-right"
	if cfg.WidgetPosition == "bottom-left" {
		pos = "bottom-left"
	}
	baseURL := strings.TrimRight(h.visitorAppURL, "/")
	embedURL := fmt.Sprintf("%s/embed?workspace=%s", baseURL, url.QueryEscape(resolvedSlug))
	defaultsJSON, _ := json.Marshal(map[string]any{
		"channel":      chParam,
		"workspace":    resolvedSlug,
		"baseUrl":      baseURL,
		"embedUrl":     embedURL,
		"position":     pos,
		"primaryColor": color,
		"title":        title,
	})
	if rawWS == "" && strings.Contains(r.URL.Path, "vera-widget.js") {
		defaultsJSON = []byte("null")
	}

	script := fmt.Sprintf(`window.__VERA_WIDGET_DEFAULTS__ = %s;
(function (global) {
  'use strict';
  var HOST_SOURCE = 'vera-host';
  var EMBED_SOURCE = 'vera-embed';
  var POSITIONS = ['bottom-right', 'bottom-left', 'top-right', 'top-left'];
  var currentScriptEl = document.currentScript || null;
  var instance = null;
  var listeners = {};

  function normalizePosition(p) { return POSITIONS.indexOf(p) >= 0 ? p : 'bottom-right'; }
  function posCSS(p, kind) {
    var horiz = p.indexOf('left') >= 0 ? 'left:24px' : 'right:24px';
    var top = p.indexOf('top') >= 0;
    return horiz + ';' + (kind === 'launcher' ? (top ? 'top:24px' : 'bottom:24px') : (top ? 'top:92px' : 'bottom:92px'));
  }
  function emit(ev, payload) {
    (listeners[ev] || []).slice().forEach(function (fn) { try { fn(payload); } catch (_) {} });
  }
  function createWidget(opts) {
    if (instance) instance.destroy();
    var channelId = String(opts.channel || opts.channelId || '').trim();
    var workspace = String(opts.workspace || '').trim();
    var staticToken = String(opts.token || '').trim();
    var tokenEndpoint = String(opts.tokenEndpoint || opts.token_endpoint || '').trim();
    if (!channelId && !workspace) return null;
    if (channelId && !staticToken && !tokenEndpoint) return null;

    var baseUrl = String(opts.baseUrl || opts.base || '').replace(/\/$/, '');
    if (!baseUrl && opts.scriptEl && opts.scriptEl.src) {
      baseUrl = opts.scriptEl.src.replace(/\/(vera-)?widget\.js.*$/, '');
    }
    if (!baseUrl) baseUrl = global.location ? global.location.origin : '';

    var embedUrl = channelId
      ? baseUrl + '/embed/' + encodeURIComponent(channelId)
      : (opts.embedUrl || (baseUrl + '/embed?workspace=' + encodeURIComponent(workspace || 'default')));
    var embedOrigin = baseUrl;
    try { embedOrigin = new URL(embedUrl, global.location ? global.location.href : undefined).origin; } catch (_) {}

    var pos = normalizePosition(opts.position);
    var color = String(opts.primaryColor || opts.primary_color || '#4355E8');
    var title = String(opts.title || 'Vera Support');
    var width = Number(opts.width) > 0 ? Number(opts.width) : 400;
    var height = Number(opts.height) > 0 ? Number(opts.height) : 620;
    var currentToken = staticToken || '', tokenInFlight = null, refreshTimer = null;
    var destroyed = false, open = false, ready = false, queue = [], hostCtx = null;

    function scheduleRefresh(sec) {
      if (!tokenEndpoint || destroyed) return;
      if (refreshTimer) clearTimeout(refreshTimer);
      var ttl = Number(sec) > 0 ? Number(sec) : 1800;
      refreshTimer = setTimeout(function () {
        loadToken(true).then(function (tok) { if (tok && !destroyed) provideToken(); }).catch(function () {});
      }, Math.max(Math.floor(ttl * 0.8), 30) * 1000);
    }
    function loadToken(force) {
      if (staticToken) return Promise.resolve(staticToken);
      if (!tokenEndpoint) return Promise.resolve('');
      if (currentToken && !force) return Promise.resolve(currentToken);
      if (tokenInFlight) return tokenInFlight;
      tokenInFlight = fetch(tokenEndpoint, { method: 'GET', credentials: 'include', headers: { Accept: 'application/json' } })
        .then(function (r) { if (!r.ok) throw new Error('HTTP ' + r.status); return r.json(); })
        .then(function (d) {
          var inner = (d && d.data) || d || {};
          var tok = inner.token || inner.session_token || '';
          if (!tok) throw new Error('missing token');
          currentToken = tok;
          scheduleRefresh(inner.expiresIn || inner.expires_in || 0);
          return tok;
        })
        .finally(function () { tokenInFlight = null; });
      return tokenInFlight;
    }

    var root = document.createElement('div');
    root.id = 'vera-widget-root';
    root.style.cssText = 'position:fixed;inset:0;pointer-events:none;z-index:2147483000;font-family:-apple-system,BlinkMacSystemFont,sans-serif;';
    var panel = document.createElement('div');
    panel.style.cssText = 'position:fixed;pointer-events:auto;display:none;width:' + width + 'px;height:' + height + 'px;max-width:calc(100vw - 32px);max-height:calc(100vh - 108px);border-radius:20px;overflow:hidden;box-shadow:0 20px 50px rgba(15,23,42,0.22);border:1px solid rgba(226,232,240,0.9);background:#fff;' + posCSS(pos, 'panel');
    var iframe = document.createElement('iframe');
    iframe.src = embedUrl;
    iframe.title = title;
    iframe.style.cssText = 'width:100%%;height:100%%;border:0;';
    iframe.setAttribute('allow', 'clipboard-write');
    var hostOrigin = '';
    try { hostOrigin = global.location ? global.location.origin : ''; } catch (_) {}
    var cross = Boolean(hostOrigin && embedOrigin && hostOrigin !== embedOrigin);
    var sb = String(opts.sandbox || '').trim();
    if (sb === 'true' || sb === '1' || (!sb && cross)) sb = 'allow-scripts allow-forms allow-popups allow-modals allow-same-origin';
    if (sb && sb !== 'false' && sb !== '0') iframe.setAttribute('sandbox', sb);
    panel.appendChild(iframe);

    var btn = document.createElement('button');
    btn.type = 'button';
    btn.setAttribute('aria-label', title);
    btn.style.cssText = 'position:fixed;pointer-events:auto;width:56px;height:56px;border-radius:999px;border:0;cursor:pointer;display:flex;align-items:center;justify-content:center;color:#fff;background:' + color + ';box-shadow:0 10px 28px rgba(15,23,42,0.24);transition:transform .16s ease;' + posCSS(pos, 'launcher');
    btn.innerHTML = '<svg width="24" height="24" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M21 15a2 2 0 0 1-2 2H7l-4 4V5a2 2 0 0 1 2-2h14a2 2 0 0 1 2 2z"/></svg>';
    root.appendChild(panel);
    root.appendChild(btn);
    if (document.body) document.body.appendChild(root);
    else document.addEventListener('DOMContentLoaded', function () { if (!destroyed && document.body) document.body.appendChild(root); }, { once: true });

    function postStrict(msg) {
      if (!iframe.contentWindow || !embedOrigin || embedOrigin === 'null') return;
      iframe.contentWindow.postMessage(msg, embedOrigin);
    }
    function provideToken() {
      if (!channelId) return;
      loadToken(false).then(function (tok) {
        if (tok && !destroyed) postStrict({ source: HOST_SOURCE, type: 'provide_token', token: tok, channel_id: channelId });
      }).catch(function () {});
    }
    function sendOrQueue(msg) {
      if (!ready || !iframe.contentWindow) { queue.push(msg); return; }
      postStrict(msg);
    }
    function toggle(next) {
      open = typeof next === 'boolean' ? next : !open;
      panel.style.display = open ? 'block' : 'none';
      emit(open ? 'open' : 'close', { open: open });
    }
    btn.onclick = function () { toggle(); };
    function onMsg(ev) {
      if (ev.source !== iframe.contentWindow) return;
      if (!ev.origin || ev.origin === 'null' || ev.origin !== embedOrigin) return;
      if (!ev.data || ev.data.source !== EMBED_SOURCE) return;
      var t = ev.data.event || ev.data.type || '';
      if (t === 'bootstrap_request') { provideToken(); if (hostCtx) postStrict({ source: HOST_SOURCE, type: 'set_context', payload: hostCtx }); return; }
      if (t === 'ready') {
        ready = true;
        if (hostCtx) postStrict({ source: HOST_SOURCE, type: 'set_context', payload: hostCtx });
        while (queue.length > 0) postStrict(queue.shift());
        emit('ready', ev.data.payload || {});
        return;
      }
      if (t) emit(t, ev.data.payload);
    }
    global.addEventListener('message', onMsg);
    var api = {
      open: function () { toggle(true); },
      close: function () { toggle(false); },
      toggle: function () { toggle(); },
      destroy: function () {
        if (destroyed) return; destroyed = true;
        if (refreshTimer) clearTimeout(refreshTimer);
        global.removeEventListener('message', onMsg);
        if (root.parentNode) root.parentNode.removeChild(root);
        if (instance === api) instance = null;
      },
      setContext: function (c) { if (c && typeof c === 'object') { hostCtx = c; sendOrQueue({ source: HOST_SOURCE, type: 'set_context', payload: c }); } },
      openWithQuery: function (q) { var s = String(q || '').trim(); if (s) { toggle(true); sendOrQueue({ source: HOST_SOURCE, type: 'open_with_query', payload: { query: s } }); } },
      setLocale: function (l) { var s = String(l || '').trim(); if (s) sendOrQueue({ source: HOST_SOURCE, type: 'set_locale', payload: { locale: s } }); },
      sendProductCard: function (card) { toggle(true); sendOrQueue({ source: HOST_SOURCE, target: EMBED_SOURCE, action: 'sendProductCard', type: 'send_product_card', payload: card }); },
      requestHuman: function () { toggle(true); sendOrQueue({ source: HOST_SOURCE, target: EMBED_SOURCE, action: 'requestHuman', type: 'request_human' }); },
      trackEvent: function (e) { sendOrQueue({ source: HOST_SOURCE, target: EMBED_SOURCE, action: 'trackEvent', type: 'track_event', payload: e || {} }); }
    };
    instance = api;
    return api;
  }

  global.Vera = {
    __mounted: true,
    init: function (o) { return createWidget(o || {}); },
    open: function () { if (instance) instance.open(); },
    close: function () { if (instance) instance.close(); },
    toggle: function () { if (instance) instance.toggle(); },
    destroy: function () { if (instance) instance.destroy(); },
    setContext: function (c) { if (instance) instance.setContext(c); },
    openWithQuery: function (q) { if (instance) instance.openWithQuery(q); },
    setLocale: function (l) { if (instance) instance.setLocale(l); },
    sendProductCard: function (c) { if (instance) instance.sendProductCard(c); },
    requestHuman: function () { if (instance) instance.requestHuman(); },
    trackEvent: function (e) { if (instance) instance.trackEvent(e); },
    on: function (ev, cb) { if (typeof cb === 'function') { listeners[ev] = listeners[ev] || []; listeners[ev].push(cb); } },
    off: function (ev, cb) { if (listeners[ev]) listeners[ev] = listeners[ev].filter(function (f) { return f !== cb; }); }
  };

  var d = global.__VERA_WIDGET_DEFAULTS__;
  var el = currentScriptEl;
  var attrCh = el && el.getAttribute('data-channel');
  var attrTok = el && el.getAttribute('data-token');
  var attrEp = el && el.getAttribute('data-token-endpoint');
  if (attrCh && (attrTok || attrEp)) {
    createWidget({
      channel: attrCh,
      token: attrTok,
      tokenEndpoint: attrEp,
      baseUrl: el.getAttribute('data-base-url') || '',
      position: el.getAttribute('data-position') || 'bottom-right',
      primaryColor: el.getAttribute('data-primary-color') || '#4355E8',
      title: el.getAttribute('data-title') || 'Vera Support',
      width: el.getAttribute('data-width') || 400,
      height: el.getAttribute('data-height') || 620,
      sandbox: el.getAttribute('data-sandbox') || '',
      scriptEl: el
    });
  } else if (d && d.workspace) {
    createWidget(Object.assign({}, d, { scriptEl: el }));
  }
})(window);`, string(defaultsJSON))

	w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	_, _ = w.Write([]byte(script))
}

// --- 3. Workspace Settings Center ---

func (h *Phase4Handler) GetSettings(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	dto, err := h.settingsSvc.Get(r.Context(), p.WorkspaceID)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	ws, _ := h.queries.GetWorkspaceByID(r.Context(), pgtype.UUID{Bytes: p.WorkspaceID, Valid: true})
	writeJSON(w, http.StatusOK, map[string]any{
		"settings":        dto,
		"workspace_slug":  cmp.Or(ws.Slug, "default"),
		"visitor_app_url": h.visitorAppURL,
	})
}

func (h *Phase4Handler) UpdateSettings(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	var req settings.UpdateInput
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_json", "请求格式无效"))
		return
	}
	dto, err := h.settingsSvc.Update(r.Context(), p, req)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"settings": dto})
}

func (h *Phase4Handler) TestModelConnection(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	var req struct {
		BaseURL string `json:"llm_base_url"`
		APIKey  string `json:"llm_api_key"`
		Model   string `json:"primary_model"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	latency, model, err := h.settingsSvc.TestModelConnection(r.Context(), p.WorkspaceID, req.BaseURL, req.APIKey, req.Model)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":         false,
			"latency_ms": latency,
			"message":    err.Error(),
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":         true,
		"latency_ms": latency,
		"model":      model,
		"message":    fmt.Sprintf("连接成功（%dms）", latency),
	})
}

func (h *Phase4Handler) TestToolServer(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Endpoint string `json:"endpoint"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_json", "请求格式无效"))
		return
	}
	latency, statusCode, err := h.settingsSvc.TestExternalEndpoint(r.Context(), req.Endpoint)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":         false,
			"latency_ms": latency,
			"message":    "连接失败：" + err.Error(),
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":          statusCode < 500,
		"status_code": statusCode,
		"latency_ms":  latency,
		"message":     fmt.Sprintf("服务可达（状态 %d，%dms）", statusCode, latency),
	})
}

// --- 4. Multi-Channel Adapters & Inbound Webhook ---

type channelWithRuntimeStatus struct {
	sqlc.Channel
	RuntimeStatus *channel.IMChannelRuntimeStatus `json:"runtime_status,omitzero"`
}

func (h *Phase4Handler) ListChannels(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	rows, err := h.settingsSvc.ListChannels(r.Context(), p.WorkspaceID)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	if h.imManager == nil {
		writeJSON(w, http.StatusOK, map[string]any{"channels": rows})
		return
	}
	out := make([]channelWithRuntimeStatus, 0, len(rows))
	for _, row := range rows {
		st := h.imManager.Status(uuid.UUID(row.ID.Bytes))
		out = append(out, channelWithRuntimeStatus{
			Channel:       row,
			RuntimeStatus: &st,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"channels": out})
}

func (h *Phase4Handler) CreateChannel(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	var req struct {
		Kind   string         `json:"kind"`
		Name   string         `json:"name"`
		Config map[string]any `json:"config"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_json", "请求格式无效"))
		return
	}
	row, err := h.settingsSvc.CreateChannel(r.Context(), p, req.Kind, req.Name, req.Config)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	if h.imManager != nil {
		h.imManager.ReloadChannel(context.Background(), row)
	}
	writeJSON(w, http.StatusCreated, row)
}

func (h *Phase4Handler) UpdateChannel(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_id", "渠道编号无效"))
		return
	}
	var req struct {
		Name   string         `json:"name"`
		Status string         `json:"status"`
		Config map[string]any `json:"config"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_json", "请求格式无效"))
		return
	}
	row, err := h.settingsSvc.UpdateChannel(r.Context(), p, id, req.Name, req.Status, req.Config)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	if h.imManager != nil {
		h.imManager.ReloadChannel(context.Background(), row)
	}
	writeJSON(w, http.StatusOK, row)
}

func (h *Phase4Handler) DeleteChannel(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_id", "渠道编号无效"))
		return
	}
	if err := h.settingsSvc.DeleteChannel(r.Context(), p, id); err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	if h.imManager != nil {
		h.imManager.StopChannel(id)
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

// HandleChannelWebhook receives normalized inbound messages from Feishu / WeCom / WeCom KF / WeChat MP / Generic Webhook
// via internal/channel.Registry + DedupStore, routes them into the workspace Conversation Queue + AI Assistant,
// and durably enqueues outbound channel replies via OutboxService.
func (h *Phase4Handler) HandleChannelWebhook(w http.ResponseWriter, r *http.Request) {
	chID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_id", "渠道编号无效"))
		return
	}
	ch, err := h.settingsSvc.GetChannel(r.Context(), chID)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	if ch.Status != "active" {
		apperror.WriteHTTP(w, apperror.Forbidden("channel_paused", "该接入渠道已暂停"))
		return
	}

	var rawBody []byte
	if r.Method != http.MethodGet {
		rawBody, err = io.ReadAll(io.LimitReader(r.Body, 2<<20))
		if err != nil {
			apperror.WriteHTTP(w, apperror.BadRequest("read_body_failed", "读取消息体失败"))
			return
		}
	}

	// Verify X-Channel-Secret header or JSON "secret" when configured on the channel (skip for GET callback URL verification).
	if r.Method != http.MethodGet && ch.WebhookSecret != "" {
		providedSecret := strings.TrimSpace(r.Header.Get("X-Channel-Secret"))
		if providedSecret == "" {
			var secretEnvelope struct {
				Secret string `json:"secret"`
			}
			if json.Unmarshal(rawBody, &secretEnvelope) == nil {
				providedSecret = strings.TrimSpace(secretEnvelope.Secret)
			}
		}
		if providedSecret != "" && providedSecret != ch.WebhookSecret {
			apperror.WriteHTTP(w, apperror.Unauthorized("invalid_secret", "渠道密钥校验失败"))
			return
		}
	}

	chCfg, err := channel.ParseChannelConfig(ch.Config)
	if err != nil {
		apperror.WriteHTTP(w, apperror.Internal("parse channel config", err))
		return
	}

	reg := h.channelRegistry
	if reg == nil {
		reg = channel.NewRegistry(nil)
	}
	adapter, ok := reg.Get(ch.Kind)
	if !ok {
		adapter, _ = reg.Get(channel.TypeWebhook)
	}

	headers := r.Header.Clone()
	q := r.URL.Query()
	if v := strings.TrimSpace(q.Get("msg_signature")); v != "" {
		headers.Set("X-WeCom-Msg-Signature", v)
	}
	if v := strings.TrimSpace(q.Get("timestamp")); v != "" {
		headers.Set("X-WeCom-Timestamp", v)
	}
	if v := strings.TrimSpace(q.Get("nonce")); v != "" {
		headers.Set("X-WeCom-Nonce", v)
	}
	if v := strings.TrimSpace(q.Get("echostr")); v != "" {
		headers.Set("X-WeCom-EchoStr", v)
	}

	parseRes, parseErr := adapter.ParseWebhook(r.Context(), chCfg, headers, rawBody)
	if parseErr != nil {
		switch {
		case errors.Is(parseErr, channel.ErrInvalidVerificationToken):
			apperror.WriteHTTP(w, apperror.Unauthorized("invalid_token", "渠道校验令牌无效"))
		case errors.Is(parseErr, channel.ErrEmptyMessage):
			apperror.WriteHTTP(w, apperror.BadRequest("empty_message", "消息内容不能为空"))
		default:
			apperror.WriteHTTP(w, apperror.BadRequest("invalid_payload", "消息体格式无效"))
		}
		return
	}

	// Handle platform URL verification challenge (Feishu, WeCom, WeChat MP, Webhook).
	if len(parseRes.ChallengeResponse) > 0 {
		w.Header().Set("Content-Type", cmp.Or(parseRes.ChallengeContentType, "application/json; charset=utf-8"))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(parseRes.ChallengeResponse)
		return
	}

	// Ignore non-message callbacks (e.g., Feishu app echoes, WeCom KF sync triggers).
	if len(parseRes.Messages) == 0 {
		writeJSON(w, http.StatusOK, map[string]any{
			"status":       "ignored",
			"channel_kind": ch.Kind,
			"sync_trigger": parseRes.SyncTrigger,
			"reply":        "",
		})
		return
	}

	inMsg := parseRes.Messages[0]
	msgText := strings.TrimSpace(inMsg.Text)
	if msgText == "" {
		apperror.WriteHTTP(w, apperror.BadRequest("empty_message", "消息内容不能为空"))
		return
	}

	// Deduplicate redelivered external webhook events via channel_inbound_dedup.
	if h.dedupStore != nil && strings.TrimSpace(inMsg.ExternalEventID) != "" {
		isNew, dedupErr := h.dedupStore.CheckAndRecord(r.Context(), ch.ID, inMsg.ExternalEventID)
		if dedupErr != nil {
			apperror.WriteHTTP(w, apperror.Internal("dedup channel webhook", dedupErr))
			return
		}
		if !isNew {
			writeJSON(w, http.StatusOK, map[string]any{
				"status":       "duplicate",
				"duplicate":    true,
				"channel_kind": ch.Kind,
				"event_id":     inMsg.ExternalEventID,
				"reply":        "",
			})
			return
		}
	}

	wsID := uuid.UUID(ch.WorkspaceID.Bytes)
	extID := cmp.Or(strings.TrimSpace(inMsg.ExternalUserID), ch.Kind+"-user-"+uuid.NewString()[:6])
	displayName := cmp.Or(strings.TrimSpace(inMsg.ExternalUserName), channelKindLabel(ch.Kind)+"客户 "+extID)

	visitor, err := h.queries.UpsertVisitor(r.Context(), sqlc.UpsertVisitorParams{
		WorkspaceID: ch.WorkspaceID,
		ExternalID:  extID,
		DisplayName: displayName,
		Metadata:    json.RawMessage(fmt.Sprintf(`{"channel":"%s","channel_name":"%s"}`, ch.Kind, ch.Name)),
	})
	if err != nil {
		apperror.WriteHTTP(w, apperror.Internal("upsert channel visitor", err))
		return
	}
	visitorID := uuid.UUID(visitor.ID.Bytes)

	// Reuse latest open conversation for this channel visitor if any, else create a new one.
	var convID uuid.UUID
	existingConvs, _ := h.convSvc.ListByVisitor(r.Context(), wsID, visitorID, 1)
	if len(existingConvs) > 0 && existingConvs[0].Status != "resolved" {
		convID = uuid.UUID(existingConvs[0].ID.Bytes)
	} else {
		conv, err := h.convSvc.Create(r.Context(), wsID, visitorID, extID)
		if err != nil {
			apperror.WriteHTTP(w, err)
			return
		}
		convID = uuid.UUID(conv.ID.Bytes)
	}
	_ = h.queries.UpdateConversationChannelKind(r.Context(), sqlc.UpdateConversationChannelKindParams{
		ID:          pgtype.UUID{Bytes: convID, Valid: true},
		ChannelKind: ch.Kind,
	})
	h.ensureWebhookIMSessionBinding(r.Context(), ch, chCfg, extID, inMsg, convID)
	h.settingsSvc.TouchChannelEvent(r.Context(), chID)

	msgMeta := map[string]any{
		"channel_kind": ch.Kind,
		"channel_name": ch.Name,
	}
	if inMsg.ExternalEventID != "" {
		msgMeta["external_event_id"] = inMsg.ExternalEventID
	}
	_, err = h.convSvc.AppendMessage(r.Context(), wsID, convID, "visitor", visitorID.String(), msgText, msgMeta)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	if h.memorySvc != nil {
		go h.memorySvc.ExtractAndSave(context.Background(), wsID, visitorID, msgText)
	}
	if h.broker != nil {
		_ = h.broker.PublishWorkspace(r.Context(), wsID, realtime.Event{
			Type:           "VISITOR_MESSAGE",
			ConversationID: convID.String(),
			Payload: map[string]any{
				"channel_kind": ch.Kind,
				"content":      msgText,
			},
		})
	}

	// If a human operator already owns the conversation in Desk, do not let AI auto-reply on the IM channel.
	if conv, cErr := h.convSvc.Get(r.Context(), wsID, convID); cErr == nil && conv.Status == string(conversation.StatusHumanHandling) {
		writeJSON(w, http.StatusOK, map[string]any{
			"conversation_id":    convID.String(),
			"channel_kind":       ch.Kind,
			"routed_to_operator": true,
			"reply":              "",
		})
		return
	}

	runID := uuid.NewString()
	if h.runRegistry != nil {
		h.runRegistry.Cancel(r.Context(), convID, "superseded_by_new_message")
	}
	lockToken := uuid.NewString()
	if h.broker != nil {
		acquired, lErr := acquireConvLockWithPreempt(r.Context(), h.broker, convID, lockToken, 60*time.Second, 1500*time.Millisecond)
		if lErr == nil && !acquired {
			writeJSON(w, http.StatusOK, map[string]any{
				"conversation_id": convID.String(),
				"channel_kind":    ch.Kind,
				"superseded":      true,
				"reply":           "",
			})
			return
		}
		defer func() {
			relCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			_ = h.broker.ReleaseConvLock(relCtx, convID, lockToken)
		}()
	}

	runCtx := r.Context()
	if h.runRegistry != nil {
		var cleanupRun func()
		runCtx, cleanupRun = h.runRegistry.Register(r.Context(), convID, runID)
		defer cleanupRun()
	}

	// Optional per-channel burst debounce (config.debounce_ms, e.g. 800ms for Feishu/WeCom):
	// if another message arrives during the debounce window, this run is superseded cleanly
	// so the latest message replies once over the full accumulated PG history.
	if debounceMs := channelDebounceMs(ch.Config); debounceMs > 0 {
		timer := time.NewTimer(time.Duration(debounceMs) * time.Millisecond)
		select {
		case <-runCtx.Done():
			timer.Stop()
			writeJSON(w, http.StatusOK, map[string]any{
				"conversation_id": convID.String(),
				"channel_kind":    ch.Kind,
				"superseded":      true,
				"reply":           "",
			})
			return
		case <-timer.C:
		}
	}

	var reply strings.Builder
	for evt, sErr := range h.engine.RunStream(runCtx, assistant.RunInput{
		WorkspaceID:     wsID,
		ConversationID:  convID,
		VisitorID:       visitorID,
		BuyerExternalID: extID,
		UserMessage:     msgText,
	}) {
		if _, ok := realtime.CancelReason(context.Cause(runCtx)); ok {
			writeJSON(w, http.StatusOK, map[string]any{
				"conversation_id": convID.String(),
				"channel_kind":    ch.Kind,
				"superseded":      true,
				"reply":           "",
			})
			return
		}
		if evt.Type == "TEXT_MESSAGE_CONTENT" {
			reply.WriteString(evt.Delta)
		}
		if sErr != nil {
			break
		}
	}
	if _, ok := realtime.CancelReason(context.Cause(runCtx)); ok {
		writeJSON(w, http.StatusOK, map[string]any{
			"conversation_id": convID.String(),
			"channel_kind":    ch.Kind,
			"superseded":      true,
			"reply":           "",
		})
		return
	}

	replyText := strings.TrimSpace(reply.String())
	if h.broker != nil && replyText != "" {
		pubCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_ = h.broker.PublishWorkspace(pubCtx, wsID, realtime.Event{
			Type:           "ASSISTANT_MESSAGE",
			ConversationID: convID.String(),
			Payload: map[string]any{
				"role":         "assistant",
				"channel_kind": ch.Kind,
				"run_id":       runID,
				"timestamp":    time.Now().UnixMilli(),
			},
		})
		cancel()
	}

	var outboxID string
	if h.outboxSvc != nil && replyText != "" {
		payloadJSON, mErr := channel.MarshalOutboundPayload(channel.OutboundMessage{
			ExternalUserID: extID,
			Text:           replyText,
			ContentType:    "text",
			ReplyToEventID: inMsg.ExternalEventID,
			Metadata: map[string]any{
				"conversation_id": convID.String(),
				"run_id":          runID,
			},
		})
		if mErr == nil {
			idemSuffix := cmp.Or(strings.TrimSpace(inMsg.ExternalEventID), runID)
			idemKey := fmt.Sprintf("channel-reply:%s:%s:%s", chID.String(), convID.String(), idemSuffix)
			if obRow, _, obErr := h.outboxSvc.Enqueue(r.Context(), channel.EnqueueInput{
				WorkspaceID:    ch.WorkspaceID,
				ChannelID:      ch.ID,
				ConversationID: pgtype.UUID{Bytes: convID, Valid: true},
				ChannelType:    channel.NormalizeChannelType(ch.Kind),
				ExternalUserID: extID,
				IdempotencyKey: idemKey,
				Payload:        payloadJSON,
			}); obErr == nil && obRow.ID.Valid {
				outboxID = uuid.UUID(obRow.ID.Bytes).String()
			}
		}
	}

	resp := map[string]any{
		"conversation_id": convID.String(),
		"channel_kind":    ch.Kind,
		"reply":           replyText,
	}
	if outboxID != "" {
		resp["outbox_id"] = outboxID
	}
	writeJSON(w, http.StatusOK, resp)
}

func channelDebounceMs(rawConfig []byte) int {
	if len(rawConfig) == 0 {
		return 0
	}
	var cfg map[string]any
	if err := json.Unmarshal(rawConfig, &cfg); err != nil {
		return 0
	}
	v, ok := cfg["debounce_ms"].(float64)
	if !ok || v <= 0 {
		return 0
	}
	return min(int(v), 5000)
}

func (h *Phase4Handler) ensureWebhookIMSessionBinding(ctx context.Context, ch sqlc.Channel, cfg channel.ChannelConfig, extUserID string, inMsg channel.InboundMessage, convID uuid.UUID) {
	if h.queries == nil {
		return
	}
	var chatID, threadID string
	if cfg.SessionMode == "thread" {
		chatID = strings.TrimSpace(inMsg.ChatID)
		threadID = cmp.Or(strings.TrimSpace(inMsg.ThreadID), strings.TrimSpace(inMsg.RootID), strings.TrimSpace(inMsg.MessageID))
	}
	sess, err := h.queries.GetActiveIMChannelSession(ctx, sqlc.GetActiveIMChannelSessionParams{
		ChannelID:      ch.ID,
		ExternalUserID: extUserID,
		ChatID:         chatID,
		ThreadID:       threadID,
	})
	if err == nil {
		if uuid.UUID(sess.ConversationID.Bytes) == convID {
			_ = h.queries.TouchIMChannelSession(ctx, sess.ID)
			return
		}
		_, _ = h.queries.DeactivateIMChannelSession(ctx, sqlc.DeactivateIMChannelSessionParams{
			ChannelID:      ch.ID,
			ExternalUserID: extUserID,
			ChatID:         chatID,
			ThreadID:       threadID,
		})
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return
	}
	_, _ = h.queries.CreateIMChannelSession(ctx, sqlc.CreateIMChannelSessionParams{
		WorkspaceID:    ch.WorkspaceID,
		ChannelID:      ch.ID,
		Platform:       ch.Kind,
		ExternalUserID: extUserID,
		ChatID:         chatID,
		ThreadID:       threadID,
		ConversationID: pgtype.UUID{Bytes: convID, Valid: true},
	})
}

func channelKindLabel(k string) string {
	switch k {
	case "wecom":
		return "企业微信"
	case "wecom_kf":
		return "微信客服"
	case "feishu":
		return "飞书"
	case "lark":
		return "Lark"
	case "wechat_mp":
		return "微信公众号"
	case "web_widget":
		return "网站挂件"
	default:
		return "外部渠道"
	}
}

// --- 5. Visitor Long-Term Memories ---

func (h *Phase4Handler) ListConversationMemories(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	convID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_id", "会话编号无效"))
		return
	}
	conv, err := h.convSvc.Get(r.Context(), p.WorkspaceID, convID)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	rows, err := h.memorySvc.List(r.Context(), p.WorkspaceID, uuid.UUID(conv.VisitorID.Bytes))
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"memories": rows})
}

func (h *Phase4Handler) AddConversationMemory(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	convID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_id", "会话编号无效"))
		return
	}
	conv, err := h.convSvc.Get(r.Context(), p.WorkspaceID, convID)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	var req struct {
		Category  string `json:"category"`
		Content   string `json:"content"`
		MemoryKey string `json:"memory_key"`
		Tier      string `json:"tier"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_json", "请求格式无效"))
		return
	}
	row, err := h.memorySvc.AddGoverned(r.Context(), p.WorkspaceID, uuid.UUID(conv.VisitorID.Bytes), memory.AddMemoryInput{
		Category:  req.Category,
		Content:   req.Content,
		Source:    "operator",
		MemoryKey: req.MemoryKey,
		Tier:      req.Tier,
	})
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, row)
}

func (h *Phase4Handler) DeleteVisitorMemory(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	memID, err := uuid.Parse(chi.URLParam(r, "memoryId"))
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_id", "记忆编号无效"))
		return
	}
	if err := h.memorySvc.Delete(r.Context(), p.WorkspaceID, memID); err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

// --- 6. Scheduled Automation Rules ---

func (h *Phase4Handler) ListAutomations(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	rows, err := h.automationSvc.ListRules(r.Context(), p.WorkspaceID)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"rules": rows})
}

func (h *Phase4Handler) CreateAutomationRule(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	var req automation.CreateEventRuleInput
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_json", "请求格式无效"))
		return
	}
	row, err := h.automationSvc.CreateEventRule(r.Context(), p.WorkspaceID, req)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, row)
}

func (h *Phase4Handler) ToggleAutomation(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_id", "规则编号无效"))
		return
	}
	var req struct {
		Enabled bool `json:"enabled"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_json", "请求格式无效"))
		return
	}
	row, err := h.automationSvc.ToggleRule(r.Context(), p.WorkspaceID, id, req.Enabled)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, row)
}

func (h *Phase4Handler) RunAutomationNow(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_id", "规则编号无效"))
		return
	}
	row, err := h.automationSvc.RunRuleNow(r.Context(), p.WorkspaceID, id)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, row)
}

// --- 7. Multi-Workspace / Multi-Store Switching ---

func (h *Phase4Handler) ListWorkspaces(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	list, err := h.authSvc.ListOperatorWorkspaces(r.Context(), p.SubjectID)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"workspaces":           list,
		"current_workspace_id": p.WorkspaceID.String(),
	})
}

func (h *Phase4Handler) CreateWorkspace(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	var req struct {
		Name string `json:"name"`
		Slug string `json:"slug"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_json", "请求格式无效"))
		return
	}
	ws, err := h.authSvc.CreateWorkspace(r.Context(), p, req.Name, req.Slug)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	wsID := uuid.UUID(ws.ID.Bytes)
	_ = h.settingsSvc.EnsureDefaults(r.Context(), wsID, ws.Name)
	_ = h.knowledgeSvc.SeedDefaultPolicies(r.Context(), wsID)
	_ = h.fallbackSvc.SeedDefaultRules(r.Context(), wsID)
	_ = h.automationSvc.SeedDefaultRules(r.Context(), wsID)

	writeJSON(w, http.StatusCreated, ws)
}

func (h *Phase4Handler) SwitchWorkspace(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	targetID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_id", "工作空间编号无效"))
		return
	}
	pair, err := h.authSvc.SwitchWorkspace(r.Context(), p, targetID)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, pair)
}

// --- 8. Operator Profile & Custom Avatar Upload ---

func (h *Phase4Handler) GetOperatorProfile(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	row, err := h.queries.GetOperatorProfile(r.Context(), pgtype.UUID{Bytes: p.SubjectID, Valid: true})
	if err != nil {
		apperror.WriteHTTP(w, apperror.NotFound("operator_not_found", "坐席账号不存在"))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"id":                   uuid.UUID(row.ID.Bytes).String(),
		"email":                row.Email,
		"name":                 row.Name,
		"role":                 row.Role,
		"avatar_url":           cmp.Or(row.AvatarUrl, "preset:agent-luna"),
		"status":               cmp.Or(row.Status, "online"),
		"max_concurrent_chats": row.MaxConcurrentChats,
		"skill_groups":         row.SkillGroups,
		"wecom_userid":         row.WecomUserid,
		"feishu_open_id":       row.FeishuOpenID,
	})
}

func (h *Phase4Handler) UpdateOperatorProfile(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	var req struct {
		Name         string  `json:"name"`
		AvatarURL    string  `json:"avatar_url"`
		Status       string  `json:"status"`
		WecomUserID  *string `json:"wecom_userid"`
		FeishuOpenID *string `json:"feishu_open_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_json", "请求格式无效"))
		return
	}
	status := req.Status
	switch status {
	case "online", "busy", "away":
	default:
		status = "online"
	}
	row, err := h.queries.UpdateOperatorProfile(r.Context(), sqlc.UpdateOperatorProfileParams{
		ID:        pgtype.UUID{Bytes: p.SubjectID, Valid: true},
		Name:      cmp.Or(strings.TrimSpace(req.Name), p.Name),
		AvatarUrl: strings.TrimSpace(req.AvatarURL),
		Status:    status,
	})
	if err != nil {
		apperror.WriteHTTP(w, apperror.Internal("update operator profile", err))
		return
	}
	wecomUserID := row.WecomUserid
	feishuOpenID := row.FeishuOpenID
	if req.WecomUserID != nil || req.FeishuOpenID != nil {
		if req.WecomUserID != nil {
			wecomUserID = strings.TrimSpace(*req.WecomUserID)
		}
		if req.FeishuOpenID != nil {
			feishuOpenID = strings.TrimSpace(*req.FeishuOpenID)
		}
		if imRow, imErr := h.queries.UpdateOperatorIMAccounts(r.Context(), sqlc.UpdateOperatorIMAccountsParams{
			ID:           pgtype.UUID{Bytes: p.SubjectID, Valid: true},
			WecomUserid:  wecomUserID,
			FeishuOpenID: feishuOpenID,
		}); imErr == nil {
			wecomUserID = imRow.WecomUserid
			feishuOpenID = imRow.FeishuOpenID
		}
	}
	if status == "online" && h.onOperatorOnline != nil {
		go h.onOperatorOnline(p.WorkspaceID)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"id":                   uuid.UUID(row.ID.Bytes).String(),
		"email":                row.Email,
		"name":                 row.Name,
		"role":                 row.Role,
		"avatar_url":           cmp.Or(row.AvatarUrl, "preset:agent-luna"),
		"status":               cmp.Or(row.Status, "online"),
		"max_concurrent_chats": row.MaxConcurrentChats,
		"skill_groups":         row.SkillGroups,
		"wecom_userid":         wecomUserID,
		"feishu_open_id":       feishuOpenID,
	})
}

func (h *Phase4Handler) UploadDeskAvatar(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	if err := r.ParseMultipartForm(attachments.MaxUploadBytes + (1 << 20)); err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_multipart", "头像上传失败"))
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("missing_file", "请选择头像图片"))
		return
	}
	defer file.Close()
	raw, err := io.ReadAll(io.LimitReader(file, 4<<20))
	if err != nil {
		apperror.WriteHTTP(w, apperror.Internal("read avatar", err))
		return
	}
	uploaded, err := h.attachSvc.UploadImage(r.Context(), p.WorkspaceID, nil, "operator", p.SubjectID.String(), header.Filename, raw, nil)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]string{"url": uploaded.URL})
}
