package opspro

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/9Ashwin/vera/internal/apperror"
	"github.com/9Ashwin/vera/internal/auth"
	"github.com/9Ashwin/vera/internal/channel"
	"github.com/9Ashwin/vera/internal/db/sqlc"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

const defaultCardCallbackWait = 2500 * time.Millisecond

// ApprovalCardDecisionResult mirrors the outcome returned by ledger.ApprovalService.DecideOperatorApproval
// without introducing a package dependency from opspro to ledger.
type ApprovalCardDecisionResult struct {
	Approval     sqlc.Approval
	Uncertain    bool
	ErrorMessage string
}

// ApprovalCardDecider executes an operator approval decision.
type ApprovalCardDecider func(ctx context.Context, op auth.Principal, approvalID uuid.UUID, approve bool, note string) (ApprovalCardDecisionResult, error)

// ApprovalCardMemberStore looks up active workspace operators bound to a Feishu OpenID.
type ApprovalCardMemberStore interface {
	FindWorkspaceMemberByFeishuOpenID(ctx context.Context, arg sqlc.FindWorkspaceMemberByFeishuOpenIDParams) (sqlc.FindWorkspaceMemberByFeishuOpenIDRow, error)
}

// FeishuApprovalCardHandler authorizes and executes in-card Approve/Reject button clicks received
// over a Feishu/Lark WebSocket connection, returning an immediate Toast and in-place card update.
type FeishuApprovalCardHandler struct {
	members     ApprovalCardMemberStore
	authSvc     *auth.Service
	decider     ApprovalCardDecider
	deskAppURL  string
	waitTimeout time.Duration
}

// NewFeishuApprovalCardHandler constructs a handler for Feishu interactive approval card callbacks.
func NewFeishuApprovalCardHandler(
	members ApprovalCardMemberStore,
	authSvc *auth.Service,
	decider ApprovalCardDecider,
	deskAppURL string,
) *FeishuApprovalCardHandler {
	return &FeishuApprovalCardHandler{
		members:     members,
		authSvc:     authSvc,
		decider:     decider,
		deskAppURL:  strings.TrimRight(strings.TrimSpace(deskAppURL), "/"),
		waitTimeout: defaultCardCallbackWait,
	}
}

// Handle processes `card.action.trigger` callbacks for `approval_decide` and `approval_test_decide`.
func (h *FeishuApprovalCardHandler) Handle(ctx context.Context, ev channel.FeishuCardActionEvent) (*channel.FeishuCardActionResponse, error) {
	if h == nil || len(ev.ActionValue) == 0 {
		return nil, nil
	}
	action := strings.TrimSpace(anyString(ev.ActionValue["vera_action"]))
	if action != "approval_decide" && action != "approval_test_decide" {
		return nil, nil
	}
	if ev.WorkspaceID == uuid.Nil {
		return errorCardToast("无效的工作区审批上下文"), nil
	}
	if claimedWS := strings.TrimSpace(anyString(ev.ActionValue["workspace_id"])); claimedWS != "" && !strings.EqualFold(claimedWS, ev.WorkspaceID.String()) {
		h.recordDeniedAudit(ctx, ev, "workspace_mismatch", "")
		return errorCardToast("跨工作区审批操作已被拒绝"), nil
	}

	principal, denyMsg, ok := h.authorizeClicker(ctx, ev)
	if !ok {
		return errorCardToast(denyMsg), nil
	}

	decision := strings.TrimSpace(anyString(ev.ActionValue["decision"]))
	if decision != "approve" && decision != "reject" {
		return errorCardToast("未知的审批动作"), nil
	}
	approve := decision == "approve"

	if action == "approval_test_decide" {
		return h.handleTestDrillDecision(ctx, ev, principal, approve), nil
	}
	return h.handleRealApprovalDecision(ctx, ev, principal, approve), nil
}

