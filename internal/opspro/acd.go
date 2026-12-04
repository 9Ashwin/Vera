package opspro

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/9Ashwin/vera/internal/apperror"
	"github.com/9Ashwin/vera/internal/conversation"
	"github.com/9Ashwin/vera/internal/db/sqlc"
	"github.com/9Ashwin/vera/internal/realtime"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

// OperatorCandidate represents one operator's live routing eligibility and load snapshot for ACD assignment.
type OperatorCandidate struct {
	ID                 uuid.UUID
	Name               string
	Status             string
	IsActive           bool
	MaxConcurrentChats int
	ActiveChatCount    int
	SkillGroups        []string
	WeComUserID        string
	FeishuOpenID       string
}

// ACDAssignment records one conversation automatically dispatched from the waiting queue to an operator.
type ACDAssignment struct {
	ConversationID string `json:"conversation_id"`
	OperatorID     string `json:"operator_id"`
	OperatorName   string `json:"operator_name"`
	SkillGroupSlug string `json:"skill_group_slug"`
	WeComUserID    string `json:"wecom_userid,omitzero"`
	FeishuOpenID   string `json:"feishu_open_id,omitzero"`
}

// IMDispatchEvent carries employee IM identifiers and handoff context for external IM notifications.
type IMDispatchEvent struct {
	WorkspaceID    uuid.UUID
	ConversationID uuid.UUID
	OperatorID     uuid.UUID
	OperatorName   string
	WeComUserID    string
	FeishuOpenID   string
	SkillGroupSlug string
	HintText       string
}

// SelectBestOperator picks the least-loaded eligible online operator matching requiredSkillGroup.
// Matching order:
//  1. Active, online operators below MaxConcurrentChats whose SkillGroups contains requiredSkillGroup or "*".
//  2. If requiredSkillGroup is empty or "general" and no explicit match exists, falls back to any eligible online operator.
//
// Among eligible candidates, chooses lowest ActiveChatCount, tie-breaking by lower load ratio (Active/Max), then UUID.
func SelectBestOperator(candidates []OperatorCandidate, requiredSkillGroup string) (OperatorCandidate, bool) {
	reqSkill := strings.ToLower(strings.TrimSpace(requiredSkillGroup))
	if reqSkill == "" {
		reqSkill = "general"
	}

	eligible := make([]OperatorCandidate, 0, len(candidates))
	fallback := make([]OperatorCandidate, 0, len(candidates))

	for _, c := range candidates {
		maxCap := max(c.MaxConcurrentChats, 1)
		if !c.IsActive || c.Status != "online" || c.ActiveChatCount >= maxCap {
			continue
		}
		if operatorMatchesSkill(c.SkillGroups, reqSkill) {
			eligible = append(eligible, c)
		} else if reqSkill == "general" {
			fallback = append(fallback, c)
		}
	}

	pool := eligible
	if len(pool) == 0 {
		pool = fallback
	}
	if len(pool) == 0 {
		return OperatorCandidate{}, false
	}

	slices.SortFunc(pool, func(a, b OperatorCandidate) int {
		if c := cmp.Compare(a.ActiveChatCount, b.ActiveChatCount); c != 0 {
			return c
		}
		// Tie-break by load ratio: a.Active/a.Max < b.Active/b.Max  <=>  a.Active*b.Max < b.Active*a.Max
		aMax := max(a.MaxConcurrentChats, 1)
		bMax := max(b.MaxConcurrentChats, 1)
		if c := cmp.Compare(a.ActiveChatCount*bMax, b.ActiveChatCount*aMax); c != 0 {
			return c
		}
		return cmp.Compare(a.ID.String(), b.ID.String())
	})
	return pool[0], true
}

func operatorMatchesSkill(groups []string, required string) bool {
	for _, g := range groups {
		norm := strings.ToLower(strings.TrimSpace(g))
		if norm == "*" || norm == required {
			return true
		}
	}
	return false
}

// acdDrainLocks serializes queue drain runs per workspace within this process.
var acdDrainLocks sync.Map

func workspaceDrainLock(workspaceID uuid.UUID) *sync.Mutex {
	val, _ := acdDrainLocks.LoadOrStore(workspaceID, &sync.Mutex{})
	return val.(*sync.Mutex)
}

