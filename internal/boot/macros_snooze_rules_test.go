package boot_test

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/9Ashwin/vera/internal/automation"
	"github.com/9Ashwin/vera/internal/boot"
	"github.com/9Ashwin/vera/internal/db/sqlc"
	"github.com/9Ashwin/vera/internal/settings"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

func TestMacrosSnoozeWorkingHoursAndEventRules(t *testing.T) {
	app := bootPhase2App(t, boot.Options{})
	adminToken := loginPhase2Admin(t, app.Handler)
	authHdr := map[string]string{"Authorization": "Bearer " + adminToken}
	wsID := app.AuthService.DefaultWorkspaceID()

	// Create visitor & conversation for testing
	visRec := doJSON(t, app.Handler, http.MethodPost, "/api/v1/visitor/token", map[string]any{
		"external_id":  "buyer-macro-snooze-test",
		"display_name": "宏与延后测试买家",
	}, nil)
	if visRec.Code != http.StatusOK {
		t.Fatalf("visitor token failed: %d %s", visRec.Code, visRec.Body.String())
	}
	var visTok struct {
		Token   string `json:"token"`
		Visitor struct {
			SubjectID string `json:"subject_id"`
		} `json:"visitor"`
	}
	_ = json.Unmarshal(visRec.Body.Bytes(), &visTok)
	visHdr := map[string]string{"Authorization": "Bearer " + visTok.Token}

	convRec := doJSON(t, app.Handler, http.MethodPost, "/api/v1/visitor/conversations", map[string]any{}, visHdr)
	if convRec.Code != http.StatusCreated {
		t.Fatalf("create conversation failed: %d %s", convRec.Code, convRec.Body.String())
	}
	var convResp struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(convRec.Body.Bytes(), &convResp)
	convID, err := uuid.Parse(convResp.ID)
	if err != nil {
		t.Fatalf("parse conv id: %v", err)
	}

	// --- 1. Macros CRUD & Execution ---
	listMacrosRec := doJSON(t, app.Handler, http.MethodGet, "/api/v1/desk/macros", nil, authHdr)
	if listMacrosRec.Code != http.StatusOK {
		t.Fatalf("list macros failed: %d %s", listMacrosRec.Code, listMacrosRec.Body.String())
	}
	var macrosList struct {
		Macros []struct {
			ID   string `json:"id"`
			Slug string `json:"slug"`
		} `json:"macros"`
	}
	_ = json.Unmarshal(listMacrosRec.Body.Bytes(), &macrosList)
	if len(macrosList.Macros) < 3 {
		t.Fatalf("expected >= 3 default seeded macros, got %d", len(macrosList.Macros))
	}

	upsertMacroRec := doJSON(t, app.Handler, http.MethodPost, "/api/v1/desk/macros", map[string]any{
		"slug":        "test-vip-macro",
		"name":        "测试一键宏",
		"description": "转售后 + 打标签 + 建工单 + 发送回复",
		"actions": []map[string]any{
			{"type": "assign_skill_group", "value": "after_sales"},
			{"type": "add_tag", "value": "macro-tag-1"},
			{"type": "create_ticket", "value": "宏测试加急工单", "meta": map[string]string{"category": "refund", "priority": "urgent"}},
			{"type": "send_reply", "value": "宏自动回复：已为您加急建单。"},
		},
	}, authHdr)
	if upsertMacroRec.Code != http.StatusOK {
		t.Fatalf("upsert macro failed: %d %s", upsertMacroRec.Code, upsertMacroRec.Body.String())
	}
	var createdMacro struct {
		ID   string `json:"id"`
		Slug string `json:"slug"`
	}
	_ = json.Unmarshal(upsertMacroRec.Body.Bytes(), &createdMacro)
	t.Cleanup(func() {
		_ = doJSON(t, app.Handler, http.MethodDelete, "/api/v1/desk/macros/"+createdMacro.ID, nil, authHdr)
	})

	execRec := doJSON(t, app.Handler, http.MethodPost, "/api/v1/desk/conversations/"+convResp.ID+"/macros/"+createdMacro.ID+"/execute", nil, authHdr)
	if execRec.Code != http.StatusOK {
		t.Fatalf("execute macro failed: %d %s", execRec.Code, execRec.Body.String())
	}
	var execRes struct {
		ExecutedSteps []string `json:"executed_steps"`
		CreatedTicket string   `json:"created_ticket_id"`
		Tags          []string `json:"tags"`
	}
	_ = json.Unmarshal(execRec.Body.Bytes(), &execRes)
	if len(execRes.ExecutedSteps) != 4 {
		t.Fatalf("expected 4 executed steps, got %v", execRes.ExecutedSteps)
	}
	if execRes.CreatedTicket == "" {
		t.Fatalf("expected created_ticket_id from macro execution")
	}
	if !slices.Contains(execRes.Tags, "macro-tag-1") {
		t.Fatalf("expected tag macro-tag-1 in %v", execRes.Tags)
	}

	// --- 2. Conversation Snooze + Background Wakeup ---
	snoozeRec := doJSON(t, app.Handler, http.MethodPost, "/api/v1/desk/conversations/"+convResp.ID+"/snooze", map[string]any{
		"duration_minutes": 30,
	}, authHdr)
	if snoozeRec.Code != http.StatusOK {
		t.Fatalf("snooze failed: %d %s", snoozeRec.Code, snoozeRec.Body.String())
	}
	var snoozeRes struct {
		SnoozedUntil *time.Time `json:"snoozed_until"`
	}
	_ = json.Unmarshal(snoozeRec.Body.Bytes(), &snoozeRes)
	if snoozeRes.SnoozedUntil == nil {
		t.Fatalf("expected non-nil snoozed_until after snooze(30)")
	}

	// Backdate snoozed_until to 2 minutes ago and verify background wake-up clears it and appends reminder
	_, err = app.Queries.SetConversationSnooze(context.Background(), sqlc.SetConversationSnoozeParams{
		ID:           pgtype.UUID{Bytes: convID, Valid: true},
		WorkspaceID:  pgtype.UUID{Bytes: wsID, Valid: true},
		SnoozedUntil: pgtype.Timestamptz{Time: time.Now().UTC().Add(-2 * time.Minute), Valid: true},
	})
	if err != nil {
		t.Fatalf("backdate snoozed_until: %v", err)
	}
	woken := app.OpsProService.WakeDueSnoozedConversations(context.Background())
	if woken < 1 {
		t.Fatalf("expected >= 1 woken conversation, got %d", woken)
	}
	afterWake, err := app.ConversationService.Get(context.Background(), wsID, convID)
	if err != nil {
		t.Fatalf("get conversation after wake: %v", err)
	}
	if afterWake.SnoozedUntil.Valid {
		t.Fatalf("expected snoozed_until cleared after wake, still %v", afterWake.SnoozedUntil.Time)
	}

	// Verify explicit clear via duration_minutes=0
	_ = doJSON(t, app.Handler, http.MethodPost, "/api/v1/desk/conversations/"+convResp.ID+"/snooze", map[string]any{"duration_minutes": 60}, authHdr)
	clearRec := doJSON(t, app.Handler, http.MethodPost, "/api/v1/desk/conversations/"+convResp.ID+"/snooze", map[string]any{"duration_minutes": 0}, authHdr)
	if clearRec.Code != http.StatusOK {
		t.Fatalf("clear snooze failed: %d %s", clearRec.Code, clearRec.Body.String())
	}
	var clearRes struct {
		SnoozedUntil *time.Time `json:"snoozed_until"`
	}
	_ = json.Unmarshal(clearRec.Body.Bytes(), &clearRes)
	if clearRes.SnoozedUntil != nil {
		t.Fatalf("expected nil snoozed_until after clear, got %v", clearRes.SnoozedUntil)
	}

	// --- 3. Working Hours Off-Hours Handoff Routing ---
	origSettings, err := app.SettingsService.Get(context.Background(), wsID)
	if err != nil {
		t.Fatalf("get settings: %v", err)
	}
	allClosed := map[string]settings.WorkingDaySchedule{
		"mon": {Enabled: false, Start: "09:00", End: "18:00"},
		"tue": {Enabled: false, Start: "09:00", End: "18:00"},
		"wed": {Enabled: false, Start: "09:00", End: "18:00"},
		"thu": {Enabled: false, Start: "09:00", End: "18:00"},
		"fri": {Enabled: false, Start: "09:00", End: "18:00"},
		"sat": {Enabled: false, Start: "09:00", End: "18:00"},
		"sun": {Enabled: false, Start: "09:00", End: "18:00"},
	}
	customOffMsg := "当前处于非营业时间，我们已为您登记离线跟进单，明早 09:00 优先联系您。"
	t.Cleanup(func() {
		_ = doJSON(t, app.Handler, http.MethodPut, "/api/v1/desk/settings", map[string]any{
			"brand_name":            origSettings.BrandName,
			"primary_color":         origSettings.PrimaryColor,
			"welcome_message":       origSettings.WelcomeMessage,
			"quick_prompts":         origSettings.QuickPrompts,
			"refund_auto_limit_cny": origSettings.RefundAutoLimitCNY,
			"system_prompt":         origSettings.SystemPrompt,
			"primary_model":         origSettings.PrimaryModel,
			"vision_model":          origSettings.VisionModel,
			"embedding_model":       origSettings.EmbeddingModel,
			"llm_base_url":          origSettings.LLMBaseURL,
			"widget_enabled":        origSettings.WidgetEnabled,
			"widget_position":       origSettings.WidgetPosition,
			"bot_avatar_url":        origSettings.BotAvatarURL,
			"mcp_servers":           origSettings.MCPServers,
			"working_hours_enabled": false,
			"working_timezone":      origSettings.WorkingTimezone,
			"working_hours":         origSettings.WorkingHours,
			"off_hours_message":     origSettings.OffHoursMessage,
		}, authHdr)
	})

	putSettingsRec := doJSON(t, app.Handler, http.MethodPut, "/api/v1/desk/settings", map[string]any{
		"brand_name":            origSettings.BrandName,
		"primary_color":         origSettings.PrimaryColor,
		"welcome_message":       origSettings.WelcomeMessage,
		"quick_prompts":         origSettings.QuickPrompts,
		"refund_auto_limit_cny": origSettings.RefundAutoLimitCNY,
		"system_prompt":         origSettings.SystemPrompt,
		"primary_model":         origSettings.PrimaryModel,
		"vision_model":          origSettings.VisionModel,
		"embedding_model":       origSettings.EmbeddingModel,
		"llm_base_url":          origSettings.LLMBaseURL,
		"widget_enabled":        origSettings.WidgetEnabled,
		"widget_position":       origSettings.WidgetPosition,
		"bot_avatar_url":        origSettings.BotAvatarURL,
		"mcp_servers":           origSettings.MCPServers,
		"working_hours_enabled": true,
		"working_timezone":      "Asia/Shanghai",
		"working_hours":         allClosed,
		"off_hours_message":     customOffMsg,
	}, authHdr)
	if putSettingsRec.Code != http.StatusOK {
		t.Fatalf("update working hours settings failed: %d %s", putSettingsRec.Code, putSettingsRec.Body.String())
	}

	handoffRec := doJSON(t, app.Handler, http.MethodPost, "/api/v1/visitor/conversations/"+convResp.ID+"/request-human", map[string]any{
		"reason": "深夜申请人工协助",
	}, visHdr)
	if handoffRec.Code != http.StatusOK {
		t.Fatalf("off-hours handoff failed: %d %s", handoffRec.Code, handoffRec.Body.String())
	}
	var handoffResp struct {
		OffHours        bool   `json:"off_hours"`
		OffHoursMessage string `json:"off_hours_message"`
		OfflineTicketID string `json:"offline_ticket_id"`
	}
	_ = json.Unmarshal(handoffRec.Body.Bytes(), &handoffResp)
	if !handoffResp.OffHours || handoffResp.OffHoursMessage != customOffMsg || handoffResp.OfflineTicketID == "" {
		t.Fatalf("expected off-hours routing with message & ticket, got %+v", handoffResp)
	}

	// --- 4. Declarative Event Automation Rules (Event -> Conditions -> Actions) ---
	createRuleRec := doJSON(t, app.Handler, http.MethodPost, "/api/v1/desk/automations", map[string]any{
		"name":          "测试关键词自动路由 VIP",
		"event_trigger": "visitor_message",
		"conditions": []map[string]any{
			{"attribute": "message_text", "operator": "contains_any", "values": []string{"custom-vip-trigger"}},
		},
		"actions": []map[string]any{
			{"type": "assign_skill_group", "value": "vip"},
			{"type": "add_tag", "value": "auto-vip-rule"},
			{"type": "notify_desk", "value": "命中测试 VIP 事件规则"},
		},
	}, authHdr)
	if createRuleRec.Code != http.StatusCreated {
		t.Fatalf("create event rule failed: %d %s", createRuleRec.Code, createRuleRec.Body.String())
	}

	evalSummary := app.AutomationService.EvaluateEvent(context.Background(), automation.EventContext{
		WorkspaceID:    wsID,
		ConversationID: convID,
		EventType:      "visitor_message",
		MessageText:    "hello custom-vip-trigger please help immediately",
		SkillGroup:     "general",
		OffHours:       false,
	})
	if len(evalSummary.MatchedRules) == 0 {
		t.Fatalf("expected declarative event rule to match, got %+v", evalSummary)
	}
	if !slices.Contains(evalSummary.ExecutedActions, "assign_skill_group:vip") ||
		!slices.Contains(evalSummary.ExecutedActions, "add_tag:auto-vip-rule") {
		t.Fatalf("expected vip skill group & tag actions, got %v", evalSummary.ExecutedActions)
	}

	updatedConv, err := app.ConversationService.Get(context.Background(), wsID, convID)
	if err != nil {
		t.Fatalf("reload conversation: %v", err)
	}
	if updatedConv.SkillGroupSlug != "vip" {
		t.Fatalf("expected skill_group_slug=vip after event rule, got %q", updatedConv.SkillGroupSlug)
	}
	if !slices.Contains(updatedConv.Tags, "auto-vip-rule") || !slices.Contains(updatedConv.Tags, "off-hours") {
		t.Fatalf("expected tags auto-vip-rule and off-hours on conversation, got %v", updatedConv.Tags)
	}

	// Verify visitor messages include the off-hours notice
	visMsgsRec := doJSON(t, app.Handler, http.MethodGet, "/api/v1/visitor/conversations/"+convResp.ID+"/messages", nil, visHdr)
	if !strings.Contains(visMsgsRec.Body.String(), customOffMsg) {
		t.Fatalf("expected off-hours message visible to visitor, got: %s", visMsgsRec.Body.String())
	}
}