func (h *FeishuApprovalCardHandler) authorizeClicker(ctx context.Context, ev channel.FeishuCardActionEvent) (auth.Principal, string, bool) {
	openID := strings.TrimSpace(ev.OperatorOpenID)
	if openID == "" {
		h.recordDeniedAudit(ctx, ev, "missing_open_id", "")
		return auth.Principal{}, "无法识别当前操作人的飞书身份", false
	}

	if h.members != nil {
		row, err := h.members.FindWorkspaceMemberByFeishuOpenID(ctx, sqlc.FindWorkspaceMemberByFeishuOpenIDParams{
			WorkspaceID:  toPGUUID(ev.WorkspaceID),
			FeishuOpenID: openID,
		})
		if err == nil {
			role := auth.Role(row.Role)
			if !row.IsActive || !role.HasAtLeast(auth.RoleOperator) {
				h.recordDeniedAudit(ctx, ev, "insufficient_role", row.Role)
				return auth.Principal{}, "无审批权限：仅坐席（Operator）及以上角色可操作审批", false
			}
			return auth.Principal{
				Kind:        auth.PrincipalOperator,
				WorkspaceID: ev.WorkspaceID,
				SubjectID:   uuid.UUID(row.ID.Bytes),
				Email:       row.Email,
				Name:        cmp.Or(strings.TrimSpace(row.Name), row.Email),
				Role:        role,
			}, "", true
		}
		if !errors.Is(err, pgx.ErrNoRows) && !errors.Is(err, sql.ErrNoRows) {
			slog.Error("feishu approval card member lookup failed", "workspace_id", ev.WorkspaceID.String(), "error", err)
			h.recordDeniedAudit(ctx, ev, "member_lookup_error", err.Error())
			return auth.Principal{}, "权限校验异常，请前往工作台操作", false
		}
	}

	// Only fall back to explicit channel OpenID allowlist when no bound DB member row exists;
	// wildcard "all" must never grant approval authority.
	notifyCfg := parseFeishuApprovalNotifyConfig(ev.ChannelConfig.Extra)
	allowlisted := slices.Contains(notifyCfg.NotifyOpenIDs, openID) ||
		(!strings.EqualFold(openID, "all") && slices.Contains(notifyCfg.MentionIDs, openID))
	if !allowlisted {
		h.recordDeniedAudit(ctx, ev, "not_allowlisted", openID)
		return auth.Principal{}, "无审批权限：请先在工作台绑定飞书 OpenID（坐席及以上角色）或由管理员加入审批白名单", false
	}

	return auth.Principal{
		Kind:        auth.PrincipalOperator,
		WorkspaceID: ev.WorkspaceID,
		SubjectID:   uuid.NewSHA1(uuid.NameSpaceOID, []byte("feishu:"+openID)),
		Name:        "飞书审批人 (" + openID + ")",
		Role:        auth.RoleOperator,
	}, "", true
}

func (h *FeishuApprovalCardHandler) handleTestDrillDecision(
	ctx context.Context,
	ev channel.FeishuCardActionEvent,
	principal auth.Principal,
	approve bool,
) *channel.FeishuCardActionResponse {
	status := "rejected"
	execStatus := ""
	toastType := "info"
	toastText := "演练审批已驳回（未产生真实单据）"
	if approve {
		status = "approved"
		execStatus = "succeeded"
		toastType = "success"
		toastText = "演练审批已通过（未产生真实退款单）"
	}

	if h.authSvc != nil {
		_ = h.authSvc.RecordAudit(ctx, ev.WorkspaceID, "operator", principal.SubjectID.String(), "im.approval_test_decided", "approval", "test", map[string]any{
			"channel_id":       ev.ChannelID.String(),
			"operator_open_id": ev.OperatorOpenID,
			"operator_name":    principal.Name,
			"decision":         status,
			"event_id":         ev.EventID,
		})
	}

	cardEv := ApprovalNotifyEvent{
		EventType:       "decided",
		WorkspaceID:     ev.WorkspaceID,
		ToolName:        "create_refund",
		Summary:         "测试审批通知（>¥500 退款复核演练 · 非真实订单）",
		OrderID:         "ORD-TEST-1001",
		Reason:          "渠道设置页演练卡片回调验证",
		AmountCNY:       699.00,
		BuyerExternalID: "demo-visitor",
		Status:          status,
		ExecutionStatus: execStatus,
		ActorName:       principal.Name,
		ActorID:         principal.SubjectID.String(),
		DecisionNote:    "测试模式，未产生真实退款",
	}
	return &channel.FeishuCardActionResponse{
		ToastType:    toastType,
		ToastContent: toastText,
		UpdatedCard:  buildFeishuApprovalCard(cardEv, h.deskAppURL, nil, "测试访客", false),
	}
}

