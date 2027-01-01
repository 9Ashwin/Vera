package boot_test

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/9Ashwin/vera/internal/boot"
	"github.com/google/uuid"
)

func TestQiyuWebhookStreamAndRedelivery(t *testing.T) {
	mock := &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		sse := `data: {"id":"chatcmpl-qiyu","choices":[{"index":0,"delta":{"role":"assistant","content":"Catalog ready."}}]}

data: [DONE]

`
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/event-stream"}}, Body: io.NopCloser(strings.NewReader(sse))}, nil
	})}
	app := bootTestApp(t, boot.Options{LLMHTTPClient: mock})
	auth := map[string]string{"Authorization": "Bearer " + loginTestAdmin(t, app.Handler)}
	rec := doJSON(t, app.Handler, http.MethodPost, "/api/v1/desk/channels", map[string]any{"kind": "qiyu", "name": "Test bridge", "config": map[string]any{"verification_token": "mock-token", "webhook_url": "https://example.invalid/reply"}}, auth)
	var ch struct {
		ID string `json:"id"`
	}
	if rec.Code != http.StatusCreated || json.Unmarshal(rec.Body.Bytes(), &ch) != nil || ch.ID == "" {
		t.Fatalf("create channel: %d %s", rec.Code, rec.Body.String())
	}
	defer doJSON(t, app.Handler, http.MethodDelete, "/api/v1/desk/channels/"+ch.ID, nil, auth)
	path := "/api/v1/channels/" + ch.ID + "/webhook"
	msg := map[string]string{"message_id": uuid.NewString(), "user_id": "test-" + uuid.NewString(), "query": "Hello"}
	if denied := doJSON(t, app.Handler, http.MethodPost, path, msg, nil); denied.Code != http.StatusUnauthorized {
		t.Fatalf("unverified request: %d", denied.Code)
	}
	hdr := map[string]string{"X-Qiyu-Token": "mock-token", "Accept": "text/event-stream"}
	res := doJSON(t, app.Handler, http.MethodPost, path, msg, hdr)
	if res.Code != 200 || res.Header().Get("Content-Type") != "text/event-stream" || !res.Flushed || !strings.Contains(res.Body.String(), `"event":"message"`) || !strings.Contains(res.Body.String(), `"event":"done"`) || strings.Count(res.Body.String(), "Catalog ready.") != 1 {
		t.Fatalf("unexpected stream: %d %s", res.Code, res.Body.String())
	}
	retry := doJSON(t, app.Handler, http.MethodPost, path, msg, hdr)
	if retry.Code != 200 || !strings.Contains(retry.Body.String(), `"event":"duplicate"`) {
		t.Fatalf("duplicate: %d %s", retry.Code, retry.Body.String())
	}
}
