package job

import (
	"context"
	"maps"
	"slices"
	"sync"
)

// Store persists asynchronous job state.
type Store interface {
	Create(ctx context.Context, j Job) (Job, error)
	Get(ctx context.Context, id string) (Job, error)
	List(ctx context.Context, workspaceID string) ([]Job, error)
	// Update must compare and advance Revision atomically.
	Update(ctx context.Context, j Job) (Job, error)
}

// MemoryStore is a concurrency-safe in-memory Store implementation for tests and local runs.
type MemoryStore struct {
	mu   sync.RWMutex
	jobs map[string]Job
}

// NewMemoryStore creates an empty MemoryStore.
func NewMemoryStore() *MemoryStore {
	return &MemoryStore{jobs: make(map[string]Job)}
}

func cloneJob(j Job) Job {
	cp := j
	if j.Payload != nil {
		cp.Payload = maps.Clone(j.Payload)
	}
	if j.Logs != nil {
		cp.Logs = slices.Clone(j.Logs)
	}
	if j.Steps != nil {
		cp.Steps = make([]JobStep, len(j.Steps))
		for i, s := range j.Steps {
			cp.Steps[i] = s
			cp.Steps[i].UpdatedAt = cloneTimePtr(s.UpdatedAt)
		}
	}
	if j.Deadline != nil {
		cp.Deadline = new(*j.Deadline)
	}
	if j.LastScanAt != nil {
		cp.LastScanAt = new(*j.LastScanAt)
	}
	if j.NextScanAt != nil {
		cp.NextScanAt = new(*j.NextScanAt)
	}
	return cp
}

// Create stores a new job.
func (s *MemoryStore) Create(_ context.Context, j Job) (Job, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	cp := cloneJob(j)
	s.jobs[cp.ID] = cp
	return cloneJob(cp), nil
}

// Get fetches a job by ID.
func (s *MemoryStore) Get(_ context.Context, id string) (Job, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	j, ok := s.jobs[id]
	if !ok {
		return Job{}, ErrNotFound
	}
	return cloneJob(j), nil
}

// List returns jobs (optionally filtered by workspaceID) sorted by UpdatedAt DESC.
func (s *MemoryStore) List(_ context.Context, workspaceID string) ([]Job, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]Job, 0, len(s.jobs))
	for _, j := range s.jobs {
		if workspaceID != "" && j.WorkspaceID != workspaceID {
			continue
		}
		out = append(out, cloneJob(j))
	}
	slices.SortFunc(out, func(a, b Job) int {
		if a.UpdatedAt.After(b.UpdatedAt) {
			return -1
		}
		if a.UpdatedAt.Before(b.UpdatedAt) {
			return 1
		}
		return 0
	})
	return out, nil
}

// Update commits only the revision the caller read, then advances it atomically.
func (s *MemoryStore) Update(_ context.Context, j Job) (Job, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	current, ok := s.jobs[j.ID]
	if !ok {
		return Job{}, ErrNotFound
	}
	if current.Revision != j.Revision {
		return Job{}, ErrRevisionConflict
	}
	j.Revision++
	cp := cloneJob(j)
	s.jobs[cp.ID] = cp
	return cloneJob(cp), nil
}
