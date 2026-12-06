package adkruntime

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/9Ashwin/vera/internal/netguard"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"google.golang.org/adk/v2/agent"
	"google.golang.org/adk/v2/session"
	"google.golang.org/adk/v2/tool"
	"google.golang.org/adk/v2/tool/mcptoolset"
	"google.golang.org/genai"
)

const defaultMCPHTTPTimeout = 10 * time.Second

// MCPServerSpec describes one configured Streamable HTTP external MCP server.
type MCPServerSpec struct {
	ID          string
	Name        string
	Endpoint    string
	Description string
	Enabled     bool
	AuthHeader  string
}

// MCPToolsetBuilderConfig configures SSRF policies and HTTP timeouts for BuildMCPToolsets.
type MCPToolsetBuilderConfig struct {
	Policy      netguard.Policy
	HTTPTimeout time.Duration
}

type staticAuthHeaderRoundTripper struct {
	base  http.RoundTripper
	name  string
	value string
}

func (rt *staticAuthHeaderRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	cloned := req.Clone(req.Context())
	if rt.name != "" && rt.value != "" {
		cloned.Header.Set(rt.name, rt.value)
	}
	return rt.base.RoundTrip(cloned)
}

type resilientMCPToolset struct {
	name     string
	endpoint string
	prefix   string
	inner    tool.Toolset
	closer   io.Closer

	closeOnce sync.Once
	closeErr  error
}

func (t *resilientMCPToolset) Name() string {
	return t.name
}

func (t *resilientMCPToolset) Tools(ctx agent.ReadonlyContext) ([]tool.Tool, error) {
	tools, err := t.inner.Tools(ctx)
	if err != nil {
		slog.WarnContext(ctx, "adkruntime: external MCP toolset degraded",
			"endpoint", t.endpoint, "prefix", t.prefix, "error", err)
		return nil, nil
	}
	return tools, nil
}

func (t *resilientMCPToolset) Close() error {
	t.closeOnce.Do(func() {
		if t.closer != nil {
			t.closeErr = t.closer.Close()
		}
	})
	return t.closeErr
}

type probeReadonlyContext struct {
	context.Context
}

func (probeReadonlyContext) UserContent() *genai.Content          { return nil }
func (probeReadonlyContext) InvocationID() string                 { return "mcp-probe" }
func (probeReadonlyContext) AgentName() string                    { return SupportAgentName }
func (probeReadonlyContext) ReadonlyState() session.ReadonlyState { return nil }
func (probeReadonlyContext) UserID() string                       { return "probe" }
func (probeReadonlyContext) AppName() string                      { return DefaultAppName }
func (probeReadonlyContext) SessionID() string                    { return "probe" }
func (probeReadonlyContext) Branch() string                       { return "" }

// BuildMCPToolsets constructs SSRF-safe, shell-filtered ADK mcptoolset instances for enabled HTTP
// MCP servers and returns a single idempotent cleanup closure closing all opened transports.
// Transport errors degrade gracefully to 0 tools rather than failing the visitor turn.
func BuildMCPToolsets(ctx context.Context, servers []MCPServerSpec, cfg MCPToolsetBuilderConfig) ([]tool.Toolset, func()) {
	if len(servers) == 0 {
		return nil, nil
	}
	timeout := cmp.Or(cfg.HTTPTimeout, defaultMCPHTTPTimeout)
	usedPrefixes := make(map[string]int, len(servers))

	var toolsets []tool.Toolset
	var closers []io.Closer

	for _, srv := range servers {
		if !srv.Enabled {
			continue
		}
		endpoint := strings.TrimSpace(srv.Endpoint)
		if endpoint == "" {
			continue
		}
		if _, err := netguard.ValidateURL(ctx, endpoint, cfg.Policy); err != nil {
			slog.WarnContext(ctx, "adkruntime: skipped external MCP server failing URL validation",
				"name", srv.Name, "endpoint", endpoint, "error", err)
			continue
		}

		prefix := sanitizeMCPToolPrefix(cmp.Or(srv.Name, srv.ID), usedPrefixes)
		httpClient := buildMCPHTTPClient(cfg.Policy, timeout, srv.AuthHeader)
		rawTS, err := mcptoolset.New(mcptoolset.Config{
			Transport: &mcp.StreamableClientTransport{
				Endpoint:             endpoint,
				HTTPClient:           httpClient,
				MaxRetries:           -1,
				DisableStandaloneSSE: true,
			},
			ToolNamePrefix: prefix,
		})
		if err != nil {
			slog.WarnContext(ctx, "adkruntime: init external MCP toolset failed",
				"name", srv.Name, "endpoint", endpoint, "error", err)
			continue
		}

		closer, _ := rawTS.(io.Closer)
		filtered := tool.FilterToolset(rawTS, func(_ agent.ReadonlyContext, t tool.Tool) bool {
			if t == nil {
				return false
			}
			exposed := strings.TrimSpace(t.Name())
			orig := strings.TrimPrefix(exposed, prefix+"_")
			return !IsForbiddenToolName(exposed) && !IsForbiddenToolName(orig)
		})

		wrapped := &resilientMCPToolset{
			name:     "mcp_toolset_" + prefix,
			endpoint: endpoint,
			prefix:   prefix,
			inner:    filtered,
			closer:   closer,
		}
		toolsets = append(toolsets, wrapped)
		closers = append(closers, wrapped)
	}

	if len(toolsets) == 0 {
		return nil, nil
	}
	var closeAllOnce sync.Once
	cleanup := func() {
		closeAllOnce.Do(func() {
			for _, c := range closers {
				if c != nil {
					_ = c.Close()
				}
			}
		})
	}
	return toolsets, cleanup
}

