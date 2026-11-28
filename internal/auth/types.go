package auth

import (
	"context"

	"github.com/google/uuid"
)

// Role represents an Operator permission tier within a Workspace.
// Hierarchy: owner (40) > admin (30) > operator (20) > viewer (10).
type Role string

const (
	RoleOwner    Role = "owner"
	RoleAdmin    Role = "admin"
	RoleOperator Role = "operator"
	RoleViewer   Role = "viewer"
)

var roleLevel = map[Role]int{
	RoleOwner:    40,
	RoleAdmin:    30,
	RoleOperator: 20,
	RoleViewer:   10,
}

// IsValid reports whether r is one of the 4 defined workspace roles.
func (r Role) IsValid() bool {
	_, ok := roleLevel[r]
	return ok
}

// Level returns the numeric privilege rank of r (0 for unknown roles).
func (r Role) Level() int {
	return roleLevel[r]
}

// HasAtLeast reports whether r satisfies at least the required minimum role tier.
func (r Role) HasAtLeast(min Role) bool {
	return r.Level() > 0 && r.Level() >= min.Level()
}

// CanManage reports whether an actor with role r can manage a member holding targetRole.
// Owners can manage any role (subject to last-owner protection); Admins can manage Operator/Viewer only.
func (r Role) CanManage(targetRole Role) bool {
	if r == RoleOwner {
		return targetRole.IsValid()
	}
	if r == RoleAdmin {
		return targetRole == RoleOperator || targetRole == RoleViewer
	}
	return false
}

// CanAssign reports whether an actor with role r can assign targetRole to a member or invite link.
func (r Role) CanAssign(targetRole Role) bool {
	return r.CanManage(targetRole)
}

// PrincipalKind identifies which credential channel authenticated a request.
type PrincipalKind string

const (
	PrincipalOperator PrincipalKind = "operator"
	PrincipalVisitor  PrincipalKind = "visitor"
	PrincipalAPIKey   PrincipalKind = "api_key"
)

// Principal is the unified workspace-scoped identity attached to every authenticated request.
type Principal struct {
	Kind               PrincipalKind `json:"kind"`
	WorkspaceID        uuid.UUID     `json:"workspace_id"`
	SubjectID          uuid.UUID     `json:"subject_id"`
	ExternalID         string        `json:"external_id,omitempty"`
	Email              string        `json:"email,omitempty"`
	Name               string        `json:"name,omitempty"`
	Role               Role          `json:"role,omitempty"`
	Scopes             []string      `json:"scopes,omitempty"`
	TokenVersion       int           `json:"-"`
	MustChangePassword bool          `json:"must_change_password,omitzero"`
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
