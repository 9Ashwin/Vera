package opspro

import (
	"bytes"
	"cmp"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/9Ashwin/vera/internal/adkruntime"
	"github.com/9Ashwin/vera/internal/apperror"
	"github.com/9Ashwin/vera/internal/assistant"
	"github.com/9Ashwin/vera/internal/db/sqlc"
	"github.com/9Ashwin/vera/internal/netguard"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"google.golang.org/adk/v2/tool"
)

// ListAPIToolGroups lists declarative no-code HTTP API tool groups configured for workspaceID.
func (s *Service) ListAPIToolGroups(ctx context.Context, workspaceID uuid.UUID) ([]APIToolGroup, error) {
	rows, err := s.q.ListAPIToolGroups(ctx, toPGUUID(workspaceID))
	if err != nil {
		return nil, apperror.Internal("list api tool groups", err)
	}

	out := make([]APIToolGroup, 0, len(rows))
	for _, row := range rows {
		g := APIToolGroup{
			ID:          fromPGUUID(row.ID),
			Name:        row.Name,
			BaseURL:     row.BaseUrl,
			AuthKind:    row.AuthKind,
			AuthHeader:  row.AuthHeader,
			HasSecret:   row.HasSecret,
			Description: row.Description,
			Enabled:     row.Enabled,
			UpdatedAt:   row.UpdatedAt.Time,
		}
		_ = json.Unmarshal(row.Tools, &g.Tools)
		if g.Tools == nil {
			g.Tools = []APIToolSpec{}
		}
		out = append(out, g)
	}
	return out, nil
}

// UpsertAPIToolGroupInput carries fields for creating or updating a no-code HTTP API tool group.
type UpsertAPIToolGroupInput struct {
	ID          string        `json:"id,omitempty"`
	Name        string        `json:"name"`
	BaseURL     string        `json:"base_url"`
	AuthKind    string        `json:"auth_kind"`
	AuthHeader  string        `json:"auth_header"`
	AuthSecret  string        `json:"auth_secret,omitempty"`
	Description string        `json:"description"`
	Tools       []APIToolSpec `json:"tools"`
	Enabled     *bool         `json:"enabled,omitempty"`
}

func (s *Service) UpsertAPIToolGroup(ctx context.Context, workspaceID uuid.UUID, in UpsertAPIToolGroupInput) (APIToolGroup, error) {
	in.Name = strings.TrimSpace(in.Name)
	in.BaseURL = strings.TrimRight(strings.TrimSpace(in.BaseURL), "/")
	if in.Name == "" || in.BaseURL == "" {
		return APIToolGroup{}, apperror.BadRequest("invalid_tool_group", "name and base_url are required")
	}
	if _, err := url.ParseRequestURI(in.BaseURL); err != nil {
		return APIToolGroup{}, apperror.BadRequest("invalid_base_url", "base_url must be a valid HTTP(S) URL")
	}
	if in.AuthKind == "" {
		in.AuthKind = "none"
	}
	if in.AuthKind != "none" && in.AuthKind != "bearer" && in.AuthKind != "hmac_sha256" {
		return APIToolGroup{}, apperror.BadRequest("invalid_auth_kind", "auth_kind must be none, bearer, or hmac_sha256")
	}
	if in.AuthHeader == "" {
		in.AuthHeader = "Authorization"
	}
	enabled := true
	if in.Enabled != nil {
		enabled = *in.Enabled
	}
	if in.Tools == nil {
		in.Tools = []APIToolSpec{}
	}
	toolsJSON, _ := json.Marshal(in.Tools)

	var idStr string
	var updatedAt time.Time
	var hasSecret bool
	if parsed, err := uuid.Parse(in.ID); err == nil {
		row, uErr := s.q.UpdateAPIToolGroup(ctx, sqlc.UpdateAPIToolGroupParams{
			Name:        in.Name,
			BaseUrl:     in.BaseURL,
			AuthKind:    in.AuthKind,
			AuthHeader:  in.AuthHeader,
			Column5:     in.AuthSecret,
			Description: in.Description,
			Tools:       toolsJSON,
			Enabled:     enabled,
			ID:          toPGUUID(parsed),
			WorkspaceID: toPGUUID(workspaceID),
		})
		if uErr != nil {
			return APIToolGroup{}, apperror.Internal("update api tool group", uErr)
		}
		idStr = fromPGUUID(row.ID)
		hasSecret = row.HasSecret
		updatedAt = row.UpdatedAt.Time
	} else {
		row, cErr := s.q.CreateAPIToolGroup(ctx, sqlc.CreateAPIToolGroupParams{
			WorkspaceID: toPGUUID(workspaceID),
			Name:        in.Name,
			BaseUrl:     in.BaseURL,
			AuthKind:    in.AuthKind,
			AuthHeader:  in.AuthHeader,
			AuthSecret:  in.AuthSecret,
			Description: in.Description,
			Tools:       toolsJSON,
			Enabled:     enabled,
		})
		if cErr != nil {
			return APIToolGroup{}, apperror.Internal("create api tool group", cErr)
		}
		idStr = fromPGUUID(row.ID)
		hasSecret = row.HasSecret
		updatedAt = row.UpdatedAt.Time
	}

	return APIToolGroup{
		ID:          idStr,
		Name:        in.Name,
		BaseURL:     in.BaseURL,
		AuthKind:    in.AuthKind,
		AuthHeader:  in.AuthHeader,
		HasSecret:   hasSecret,
		Description: in.Description,
		Tools:       in.Tools,
		Enabled:     enabled,
		UpdatedAt:   updatedAt,
	}, nil
}

