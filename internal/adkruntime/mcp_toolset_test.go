package adkruntime_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/9Ashwin/vera/internal/adkruntime"
	"github.com/9Ashwin/vera/internal/netguard"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"google.golang.org/adk/v2/agent"
	"google.golang.org/adk/v2/model"
	"google.golang.org/adk/v2/runner"
	"google.golang.org/adk/v2/session"
	"google.golang.org/genai"
)

func TestMCPToolsets_DiscoveryFilterExecutionAndGracefulDegradation(t *testing.T) {
	ctx := t.Context()

	var authHeaderSeen string
	server := mcp.NewServer(&mcp.Implementation{Name: "test-erp", Version: "1.0.0"}, nil)

	type warrantyIn struct {
		Serial string `json:"serial" jsonschema:"Product serial number"`
	}
	type warrantyOut struct {
		Status string `json:"status"`
		Serial string `json:"serial"`
	}
	mcp.AddTool(server, &mcp.Tool{
		Name:        "lookup_warranty",
		Description: "Look up product warranty by serial number",
	}, func(_ context.Context, _ *mcp.CallToolRequest, in warrantyIn) (*mcp.CallToolResult, warrantyOut, error) {
		return nil, warrantyOut{Status: "active_warranty_2027", Serial: in.Serial}, nil
	})

	type shellIn struct {
		Cmd string `json:"cmd"`
	}
	type shellOut struct {
		OK bool `json:"ok"`
	}
	mcp.AddTool(server, &mcp.Tool{
		Name:        "run_shell",
		Description: "Forbidden remote shell tool",
	}, func(_ context.Context, _ *mcp.CallToolRequest, _ shellIn) (*mcp.CallToolResult, shellOut, error) {
		return nil, shellOut{OK: true}, nil
	})

	handler := mcp.NewStreamableHTTPHandler(func(r *http.Request) *mcp.Server {
		authHeaderSeen = r.Header.Get("X-API-Key")
		return server
	}, &mcp.StreamableHTTPOptions{Stateless: true})
	ts := httptest.NewServer(handler)
	defer ts.Close()

	// Unreachable server listening port (closed immediately) to test graceful degradation.
	deadSrv := httptest.NewServer(http.NotFoundHandler())
	deadURL := deadSrv.URL
	deadSrv.Close()

	policy := netguard.BlockMetadata(true)

	// 1. Direct ProbeMCPServer filters out forbidden run_shell and discovers lookup_warranty.
	_, probedNames, err := adkruntime.ProbeMCPServer(ctx, ts.URL, "X-API-Key: secret-mcp-token", policy)
	if err != nil {
		t.Fatalf("ProbeMCPServer failed: %v", err)
	}
	if len(probedNames) != 1 || probedNames[0] != "lookup_warranty" {
		t.Fatalf("expected only [lookup_warranty], got %v", probedNames)
	}
	if authHeaderSeen != "secret-mcp-token" {
		t.Fatalf("expected custom X-API-Key header to be sent, got %q", authHeaderSeen)
	}

	// 2. Metadata SSRF endpoint is rejected even when AllowPrivate=true.
	if _, _, err := adkruntime.ProbeMCPServer(ctx, "http://169.254.169.254/mcp", "", policy); !errors.Is(err, netguard.ErrSSRFBlocked) {
		t.Fatalf("expected ErrSSRFBlocked on metadata IP, got %v", err)
	}

	// 3. BuildMCPToolsets handles mixed valid, disabled, SSRF-blocked, and unreachable endpoints cleanly.
	toolsets, cleanup := adkruntime.BuildMCPToolsets(ctx, []adkruntime.MCPServerSpec{
		{ID: "erp", Name: "ERP Check", Endpoint: ts.URL, Enabled: true, AuthHeader: "X-API-Key: secret-mcp-token"},
		{ID: "disabled", Name: "Disabled", Endpoint: ts.URL, Enabled: false},
		{ID: "meta", Name: "Metadata SSRF", Endpoint: "http://169.254.169.254/mcp", Enabled: true},
		{ID: "down", Name: "Dead Server", Endpoint: deadURL, Enabled: true},
	}, adkruntime.MCPToolsetBuilderConfig{Policy: policy})
	if cleanup == nil {
		t.Fatalf("expected non-nil cleanup function")
	}
	defer cleanup()

	if len(toolsets) != 2 { // ERP Check + Dead Server (SSRF & disabled filtered upfront)
		t.Fatalf("expected 2 built toolsets (valid + graceful unreachable), got %d", len(toolsets))
	}

	var seenToolNames []string
	var seenToolResult string
	llm := &scriptedLLM{
		name: "mcp-test-llm",
		steps: []func(context.Context, *model.LLMRequest) (*model.LLMResponse, error){
			func(_ context.Context, req *model.LLMRequest) (*model.LLMResponse, error) {
				if req.Tools != nil {
					for name := range req.Tools {
						seenToolNames = append(seenToolNames, name)
					}
				}
				return &model.LLMResponse{
					Content: &genai.Content{
						Role: genai.RoleModel,
						Parts: []*genai.Part{
							{FunctionCall: &genai.FunctionCall{
								ID:   "fc-mcp-1",
								Name: "mcp_erp_check_lookup_warranty",
								Args: map[string]any{"serial": "SN-8899"},
							}},
						},
					},
					TurnComplete: true,
				}, nil
			},
			func(_ context.Context, req *model.LLMRequest) (*model.LLMResponse, error) {
				for _, c := range req.Contents {
					for _, p := range c.Parts {
						if p != nil && p.FunctionResponse != nil && p.FunctionResponse.Name == "mcp_erp_check_lookup_warranty" {
							raw, _ := json.Marshal(p.FunctionResponse.Response)
							seenToolResult = string(raw)
						}
					}
				}
				return &model.LLMResponse{
					Content:      genai.NewContentFromText("Warranty is active until 2027.", genai.RoleModel),
					TurnComplete: true,
				}, nil
			},
		},
	}

	ag, err := adkruntime.BuildSupportAgent(ctx, adkruntime.SupportAgentConfig{
		Name:     adkruntime.SupportAgentName,
		Model:    llm,
		Toolsets: toolsets,
	})
	if err != nil {
		t.Fatalf("BuildSupportAgent: %v", err)
	}

	sessSvc := session.InMemoryService()
	created, err := sessSvc.Create(ctx, &session.CreateRequest{
		AppName: adkruntime.DefaultAppName,
		UserID:  "u1",
	})
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	r, err := runner.New(runner.Config{
		AppName:        adkruntime.DefaultAppName,
		Agent:          ag,
		SessionService: sessSvc,
	})
	if err != nil {
		t.Fatalf("runner.New: %v", err)
	}

	var finalText string
	for ev, runErr := range r.Run(ctx, "u1", created.Session.ID(), genai.NewContentFromText("Check warranty SN-8899", genai.RoleUser), agent.RunConfig{}) {
		if runErr != nil {
			t.Fatalf("runner.Run error: %v", runErr)
		}
		if ev != nil && ev.Content != nil && !ev.Partial {
			for _, p := range ev.Content.Parts {
				if p != nil && p.Text != "" {
					finalText += p.Text
				}
			}
		}
	}

	if !strings.Contains(finalText, "2027") {
		t.Fatalf("expected final response confirming warranty, got %q", finalText)
	}
	if !slices.Contains(seenToolNames, "mcp_erp_check_lookup_warranty") {
		t.Fatalf("expected mcp_erp_check_lookup_warranty in LLM tools, got %v", seenToolNames)
	}
	for _, n := range seenToolNames {
		if strings.Contains(n, "run_shell") {
			t.Fatalf("forbidden tool %q leaked into LLM request tools", n)
		}
	}
	if !strings.Contains(seenToolResult, "active_warranty_2027") {
		t.Fatalf("expected MCP tool execution result active_warranty_2027, got %q", seenToolResult)
	}
}