func (h *FeishuApprovalCardHandler) handleRealApprovalDecision(
	ctx context.Context,
	ev channel.FeishuCardActionEvent,
	principal auth.Principal,
	approve bool,
) *channel.FeishuCardActionResponse {
	if h.decider == nil {
		return errorCardToast("审批执行器未配置，请前往工作台处理")
	}
	approvalID, err := uuid.Parse(strings.TrimSpace(anyString(ev.ActionValue["approval_id"])))
	if err != nil || approvalID == uuid.Nil {
		return errorCardToast("无效的审批单号")
	}

	note := "通过飞书卡片驳回"
	if approve {
		note = "通过飞书卡片批准"
	}

	type decideOut struct {
		res ApprovalCardDecisionResult
		err error
	}
	wait := h.waitTimeout
	if wait <= 0 {
		wait = defaultCardCallbackWait
	}
	done := make(chan decideOut, 1)
	// Run decision in a detached 15s context so Feishu's 3s callback timeout never aborts an upstream refund mid-flight.
	go func() {
		defer func() {
			if r := recover(); r != nil {
				slog.Error("feishu approval card decider panicked",
					"approval_id", approvalID.String(),
					"workspace_id", ev.WorkspaceID.String(),
					"panic", r,
				)
				done <- decideOut{err: fmt.Errorf("审批执行异常 (%v)", r)}
			}
		}()
		execCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		res, dErr := h.decider(execCtx, principal, approvalID, approve, note)
		if dErr == nil && h.authSvc != nil && cardActionTransitionedByClicker(res.Approval, principal, approve) {
			auditCtx, auditCancel := context.WithTimeout(context.Background(), 5*time.Second)
			_ = h.authSvc.RecordAudit(auditCtx, ev.WorkspaceID, "operator", principal.SubjectID.String(), "im.approval_card_action", "approval", approvalID.String(), map[string]any{
				"channel_id":       ev.ChannelID.String(),
				"operator_open_id": ev.OperatorOpenID,
				"operator_name":    principal.Name,
				"decision":         res.Approval.Status,
				"execution_status": res.Approval.ExecutionStatus,
				"event_id":         ev.EventID,
			})
			auditCancel()
		}
		done <- decideOut{res: res, err: dErr}
	}()

	timer := time.NewTimer(wait)
	defer timer.Stop()

	var out decideOut
	select {
	case out = <-done:
	case <-timer.C:
		return &channel.FeishuCardActionResponse{
			ToastType:    "info",
			ToastContent: "审批正在执行中，完成后将自动发送结果通知",
		}
	case <-ctx.Done():
		return &channel.FeishuCardActionResponse{
			ToastType:    "info",
			ToastContent: "审批已受理，完成后将发送结果通知",
		}
	}

	if out.err != nil {
		var ae *apperror.Error
		if errors.As(out.err, &ae) {
			switch ae.Code {
			case "approval_expired":
				expiredEv := ApprovalNotifyEvent{
					EventType:    "decided",
					WorkspaceID:  ev.WorkspaceID,
					ApprovalID:   approvalID,
					Summary:      "该审批单已超过有效期",
					Status:       "expired",
					ActorName:    principal.Name,
					DecisionNote: "审批单已超过有效期",
				}
				return &channel.FeishuCardActionResponse{
					ToastType:    "warning",
					ToastContent: "该审批单已超时过期",
					UpdatedCard:  buildFeishuApprovalCard(expiredEv, h.deskAppURL, nil, "", false),
				}
			case "already_decided":
				return &channel.FeishuCardActionResponse{
					ToastType:    "info",
					ToastContent: "该审批单刚刚已被处理，请查看工作台最新状态",
				}
			case "approval_not_found", "not_found":
				return errorCardToast("未找到对应审批单")
			default:
				return errorCardToast("审批处理失败：" + ae.Message)
			}
		}
		return errorCardToast("审批处理失败：" + out.err.Error())
	}

	if out.res.Approval.Status == "approved" && strings.TrimSpace(out.res.Approval.ExecutionStatus) == "" {
		return &channel.FeishuCardActionResponse{
			ToastType:    "info",
			ToastContent: "审批正在执行中，请勿重复操作",
		}
	}

	cardEv := approvalNotifyEventFromSQLC(out.res.Approval, out.res.ErrorMessage, principal)
	toastType, toastText := decisionToast(out.res.Approval, out.res.Uncertain, principal, approve)
	return &channel.FeishuCardActionResponse{
		ToastType:    toastType,
		ToastContent: toastText,
		UpdatedCard:  buildFeishuApprovalCard(cardEv, h.deskAppURL, nil, "", false),
	}
}

