package assistant

import (
	"context"
	"errors"
	"fmt"
	"iter"
	"log/slog"
	"net"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/9Ashwin/vera/internal/adkruntime"
	"google.golang.org/adk/v2/model"
)

// retryingADKModel wraps an ADK model.LLM with single-attempt transient retry for HTTP 429 / timeouts
// before any output is streamed, while letting 5xx fail fast for ResilientRouter/Engine fallback.
type retryingADKModel struct {
	inner       model.LLM
	baseDelay   time.Duration
	hasFallback bool
	runID       string
}

func (m *retryingADKModel) Name() string {
	return m.inner.Name()
}

func (m *retryingADKModel) Capabilities() model.Capabilities {
	return m.inner.Capabilities()
}

func (m *retryingADKModel) GenerateContent(ctx context.Context, req *model.LLMRequest, stream bool) iter.Seq2[*model.LLMResponse, error] {
	return func(yield func(*model.LLMResponse, error) bool) {
		for attempt := 0; ; attempt++ {
			emittedAny := false
			var stepErr error
			for resp, err := range m.inner.GenerateContent(ctx, req, stream) {
				if err != nil {
					stepErr = err
					break
				}
				emittedAny = true
				if !yield(resp, nil) {
					return
				}
			}
			if stepErr == nil {
				return
			}
			if attempt < maxStepRetryAttempts && !emittedAny {
				if delay, ok := classifyTransientModelError(ctx, stepErr, m.baseDelay, m.hasFallback); ok {
					slog.WarnContext(ctx, "assistant model call failed transiently, retrying",
						"run_id", m.runID, "attempt", attempt+1, "model", m.inner.Name(), "delay_ms", delay.Milliseconds(), "error", stepErr)
					if sleepErr := sleepWithContext(ctx, delay); sleepErr != nil {
						yield(nil, sleepErr)
						return
					}
					continue
				}
			}
			yield(nil, stepErr)
			return
		}
	}
}

func classifyTransientModelError(ctx context.Context, err error, baseDelay time.Duration, hasFallback bool) (time.Duration, bool) {
	if err == nil || errors.Is(err, context.Canceled) || (ctx != nil && errors.Is(ctx.Err(), context.Canceled)) {
		return 0, false
	}
	if statusCode, ok := adkruntime.ExtractHTTPStatusCode(err); ok {
		switch {
		case statusCode == http.StatusUnauthorized || statusCode == http.StatusForbidden || statusCode == http.StatusBadRequest:
			return 0, false
		case statusCode == http.StatusTooManyRequests:
			return min(baseDelay, maxRetryAfterCap), true
		case statusCode >= 500 && statusCode <= 599:
			// When a fallback model is configured, fail over immediately on 5xx instead of waiting on a degraded primary.
			if hasFallback {
				return 0, false
			}
			return min(baseDelay, maxRetryAfterCap), true
		default:
			return 0, false
		}
	}
	if netErr, ok := errors.AsType[net.Error](err); ok && netErr.Timeout() {
		return min(baseDelay, maxRetryAfterCap), true
	}
	msg := strings.ToLower(err.Error())
	if strings.Contains(msg, "429") || strings.Contains(msg, "rate limit") || strings.Contains(msg, "too many requests") {
		return min(baseDelay, maxRetryAfterCap), true
	}
	if !hasFallback && (strings.Contains(msg, "503") || strings.Contains(msg, "502") || strings.Contains(msg, "500") || strings.Contains(msg, "overloaded")) {
		return min(baseDelay, maxRetryAfterCap), true
	}
	return 0, false
}

func isFailoverEligible(ctx context.Context, err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, ErrEmptyModelResponse) {
		return true
	}
	if statusCode, ok := adkruntime.ExtractHTTPStatusCode(err); ok {
		if statusCode == http.StatusUnauthorized || statusCode == http.StatusForbidden || statusCode == http.StatusBadRequest {
			return false
		}
	}
	return adkruntime.IsTransientModelError(ctx, err)
}

func sleepWithContext(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func decodeOrderIDState(raw any) []string {
	switch v := raw.(type) {
	case []string:
		return slices.Clone(v)
	case []any:
		out := make([]string, 0, len(v))
		for _, item := range v {
			if s := strings.TrimSpace(fmt.Sprint(item)); s != "" && s != "<nil>" {
				out = append(out, s)
			}
		}
		return out
	default:
		return nil
	}
}

func extractVerifiedOrderIDs(toolName string, result map[string]any) []string {
	if hasErr, _ := result["error"].(string); strings.TrimSpace(hasErr) != "" {
		return nil
	}
	var out []string
	switch toolName {
	case "query_order":
		if found, ok := result["found"].(bool); ok && !found {
			return nil
		}
		if oid, _ := result["order_id"].(string); strings.TrimSpace(oid) != "" {
			out = append(out, strings.TrimSpace(oid))
		} else if ord, ok := result["order"].(map[string]any); ok {
			if oid, _ := ord["order_id"].(string); strings.TrimSpace(oid) != "" {
				out = append(out, strings.TrimSpace(oid))
			}
		}
	case "query_shipping":
		if oid, _ := result["order_id"].(string); strings.TrimSpace(oid) != "" {
			out = append(out, strings.TrimSpace(oid))
		}
	case "list_buyer_orders":
		if rawOrders, ok := result["orders"].([]any); ok {
			for _, item := range rawOrders {
				if ord, ok := item.(map[string]any); ok {
					if oid, _ := ord["order_id"].(string); strings.TrimSpace(oid) != "" {
						out = append(out, strings.TrimSpace(oid))
					}
				}
			}
		}
	}
	return out
}

func mergeRecentOrderIDs(existing, added []string, maxKeep int) []string {
	merged := make([]string, 0, len(existing)+len(added))
	seen := make(map[string]bool, len(existing)+len(added))
	for _, id := range append(slices.Clone(existing), added...) {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		merged = append(merged, id)
	}
	if maxKeep > 0 && len(merged) > maxKeep {
		merged = merged[len(merged)-maxKeep:]
	}
	return merged
}

func (e *Engine) resolveTurnTools(input RunInput) []Tool {
	rawTools := append(slices.Clone(e.baseTools), input.Tools...)
	if len(input.AllowedTools) == 0 {
		return rawTools
	}
	allowSet := make(map[string]bool, len(input.AllowedTools))
	for _, name := range input.AllowedTools {
		allowSet[strings.TrimSpace(name)] = true
	}
	filtered := make([]Tool, 0, len(rawTools))
	for _, t := range rawTools {
		if allowSet[t.Name()] {
			filtered = append(filtered, t)
		}
	}
	return filtered
}
