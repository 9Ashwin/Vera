package boot

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/9Ashwin/vera/internal/auth"
	"github.com/9Ashwin/vera/internal/config"
	"github.com/9Ashwin/vera/internal/knowledge"
	"github.com/google/uuid"
)

func TestKnowledgeUploadLifecycleAndShowcaseSeedIdempotency(t *testing.T) {
	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	cfg.SeedDemoData = false
	cfg.LLMEmbedModel = ""
	cfg.LLMRerankModel = ""

	ctx := context.Background()
	app, err := New(ctx, cfg, Options{})
	if err != nil {
		if os.Getenv("CI") != "" {
			t.Fatalf("CI requires integration stack: %v", err)
		}
		t.Skipf("integration stack unavailable: %v", err)
	}
	t.Cleanup(func() { _ = app.Close(context.Background()) })

	// Login as default workspace admin
	loginBody, _ := json.Marshal(map[string]string{
		"email":    "admin@vera.local",
		"password": "vera-admin-123",
	})
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", bytes.NewReader(loginBody))
	req.Header.Set("Content-Type", "application/json")
	app.Handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("login failed: %d %s", rec.Code, rec.Body.String())
	}
	var loginResp struct {
		AccessToken string `json:"access_token"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &loginResp)
	token := loginResp.AccessToken

	// 1. Test real multipart CSV & PDF upload through HTTP /api/v1/desk/knowledge/upload
	uniqueMarker := "VERA-UPLOAD-" + uuid.NewString()[:8]
	uploadFile := func(filename string, raw []byte) string {
		var body bytes.Buffer
		mw := multipart.NewWriter(&body)
		fw, _ := mw.CreateFormFile("file", filename)
		_, _ = fw.Write(raw)
		_ = mw.WriteField("category", "通用政策")
		_ = mw.Close()

		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodPost, "/api/v1/desk/knowledge/upload", &body)
		r.Header.Set("Authorization", "Bearer "+token)
		r.Header.Set("Content-Type", mw.FormDataContentType())
		app.Handler.ServeHTTP(w, r)
		if w.Code != http.StatusCreated {
			t.Fatalf("upload %s failed: %d %s", filename, w.Code, w.Body.String())
		}
		var doc struct {
			ID string `json:"id"`
		}
		_ = json.Unmarshal(w.Body.Bytes(), &doc)
		return doc.ID
	}

	csvDocID := uploadFile("faq-upload-test.csv", []byte(fmt.Sprintf("问题,答案\n%s 会员积分怎么兑换,订单签收后系统自动发放积分可在商城兑换券。", uniqueMarker)))
	t.Cleanup(func() {
		delReq := httptest.NewRequest(http.MethodDelete, "/api/v1/desk/knowledge/"+csvDocID, nil)
		delReq.Header.Set("Authorization", "Bearer "+token)
		app.Handler.ServeHTTP(httptest.NewRecorder(), delReq)
	})

	// Verify uploaded CSV is immediately retrievable via hybrid search
	hits, err := app.KnowledgeService.Search(ctx, app.AuthService.DefaultWorkspaceID(), uniqueMarker+" 会员积分兑换", 3)
	if err != nil {
		t.Fatalf("search uploaded csv: %v", err)
	}
	foundCSV := false
	for _, h := range hits {
		if strings.Contains(h.Content, uniqueMarker) {
			foundCSV = true
			break
		}
	}
	if !foundCSV {
		t.Fatalf("expected uploaded CSV doc with marker %s in search hits, got %+v", uniqueMarker, hits)
	}

	// 2. Test Structured FAQ + Expired Doc Exclusion
	adminPrincipal := auth.Principal{
		Kind:        auth.PrincipalOperator,
		WorkspaceID: app.AuthService.DefaultWorkspaceID(),
		SubjectID:   uuid.Nil,
		Name:        "Test Admin",
	}
	past := time.Now().Add(-24 * time.Hour)
	expiredMarker := "EXPIRED-PROMO-" + uuid.NewString()[:8]
	expDoc, err := app.KnowledgeService.UpsertDocumentFull(ctx, adminPrincipal, knowledge.UpsertDocumentInput{
		Title:     expiredMarker + " 限时双十一活动规则",
		Slug:      "expired-" + uuid.NewString()[:8],
		Content:   expiredMarker + " 限时双十一额外返现 100 元。",
		Category:  "通用政策",
		DocKind:   "document",
		ExpiresAt: &past,
	})
	if err != nil {
		t.Fatalf("create expired doc: %v", err)
	}
	expDocID := uuid.UUID(expDoc.ID.Bytes)
	t.Cleanup(func() { _ = app.KnowledgeService.DeleteDocument(ctx, adminPrincipal, expDocID) })

	expHits, err := app.KnowledgeService.Search(ctx, app.AuthService.DefaultWorkspaceID(), expiredMarker, 3)
	if err != nil {
		t.Fatalf("search expired doc: %v", err)
	}
	for _, h := range expHits {
		if h.DocID == expDocID {
			t.Fatalf("expired document should be excluded from search results")
		}
	}

	// 3. Test SeedShowcaseDemoData non-destructive guard on populated workspaces
	sum, err := SeedShowcaseDemoData(ctx, app)
	if err != nil {
		t.Fatalf("SeedShowcaseDemoData: %v", err)
	}
	// Running a second time must always skip already-populated workspaces cleanly (0 newly seeded)
	sum2, err := SeedShowcaseDemoData(ctx, app)
	if err != nil {
		t.Fatalf("SeedShowcaseDemoData second call: %v", err)
	}
	if len(sum2.SeededWorkspaces) != 0 || sum2.Conversations != 0 {
		t.Fatalf("expected second SeedShowcaseDemoData call to be a no-op, got first=%+v second=%+v", sum, sum2)
	}
}
