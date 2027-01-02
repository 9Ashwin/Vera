package adkruntime

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"strings"

	"github.com/google/uuid"
	"google.golang.org/adk/v2/artifact"
	"google.golang.org/adk/v2/memory"
	"google.golang.org/adk/v2/session"
)

type tenantWorkspaceKey struct{}

// ErrCrossTenantAccess indicates an ADK or A2A request tried to access another workspace's namespace.
var ErrCrossTenantAccess = errors.New("adkruntime: cross-tenant access denied")

// WithTenantWorkspace binds the authenticated caller workspace UUID to ctx for ADK/A2A tenant isolation.
func WithTenantWorkspace(ctx context.Context, workspaceID uuid.UUID) context.Context {
	if workspaceID == uuid.Nil {
		return ctx
	}
	return context.WithValue(ctx, tenantWorkspaceKey{}, workspaceID)
}

// TenantWorkspaceFromContext extracts the authenticated workspace UUID bound by WithTenantWorkspace.
func TenantWorkspaceFromContext(ctx context.Context) (uuid.UUID, bool) {
	if ctx == nil {
		return uuid.Nil, false
	}
	wsID, ok := ctx.Value(tenantWorkspaceKey{}).(uuid.UUID)
	if !ok || wsID == uuid.Nil {
		return uuid.Nil, false
	}
	return wsID, true
}

func scopeUserIDForContext(ctx context.Context, rawUserID string) (string, error) {
	wsID, ok := TenantWorkspaceFromContext(ctx)
	if !ok {
		return rawUserID, nil
	}
	prefix := wsID.String() + ":"
	if strings.HasPrefix(rawUserID, prefix) {
		return rawUserID, nil
	}
	if head, _, hasColon := strings.Cut(rawUserID, ":"); hasColon {
		if parsed, err := uuid.Parse(head); err == nil && parsed != wsID {
			return "", fmt.Errorf("%w: user_id targets workspace %s", ErrCrossTenantAccess, parsed)
		}
	}
	return prefix + rawUserID, nil
}

func scopeAppNameForContext(ctx context.Context, appName string) string {
	wsID, ok := TenantWorkspaceFromContext(ctx)
	if !ok {
		return appName
	}
	prefix := "ws:" + wsID.String() + ":"
	if strings.HasPrefix(appName, prefix) {
		return appName
	}
	return prefix + appName
}

func unscopeUserIDForContext(ctx context.Context, storedUserID string) string {
	wsID, ok := TenantWorkspaceFromContext(ctx)
	if !ok {
		return storedUserID
	}
	return strings.TrimPrefix(storedUserID, wsID.String()+":")
}

func unscopeAppNameForContext(ctx context.Context, storedAppName string) string {
	wsID, ok := TenantWorkspaceFromContext(ctx)
	if !ok {
		return storedAppName
	}
	return strings.TrimPrefix(storedAppName, "ws:"+wsID.String()+":")
}

type tenantSessionWrapper struct {
	session.Session
	appName string
	userID  string
}

func (w tenantSessionWrapper) AppName() string { return w.appName }
func (w tenantSessionWrapper) UserID() string  { return w.userID }

func wrapTenantSession(ctx context.Context, s session.Session) session.Session {
	if s == nil {
		return nil
	}
	if _, ok := TenantWorkspaceFromContext(ctx); !ok {
		return s
	}
	return tenantSessionWrapper{
		Session: s,
		appName: unscopeAppNameForContext(ctx, s.AppName()),
		userID:  unscopeUserIDForContext(ctx, s.UserID()),
	}
}

func unwrapTenantSession(s session.Session) session.Session {
	if w, ok := s.(tenantSessionWrapper); ok {
		return w.Session
	}
	return s
}

// TenantScopedSessionService isolates ADK sessions and app-scoped state by authenticated workspace UUID.
type TenantScopedSessionService struct {
	inner session.Service
}

var _ session.Service = (*TenantScopedSessionService)(nil)