func (s *Service) DeleteAPIToolGroup(ctx context.Context, workspaceID, groupID uuid.UUID) error {
	affected, err := s.q.DeleteAPIToolGroup(ctx, sqlc.DeleteAPIToolGroupParams{
		ID:          toPGUUID(groupID),
		WorkspaceID: toPGUUID(workspaceID),
	})
	if err != nil {
		return apperror.Internal("delete api tool group", err)
	}
	if affected == 0 {
		return apperror.NotFound("tool_group_not_found", "api tool group not found")
	}
	return nil
}

// TestAPITool runs a live inline debug request against a configured API Tool Group endpoint with HMAC-SHA256 / Bearer auth.
func (s *Service) TestAPITool(ctx context.Context, workspaceID, groupID uuid.UUID, method, path string, params map[string]any) (APIToolTestResult, error) {
	return s.executeAPITool(ctx, workspaceID, groupID, method, path, params, true, "")
}

func (s *Service) executeAPITool(
	ctx context.Context,
	workspaceID, groupID uuid.UUID,
	method, path string,
	params map[string]any,
	readOnly bool,
	idempotencyKey string,
) (APIToolTestResult, error) {
	cfg, err := s.q.GetAPIToolGroupAuth(ctx, sqlc.GetAPIToolGroupAuthParams{
		ID:          toPGUUID(groupID),
		WorkspaceID: toPGUUID(workspaceID),
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return APIToolTestResult{}, apperror.NotFound("tool_group_not_found", "api tool group not found")
		}
		return APIToolTestResult{}, apperror.Internal("load api tool group", err)
	}
	return s.dispatchAPIToolRequest(ctx, cfg.BaseUrl, cfg.AuthKind, cfg.AuthHeader, cfg.AuthSecret, method, path, params, readOnly, idempotencyKey)
}

func (s *Service) dispatchAPIToolRequest(
	ctx context.Context,
	baseURL, authKind, authHeader, authSecret, method, path string,
	params map[string]any,
	readOnly bool,
	idempotencyKey string,
) (APIToolTestResult, error) {
	if _, vErr := netguard.ValidateURL(ctx, baseURL, s.outboundPolicy); vErr != nil {
		if errors.Is(vErr, netguard.ErrSSRFBlocked) {
			return APIToolTestResult{}, apperror.Forbidden("blocked_host", "cloud metadata or disallowed host is blocked")
		}
		return APIToolTestResult{}, apperror.BadRequest("invalid_base_url", "only http/https endpoints are allowed")
	}

	method = strings.ToUpper(strings.TrimSpace(method))
	if method != http.MethodPost {
		method = http.MethodGet
	}
	if !strings.HasPrefix(path, "/") && path != "" {
		path = "/" + path
	}
	targetURL := strings.TrimRight(baseURL, "/") + path

	var bodyBytes []byte
	if method == http.MethodPost {
		if params == nil {
			params = map[string]any{}
		}
		bodyBytes, _ = json.Marshal(params)
	} else if len(params) > 0 {
		q := url.Values{}
		for k, v := range params {
			q.Set(k, fmt.Sprint(v))
		}
		if strings.Contains(targetURL, "?") {
			targetURL += "&" + q.Encode()
		} else {
			targetURL += "?" + q.Encode()
		}
	}

	req, err := http.NewRequestWithContext(ctx, method, targetURL, bytes.NewReader(bodyBytes))
	if err != nil {
		return APIToolTestResult{}, apperror.BadRequest("invalid_request", err.Error())
	}
	if method == http.MethodPost {
		req.Header.Set("Content-Type", "application/json")
		if idempotencyKey != "" {
			req.Header.Set("Idempotency-Key", idempotencyKey)
		}
	}
	req.Header.Set("User-Agent", "Vera-APITool-Debugger/1.0")

	switch authKind {
	case "bearer":
		if authSecret != "" {
			hdr := authHeader
			if hdr == "" {
				hdr = "Authorization"
			}
			val := authSecret
			if strings.EqualFold(hdr, "Authorization") && !strings.HasPrefix(strings.ToLower(val), "bearer ") {
				val = "Bearer " + val
			}
			req.Header.Set(hdr, val)
		}
	case "hmac_sha256":
		ts := strconv.FormatInt(time.Now().Unix(), 10)
		mac := hmac.New(sha256.New, []byte(authSecret))
		mac.Write([]byte(ts + "\n" + string(bodyBytes)))
		req.Header.Set("X-Vera-Timestamp", ts)
		req.Header.Set("X-Vera-Signature", hex.EncodeToString(mac.Sum(nil)))
	}

	start := time.Now()
	resp, err := s.httpClient.Do(req)
	latency := time.Since(start).Milliseconds()
	if err != nil {
		out := APIToolTestResult{
			OK:             false,
			LatencyMS:      latency,
			RequestURL:     targetURL,
			ErrorDetail:    err.Error(),
			IdempotencyKey: idempotencyKey,
		}
		if !readOnly && method == http.MethodPost && isExternalTimeoutError(err) {
			out.OutcomeUncertain = true
			out.RecoveryHint = "Write request timed out and may have already committed downstream. Do NOT retry blindly; call a read-only lookup tool to verify state first or escalate to a human specialist."
		}
		return out, nil
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))

	return APIToolTestResult{
		OK:             resp.StatusCode >= 200 && resp.StatusCode < 300,
		StatusCode:     resp.StatusCode,
		LatencyMS:      latency,
		RequestURL:     targetURL,
		Response:       string(raw),
		IdempotencyKey: idempotencyKey,
	}, nil
}

