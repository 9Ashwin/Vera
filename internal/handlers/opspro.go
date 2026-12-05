package handlers

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/9Ashwin/vera/internal/apperror"
	"github.com/9Ashwin/vera/internal/auth"
	"github.com/9Ashwin/vera/internal/opspro"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

// OpsProHandler exposes production support endpoints: online Auto-QA, Knowledge Mining, Skill Group Routing & Queue Status, Offline Leave-Message, and No-Code HTTP API Tool Groups.
type OpsProHandler struct {
	svc *opspro.Service
}

func NewOpsProHandler(svc *opspro.Service) *OpsProHandler {
	return &OpsProHandler{svc: svc}
}

// --- Visitor Endpoints ---

func (h *OpsProHandler) GetVisitorQueueStatus(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	convID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_id", "invalid conversation id"))
		return
	}
	res, err := h.svc.GetVisitorQueueStatus(r.Context(), p.WorkspaceID, convID)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *OpsProHandler) CreateOfflineLeaveMessage(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	convID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_id", "invalid conversation id"))
		return
	}
	var req struct {
		Note string `json:"note"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&req)
	}
	ticketID, err := h.svc.CreateOfflineLeaveMessage(r.Context(), p, convID, req.Note)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]string{"ticket_id": ticketID})
}

// --- Desk Endpoints: Skill Groups ---

func (h *OpsProHandler) ListSkillGroups(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	groups, err := h.svc.ListSkillGroups(r.Context(), p.WorkspaceID)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"skill_groups": groups})
}

func (h *OpsProHandler) AssignSkillGroup(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	convID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_id", "invalid conversation id"))
		return
	}
	var req struct {
		SkillGroupSlug string `json:"skill_group_slug"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_json", "invalid request body"))
		return
	}
	if err := h.svc.AssignConversationSkillGroup(r.Context(), p.WorkspaceID, convID, req.SkillGroupSlug); err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "updated", "skill_group_slug": req.SkillGroupSlug})
}

// --- Desk Endpoints: Online Auto-QA ---

func (h *OpsProHandler) ListQAReports(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	status := r.URL.Query().Get("status")
	reports, summary, err := h.svc.ListQAReports(r.Context(), p.WorkspaceID, status)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"reports": reports,
		"summary": summary,
	})
}

func (h *OpsProHandler) InspectConversationQA(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	convID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_id", "invalid conversation id"))
		return
	}
	rep, err := h.svc.InspectConversation(r.Context(), p.WorkspaceID, convID)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, rep)
}

func (h *OpsProHandler) MarkQAReviewed(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	reportID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_id", "invalid qa report id"))
		return
	}
	if err := h.svc.MarkQAReviewed(r.Context(), p.WorkspaceID, reportID); err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "reviewed"})
}

// --- Desk Endpoints: Knowledge Mining Loop ---

func (h *OpsProHandler) ListKnowledgeMining(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	status := r.URL.Query().Get("status")
	items, err := h.svc.ListKnowledgeMining(r.Context(), p.WorkspaceID, status)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (h *OpsProHandler) AdoptMiningItem(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	itemID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_id", "invalid mining item id"))
		return
	}
	var req opspro.AdoptMiningInput
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_json", "invalid request body"))
		return
	}
	docID, err := h.svc.AdoptMiningItem(r.Context(), p, itemID, req)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]string{"doc_id": docID.String()})
}

func (h *OpsProHandler) IgnoreMiningItem(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	itemID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_id", "invalid mining item id"))
		return
	}
	var req struct {
		Reason string `json:"reason"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_json", "invalid request body"))
		return
	}
	if err := h.svc.IgnoreMiningItem(r.Context(), p, itemID, req.Reason); err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ignored"})
}

// --- Desk Endpoints: No-Code HTTP API Tool Groups ---

func (h *OpsProHandler) ListAPIToolGroups(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	groups, err := h.svc.ListAPIToolGroups(r.Context(), p.WorkspaceID)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"groups": groups})
}

func (h *OpsProHandler) UpsertAPIToolGroup(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	var req opspro.UpsertAPIToolGroupInput
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_json", "invalid request body"))
		return
	}
	group, err := h.svc.UpsertAPIToolGroup(r.Context(), p.WorkspaceID, req)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, group)
}

func (h *OpsProHandler) DeleteAPIToolGroup(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	groupID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_id", "invalid tool group id"))
		return
	}
	if err := h.svc.DeleteAPIToolGroup(r.Context(), p.WorkspaceID, groupID); err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

func (h *OpsProHandler) TestAPITool(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	groupID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_id", "invalid tool group id"))
		return
	}
	var req struct {
		Method string         `json:"method"`
		Path   string         `json:"path"`
		Params map[string]any `json:"params"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_json", "invalid request body"))
		return
	}
	res, err := h.svc.TestAPITool(r.Context(), p.WorkspaceID, groupID, req.Method, req.Path, req.Params)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// --- Desk Endpoints: Declarative Agent Profiles & Editable Workspace Skills ---

func (h *OpsProHandler) ListAgentProfiles(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	profiles, err := h.svc.ListAgentProfiles(r.Context(), p.WorkspaceID)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"profiles":     profiles,
		"tool_catalog": opspro.SupportedToolCatalog,
	})
}