// ProbeMCPServer validates endpoint against policy, opens a temporary Streamable HTTP MCP
// session, discovers non-forbidden tool names, and closes the transport immediately.
func ProbeMCPServer(ctx context.Context, endpoint, authHeader string, policy netguard.Policy) (int64, []string, error) {
	trimmed := strings.TrimSpace(endpoint)
	if trimmed == "" {
		return 0, nil, netguard.ErrEmptyURL
	}
	if _, err := netguard.ValidateURL(ctx, trimmed, policy); err != nil {
		return 0, nil, err
	}

	probeCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	httpClient := buildMCPHTTPClient(policy, 5*time.Second, authHeader)
	rawTS, err := mcptoolset.New(mcptoolset.Config{
		Transport: &mcp.StreamableClientTransport{
			Endpoint:             trimmed,
			HTTPClient:           httpClient,
			MaxRetries:           -1,
			DisableStandaloneSSE: true,
		},
	})
	if err != nil {
		return 0, nil, err
	}
	if closer, ok := rawTS.(io.Closer); ok {
		defer func() { _ = closer.Close() }()
	}

	start := time.Now()
	discovered, err := rawTS.Tools(probeReadonlyContext{Context: probeCtx})
	latency := time.Since(start).Milliseconds()
	if err != nil {
		return latency, nil, err
	}

	names := make([]string, 0, len(discovered))
	for _, t := range discovered {
		if t == nil || IsForbiddenToolName(t.Name()) {
			continue
		}
		names = append(names, t.Name())
	}
	return latency, names, nil
}

func buildMCPHTTPClient(policy netguard.Policy, timeout time.Duration, authHeader string) *http.Client {
	client := netguard.NewHTTPClient(policy, timeout)
	headerName, headerVal := parseMCPAuthHeader(authHeader)
	if headerName != "" && headerVal != "" {
		baseRT := client.Transport
		if baseRT == nil {
			baseRT = http.DefaultTransport
		}
		client.Transport = &staticAuthHeaderRoundTripper{
			base:  baseRT,
			name:  headerName,
			value: headerVal,
		}
	}
	return client
}

func parseMCPAuthHeader(raw string) (string, string) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", ""
	}
	if name, val, ok := strings.Cut(trimmed, ":"); ok {
		hdr := strings.TrimSpace(name)
		v := strings.TrimSpace(val)
		if hdr != "" && !strings.ContainsAny(hdr, " \t") && v != "" {
			return hdr, v
		}
	}
	return "Authorization", trimmed
}

func sanitizeMCPToolPrefix(raw string, used map[string]int) string {
	var b strings.Builder
	prevUnderscore := false
	for _, r := range strings.ToLower(strings.TrimSpace(raw)) {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'):
			b.WriteRune(r)
			prevUnderscore = false
		case !prevUnderscore:
			b.WriteByte('_')
			prevUnderscore = true
		}
	}
	slug := strings.Trim(b.String(), "_")
	if slug == "" {
		slug = "ext"
	}
	prefix := slug
	if !strings.HasPrefix(prefix, "mcp_") {
		prefix = "mcp_" + prefix
	}
	if len(prefix) > 24 {
		prefix = strings.TrimRight(prefix[:24], "_")
	}
	base := prefix
	n := used[base]
	used[base] = n + 1
	if n > 0 {
		prefix = fmt.Sprintf("%s_%d", base, n+1)
	}
	return prefix
}