func isExternalTimeoutError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	var netErr net.Error
	return errors.As(err, &netErr) && netErr.Timeout()
}

func buildExternalWriteIdempotencyKey(ctx context.Context, toolName string, rawArgs json.RawMessage) string {
	convPrefix := "turn"
	if tc, ok := assistant.TurnContextFrom(ctx); ok && tc.ConversationID != uuid.Nil {
		convPrefix = tc.ConversationID.String()
	}
	h := sha256.New()
	h.Write([]byte(convPrefix))
	h.Write([]byte("|"))
	h.Write([]byte(toolName))
	h.Write([]byte("|"))
	h.Write(bytes.TrimSpace(rawArgs))
	return fmt.Sprintf("%s:%s", toolName, hex.EncodeToString(h.Sum(nil))[:16])
}

// BuildWorkspaceADKTools converts all enabled workspace HTTP API Tool Groups into native ADK
// tool.Tool instances backed by s.TestAPITool so they can be registered via ADK toolsearch.
func (s *Service) BuildWorkspaceADKTools(ctx context.Context, workspaceID uuid.UUID) ([]tool.Tool, error) {
	groups, err := s.ListAPIToolGroups(ctx, workspaceID)
	if err != nil {
		return nil, err
	}

	var out []tool.Tool
	seen := make(map[string]bool)
	for _, g := range groups {
		if !g.Enabled {
			continue
		}
		groupUUID, pErr := uuid.Parse(g.ID)
		if pErr != nil {
			continue
		}
		for _, spec := range g.Tools {
			toolName := strings.TrimSpace(spec.Name)
			if toolName == "" || seen[toolName] || adkruntime.IsForbiddenToolName(toolName) {
				continue
			}
			seen[toolName] = true

			var rawSchema json.RawMessage
			if len(spec.InputSchema) > 0 {
				rawSchema, _ = json.Marshal(spec.InputSchema)
			}

			method := spec.Method
			endpointPath := spec.Path
			desc := cmp.Or(strings.TrimSpace(spec.Description), toolName)
			readOnly := spec.ReadOnly

			adapted, aErr := adkruntime.NewToolAdapter(adkruntime.ToolSpec{
				Name:             toolName,
				Description:      desc,
				JSONSchema:       rawSchema,
				ReadOnly:         readOnly,
				RequiresApproval: !readOnly,
				Execute: func(execCtx context.Context, rawArgs json.RawMessage) (string, error) {
					var params map[string]any
					if len(rawArgs) > 0 {
						if jErr := json.Unmarshal(rawArgs, &params); jErr != nil {
							return "", fmt.Errorf("invalid arguments for workspace api tool %s: %w", toolName, jErr)
						}
					}
					var idempKey string
					if !readOnly && strings.EqualFold(method, http.MethodPost) {
						idempKey = buildExternalWriteIdempotencyKey(execCtx, toolName, rawArgs)
					}
					res, tErr := s.executeAPITool(execCtx, workspaceID, groupUUID, method, endpointPath, params, readOnly, idempKey)
					if tErr != nil {
						res = APIToolTestResult{
							OK:             false,
							ErrorDetail:    tErr.Error(),
							IdempotencyKey: idempKey,
						}
					}
					encoded, mErr := json.Marshal(res)
					if mErr != nil {
						return "", mErr
					}
					return string(encoded), nil
				},
			})
			if aErr != nil {
				return nil, aErr
			}
			out = append(out, adapted)
		}
	}
	return out, nil
}