// NewTenantScopedSessionService wraps inner with workspace-scoped AppName and UserID isolation.
func NewTenantScopedSessionService(inner session.Service) *TenantScopedSessionService {
	return &TenantScopedSessionService{inner: inner}
}

func (s *TenantScopedSessionService) Create(ctx context.Context, req *session.CreateRequest) (*session.CreateResponse, error) {
	if req == nil {
		return s.inner.Create(ctx, nil)
	}
	scopedUser, err := scopeUserIDForContext(ctx, req.UserID)
	if err != nil {
		return nil, err
	}
	cp := *req
	cp.AppName = scopeAppNameForContext(ctx, req.AppName)
	cp.UserID = scopedUser
	if req.State != nil {
		cp.State = maps.Clone(req.State)
	}
	resp, err := s.inner.Create(ctx, &cp)
	if err != nil || resp == nil {
		return resp, err
	}
	return &session.CreateResponse{Session: wrapTenantSession(ctx, resp.Session)}, nil
}

func (s *TenantScopedSessionService) Get(ctx context.Context, req *session.GetRequest) (*session.GetResponse, error) {
	if req == nil {
		return s.inner.Get(ctx, nil)
	}
	scopedUser, err := scopeUserIDForContext(ctx, req.UserID)
	if err != nil {
		return nil, err
	}
	cp := *req
	cp.AppName = scopeAppNameForContext(ctx, req.AppName)
	cp.UserID = scopedUser
	resp, err := s.inner.Get(ctx, &cp)
	if err != nil || resp == nil {
		return resp, err
	}
	return &session.GetResponse{Session: wrapTenantSession(ctx, resp.Session)}, nil
}

func (s *TenantScopedSessionService) List(ctx context.Context, req *session.ListRequest) (*session.ListResponse, error) {
	if req == nil {
		return s.inner.List(ctx, nil)
	}
	scopedUser, err := scopeUserIDForContext(ctx, req.UserID)
	if err != nil {
		return nil, err
	}
	cp := *req
	cp.AppName = scopeAppNameForContext(ctx, req.AppName)
	cp.UserID = scopedUser
	resp, err := s.inner.List(ctx, &cp)
	if err != nil || resp == nil {
		return resp, err
	}
	out := make([]session.Session, 0, len(resp.Sessions))
	for _, sess := range resp.Sessions {
		out = append(out, wrapTenantSession(ctx, sess))
	}
	return &session.ListResponse{Sessions: out}, nil
}

func (s *TenantScopedSessionService) Delete(ctx context.Context, req *session.DeleteRequest) error {
	if req == nil {
		return s.inner.Delete(ctx, nil)
	}
	scopedUser, err := scopeUserIDForContext(ctx, req.UserID)
	if err != nil {
		return err
	}
	cp := *req
	cp.AppName = scopeAppNameForContext(ctx, req.AppName)
	cp.UserID = scopedUser
	return s.inner.Delete(ctx, &cp)
}

func (s *TenantScopedSessionService) AppendEvent(ctx context.Context, sess session.Session, ev *session.Event) error {
	return s.inner.AppendEvent(ctx, unwrapTenantSession(sess), ev)
}

// TenantScopedMemoryService isolates ADK long-term memories by authenticated workspace UUID.
type TenantScopedMemoryService struct {
	inner memory.Service
}

var _ memory.Service = (*TenantScopedMemoryService)(nil)

// NewTenantScopedMemoryService wraps inner with workspace-scoped AppName and UserID isolation.
func NewTenantScopedMemoryService(inner memory.Service) *TenantScopedMemoryService {
	return &TenantScopedMemoryService{inner: inner}
}

func (s *TenantScopedMemoryService) AddSessionToMemory(ctx context.Context, sess session.Session) error {
	return s.inner.AddSessionToMemory(ctx, unwrapTenantSession(sess))
}

