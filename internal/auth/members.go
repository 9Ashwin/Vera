package auth

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/9Ashwin/vera/internal/apperror"
	"github.com/9Ashwin/vera/internal/db/sqlc"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"golang.org/x/crypto/bcrypt"
)

const minPasswordLength = 8

// MemberRecord describes an operator's membership and status inside a workspace.
type MemberRecord struct {
	ID                 string    `json:"id"`
	Email              string    `json:"email"`
	Name               string    `json:"name"`
	AvatarURL          string    `json:"avatar_url"`
	Status             string    `json:"status"`
	IsActive           bool      `json:"is_active"`
	MustChangePassword bool      `json:"must_change_password"`
	Role               Role      `json:"role"`
	JoinedAt           time.Time `json:"joined_at"`
	CreatedAt          time.Time `json:"created_at"`
}

// CreateMemberInput holds fields for directly provisioning or adding a workspace member.
type CreateMemberInput struct {
	Email    string
	Name     string
	Role     Role
	Password string // optional; auto-generated when empty for brand-new accounts
}

// CreatedMemberResult returns the new membership plus any one-time generated initial password.
type CreatedMemberResult struct {
	Member          MemberRecord `json:"member"`
	InitialPassword string       `json:"initial_password,omitempty"`
	ExistingAccount bool         `json:"existing_account"`
}

// InvitationRecord describes a shareable workspace invite link (never exposing plaintext token after creation).
type InvitationRecord struct {
	ID            string     `json:"id"`
	WorkspaceID   string     `json:"workspace_id"`
	Role          Role       `json:"role"`
	Note          string     `json:"note"`
	MaxUses       int        `json:"max_uses"`
	UsedCount     int        `json:"used_count"`
	CreatedByName string     `json:"created_by_name,omitempty"`
	ExpiresAt     time.Time  `json:"expires_at"`
	RevokedAt     *time.Time `json:"revoked_at,omitempty"`
	CreatedAt     time.Time  `json:"created_at"`
	Status        string     `json:"status"` // active | expired | exhausted | revoked
}

// CreatedInvitationResult returns the newly minted invite link metadata and one-time plaintext token.
type CreatedInvitationResult struct {
	Invitation InvitationRecord `json:"invitation"`
	Token      string           `json:"token"`
}

// InvitationPreview is the public metadata shown on the invite registration page.
type InvitationPreview struct {
	WorkspaceName string    `json:"workspace_name"`
	WorkspaceSlug string    `json:"workspace_slug"`
	Role          Role      `json:"role"`
	Note          string    `json:"note"`
	ExpiresAt     time.Time `json:"expires_at"`
}

// CreateInvitationInput configures a workspace invitation link.
type CreateInvitationInput struct {
	Role           Role
	Note           string
	MaxUses        int // 0 = unlimited, >= 1 = capped
	ExpiresInHours int // defaults to 72, max 720 (30 days)
}

// ListMembers returns all members assigned to workspaceID, ordered by role hierarchy.
func (s *Service) ListMembers(ctx context.Context, workspaceID uuid.UUID) ([]MemberRecord, error) {
	rows, err := s.queries.ListWorkspaceMembers(ctx, pgtype.UUID{Bytes: workspaceID, Valid: true})
	if err != nil {
		return nil, apperror.Internal("list workspace members", err)
	}
	out := make([]MemberRecord, 0, len(rows))
	for _, r := range rows {
		out = append(out, MemberRecord{
			ID:                 uuid.UUID(r.ID.Bytes).String(),
			Email:              r.Email,
			Name:               r.Name,
			AvatarURL:          r.AvatarUrl,
			Status:             r.Status,
			IsActive:           r.IsActive,
			MustChangePassword: r.MustChangePassword,
			Role:               Role(r.Role),
			JoinedAt:           r.JoinedAt.Time,
			CreatedAt:          r.CreatedAt.Time,
		})
	}
	return out, nil
}