// UpdateOperatorCapacity updates an operator's max concurrent chat limit and skill group memberships.
func (s *Service) UpdateOperatorCapacity(ctx context.Context, operatorID uuid.UUID, maxConcurrent int, skillGroups []string) (sqlc.UpdateOperatorCapacityRow, error) {
	if maxConcurrent < 1 || maxConcurrent > 50 {
		return sqlc.UpdateOperatorCapacityRow{}, apperror.BadRequest("invalid_capacity", "max_concurrent_chats must be between 1 and 50")
	}
	cleaned := make([]string, 0, len(skillGroups))
	seen := make(map[string]bool, len(skillGroups))
	for _, g := range skillGroups {
		slug := strings.ToLower(strings.TrimSpace(g))
		if slug == "" || seen[slug] {
			continue
		}
		seen[slug] = true
		cleaned = append(cleaned, slug)
	}
	if len(cleaned) == 0 {
		cleaned = []string{"general"}
	}
	row, err := s.q.UpdateOperatorCapacity(ctx, sqlc.UpdateOperatorCapacityParams{
		ID:                 toPGUUID(operatorID),
		MaxConcurrentChats: int32(maxConcurrent),
		SkillGroups:        cleaned,
	})
	if err != nil {
		return sqlc.UpdateOperatorCapacityRow{}, apperror.Internal("update operator capacity", err)
	}
	return row, nil
}

// UpdateOperatorIMAccounts updates an operator's bound WeCom userid and Feishu open_id for IM employee dispatch.
func (s *Service) UpdateOperatorIMAccounts(ctx context.Context, operatorID uuid.UUID, wecomUserID, feishuOpenID string) error {
	_, err := s.q.UpdateOperatorIMAccounts(ctx, sqlc.UpdateOperatorIMAccountsParams{
		ID:           toPGUUID(operatorID),
		WecomUserid:  strings.TrimSpace(wecomUserID),
		FeishuOpenID: strings.TrimSpace(feishuOpenID),
	})
	if err != nil {
		return apperror.Internal("update operator IM accounts", err)
	}
	return nil
}