func (h *OpsProHandler) UpsertAgentProfile(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	var in opspro.UpsertAgentProfileInput
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_json", "invalid request body"))
		return
	}
	saved, err := h.svc.UpsertAgentProfile(r.Context(), p.WorkspaceID, in)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (h *OpsProHandler) DeleteAgentProfile(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_id", "invalid profile id"))
		return
	}
	if err := h.svc.DeleteAgentProfile(r.Context(), p.WorkspaceID, id); err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

func (h *OpsProHandler) ListWorkspaceSkills(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	skills, err := h.svc.ListWorkspaceSkills(r.Context(), p.WorkspaceID)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"skills": skills})
}

func (h *OpsProHandler) UpsertWorkspaceSkill(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	var in opspro.UpsertWorkspaceSkillInput
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_json", "invalid request body"))
		return
	}
	saved, err := h.svc.UpsertWorkspaceSkill(r.Context(), p, in)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (h *OpsProHandler) DeleteWorkspaceSkill(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_id", "invalid skill id"))
		return
	}
	if err := h.svc.DeleteWorkspaceSkill(r.Context(), p.WorkspaceID, id); err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

// --- Desk Endpoints: Canned Responses (/shortcut quick replies) ---

func (h *OpsProHandler) ListCannedResponses(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	items, err := h.svc.ListCannedResponses(r.Context(), p.WorkspaceID)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"canned_responses": items})
}

func (h *OpsProHandler) UpsertCannedResponse(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	var in opspro.UpsertCannedResponseInput
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_json", "invalid request body"))
		return
	}
	saved, err := h.svc.UpsertCannedResponse(r.Context(), p.WorkspaceID, in)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (h *OpsProHandler) DeleteCannedResponse(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_id", "invalid canned response id"))
		return
	}
	if err := h.svc.DeleteCannedResponse(r.Context(), p.WorkspaceID, id); err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

// --- Desk Endpoints: One-Click Macros & Conversation Snooze ---

func (h *OpsProHandler) ListMacros(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	items, err := h.svc.ListMacros(r.Context(), p.WorkspaceID)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"macros": items})
}

func (h *OpsProHandler) UpsertMacro(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	var in opspro.UpsertMacroInput
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_json", "invalid request body"))
		return
	}
	saved, err := h.svc.UpsertMacro(r.Context(), p.WorkspaceID, in)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (h *OpsProHandler) DeleteMacro(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_id", "invalid macro id"))
		return
	}
	if err := h.svc.DeleteMacro(r.Context(), p.WorkspaceID, id); err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

func (h *OpsProHandler) ExecuteMacro(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	convID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_id", "invalid conversation id"))
		return
	}
	macroID, err := uuid.Parse(chi.URLParam(r, "macroId"))
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_id", "invalid macro id"))
		return
	}
	res, err := h.svc.ExecuteMacro(r.Context(), p, convID, macroID)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *OpsProHandler) SnoozeConversation(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	convID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_id", "invalid conversation id"))
		return
	}
	var req struct {
		DurationMinutes int `json:"duration_minutes"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_json", "invalid request body"))
		return
	}
	res, err := h.svc.SnoozeConversation(r.Context(), p, convID, req.DurationMinutes)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// --- Desk Endpoints: Event-Driven ACD Queue & Operator Capacity ---

func (h *OpsProHandler) UpdateOperatorCapacity(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	var req struct {
		MaxConcurrentChats int      `json:"max_concurrent_chats"`
		SkillGroups        []string `json:"skill_groups"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_json", "invalid request body"))
		return
	}
	row, err := h.svc.UpdateOperatorCapacity(r.Context(), p.SubjectID, req.MaxConcurrentChats, req.SkillGroups)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	if row.Status == "online" {
		_, _ = h.svc.DrainWaitingQueue(r.Context(), p.WorkspaceID, false)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"id":                   uuid.UUID(row.ID.Bytes).String(),
		"status":               row.Status,
		"max_concurrent_chats": row.MaxConcurrentChats,
		"skill_groups":         row.SkillGroups,
	})
}

func (h *OpsProHandler) DrainACDQueue(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	assignments, err := h.svc.DrainWaitingQueue(r.Context(), p.WorkspaceID, true)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	if assignments == nil {
		assignments = []opspro.ACDAssignment{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"assigned_count": len(assignments),
		"assignments":    assignments,
	})
}

// --- Context Clearance Barrier & Real-Time Visitor Insights / Activities ---

func (h *OpsProHandler) ClearConversationContext(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	convID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_id", "invalid conversation id"))
		return
	}
	res, err := h.svc.ClearConversationContext(r.Context(), p, convID)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *OpsProHandler) TrackVisitorActivity(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	var in opspro.TrackActivityInput
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_json", "invalid request body"))
		return
	}
	act, err := h.svc.TrackVisitorActivity(r.Context(), p.WorkspaceID, p.SubjectID, in)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, act)
}

func (h *OpsProHandler) GetConversationInsights(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	convID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_id", "invalid conversation id"))
		return
	}
	bundle, err := h.svc.GetConversationInsights(r.Context(), p.WorkspaceID, convID)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, bundle)
}

// UpsertSkillGroup creates or updates a dynamic skill-group routing rule and IM employee fallback owners.
func (h *OpsProHandler) UpsertSkillGroup(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	var in opspro.UpsertSkillGroupInput
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_json", "invalid request body"))
		return
	}
	in.Slug = chi.URLParam(r, "slug")
	sg, err := h.svc.UpsertSkillGroup(r.Context(), p.WorkspaceID, in)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, sg)
}