// CreateMember creates a new operator account or attaches an existing operator by email into actor's workspace.
func (s *Service) CreateMember(ctx context.Context, actor Principal, in CreateMemberInput) (CreatedMemberResult, error) {
	email := strings.ToLower(strings.TrimSpace(in.Email))
	name := strings.TrimSpace(in.Name)
	if email == "" || !strings.Contains(email, "@") {
		return CreatedMemberResult{}, apperror.BadRequest("invalid_email", "valid email address is required")
	}
	if !in.Role.IsValid() {
		return CreatedMemberResult{}, apperror.BadRequest("invalid_role", "role must be one of owner, admin, operator, viewer")
	}
	if !actor.Role.CanAssign(in.Role) {
		return CreatedMemberResult{}, apperror.Forbidden("insufficient_role", "cannot assign a role equal to or higher than your authority")
	}

	wsPG := pgtype.UUID{Bytes: actor.WorkspaceID, Valid: true}
	var (
		op              sqlc.Operator
		initialPassword string
		existingAccount bool
	)

	existingOp, err := s.queries.FindOperatorByEmailAnyWorkspace(ctx, email)
	if err == nil {
		// Existing operator: check if already in this workspace.
		if _, memErr := s.queries.GetWorkspaceMember(ctx, sqlc.GetWorkspaceMemberParams{
			WorkspaceID: wsPG,
			OperatorID:  existingOp.ID,
		}); memErr == nil {
			return CreatedMemberResult{}, apperror.Conflict("member_exists", "this email is already a member of this workspace")
		}
		op = existingOp
		existingAccount = true
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return CreatedMemberResult{}, apperror.Internal("lookup existing operator", err)
	} else {
		if name == "" {
			local, _, _ := strings.Cut(email, "@")
			name = local
		}
		rawPassword := strings.TrimSpace(in.Password)
		if rawPassword == "" {
			gen, genErr := generateTempPassword()
			if genErr != nil {
				return CreatedMemberResult{}, apperror.Internal("generate initial password", genErr)
			}
			rawPassword = gen
		} else if len(rawPassword) < minPasswordLength {
			return CreatedMemberResult{}, apperror.BadRequest("weak_password", fmt.Sprintf("password must be at least %d characters", minPasswordLength))
		}
		initialPassword = rawPassword

		hash, hashErr := bcrypt.GenerateFromPassword([]byte(rawPassword), bcrypt.DefaultCost)
		if hashErr != nil {
			return CreatedMemberResult{}, apperror.Internal("hash password", hashErr)
		}
		created, cErr := s.queries.CreateOperatorAccount(ctx, sqlc.CreateOperatorAccountParams{
			WorkspaceID:        wsPG,
			Email:              email,
			Name:               name,
			Role:               string(in.Role),
			PasswordHash:       string(hash),
			MustChangePassword: true,
		})
		if cErr != nil {
			return CreatedMemberResult{}, apperror.Internal("create operator account", cErr)
		}
		op = created
	}

	if err := s.queries.AddOperatorWorkspace(ctx, sqlc.AddOperatorWorkspaceParams{
		OperatorID:  op.ID,
		WorkspaceID: wsPG,
		Role:        string(in.Role),
	}); err != nil {
		return CreatedMemberResult{}, apperror.Internal("attach operator workspace", err)
	}

	opID := uuid.UUID(op.ID.Bytes)
	_ = s.RecordAudit(ctx, actor.WorkspaceID, string(actor.Kind), actor.SubjectID.String(), "member.create", "operator", opID.String(), map[string]any{
		"email":            op.Email,
		"role":             string(in.Role),
		"existing_account": existingAccount,
	})

	return CreatedMemberResult{
		Member: MemberRecord{
			ID:                 opID.String(),
			Email:              op.Email,
			Name:               op.Name,
			AvatarURL:          op.AvatarUrl,
			Status:             op.Status,
			IsActive:           op.IsActive,
			MustChangePassword: op.MustChangePassword,
			Role:               in.Role,
			JoinedAt:           time.Now(),
			CreatedAt:          op.CreatedAt.Time,
		},
		InitialPassword: initialPassword,
		ExistingAccount: existingAccount,
	}, nil
}

