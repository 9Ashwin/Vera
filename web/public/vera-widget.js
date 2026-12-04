/**
 * Vera Embed Widget SDK — floating support launcher & iframe bridge.
 *
 * Secure Channel Mode (recommended):
 *   <script
 *     src="https://vera.example.com/vera-widget.js"
 *     data-channel="CHANNEL_UUID"
 *     data-token-endpoint="https://host.example.com/api/vera-embed-token"
 *     data-position="bottom-right"
 *     defer
 *   ></script>
 *
 * Static Token Mode:
 *   <script
 *     src="https://vera.example.com/vera-widget.js"
 *     data-channel="CHANNEL_UUID"
 *     data-token="vera_em_..."
 *     defer
 *   ></script>
 *
 * Programmatic API:
 *   Vera.init({ channel, tokenEndpoint, position, primaryColor, title, baseUrl, width, height })
 *   Vera.open() | close() | toggle() | destroy()
 *   Vera.setContext({ userId, page, ... })
 *   Vera.openWithQuery('How do I return an item?')
 *   Vera.setLocale('en' | 'zh')
 *   Vera.sendProductCard(card) | requestHuman() | trackEvent(evt)
 *   Vera.on(event, fn) | off(event, fn)
 */
(function (global) {
  'use strict';

  var HOST_SOURCE = 'vera-host';
  var EMBED_SOURCE = 'vera-embed';
  var POSITIONS = ['bottom-right', 'bottom-left', 'top-right', 'top-left'];
  var DEFAULT_POSITION = 'bottom-right';
  var DEFAULT_COLOR = '#4355E8';
  var DEFAULT_TITLE = 'Vera Support';
  var DEFAULT_WIDTH = 400;
  var DEFAULT_HEIGHT = 620;

  var currentScriptEl = document.currentScript || null;
  var instance = null;
  var listeners = {};

  function normalizePosition(pos) {
    if (!pos || POSITIONS.indexOf(pos) < 0) return DEFAULT_POSITION;
    return pos;
  }

  function positionStyles(position, kind) {
    var isLeft = position.indexOf('left') >= 0;
    var isTop = position.indexOf('top') >= 0;
    var horizontal = isLeft ? 'left:24px' : 'right:24px';
    if (kind === 'launcher') {
      return horizontal + ';' + (isTop ? 'top:24px' : 'bottom:24px');
    }
    return horizontal + ';' + (isTop ? 'top:92px' : 'bottom:92px');
  }

  function emit(event, payload) {
    var handlers = listeners[event];
    if (!handlers) return;
    handlers.slice().forEach(function (fn) {
      try {
        fn(payload);
      } catch (err) {
        console.error('[Vera]', err);
      }
    });
  }

  function deriveScriptBase(scriptEl) {
    if (scriptEl && scriptEl.src) {
      return scriptEl.src.replace(/\/(vera-)?widget\.js.*$/, '');
    }
    return global.location ? global.location.origin : '';
  }

  function createWidget(opts) {
    if (instance) {
      instance.destroy();
    }

    var channelId = String(opts.channel || opts.channelId || '').trim();
    var workspaceSlug = String(opts.workspace || '').trim();
    var staticToken = String(opts.token || '').trim();
    var tokenEndpoint = String(opts.tokenEndpoint || opts.token_endpoint || '').trim();

    if (!channelId && !workspaceSlug) {
      console.warn('[Vera] channel (or workspace) is required');
      return null;
    }
    if (channelId && !staticToken && !tokenEndpoint) {
      console.warn('[Vera] channel mode requires tokenEndpoint or token');
      return null;
    }

    var baseUrl = String(opts.baseUrl || opts.base || '').replace(/\/$/, '');
    if (!baseUrl) {
      baseUrl = deriveScriptBase(opts.scriptEl || currentScriptEl);
    }

    var embedUrl = channelId
      ? baseUrl + '/embed/' + encodeURIComponent(channelId)
      : (opts.embedUrl || (baseUrl + '/embed?workspace=' + encodeURIComponent(workspaceSlug || 'default')));

    var embedOrigin = baseUrl;
    try {
      embedOrigin = new URL(embedUrl, global.location ? global.location.href : undefined).origin;
    } catch (_) {
      embedOrigin = baseUrl;
    }

    var position = normalizePosition(opts.position);
    var primaryColor = String(opts.primaryColor || opts.primary_color || DEFAULT_COLOR).trim() || DEFAULT_COLOR;
    var title = String(opts.title || DEFAULT_TITLE).trim() || DEFAULT_TITLE;
    var panelWidth = Number(opts.width) > 0 ? Number(opts.width) : DEFAULT_WIDTH;
    var panelHeight = Number(opts.height) > 0 ? Number(opts.height) : DEFAULT_HEIGHT;

    var currentToken = staticToken || '';
    var tokenInFlight = null;
    var refreshTimer = null;
    var destroyed = false;
    var panelOpen = false;
    var iframeReady = false;
    var pendingMessages = [];
    var hostContext = null;

    function scheduleRefresh(expiresInSec) {
      if (!tokenEndpoint || destroyed) return;
      if (refreshTimer) clearTimeout(refreshTimer);
      var ttl = Number(expiresInSec) > 0 ? Number(expiresInSec) : 1800;
      var delayMs = Math.max(Math.floor(ttl * 0.8), 30) * 1000;
      refreshTimer = setTimeout(function () {
        loadToken(true)
          .then(function (tok) {
            if (tok && !destroyed) provideToken();
          })
          .catch(function () {});
      }, delayMs);
    }

    function loadToken(force) {
      if (staticToken) return Promise.resolve(staticToken);
      if (!tokenEndpoint) return Promise.resolve('');
      if (currentToken && !force) return Promise.resolve(currentToken);
      if (tokenInFlight) return tokenInFlight;
      tokenInFlight = fetch(tokenEndpoint, {
        method: 'GET',
        credentials: 'include',
        headers: { Accept: 'application/json' },
      })
        .then(function (res) {
          if (!res.ok) throw new Error('token endpoint HTTP ' + res.status);
          return res.json();
        })
        .then(function (data) {
          var d = data || {};
          var inner = d.data || d;
          var tok = inner.token || inner.session_token || '';
          var expiresIn = inner.expiresIn || inner.expires_in || 0;
          if (!tok) throw new Error('token endpoint returned empty token');
          currentToken = tok;
          scheduleRefresh(expiresIn);
          return tok;
        })
        .finally(function () {
          tokenInFlight = null;
        });
      return tokenInFlight;
    }

    var root = document.createElement('div');
    root.id = 'vera-widget-root';
    root.style.cssText = 'position:fixed;inset:0;pointer-events:none;z-index:2147483000;font-family:-apple-system,BlinkMacSystemFont,sans-serif;';

    var launcher = document.createElement('button');
    launcher.type = 'button';
    launcher.setAttribute('aria-label', title);
    launcher.style.cssText = [
      'position:fixed',
      'pointer-events:auto',
      'width:56px',
      'height:56px',
      'border-radius:999px',
      'border:0',
      'cursor:pointer',
      'display:flex',
      'align-items:center',
      'justify-content:center',
      'color:#fff',
      'background:' + primaryColor,
      'box-shadow:0 10px 28px rgba(15,23,42,0.24)',
      'transition:transform .16s ease,opacity .16s ease',
      positionStyles(position, 'launcher'),
    ].join(';');
    launcher.innerHTML =
      '<svg width="24" height="24" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M21 15a2 2 0 0 1-2 2H7l-4 4V5a2 2 0 0 1 2-2h14a2 2 0 0 1 2 2z"/></svg>';

    var panel = document.createElement('div');
    panel.style.cssText = [
      'position:fixed',
      'pointer-events:auto',
      'display:none',
      'width:' + panelWidth + 'px',
      'height:' + panelHeight + 'px',
      'max-width:calc(100vw - 32px)',
      'max-height:calc(100vh - 108px)',
      'border-radius:20px',
      'overflow:hidden',
      'box-shadow:0 20px 50px rgba(15,23,42,0.22)',
      'border:1px solid rgba(226,232,240,0.9)',
      'background:#fff',
      positionStyles(position, 'panel'),
    ].join(';');

    var iframe = document.createElement('iframe');
    iframe.src = embedUrl;
    iframe.title = title;
    iframe.style.cssText = 'width:100%;height:100%;border:0;';
    iframe.setAttribute('allow', 'clipboard-write');

    var hostOrigin = '';
    try {
      hostOrigin = global.location ? global.location.origin : '';
    } catch (_) {
      hostOrigin = '';
    }
    var crossOriginEmbed = Boolean(hostOrigin && embedOrigin && hostOrigin !== embedOrigin);
    var sandboxAttr = String(opts.sandbox || opts.sandboxMode || '').trim();
    if (!sandboxAttr && opts.scriptEl) {
      sandboxAttr = String(opts.scriptEl.getAttribute('data-sandbox') || '').trim();
    }
    if (sandboxAttr === 'true' || sandboxAttr === '1' || (!sandboxAttr && crossOriginEmbed)) {
      sandboxAttr = 'allow-scripts allow-forms allow-popups allow-modals allow-same-origin';
    }
    if (sandboxAttr && sandboxAttr !== 'false' && sandboxAttr !== '0') {
      iframe.setAttribute('sandbox', sandboxAttr);
    }

    panel.appendChild(iframe);
    root.appendChild(panel);
    root.appendChild(launcher);

    function mountDOM() {
      if (destroyed || !document.body) return;
      document.body.appendChild(root);
    }
    if (document.body) {
      mountDOM();
    } else {
      document.addEventListener('DOMContentLoaded', mountDOM, { once: true });
    }

    function postStrict(message) {
      if (!iframe.contentWindow || !embedOrigin || embedOrigin === 'null') return false;
      iframe.contentWindow.postMessage(message, embedOrigin);
      return true;
    }

    function provideToken() {
      if (!channelId) return;
      loadToken(false)
        .then(function (tok) {
          if (!tok || destroyed) return;
          postStrict({
            source: HOST_SOURCE,
            type: 'provide_token',
            token: tok,
            channel_id: channelId,
          });
        })
        .catch(function (err) {
          console.error('[Vera] failed to load embed token', err);
        });
    }

    function dispatchOrQueue(msg) {
      if (!iframeReady || !iframe.contentWindow) {
        pendingMessages.push(msg);
        return;
      }
      postStrict(msg);
    }

    function setOpen(next) {
      panelOpen = typeof next === 'boolean' ? next : !panelOpen;
      panel.style.display = panelOpen ? 'block' : 'none';
      emit(panelOpen ? 'open' : 'close', { open: panelOpen });
    }

    launcher.addEventListener('click', function () {
      setOpen(!panelOpen);
    });

    function onMessage(ev) {
      if (ev.source !== iframe.contentWindow) return;
      if (!ev.origin || ev.origin === 'null' || ev.origin !== embedOrigin) return;
      if (!ev.data || ev.data.source !== EMBED_SOURCE) return;
      if (channelId && ev.data.channel_id && ev.data.channel_id !== channelId) return;

      var evType = ev.data.event || ev.data.type || '';
      if (evType === 'bootstrap_request') {
        provideToken();
        if (hostContext) {
          postStrict({ source: HOST_SOURCE, type: 'set_context', payload: hostContext });
        }
        return;
      }
      if (evType === 'ready') {
        iframeReady = true;
        if (hostContext) {
          postStrict({ source: HOST_SOURCE, type: 'set_context', payload: hostContext });
        }
        while (pendingMessages.length > 0) {
          postStrict(pendingMessages.shift());
        }
        emit('ready', ev.data.payload || {});
        return;
      }
      if (evType) {
        emit(evType, ev.data.payload);
      }
    }
    global.addEventListener('message', onMessage);

    var api = {
      open: function () { setOpen(true); },
      close: function () { setOpen(false); },
      toggle: function () { setOpen(!panelOpen); },
      destroy: function () {
        if (destroyed) return;
        destroyed = true;
        if (refreshTimer) clearTimeout(refreshTimer);
        global.removeEventListener('message', onMessage);
        if (root.parentNode) root.parentNode.removeChild(root);
        if (instance === api) instance = null;
      },
      setContext: function (ctx) {
        if (!ctx || typeof ctx !== 'object') return;
        hostContext = ctx;
        dispatchOrQueue({ source: HOST_SOURCE, type: 'set_context', payload: ctx });
      },
      openWithQuery: function (query) {
        var text = String(query || '').trim();
        if (!text) return;
        setOpen(true);
        dispatchOrQueue({ source: HOST_SOURCE, type: 'open_with_query', payload: { query: text } });
      },
      setLocale: function (locale) {
        var loc = String(locale || '').trim();
        if (!loc) return;
        dispatchOrQueue({ source: HOST_SOURCE, type: 'set_locale', payload: { locale: loc } });
      },
      sendProductCard: function (card) {
        setOpen(true);
        dispatchOrQueue({
          source: HOST_SOURCE,
          target: EMBED_SOURCE,
          action: 'sendProductCard',
          type: 'send_product_card',
          payload: card,
        });
      },
      requestHuman: function () {
        setOpen(true);
        dispatchOrQueue({
          source: HOST_SOURCE,
          target: EMBED_SOURCE,
          action: 'requestHuman',
          type: 'request_human',
        });
      },
      trackEvent: function (evt) {
        dispatchOrQueue({
          source: HOST_SOURCE,
          target: EMBED_SOURCE,
          action: 'trackEvent',
          type: 'track_event',
          payload: evt || {},
        });
      },
    };

    instance = api;
    return api;
  }

  global.Vera = {
    __mounted: true,
    init: function (opts) {
      return createWidget(opts || {});
    },
    open: function () { if (instance) instance.open(); },
    close: function () { if (instance) instance.close(); },
    toggle: function () { if (instance) instance.toggle(); },
    destroy: function () { if (instance) instance.destroy(); },
    setContext: function (ctx) { if (instance) instance.setContext(ctx); },
    openWithQuery: function (query) { if (instance) instance.openWithQuery(query); },
    setLocale: function (loc) { if (instance) instance.setLocale(loc); },
    sendProductCard: function (card) { if (instance) instance.sendProductCard(card); },
    requestHuman: function () { if (instance) instance.requestHuman(); },
    trackEvent: function (evt) { if (instance) instance.trackEvent(evt); },
    on: function (event, cb) {
      if (typeof cb !== 'function') return;
      listeners[event] = listeners[event] || [];
      listeners[event].push(cb);
    },
    off: function (event, cb) {
      if (!listeners[event]) return;
      listeners[event] = listeners[event].filter(function (fn) { return fn !== cb; });
    },
  };

  function autoInitFromScript(el, defaults) {
    if (!el && !defaults) return;
    var ch = el ? el.getAttribute('data-channel') : '';
    var tok = el ? el.getAttribute('data-token') : '';
    var tokEp = el ? el.getAttribute('data-token-endpoint') : '';
    var ws = (el && el.getAttribute('data-workspace')) || (defaults && defaults.workspace) || '';
    if (!ch && !ws) return;
    createWidget({
      channel: ch,
      token: tok,
      tokenEndpoint: tokEp,
      workspace: ws,
      embedUrl: defaults && defaults.embedUrl,
      baseUrl: (el && el.getAttribute('data-base-url')) || (defaults && defaults.baseUrl) || '',
      position: (el && el.getAttribute('data-position')) || (defaults && defaults.position) || DEFAULT_POSITION,
      primaryColor: (el && el.getAttribute('data-primary-color')) || (defaults && defaults.primaryColor) || DEFAULT_COLOR,
      title: (el && el.getAttribute('data-title')) || (defaults && defaults.title) || DEFAULT_TITLE,
      width: (el && el.getAttribute('data-width')) || DEFAULT_WIDTH,
      height: (el && el.getAttribute('data-height')) || DEFAULT_HEIGHT,
      sandbox: el ? el.getAttribute('data-sandbox') : '',
      scriptEl: el,
    });
  }

  var defaults = global.__VERA_WIDGET_DEFAULTS__ || null;
  if (currentScriptEl && (currentScriptEl.getAttribute('data-channel') || currentScriptEl.getAttribute('data-workspace'))) {
    autoInitFromScript(currentScriptEl, defaults);
  } else if (defaults && (defaults.workspace || defaults.channel)) {
    autoInitFromScript(currentScriptEl, defaults);
  } else {
    var attrScript = document.querySelector('script[data-channel]');
    if (attrScript) {
      autoInitFromScript(attrScript, defaults);
    }
  }
})(window);
