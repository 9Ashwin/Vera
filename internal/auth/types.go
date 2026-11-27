package auth

import (
	"context"

	"github.com/google/uuid"
)

// Role represents an Operator permission tier within a Workspace.
type Role string

const (
	RoleAdmin    Role = "admin"
	RoleOperator Role = "operator"
	RoleViewer   Role = "viewer"
)

// PrincipalKind identifies which credential channel authenticated a request.
type PrincipalKind string

const (
	PrincipalOperator PrincipalKind = "operator"
	PrincipalVisitor  PrincipalKind = "visitor"
	PrincipalAPIKey   PrincipalKind = "api_key"
)

// Principal is the unified workspace-scoped identity attached to every authenticated request.
type Principal struct {
	Kind        PrincipalKind `json:"kind"`
	WorkspaceID uuid.UUID     `json:"workspace_id"`
	SubjectID   uuid.UUID     `json:"subject_id"`
	ExternalID  string        `json:"external_id,omitempty"`
	Email       string        `json:"email,omitempty"`
	Name        string        `json:"name,omitempty"`
	Role        Role          `json:"role,omitempty"`
	Scopes      []string      `json:"scopes,omitempty"`
}

type principalContextKey struct{}

// WithPrincipal attaches p to ctx.
func WithPrincipal(ctx context.Context, p Principal) context.Context {
	return context.WithValue(ctx, principalContextKey{}, p)
}

// PrincipalFromContext retrieves the authenticated Principal from ctx.
func PrincipalFromContext(ctx context.Context) (Principal, bool) {
	p, ok := ctx.Value(principalContextKey{}).(Principal)
	return p, ok
}