// UpdateMemberRole changes a workspace member's role with strict hierarchy and last-owner protection.
func (s *Service) UpdateMemberRole(ctx context.Context, actor Principal, targetOpID uuid.UUID, newRole Role) error {
	if !newRole.IsValid() {
		return apperror.BadRequest("invalid_role", "role must be one of owner, admin, operator, viewer")
	}
	if !actor.Role.CanAssign(newRole) {
		return apperror.Forbidden("insufficient_role", "cannot assign this role")
	}

	wsPG := pgtype.UUID{Bytes: actor.WorkspaceID, Valid: true}
	targetPG := pgtype.UUID{Bytes: targetOpID, Valid: true}

	member, err := s.queries.GetWorkspaceMember(ctx, sqlc.GetWorkspaceMemberParams{
		WorkspaceID: wsPG,
		OperatorID:  targetPG,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return apperror.NotFound("member_not_found", "workspace member not found")
		}
		return apperror.Internal("get workspace member", err)
	}
	currentRole := Role(member.Role)
	if !actor.Role.CanManage(currentRole) {
		return apperror.Forbidden("insufficient_role", "cannot modify a member with equal or higher role")
	}
	if currentRole == RoleOwner && newRole != RoleOwner {
		ownerCount, cErr := s.queries.CountWorkspaceOwners(ctx, wsPG)
		if cErr != nil {
			return apperror.Internal("count workspace owners", cErr)
		}
		if ownerCount <= 1 {
			return apperror.BadRequest("last_owner", "workspace must retain at least one active owner")
		}
	}

	if err := s.queries.UpdateWorkspaceMemberRole(ctx, sqlc.UpdateWorkspaceMemberRoleParams{
		WorkspaceID: wsPG,
		OperatorID:  targetPG,
		Role:        string(newRole),
	}); err != nil {
		return apperror.Internal("update member role", err)
	}
	_ = s.queries.SyncOperatorHomeRole(ctx, sqlc.SyncOperatorHomeRoleParams{
		ID:          targetPG,
		WorkspaceID: wsPG,
		Role:        string(newRole),
	})

	_ = s.RecordAudit(ctx, actor.WorkspaceID, string(actor.Kind), actor.SubjectID.String(), "member.role_update", "operator", targetOpID.String(), map[string]any{
		"email":    member.Email,
		"old_role": string(currentRole),
		"new_role": string(newRole),
	})
	return nil
}

// SetMemberActive enables or disables a workspace member and immediately revokes sessions when disabled.
func (s *Service) SetMemberActive(ctx context.Context, actor Principal, targetOpID uuid.UUID, active bool) error {
	if actor.SubjectID == targetOpID && !active {
		return apperror.BadRequest("cannot_disable_self", "you cannot disable your own account")
	}
	wsPG := pgtype.UUID{Bytes: actor.WorkspaceID, Valid: true}
	targetPG := pgtype.UUID{Bytes: targetOpID, Valid: true}

	member, err := s.queries.GetWorkspaceMember(ctx, sqlc.GetWorkspaceMemberParams{
		WorkspaceID: wsPG,
		OperatorID:  targetPG,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return apperror.NotFound("member_not_found", "workspace member not found")
		}
		return apperror.Internal("get workspace member", err)
	}
	if !actor.Role.CanManage(Role(member.Role)) {
		return apperror.Forbidden("insufficient_role", "cannot modify a member with equal or higher role")
	}
	if !active && Role(member.Role) == RoleOwner {
		ownerCount, cErr := s.queries.CountWorkspaceOwners(ctx, wsPG)
		if cErr != nil {
			return apperror.Internal("count workspace owners", cErr)
		}
		if ownerCount <= 1 {
			return apperror.BadRequest("last_owner", "cannot disable the last active workspace owner")
		}
	}

	if _, err := s.queries.SetOperatorActiveStatus(ctx, sqlc.SetOperatorActiveStatusParams{
		ID:       targetPG,
		IsActive: active,
	}); err != nil {
		return apperror.Internal("set operator active status", err)
	}
	if !active {
		_ = s.queries.RevokeAllRefreshTokensForOperator(ctx, targetPG)
	}
	_ = s.RecordAudit(ctx, actor.WorkspaceID, string(actor.Kind), actor.SubjectID.String(), "member.status_update", "operator", targetOpID.String(), map[string]any{
		"email":     member.Email,
		"is_active": active,
	})
	return nil
}