func (h *FeishuApprovalCardHandler) recordDeniedAudit(ctx context.Context, ev channel.FeishuCardActionEvent, reason, detail string) {
	if h.authSvc == nil || ev.WorkspaceID == uuid.Nil {
		return
	}
	actorID := cmp.Or(strings.TrimSpace(ev.OperatorOpenID), "unknown")
	_ = h.authSvc.RecordAudit(ctx, ev.WorkspaceID, "system", actorID, "im.approval_card_denied", "approval", anyString(ev.ActionValue["approval_id"]), map[string]any{
		"channel_id": ev.ChannelID.String(),
		"reason":     reason,
		"detail":     detail,
		"event_id":   ev.EventID,
	})
}

func approvalNotifyEventFromSQLC(rec sqlc.Approval, errMsg string, clicker auth.Principal) ApprovalNotifyEvent {
	var args map[string]any
	_ = json.Unmarshal(rec.Arguments, &args)
	var cont struct {
		BuyerExternalID string `json:"buyer_external_id"`
	}
	_ = json.Unmarshal(rec.ContinuationState, &cont)

	var expiresAt *time.Time
	if rec.ExpiresAt.Valid {
		t := rec.ExpiresAt.Time
		expiresAt = &t
	}
	actorName := clicker.Name
	if rec.DecidedByID != "" && rec.DecidedByID != clicker.SubjectID.String() {
		actorName = "工作台其他坐席"
	}
	return ApprovalNotifyEvent{
		EventType:       "decided",
		WorkspaceID:     uuid.UUID(rec.WorkspaceID.Bytes),
		ConversationID:  uuid.UUID(rec.ConversationID.Bytes),
		ApprovalID:      uuid.UUID(rec.ID.Bytes),
		ToolName:        rec.ToolName,
		Summary:         rec.Summary,
		OrderID:         anyString(args["order_id"]),
		Reason:          anyString(args["reason"]),
		AmountCNY:       anyFloat(args, "amount_cny", "amount", "refund_amount"),
		BuyerExternalID: cont.BuyerExternalID,
		Status:          rec.Status,
		ExecutionStatus: rec.ExecutionStatus,
		ErrorMessage:    cmp.Or(strings.TrimSpace(errMsg), strings.TrimSpace(rec.ExecutionError)),
		ActorName:       actorName,
		ActorID:         rec.DecidedByID,
		DecisionNote:    rec.DecisionNote,
		ExpiresAt:       expiresAt,
	}
}

func cardActionTransitionedByClicker(rec sqlc.Approval, clicker auth.Principal, approve bool) bool {
	if rec.DecidedByID != "" && rec.DecidedByID != clicker.SubjectID.String() {
		return false
	}
	if approve && rec.Status != "approved" {
		return false
	}
	if !approve && rec.Status != "rejected" {
		return false
	}
	return true
}

func decisionToast(rec sqlc.Approval, uncertain bool, clicker auth.Principal, approve bool) (string, string) {
	if !cardActionTransitionedByClicker(rec, clicker, approve) {
		return "info", "该审批单此前已处理，已同步最新状态"
	}
	if rec.Status == "rejected" {
		return "info", "已驳回该审批申请"
	}
	if uncertain || rec.ExecutionStatus == "uncertain" {
		return "warning", "已批准，但上游超时未确认，已转人工核对"
	}
	switch rec.ExecutionStatus {
	case "succeeded":
		return "success", "已批准并完成执行"
	case "failed":
		return "error", "已批准但上游执行失败，请前往审批台重试"
	default:
		return "info", "审批状态已更新"
	}
}

func errorCardToast(msg string) *channel.FeishuCardActionResponse {
	return &channel.FeishuCardActionResponse{
		ToastType:    "error",
		ToastContent: msg,
	}
}

func anyString(v any) string {
	if v == nil {
		return ""
	}
	if s, ok := v.(string); ok {
		return strings.TrimSpace(s)
	}
	return strings.TrimSpace(fmt.Sprint(v))
}

func anyFloat(m map[string]any, keys ...string) float64 {
	for _, k := range keys {
		v, ok := m[k]
		if !ok || v == nil {
			continue
		}
		switch n := v.(type) {
		case float64:
			return n
		case int:
			return float64(n)
		case int64:
			return float64(n)
		case string:
			if f, err := strconv.ParseFloat(strings.TrimSpace(n), 64); err == nil {
				return f
			}
		}
	}
	return 0
}