func (s *TenantScopedMemoryService) SearchMemory(ctx context.Context, req *memory.SearchRequest) (*memory.SearchResponse, error) {
	if req == nil {
		return s.inner.SearchMemory(ctx, nil)
	}
	scopedUser, err := scopeUserIDForContext(ctx, req.UserID)
	if err != nil {
		return nil, err
	}
	cp := *req
	cp.AppName = scopeAppNameForContext(ctx, req.AppName)
	cp.UserID = scopedUser
	return s.inner.SearchMemory(ctx, &cp)
}

// TenantScopedArtifactService isolates ADK artifacts by authenticated workspace UUID.
type TenantScopedArtifactService struct {
	inner artifact.Service
}

var _ artifact.Service = (*TenantScopedArtifactService)(nil)

// NewTenantScopedArtifactService wraps inner with workspace-scoped AppName and UserID isolation.
func NewTenantScopedArtifactService(inner artifact.Service) *TenantScopedArtifactService {
	return &TenantScopedArtifactService{inner: inner}
}

func (s *TenantScopedArtifactService) Save(ctx context.Context, req *artifact.SaveRequest) (*artifact.SaveResponse, error) {
	if req == nil {
		return s.inner.Save(ctx, nil)
	}
	scopedUser, err := scopeUserIDForContext(ctx, req.UserID)
	if err != nil {
		return nil, err
	}
	cp := *req
	cp.AppName = scopeAppNameForContext(ctx, req.AppName)
	cp.UserID = scopedUser
	return s.inner.Save(ctx, &cp)
}

func (s *TenantScopedArtifactService) Load(ctx context.Context, req *artifact.LoadRequest) (*artifact.LoadResponse, error) {
	if req == nil {
		return s.inner.Load(ctx, nil)
	}
	scopedUser, err := scopeUserIDForContext(ctx, req.UserID)
	if err != nil {
		return nil, err
	}
	cp := *req
	cp.AppName = scopeAppNameForContext(ctx, req.AppName)
	cp.UserID = scopedUser
	return s.inner.Load(ctx, &cp)
}

func (s *TenantScopedArtifactService) Delete(ctx context.Context, req *artifact.DeleteRequest) error {
	if req == nil {
		return s.inner.Delete(ctx, nil)
	}
	scopedUser, err := scopeUserIDForContext(ctx, req.UserID)
	if err != nil {
		return err
	}
	cp := *req
	cp.AppName = scopeAppNameForContext(ctx, req.AppName)
	cp.UserID = scopedUser
	return s.inner.Delete(ctx, &cp)
}

func (s *TenantScopedArtifactService) List(ctx context.Context, req *artifact.ListRequest) (*artifact.ListResponse, error) {
	if req == nil {
		return s.inner.List(ctx, nil)
	}
	scopedUser, err := scopeUserIDForContext(ctx, req.UserID)
	if err != nil {
		return nil, err
	}
	cp := *req
	cp.AppName = scopeAppNameForContext(ctx, req.AppName)
	cp.UserID = scopedUser
	return s.inner.List(ctx, &cp)
}

func (s *TenantScopedArtifactService) Versions(ctx context.Context, req *artifact.VersionsRequest) (*artifact.VersionsResponse, error) {
	if req == nil {
		return s.inner.Versions(ctx, nil)
	}
	scopedUser, err := scopeUserIDForContext(ctx, req.UserID)
	if err != nil {
		return nil, err
	}
	cp := *req
	cp.AppName = scopeAppNameForContext(ctx, req.AppName)
	cp.UserID = scopedUser
	return s.inner.Versions(ctx, &cp)
}

func (s *TenantScopedArtifactService) GetArtifactVersion(ctx context.Context, req *artifact.GetArtifactVersionRequest) (*artifact.GetArtifactVersionResponse, error) {
	if req == nil {
		return s.inner.GetArtifactVersion(ctx, nil)
	}
	scopedUser, err := scopeUserIDForContext(ctx, req.UserID)
	if err != nil {
		return nil, err
	}
	cp := *req
	cp.AppName = scopeAppNameForContext(ctx, req.AppName)
	cp.UserID = scopedUser
	return s.inner.GetArtifactVersion(ctx, &cp)
}