// ResetMemberPassword resets a colleague's password, forces password change, and invalidates all active sessions.
func (s *Service) ResetMemberPassword(ctx context.Context, actor Principal, targetOpID uuid.UUID, customPassword string) (string, error) {
	wsPG := pgtype.UUID{Bytes: actor.WorkspaceID, Valid: true}
	targetPG := pgtype.UUID{Bytes: targetOpID, Valid: true}

	member, err := s.queries.GetWorkspaceMember(ctx, sqlc.GetWorkspaceMemberParams{
		WorkspaceID: wsPG,
		OperatorID:  targetPG,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", apperror.NotFound("member_not_found", "workspace member not found")
		}
		return "", apperror.Internal("get workspace member", err)
	}
	if actor.SubjectID != targetOpID && !actor.Role.CanManage(Role(member.Role)) {
		return "", apperror.Forbidden("insufficient_role", "cannot reset password for a member with equal or higher role")
	}

	raw := strings.TrimSpace(customPassword)
	if raw == "" {
		gen, genErr := generateTempPassword()
		if genErr != nil {
			return "", apperror.Internal("generate temporary password", genErr)
		}
		raw = gen
	} else if len(raw) < minPasswordLength {
		return "", apperror.BadRequest("weak_password", fmt.Sprintf("password must be at least %d characters", minPasswordLength))
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(raw), bcrypt.DefaultCost)
	if err != nil {
		return "", apperror.Internal("hash password", err)
	}
	if _, err := s.queries.UpdateOperatorPassword(ctx, sqlc.UpdateOperatorPasswordParams{
		ID:                 targetPG,
		PasswordHash:       string(hash),
		MustChangePassword: true,
	}); err != nil {
		return "", apperror.Internal("update operator password", err)
	}
	_ = s.queries.RevokeAllRefreshTokensForOperator(ctx, targetPG)
	_ = s.RecordAudit(ctx, actor.WorkspaceID, string(actor.Kind), actor.SubjectID.String(), "member.password_reset", "operator", targetOpID.String(), map[string]any{
		"email": member.Email,
	})
	return raw, nil
}

// RemoveMember removes an operator's membership from actor's workspace.
func (s *Service) RemoveMember(ctx context.Context, actor Principal, targetOpID uuid.UUID) error {
	if actor.SubjectID == targetOpID {
		return apperror.BadRequest("cannot_remove_self", "you cannot remove yourself from the workspace")
	}
	wsPG := pgtype.UUID{Bytes: actor.WorkspaceID, Valid: true}
	targetPG := pgtype.UUID{Bytes: targetOpID, Valid: true}

	member, err := s.queries.GetWorkspaceMember(ctx, sqlc.GetWorkspaceMemberParams{
		WorkspaceID: wsPG,
		OperatorID:  targetPG,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return apperror.NotFound("member_not_found", "workspace member not found")
		}
		return apperror.Internal("get workspace member", err)
	}
	if !actor.Role.CanManage(Role(member.Role)) {
		return apperror.Forbidden("insufficient_role", "cannot remove a member with equal or higher role")
	}
	if Role(member.Role) == RoleOwner {
		ownerCount, cErr := s.queries.CountWorkspaceOwners(ctx, wsPG)
		if cErr != nil {
			return apperror.Internal("count workspace owners", cErr)
		}
		if ownerCount <= 1 {
			return apperror.BadRequest("last_owner", "workspace must retain at least one active owner")
		}
	}

	n, err := s.queries.RemoveOperatorFromWorkspace(ctx, sqlc.RemoveOperatorFromWorkspaceParams{
		WorkspaceID: wsPG,
		OperatorID:  targetPG,
	})
	if err != nil {
		return apperror.Internal("remove member from workspace", err)
	}
	if n == 0 {
		return apperror.NotFound("member_not_found", "workspace member not found")
	}
	_ = s.queries.RevokeAllRefreshTokensForOperator(ctx, targetPG)
	_ = s.RecordAudit(ctx, actor.WorkspaceID, string(actor.Kind), actor.SubjectID.String(), "member.remove", "operator", targetOpID.String(), map[string]any{
		"email": member.Email,
		"role":  member.Role,
	})
	return nil
}

