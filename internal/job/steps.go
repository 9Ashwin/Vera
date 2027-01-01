package job

import (
	"fmt"
	"strings"
	"time"
)

const (
	maxStepsPerJob      = 20
	maxStepDetailRunes  = 500
	defaultStepKeyStart = 1
)

type stepLogEntry struct {
	kind    string
	message string
}

// normalizeSteps validates and canonicalizes checkpoint steps without touching
// UpdatedAt; callers stamp timestamps according to create/update semantics.
func normalizeSteps(input []JobStep) ([]JobStep, error) {
	if len(input) > maxStepsPerJob {
		return nil, fmt.Errorf("%w: at most %d steps are allowed", ErrInvalidConfig, maxStepsPerJob)
	}
	if len(input) == 0 {
		if input == nil {
			return nil, nil
		}
		return []JobStep{}, nil
	}
	out := make([]JobStep, 0, len(input))
	seen := make(map[string]bool, len(input))
	nextAuto := defaultStepKeyStart
	for i, raw := range input {
		label := strings.TrimSpace(raw.Label)
		if label == "" {
			return nil, fmt.Errorf("%w: step %d label is required", ErrInvalidConfig, i+1)
		}
		key := strings.TrimSpace(raw.Key)
		if key == "" {
			for {
				candidate := fmt.Sprintf("step-%d", nextAuto)
				nextAuto++
				if !seen[candidate] {
					key = candidate
					break
				}
			}
		}
		if seen[key] {
			return nil, fmt.Errorf("%w: duplicate step key %q", ErrInvalidConfig, key)
		}
		seen[key] = true

		status := StepStatus(strings.TrimSpace(string(raw.Status)))
		if status == "" {
			status = StepPending
		}
		if !status.Valid() {
			return nil, fmt.Errorf("%w: invalid step status %q", ErrInvalidConfig, raw.Status)
		}
		out = append(out, JobStep{
			Key:    key,
			Label:  label,
			Status: status,
			Detail: truncateRunes(strings.TrimSpace(raw.Detail), maxStepDetailRunes),
		})
	}
	return out, nil
}

// Valid reports whether s is a recognized step status.
func (s StepStatus) Valid() bool {
	switch s {
	case StepPending, StepInProgress, StepDone, StepFailed, StepSkipped:
		return true
	default:
		return false
	}
}

// applyStepUpdate merges normalized steps into existing state. Only added steps
// and steps whose status or detail changed get a fresh UpdatedAt; unchanged
// steps keep their previous timestamp. It returns step log entries and whether
// anything changed.
func applyStepUpdate(existing, next []JobStep, now time.Time) ([]JobStep, []stepLogEntry, bool) {
	oldByKey := make(map[string]JobStep, len(existing))
	for _, s := range existing {
		oldByKey[s.Key] = s
	}
	seenNew := make(map[string]bool, len(next))
	result := make([]JobStep, 0, len(next))
	var logs []stepLogEntry
	changed := false

	for _, s := range next {
		seenNew[s.Key] = true
		old, ok := oldByKey[s.Key]
		if !ok {
			stamp := now
			s.UpdatedAt = &stamp
			changed = true
			logs = append(logs, stepLogEntry{
				kind:    "step",
				message: fmt.Sprintf("step added: %s (%s)", s.Key, s.Status),
			})
			result = append(result, s)
			continue
		}
		statusChanged := old.Status != s.Status
		detailChanged := old.Detail != s.Detail
		labelChanged := old.Label != s.Label
		if statusChanged || detailChanged {
			stamp := now
			s.UpdatedAt = &stamp
			changed = true
			switch {
			case statusChanged:
				logs = append(logs, stepLogEntry{
					kind:    "step",
					message: fmt.Sprintf("step %s: %s -> %s", s.Key, old.Status, s.Status),
				})
			default:
				logs = append(logs, stepLogEntry{
					kind:    "step",
					message: fmt.Sprintf("step %s: detail updated", s.Key),
				})
			}
		} else {
			s.UpdatedAt = cloneTimePtr(old.UpdatedAt)
			if labelChanged {
				changed = true
				logs = append(logs, stepLogEntry{
					kind:    "step",
					message: fmt.Sprintf("step updated: %s", s.Key),
				})
			}
		}
		result = append(result, s)
	}
	for _, old := range existing {
		if seenNew[old.Key] {
			continue
		}
		changed = true
		logs = append(logs, stepLogEntry{
			kind:    "step",
			message: fmt.Sprintf("step removed: %s", old.Key),
		})
	}
	if !changed {
		return existing, nil, false
	}
	return result, logs, true
}

func truncateRunes(s string, max int) string {
	if max <= 0 {
		return ""
	}
	runes := []rune(s)
	if len(runes) <= max {
		return s
	}
	return string(runes[:max])
}

func cloneTimePtr(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	return new(*t)
}
