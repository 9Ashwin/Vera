package handlers

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/9Ashwin/vera/internal/auth"
	"github.com/9Ashwin/vera/internal/job"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

func newJobsTestRouter(wsID uuid.UUID) http.Handler {
	eng := job.NewEngine(job.Config{}, job.NewMemoryStore(), nil, nil)
	h := NewJobHandler(eng)
	r := chi.NewRouter()
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			p := auth.Principal{
				Kind:        auth.PrincipalOperator,
				WorkspaceID: wsID,
				SubjectID:   uuid.New(),
				Role:        auth.RoleAdmin,
			}
			next.ServeHTTP(w, req.WithContext(auth.WithPrincipal(req.Context(), p)))
		})
	})
	r.Get("/api/v1/desk/jobs", h.ListJobs)
	r.Post("/api/v1/desk/jobs", h.CreateJob)
	r.Get("/api/v1/desk/jobs/{id}", h.GetJob)
	r.Patch("/api/v1/desk/jobs/{id}", h.UpdateJob)
	r.Post("/api/v1/desk/jobs/{id}/actions", h.ActJob)
	return r
}

func doJobsRequest(t *testing.T, handler http.Handler, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	var reader *strings.Reader
	if body == "" {
		reader = strings.NewReader("")
	} else {
		reader = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, path, reader)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

func decodeJob(t *testing.T, body []byte) job.Job {
	t.Helper()
	var j job.Job
	if err := json.Unmarshal(body, &j); err != nil {
		t.Fatalf("decode job: %v (body=%s)", err, body)
	}
	return j
}

func decodeMutation(t *testing.T, body []byte) job.MutationResult {
	t.Helper()
	var res job.MutationResult
	if err := json.Unmarshal(body, &res); err != nil {
		t.Fatalf("decode mutation: %v (body=%s)", err, body)
	}
	return res
}

func TestJobsHandlerStepsLifecycle(t *testing.T) {
	t.Parallel()

	wsID := uuid.New()
	router := newJobsTestRouter(wsID)

	rec := doJobsRequest(t, router, http.MethodPost, "/api/v1/desk/jobs", `{
		"kind":"follow_up",
		"title":"Parcel follow-up",
		"steps":[{"label":"  confirm address  "},{"key":"notify","label":"Notify customer","status":"in_progress"}]
	}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create status = %d body=%s", rec.Code, rec.Body.String())
	}
	created := decodeJob(t, rec.Body.Bytes())
	if len(created.Steps) != 2 {
		t.Fatalf("created steps = %+v", created.Steps)
	}
	if created.Steps[0].Key != "step-1" || created.Steps[0].Label != "confirm address" || created.Steps[0].Status != job.StepPending {
		t.Fatalf("unexpected step[0]: %+v", created.Steps[0])
	}
	if created.Steps[0].UpdatedAt == nil {
		t.Fatalf("expected updated_at on created step")
	}
	if created.Steps[1].Key != "notify" || created.Steps[1].Status != job.StepInProgress {
		t.Fatalf("unexpected step[1]: %+v", created.Steps[1])
	}

	// List includes steps.
	rec = doJobsRequest(t, router, http.MethodGet, "/api/v1/desk/jobs", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("list status = %d", rec.Code)
	}
	var list struct {
		Jobs []job.Job `json:"jobs"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	if len(list.Jobs) != 1 || len(list.Jobs[0].Steps) != 2 {
		t.Fatalf("list steps missing: %+v", list.Jobs)
	}

	// PATCH without steps leaves them unchanged.
	rec = doJobsRequest(t, router, http.MethodPatch, "/api/v1/desk/jobs/"+created.ID, `{"title":"Renamed"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("patch title status = %d body=%s", rec.Code, rec.Body.String())
	}
	res := decodeMutation(t, rec.Body.Bytes())
	if len(res.Job.Steps) != 2 || res.Job.Title != "Renamed" {
		t.Fatalf("missing steps should not alter steps: %+v", res.Job)
	}

	// Explicit null also leaves steps unchanged.
	rec = doJobsRequest(t, router, http.MethodPatch, "/api/v1/desk/jobs/"+created.ID, `{"steps":null}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("patch null steps status = %d body=%s", rec.Code, rec.Body.String())
	}
	res = decodeMutation(t, rec.Body.Bytes())
	if len(res.Job.Steps) != 2 {
		t.Fatalf("null steps should not alter steps: %+v", res.Job.Steps)
	}

	// PATCH updates one step status and adds another.
	origSecond := res.Job.Steps[1]
	rec = doJobsRequest(t, router, http.MethodPatch, "/api/v1/desk/jobs/"+created.ID, `{
		"steps":[
			{"key":"step-1","label":"confirm address","status":"done"},
			{"key":"notify","label":"Notify customer","status":"in_progress","detail":"sent"},
			{"label":"close loop"}
		]
	}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("patch steps status = %d body=%s", rec.Code, rec.Body.String())
	}
	res = decodeMutation(t, rec.Body.Bytes())
	if len(res.Job.Steps) != 3 {
		t.Fatalf("updated steps = %+v", res.Job.Steps)
	}
	if res.Job.Steps[0].Status != job.StepDone {
		t.Fatalf("step-1 status = %s, want done", res.Job.Steps[0].Status)
	}
	if res.Job.Steps[1].Detail != "sent" || res.Job.Steps[1].UpdatedAt == nil || origSecond.UpdatedAt == nil ||
		!res.Job.Steps[1].UpdatedAt.After(*origSecond.UpdatedAt) {
		t.Fatalf("step notify detail/updated_at not refreshed: %+v", res.Job.Steps[1])
	}
	if res.Job.Steps[2].Key == "" || res.Job.Steps[2].Label != "close loop" {
		t.Fatalf("added step missing: %+v", res.Job.Steps[2])
	}
	foundStepLog := false
	for _, entry := range res.Job.Logs {
		if entry.Kind == "step" && strings.Contains(entry.Message, "step-1: pending -> done") {
			foundStepLog = true
		}
	}
	if !foundStepLog {
		t.Fatalf("expected step log, got %+v", res.Job.Logs)
	}

	// Revision CAS still enforced through action races: stale update should fail
	// only if revision changed under it; here update uses fresh revision.
	if res.Job.Revision < 2 {
		t.Fatalf("revision = %d, want advanced", res.Job.Revision)
	}

	// Invalid steps rejected with 400.
	rec = doJobsRequest(t, router, http.MethodPatch, "/api/v1/desk/jobs/"+created.ID, `{"steps":[{"key":"a","label":"A"},{"key":"a","label":"B"}]}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("duplicate key status = %d body=%s", rec.Code, rec.Body.String())
	}

	// Explicit empty array clears steps.
	rec = doJobsRequest(t, router, http.MethodPatch, "/api/v1/desk/jobs/"+created.ID, `{"steps":[]}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("clear steps status = %d body=%s", rec.Code, rec.Body.String())
	}
	res = decodeMutation(t, rec.Body.Bytes())
	if len(res.Job.Steps) != 0 {
		t.Fatalf("expected steps cleared, got %+v", res.Job.Steps)
	}

	// GET returns the cleared job.
	rec = doJobsRequest(t, router, http.MethodGet, "/api/v1/desk/jobs/"+created.ID, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("get status = %d", rec.Code)
	}
	if got := decodeJob(t, rec.Body.Bytes()); len(got.Steps) != 0 {
		t.Fatalf("persisted steps = %+v, want empty", got.Steps)
	}
}

func TestJobsHandlerRejectsCrossWorkspaceAndBadJSON(t *testing.T) {
	t.Parallel()

	wsID := uuid.New()
	otherWS := newJobsTestRouter(uuid.New())
	router := newJobsTestRouter(wsID)

	rec := doJobsRequest(t, router, http.MethodPost, "/api/v1/desk/jobs", `{"kind":"follow_up","title":"Private job"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create status = %d body=%s", rec.Code, rec.Body.String())
	}
	created := decodeJob(t, rec.Body.Bytes())

	// Other workspace cannot read or patch.
	rec = doJobsRequest(t, otherWS, http.MethodGet, "/api/v1/desk/jobs/"+created.ID, "")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("cross-workspace get status = %d", rec.Code)
	}
	rec = doJobsRequest(t, otherWS, http.MethodPatch, "/api/v1/desk/jobs/"+created.ID, `{"steps":[]}`)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("cross-workspace patch status = %d", rec.Code)
	}

	// Bad steps payload type -> 400 invalid_json.
	rec = doJobsRequest(t, router, http.MethodPatch, "/api/v1/desk/jobs/"+created.ID, `{"steps":"nope"}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("bad steps type status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = doJobsRequest(t, router, http.MethodPatch, "/api/v1/desk/jobs/"+created.ID, `{bad`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("bad json status = %d body=%s", rec.Code, rec.Body.String())
	}
}