// DrainWaitingQueue assigns unassigned human_handling conversations (FIFO) to the least-loaded
// eligible online operators. When force is false, it checks workspace_settings.auto_assign_enabled first.
func (s *Service) DrainWaitingQueue(ctx context.Context, workspaceID uuid.UUID, force bool) ([]ACDAssignment, error) {
	if !force {
		wsSettings, err := s.q.GetWorkspaceSettings(ctx, toPGUUID(workspaceID))
		if err != nil || !wsSettings.AutoAssignEnabled {
			return nil, nil
		}
	}

	mu := workspaceDrainLock(workspaceID)
	mu.Lock()
	defer mu.Unlock()

	wsPG := toPGUUID(workspaceID)
	waiting, err := s.q.ListWaitingHumanConversations(ctx, sqlc.ListWaitingHumanConversationsParams{
		WorkspaceID: wsPG,
		Limit:       50,
	})
	if err != nil {
		return nil, apperror.Internal("list waiting conversations", err)
	}
	if len(waiting) == 0 {
		return nil, nil
	}

	opRows, err := s.q.ListACDOnlineOperatorLoads(ctx, wsPG)
	if err != nil {
		return nil, apperror.Internal("list online operator loads", err)
	}
	if len(opRows) == 0 {
		return nil, nil
	}

	candidates := make([]OperatorCandidate, 0, len(opRows))
	for _, r := range opRows {
		candidates = append(candidates, OperatorCandidate{
			ID:                 uuid.UUID(r.ID.Bytes),
			Name:               r.Name,
			Status:             r.Status,
			IsActive:           r.IsActive,
			MaxConcurrentChats: int(r.MaxConcurrentChats),
			ActiveChatCount:    int(r.ActiveChatCount),
			SkillGroups:        r.SkillGroups,
			WeComUserID:        r.WecomUserid,
			FeishuOpenID:       r.FeishuOpenID,
		})
	}

	assignments := make([]ACDAssignment, 0, len(waiting))
	for _, conv := range waiting {
		chosen, ok := SelectBestOperator(candidates, conv.SkillGroupSlug)
		if !ok {
			continue
		}
		convID := uuid.UUID(conv.ID.Bytes)
		affected, err := s.q.ClaimUnassignedConversationACD(ctx, sqlc.ClaimUnassignedConversationACDParams{
			ID:                 conv.ID,
			WorkspaceID:        wsPG,
			AssignedOperatorID: toPGUUID(chosen.ID),
		})
		if err != nil || affected == 0 {
			continue
		}

		// Increment in-memory active count so subsequent waiting chats balance evenly across operators.
		for i := range candidates {
			if candidates[i].ID == chosen.ID {
				candidates[i].ActiveChatCount++
				break
			}
		}

		_ = s.q.UpdateHandoffPackageStatus(ctx, sqlc.UpdateHandoffPackageStatusParams{
			WorkspaceID:    wsPG,
			ConversationID: conv.ID,
			Status:         "claimed",
			ClaimedBy:      pgtype.UUID{Bytes: chosen.ID, Valid: true},
		})
		opName := cmp.Or(chosen.Name, "人工坐席")
		_, _ = s.convSvc.AppendMessage(ctx, workspaceID, convID, "system", "system",
			fmt.Sprintf("已自动分配人工坐席 %s 为您服务，请稍候。", opName),
			map[string]any{
				"event":         "acd_auto_assigned",
				"operator_id":   chosen.ID.String(),
				"operator_name": opName,
				"skill_group":   conv.SkillGroupSlug,
			})
		if s.authSvc != nil {
			_ = s.authSvc.RecordAudit(ctx, workspaceID, "system", "acd-router", "acd.auto_assigned", "conversation", convID.String(), map[string]any{
				"operator_id":   chosen.ID.String(),
				"operator_name": opName,
				"skill_group":   conv.SkillGroupSlug,
			})
		}
		if s.broker != nil {
			payload := map[string]any{
				"conversation_id": convID.String(),
				"status":          string(conversation.StatusHumanHandling),
				"operator_id":     chosen.ID.String(),
				"operator_name":   opName,
				"skill_group":     conv.SkillGroupSlug,
			}
			_ = s.broker.PublishConversation(ctx, convID, realtime.Event{Type: "STATUS_CHANGED", Payload: payload})
			_ = s.broker.PublishWorkspace(ctx, workspaceID, realtime.Event{Type: "CONVERSATION_ASSIGNED", ConversationID: convID.String(), Payload: payload})
		}

		assignments = append(assignments, ACDAssignment{
			ConversationID: convID.String(),
			OperatorID:     chosen.ID.String(),
			OperatorName:   opName,
			SkillGroupSlug: conv.SkillGroupSlug,
			WeComUserID:    chosen.WeComUserID,
			FeishuOpenID:   chosen.FeishuOpenID,
		})
		if s.imDispatcher != nil && (chosen.WeComUserID != "" || chosen.FeishuOpenID != "") {
			evt := IMDispatchEvent{
				WorkspaceID:    workspaceID,
				ConversationID: convID,
				OperatorID:     chosen.ID,
				OperatorName:   opName,
				WeComUserID:    chosen.WeComUserID,
				FeishuOpenID:   chosen.FeishuOpenID,
				SkillGroupSlug: conv.SkillGroupSlug,
			}
			go func() {
				dCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
				defer cancel()
				s.imDispatcher(dCtx, evt)
			}()
		}
	}
	return assignments, nil
}

// DispatchHandoffFallback notifies the skill group's default IM owner when a handoff remains unassigned
// (e.g., all Desk operators are offline or auto_assign_enabled is false).
func (s *Service) DispatchHandoffFallback(ctx context.Context, workspaceID, convID uuid.UUID, hintText string) {
	if s.imDispatcher == nil || s.q == nil {
		return
	}
	wsPG := toPGUUID(workspaceID)
	convRow, err := s.q.GetConversationQueueRow(ctx, sqlc.GetConversationQueueRowParams{
		ID:          toPGUUID(convID),
		WorkspaceID: wsPG,
	})
	if err != nil || convRow.AssignedOperatorID.Valid {
		return
	}
	sg, err := s.q.GetSkillGroupBySlug(ctx, sqlc.GetSkillGroupBySlugParams{
		WorkspaceID: wsPG,
		Slug:        cmp.Or(strings.TrimSpace(convRow.SkillGroupSlug), "general"),
	})
	if err != nil {
		if !errors.Is(err, context.Canceled) {
			return
		}
		return
	}
	if strings.TrimSpace(sg.DefaultWecomUserid) == "" && strings.TrimSpace(sg.DefaultFeishuOpenID) == "" {
		return
	}
	s.imDispatcher(ctx, IMDispatchEvent{
		WorkspaceID:    workspaceID,
		ConversationID: convID,
		OperatorName:   sg.Name,
		WeComUserID:    strings.TrimSpace(sg.DefaultWecomUserid),
		FeishuOpenID:   strings.TrimSpace(sg.DefaultFeishuOpenID),
		SkillGroupSlug: sg.Slug,
		HintText:       hintText,
	})
}