// ChangeOwnPassword verifies the caller's current password, rotates to newPassword, revokes old tokens, and returns a fresh TokenPair.
func (s *Service) ChangeOwnPassword(ctx context.Context, actor Principal, currentPassword, newPassword string) (TokenPair, error) {
	if len(strings.TrimSpace(newPassword)) < minPasswordLength {
		return TokenPair{}, apperror.BadRequest("weak_password", fmt.Sprintf("new password must be at least %d characters", minPasswordLength))
	}
	opPG := pgtype.UUID{Bytes: actor.SubjectID, Valid: true}
	op, err := s.queries.GetOperatorByID(ctx, opPG)
	if err != nil {
		return TokenPair{}, apperror.Unauthorized("operator_not_found", "operator not found")
	}
	if err := bcrypt.CompareHashAndPassword([]byte(op.PasswordHash), []byte(currentPassword)); err != nil {
		return TokenPair{}, apperror.BadRequest("invalid_current_password", "current password is incorrect")
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(newPassword), bcrypt.DefaultCost)
	if err != nil {
		return TokenPair{}, apperror.Internal("hash new password", err)
	}
	updated, err := s.queries.UpdateOperatorPassword(ctx, sqlc.UpdateOperatorPasswordParams{
		ID:                 opPG,
		PasswordHash:       string(hash),
		MustChangePassword: false,
	})
	if err != nil {
		return TokenPair{}, apperror.Internal("update password", err)
	}
	_ = s.queries.RevokeAllRefreshTokensForOperator(ctx, opPG)
	op.PasswordHash = string(hash)
	op.TokenVersion = updated.TokenVersion
	op.MustChangePassword = false

	pair, err := s.issueOperatorTokensForWorkspace(ctx, op, actor.WorkspaceID, actor.Role)
	if err != nil {
		return TokenPair{}, err
	}
	_ = s.RecordAudit(ctx, actor.WorkspaceID, string(actor.Kind), actor.SubjectID.String(), "operator.password_change", "operator", actor.SubjectID.String(), nil)
	return pair, nil
}

// CreateInvitation mints a shareable invite link token scoped to actor's workspace.
func (s *Service) CreateInvitation(ctx context.Context, actor Principal, in CreateInvitationInput) (CreatedInvitationResult, error) {
	if !in.Role.IsValid() {
		return CreatedInvitationResult{}, apperror.BadRequest("invalid_role", "role must be one of owner, admin, operator, viewer")
	}
	if !actor.Role.CanAssign(in.Role) {
		return CreatedInvitationResult{}, apperror.Forbidden("insufficient_role", "cannot create an invite link for this role")
	}
	if in.MaxUses < 0 {
		in.MaxUses = 1
	}
	hours := in.ExpiresInHours
	if hours <= 0 {
		hours = 72
	}
	if hours > 720 {
		hours = 720
	}

	rawTok, err := randomURLToken(24)
	if err != nil {
		return CreatedInvitationResult{}, apperror.Internal("generate invite token", err)
	}
	expiresAt := time.Now().Add(time.Duration(hours) * time.Hour)

	rec, err := s.queries.CreateWorkspaceInvitation(ctx, sqlc.CreateWorkspaceInvitationParams{
		WorkspaceID: pgtype.UUID{Bytes: actor.WorkspaceID, Valid: true},
		TokenHash:   hashToken(rawTok),
		Role:        string(in.Role),
		Note:        strings.TrimSpace(in.Note),
		MaxUses:     int32(in.MaxUses),
		CreatedBy:   pgtype.UUID{Bytes: actor.SubjectID, Valid: true},
		ExpiresAt:   pgtype.Timestamptz{Time: expiresAt, Valid: true},
	})
	if err != nil {
		return CreatedInvitationResult{}, apperror.Internal("create workspace invitation", err)
	}
	invID := uuid.UUID(rec.ID.Bytes)
	_ = s.RecordAudit(ctx, actor.WorkspaceID, string(actor.Kind), actor.SubjectID.String(), "invitation.create", "workspace_invitation", invID.String(), map[string]any{
		"role":     string(in.Role),
		"max_uses": in.MaxUses,
		"hours":    hours,
	})

	return CreatedInvitationResult{
		Invitation: InvitationRecord{
			ID:            invID.String(),
			WorkspaceID:   actor.WorkspaceID.String(),
			Role:          in.Role,
			Note:          rec.Note,
			MaxUses:       int(rec.MaxUses),
			UsedCount:     int(rec.UsedCount),
			CreatedByName: actor.Name,
			ExpiresAt:     rec.ExpiresAt.Time,
			CreatedAt:     rec.CreatedAt.Time,
			Status:        "active",
		},
		Token: rawTok,
	}, nil
}

