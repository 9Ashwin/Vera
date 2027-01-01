package handlers

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/9Ashwin/vera/internal/apperror"
	"github.com/9Ashwin/vera/internal/auth"
	"github.com/9Ashwin/vera/internal/job"
	"github.com/go-chi/chi/v5"
)

// JobHandler exposes Desk asynchronous job management over the job engine.
type JobHandler struct {
	engine *job.Engine
}

// NewJobHandler constructs a JobHandler backed by engine.
func NewJobHandler(engine *job.Engine) *JobHandler {
	return &JobHandler{engine: engine}
}

func (h *JobHandler) workspaceJob(r *http.Request, id string) (job.Job, error) {
	p, _ := auth.PrincipalFromContext(r.Context())
	j, err := h.engine.Get(r.Context(), strings.TrimSpace(id))
	if err != nil {
		if errors.Is(err, job.ErrNotFound) {
			return job.Job{}, apperror.NotFound("job_not_found", "job not found")
		}
		return job.Job{}, apperror.Internal("load job", err)
	}
	if j.WorkspaceID != p.WorkspaceID.String() {
		return job.Job{}, apperror.NotFound("job_not_found", "job not found")
	}
	return j, nil
}

func mapJobError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, job.ErrNotFound):
		return apperror.NotFound("job_not_found", "job not found")
	case errors.Is(err, job.ErrInvalidConfig):
		return apperror.BadRequest("invalid_job_config", err.Error())
	case errors.Is(err, job.ErrInvalidTransition):
		return apperror.Conflict("invalid_job_transition", err.Error())
	case errors.Is(err, job.ErrRevisionConflict):
		return apperror.Conflict("job_revision_conflict", "job was modified concurrently; reload and retry")
	default:
		return apperror.Internal("job operation failed", err)
	}
}

// ListJobs returns the workspace's asynchronous jobs.
func (h *JobHandler) ListJobs(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	jobs, err := h.engine.List(r.Context(), p.WorkspaceID.String())
	if err != nil {
		apperror.WriteHTTP(w, mapJobError(err))
		return
	}
	if jobs == nil {
		jobs = []job.Job{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"jobs": jobs})
}

// CreateJob creates a new workspace asynchronous job.
func (h *JobHandler) CreateJob(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	var req job.CreateRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_json", "invalid request body"))
		return
	}
	req.WorkspaceID = p.WorkspaceID.String()
	created, err := h.engine.Create(r.Context(), req)
	if err != nil {
		apperror.WriteHTTP(w, mapJobError(err))
		return
	}
	writeJSON(w, http.StatusCreated, created)
}

// GetJob returns one workspace job.
func (h *JobHandler) GetJob(w http.ResponseWriter, r *http.Request) {
	j, err := h.workspaceJob(r, chi.URLParam(r, "id"))
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, j)
}

// ActJob applies a lifecycle action to a workspace job.
func (h *JobHandler) ActJob(w http.ResponseWriter, r *http.Request) {
	if _, err := h.workspaceJob(r, chi.URLParam(r, "id")); err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	var req struct {
		Action string `json:"action"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_json", "invalid request body"))
		return
	}
	res, err := h.engine.PerformAction(r.Context(), chi.URLParam(r, "id"), job.Action(strings.TrimSpace(req.Action)))
	if err != nil {
		apperror.WriteHTTP(w, mapJobError(err))
		return
	}
	writeJSON(w, http.StatusOK, res)
}
