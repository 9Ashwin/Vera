package opspro

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/9Ashwin/vera/internal/channel"
	"github.com/9Ashwin/vera/internal/db/sqlc"
	"github.com/google/uuid"
)

type fakeIMDispatchStore struct {
	imCtx    sqlc.GetConversationIMContextRow
	channels []sqlc.Channel
}

func (f *fakeIMDispatchStore) GetConversationIMContext(context.Context, sqlc.GetConversationIMContextParams) (sqlc.GetConversationIMContextRow, error) {
	return f.imCtx, nil
}

func (f *fakeIMDispatchStore) ListActiveChannelsByWorkspaceAndKinds(context.Context, sqlc.ListActiveChannelsByWorkspaceAndKindsParams) ([]sqlc.Channel, error) {
	return f.channels, nil
}

func TestMatchSkillGroupByKeywordsPriority(t *testing.T) {
	groups := []SkillGroup{
		{Slug: "billing", PriorityWeight: 50, AutoRouteKeywords: []string{"发票", "增值税"}},
		{Slug: "vip", PriorityWeight: 30, AutoRouteKeywords: []string{"vip", "黑卡"}},
		{Slug: "after_sales", PriorityWeight: 20, AutoRouteKeywords: []string{"退款", "退货"}},
		{Slug: "general", PriorityWeight: 10, AutoRouteKeywords: []string{}},
	}
	if got := MatchSkillGroupByKeywords(groups, "我要补开增值税专用发票并申请退款", "buyer-1"); got != "billing" {
		t.Fatalf("MatchSkillGroupByKeywords = %q, want billing (higher priority_weight)", got)
	}
	if got := MatchSkillGroupByKeywords(groups, "请问怎么修改收货地址", "vip-buyer-99"); got != "vip" {
		t.Fatalf("MatchSkillGroupByKeywords vip external_id = %q, want vip", got)
	}
	if got := MatchSkillGroupByKeywords(groups, "这个尺码有哪些", "buyer-2"); got != "general" {
		t.Fatalf("MatchSkillGroupByKeywords fallback = %q, want general", got)
	}
}

func TestIMDispatcherWeComDMKFTransferAndFeishuCard(t *testing.T) {
	var mu sync.Mutex
	var wecomDM map[string]any
	var wecomKFTransfer map[string]any
	var feishuCard map[string]any

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		switch r.URL.Path {
		case "/cgi-bin/gettoken":
			_, _ = w.Write([]byte(`{"errcode":0,"access_token":"wc_tok_dispatch"}`))
		case "/cgi-bin/message/send":
			var body map[string]any
			_ = json.Unmarshal(raw, &body)
			mu.Lock()
			wecomDM = body
			mu.Unlock()
			_, _ = w.Write([]byte(`{"errcode":0,"errmsg":"ok"}`))
		case "/cgi-bin/kf/service_state/trans":
			var body map[string]any
			_ = json.Unmarshal(raw, &body)
			mu.Lock()
			wecomKFTransfer = body
			mu.Unlock()
			_, _ = w.Write([]byte(`{"errcode":0,"errmsg":"ok"}`))
		case "/open-apis/auth/v3/tenant_access_token/internal":
			_, _ = w.Write([]byte(`{"code":0,"tenant_access_token":"fs_tok_dispatch","expire":7200}`))
		case "/open-apis/im/v1/messages":
			var body map[string]any
			_ = json.Unmarshal(raw, &body)
			mu.Lock()
			feishuCard = body
			mu.Unlock()
			_, _ = w.Write([]byte(`{"code":0,"data":{"message_id":"om_card_1"}}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	wecomCfg, _ := json.Marshal(map[string]any{
		"corp_id":      "ww_test",
		"app_secret":   "sec_wc",
		"agent_id":     100001,
		"api_base_url": srv.URL,
	})
	kfCfg, _ := json.Marshal(map[string]any{
		"corp_id":      "ww_test",
		"app_secret":   "sec_kf",
		"open_kf_id":   "wk_store_1",
		"api_base_url": srv.URL,
	})
	feishuCfg, _ := json.Marshal(map[string]any{
		"app_id":       "cli_fs",
		"app_secret":   "sec_fs",
		"api_base_url": srv.URL,
	})

	wsID := uuid.New()
	convID := uuid.New()
	store := &fakeIMDispatchStore{
		imCtx: sqlc.GetConversationIMContextRow{
			ConversationID:      toPGUUID(convID),
			WorkspaceID:         toPGUUID(wsID),
			ChannelKind:         channel.TypeWeComKF,
			SkillGroupSlug:      "after_sales",
			VisitorDisplayName:  "王女士",
			ImExternalUserID:    "wm_visitor_88",
			SourceChannelKind:   channel.TypeWeComKF,
			SourceChannelConfig: kfCfg,
		},
		channels: []sqlc.Channel{
			{Kind: channel.TypeWeCom, Status: "active", Config: wecomCfg},
			{Kind: channel.TypeFeishu, Status: "active", Config: feishuCfg},
		},
	}

	reg := channel.NewRegistry(srv.Client())
	dispatcher := newIMDispatcherWithStore(store, reg, nil, "https://desk.example.com")
	dispatcher.Dispatch(t.Context(), IMDispatchEvent{
		WorkspaceID:    wsID,
		ConversationID: convID,
		OperatorID:     uuid.New(),
		OperatorName:   "李客服",
		WeComUserID:    "li_wecom",
		FeishuOpenID:   "ou_li_feishu",
		SkillGroupSlug: "after_sales",
		HintText:       "客户反馈商品破损申请退款",
	})

	mu.Lock()
	defer mu.Unlock()

	if wecomKFTransfer == nil || wecomKFTransfer["servicer_userid"] != "li_wecom" || wecomKFTransfer["external_userid"] != "wm_visitor_88" || wecomKFTransfer["service_state"] != float64(3) {
		t.Fatalf("expected WeCom KF transfer payload, got %+v", wecomKFTransfer)
	}
	wantURL := "https://desk.example.com/desk?conversation=" + convID.String()
	if wecomDM == nil || wecomDM["touser"] != "li_wecom" {
		t.Fatalf("expected WeCom DM touser=li_wecom, got %+v", wecomDM)
	}
	wecomText, _ := wecomDM["text"].(map[string]any)
	if content, _ := wecomText["content"].(string); !strings.Contains(content, wantURL) {
		t.Fatalf("expected WeCom DM to contain deep-link %q, got %q", wantURL, content)
	}
	if feishuCard == nil || feishuCard["receive_id"] != "ou_li_feishu" || feishuCard["msg_type"] != "interactive" {
		t.Fatalf("expected Feishu interactive card to ou_li_feishu, got %+v", feishuCard)
	}
	if cardContent, _ := feishuCard["content"].(string); !strings.Contains(cardContent, wantURL) {
		t.Fatalf("expected Feishu card action button URL %q, got %q", wantURL, cardContent)
	}
}