// ListInvitations lists workspace invitations with computed status.
func (s *Service) ListInvitations(ctx context.Context, workspaceID uuid.UUID) ([]InvitationRecord, error) {
	rows, err := s.queries.ListWorkspaceInvitations(ctx, pgtype.UUID{Bytes: workspaceID, Valid: true})
	if err != nil {
		return nil, apperror.Internal("list workspace invitations", err)
	}
	now := time.Now()
	out := make([]InvitationRecord, 0, len(rows))
	for _, r := range rows {
		status := "active"
		var revoked *time.Time
		if r.RevokedAt.Valid {
			t := r.RevokedAt.Time
			revoked = &t
			status = "revoked"
		} else if now.After(r.ExpiresAt.Time) {
			status = "expired"
		} else if r.MaxUses > 0 && r.UsedCount >= r.MaxUses {
			status = "exhausted"
		}
		out = append(out, InvitationRecord{
			ID:            uuid.UUID(r.ID.Bytes).String(),
			WorkspaceID:   uuid.UUID(r.WorkspaceID.Bytes).String(),
			Role:          Role(r.Role),
			Note:          r.Note,
			MaxUses:       int(r.MaxUses),
			UsedCount:     int(r.UsedCount),
			CreatedByName: r.CreatedByName,
			ExpiresAt:     r.ExpiresAt.Time,
			RevokedAt:     revoked,
			CreatedAt:     r.CreatedAt.Time,
			Status:        status,
		})
	}
	return out, nil
}

// RevokeInvitation revokes an active workspace invitation link.
func (s *Service) RevokeInvitation(ctx context.Context, actor Principal, invID uuid.UUID) error {
	n, err := s.queries.RevokeWorkspaceInvitation(ctx, sqlc.RevokeWorkspaceInvitationParams{
		ID:          pgtype.UUID{Bytes: invID, Valid: true},
		WorkspaceID: pgtype.UUID{Bytes: actor.WorkspaceID, Valid: true},
	})
	if err != nil {
		return apperror.Internal("revoke workspace invitation", err)
	}
	if n == 0 {
		return apperror.NotFound("invitation_not_found", "invitation not found or already revoked")
	}
	_ = s.RecordAudit(ctx, actor.WorkspaceID, string(actor.Kind), actor.SubjectID.String(), "invitation.revoke", "workspace_invitation", invID.String(), nil)
	return nil
}

// PreviewInvitation validates a raw invite token and returns public workspace/role preview metadata.
func (s *Service) PreviewInvitation(ctx context.Context, rawToken string) (InvitationPreview, error) {
	inv, err := s.lookupValidInvitation(ctx, rawToken)
	if err != nil {
		return InvitationPreview{}, err
	}
	return InvitationPreview{
		WorkspaceName: inv.WorkspaceName,
		WorkspaceSlug: inv.WorkspaceSlug,
		Role:          Role(inv.Role),
		Note:          inv.Note,
		ExpiresAt:     inv.ExpiresAt.Time,
	}, nil
}

// AcceptInvitation redeems an invite link, creates or attaches the colleague's account, and logs them in.
func (s *Service) AcceptInvitation(ctx context.Context, rawToken, email, name, password string) (TokenPair, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	name = strings.TrimSpace(name)
	if email == "" || !strings.Contains(email, "@") {
		return TokenPair{}, apperror.BadRequest("invalid_email", "valid email address is required")
	}
	if len(strings.TrimSpace(password)) < minPasswordLength {
		return TokenPair{}, apperror.BadRequest("weak_password", fmt.Sprintf("password must be at least %d characters", minPasswordLength))
	}

	inv, err := s.lookupValidInvitation(ctx, rawToken)
	if err != nil {
		return TokenPair{}, err
	}
	wsID := uuid.UUID(inv.WorkspaceID.Bytes)
	role := Role(inv.Role)

	// Atomically claim one usage slot before creating/linking membership.
	claimed, err := s.queries.IncrementInvitationUsage(ctx, inv.ID)
	if err != nil {
		return TokenPair{}, apperror.Internal("claim invitation slot", err)
	}
	if claimed == 0 {
		return TokenPair{}, apperror.BadRequest("invitation_unavailable", "invitation link is expired, revoked, or has reached its usage limit")
	}

	var op sqlc.Operator
	existingOp, err := s.queries.FindOperatorByEmailAnyWorkspace(ctx, email)
	if err == nil {
		// Existing account: require matching password so someone cannot hijack another operator's email via invite.
		if !existingOp.IsActive {
			return TokenPair{}, apperror.Forbidden("operator_disabled", "this account is disabled")
		}
		if pwErr := bcrypt.CompareHashAndPassword([]byte(existingOp.PasswordHash), []byte(password)); pwErr != nil {
			return TokenPair{}, apperror.Unauthorized("existing_account_password_mismatch", "an account with this email already exists; enter your existing password to join this workspace")
		}
		op = existingOp
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return TokenPair{}, apperror.Internal("lookup operator", err)
	} else {
		if name == "" {
			local, _, _ := strings.Cut(email, "@")
			name = local
		}
		hash, hashErr := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
		if hashErr != nil {
			return TokenPair{}, apperror.Internal("hash password", hashErr)
		}
		created, cErr := s.queries.CreateOperatorAccount(ctx, sqlc.CreateOperatorAccountParams{
			WorkspaceID:        inv.WorkspaceID,
			Email:              email,
			Name:               name,
			Role:               string(role),
			PasswordHash:       string(hash),
			MustChangePassword: false,
		})
		if cErr != nil {
			return TokenPair{}, apperror.Internal("create operator account", cErr)
		}
		op = created
	}

	if err := s.queries.AddOperatorWorkspace(ctx, sqlc.AddOperatorWorkspaceParams{
		OperatorID:  op.ID,
		WorkspaceID: inv.WorkspaceID,
		Role:        string(role),
	}); err != nil {
		return TokenPair{}, apperror.Internal("join workspace", err)
	}

	pair, err := s.issueOperatorTokensForWorkspace(ctx, op, wsID, role)
	if err != nil {
		return TokenPair{}, err
	}
	_ = s.RecordAudit(ctx, wsID, "operator", uuid.UUID(op.ID.Bytes).String(), "invitation.accept", "workspace_invitation", uuid.UUID(inv.ID.Bytes).String(), map[string]any{
		"email": op.Email,
		"role":  string(role),
	})
	return pair, nil
}

func (s *Service) lookupValidInvitation(ctx context.Context, rawToken string) (sqlc.GetWorkspaceInvitationByHashRow, error) {
	rawToken = strings.TrimSpace(rawToken)
	if rawToken == "" {
		return sqlc.GetWorkspaceInvitationByHashRow{}, apperror.NotFound("invitation_not_found", "invalid invitation link")
	}
	inv, err := s.queries.GetWorkspaceInvitationByHash(ctx, hashToken(rawToken))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return sqlc.GetWorkspaceInvitationByHashRow{}, apperror.NotFound("invitation_not_found", "invalid invitation link")
		}
		return sqlc.GetWorkspaceInvitationByHashRow{}, apperror.Internal("lookup invitation", err)
	}
	if inv.RevokedAt.Valid {
		return sqlc.GetWorkspaceInvitationByHashRow{}, apperror.BadRequest("invitation_revoked", "this invitation link has been revoked")
	}
	if time.Now().After(inv.ExpiresAt.Time) {
		return sqlc.GetWorkspaceInvitationByHashRow{}, apperror.BadRequest("invitation_expired", "this invitation link has expired")
	}
	if inv.MaxUses > 0 && inv.UsedCount >= inv.MaxUses {
		return sqlc.GetWorkspaceInvitationByHashRow{}, apperror.BadRequest("invitation_exhausted", "this invitation link has reached its usage limit")
	}
	return inv, nil
}

func randomURLToken(nBytes int) (string, error) {
	b := make([]byte, nBytes)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func generateTempPassword() (string, error) {
	const alphabet = "ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz23456789!@#$"
	b := make([]byte, 14)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	out := make([]byte, len(b))
	for i, v := range b {
		out[i] = alphabet[int(v)%len(alphabet)]
	}
	return string(out), nil
}
