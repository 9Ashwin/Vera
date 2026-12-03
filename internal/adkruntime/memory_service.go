package adkruntime

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/adk/v2/memory"
	"google.golang.org/adk/v2/session"
	"google.golang.org/genai"

	"github.com/9Ashwin/vera/internal/db/sqlc"
)

const (
	defaultMemoryMaxSearchResults = 10
	memoryCandidateScanLimit      = 250
)

// PGMemoryService is a native pgx/sqlc PostgreSQL implementation of ADK's memory.Service
// and memory.EventAdder interfaces.
type PGMemoryService struct {
	pool             *pgxpool.Pool
	queries          *sqlc.Queries
	maxSearchResults int
}

var (
	_ memory.Service    = (*PGMemoryService)(nil)
	_ memory.EventAdder = (*PGMemoryService)(nil)
)

// NewPGMemoryService creates a PostgreSQL-backed ADK memory.Service.
func NewPGMemoryService(pool *pgxpool.Pool) *PGMemoryService {
	return &PGMemoryService{
		pool:             pool,
		queries:          sqlc.New(pool),
		maxSearchResults: defaultMemoryMaxSearchResults,
	}
}

// AddSessionToMemory ingests all non-empty text events from a session into adk_memories,
// deduplicating by event ID.
func (s *PGMemoryService) AddSessionToMemory(ctx context.Context, curSession session.Session) error {
	if curSession == nil {
		return errors.New("memory: session must not be nil")
	}
	if curSession.Events() == nil {
		return nil
	}
	events := make([]*session.Event, 0, curSession.Events().Len())
	for ev := range curSession.Events().All() {
		events = append(events, ev)
	}
	return s.ingestEvents(ctx, curSession.AppName(), curSession.UserID(), curSession.ID(), events, nil)
}

// AddEventsToMemory incrementally ingests a slice of session events into adk_memories.
func (s *PGMemoryService) AddEventsToMemory(ctx context.Context, req *memory.AddEventsRequest) error {
	if req == nil {
		return errors.New("memory: AddEventsRequest must not be nil")
	}
	return s.ingestEvents(ctx, req.AppName, req.UserID, req.SessionID, req.Events, req.CustomMetadata)
}

func (s *PGMemoryService) ingestEvents(
	ctx context.Context,
	appName, userID, sessionID string,
	events []*session.Event,
	extraMeta map[string]any,
) error {
	for _, ev := range events {
		text, visibleContent, ok := extractIndexableEventContent(ev)
		if !ok {
			continue
		}

		contentJSON, err := json.Marshal(visibleContent)
		if err != nil {
			return fmt.Errorf("adkruntime: marshal memory content: %w", err)
		}

		mergedMeta := make(map[string]any, len(extraMeta)+len(ev.CustomMetadata))
		maps.Copy(mergedMeta, extraMeta)
		maps.Copy(mergedMeta, ev.CustomMetadata)
		metaJSON, err := marshalStateMap(mergedMeta)
		if err != nil {
			return fmt.Errorf("adkruntime: marshal memory metadata: %w", err)
		}

		ts := ev.Timestamp
		if ts.IsZero() {
			ts = time.Now().UTC()
		}
		tsPG := pgtype.Timestamptz{Time: ts.UTC().Truncate(time.Microsecond), Valid: true}

		if ev.ID != "" {
			if _, err := s.queries.UpsertADKMemoryByEvent(ctx, sqlc.UpsertADKMemoryByEventParams{
				AppName:        appName,
				UserID:         userID,
				SessionID:      sessionID,
				Author:         ev.Author,
				EventTimestamp: tsPG,
				ContentText:    text,
				ContentJson:    contentJSON,
				EventID:        ev.ID,
				CustomMetadata: metaJSON,
			}); err != nil {
				return fmt.Errorf("adkruntime: upsert memory event %q: %w", ev.ID, err)
			}
			continue
		}

		if _, err := s.queries.InsertADKMemory(ctx, sqlc.InsertADKMemoryParams{
			AppName:        appName,
			UserID:         userID,
			SessionID:      sessionID,
			Author:         ev.Author,
			EventTimestamp: tsPG,
			ContentText:    text,
			ContentJson:    contentJSON,
			EventID:        "",
			CustomMetadata: metaJSON,
		}); err != nil {
			return fmt.Errorf("adkruntime: insert memory event: %w", err)
		}
	}
	return nil
}

// SearchMemory searches user-scoped memories and ranks results by distinct query token matches
// with recency tie-breaking.
func (s *PGMemoryService) SearchMemory(ctx context.Context, req *memory.SearchRequest) (*memory.SearchResponse, error) {
	if req == nil {
		return nil, errors.New("memory: SearchRequest must not be nil")
	}

	tokens := tokenizeMemoryText(req.Query)
	if len(tokens) == 0 {
		return &memory.SearchResponse{}, nil
	}

	candidatesByID := make(map[int64]sqlc.AdkMemory)

	// First try direct substring query in PG for fast exact/phrase hits.
	trimmedQuery := strings.TrimSpace(req.Query)
	if trimmedQuery != "" {
		directRows, err := s.queries.SearchADKMemories(ctx, sqlc.SearchADKMemoriesParams{
			AppName: req.AppName,
			UserID:  req.UserID,
			Limit:   int32(max(s.maxSearchResults*4, 40)),
			Query:   trimmedQuery,
		})
		if err != nil {
			return nil, fmt.Errorf("adkruntime: search memories: %w", err)
		}
		for _, row := range directRows {
			candidatesByID[row.ID] = row
		}
	}

	// Also scan recent user memories so multi-word or out-of-order token queries rank accurately.
	recentRows, err := s.queries.ListADKMemoriesByUser(ctx, sqlc.ListADKMemoriesByUserParams{
		AppName: req.AppName,
		UserID:  req.UserID,
		Limit:   memoryCandidateScanLimit,
	})
	if err != nil {
		return nil, fmt.Errorf("adkruntime: list user memories: %w", err)
	}
	for _, row := range recentRows {
		candidatesByID[row.ID] = row
	}

	type scoredEntry struct {
		score int
		rowID int64
		entry memory.Entry
	}

	scored := make([]scoredEntry, 0, len(candidatesByID))
	for _, row := range candidatesByID {
		score := scoreMemoryMatch(row.ContentText, tokens)
		if score <= 0 {
			continue
		}
		entry, decErr := decodeMemoryEntry(row)
		if decErr != nil {
			return nil, decErr
		}
		scored = append(scored, scoredEntry{
			score: score,
			rowID: row.ID,
			entry: entry,
		})
	}

	slices.SortStableFunc(scored, func(a, b scoredEntry) int {
		return cmp.Or(
			cmp.Compare(b.score, a.score),
			b.entry.Timestamp.Compare(a.entry.Timestamp),
			cmp.Compare(b.rowID, a.rowID),
		)
	})

	limit := min(len(scored), s.maxSearchResults)
	out := make([]memory.Entry, 0, limit)
	for _, item := range scored[:limit] {
		out = append(out, item.entry)
	}
	return &memory.SearchResponse{Memories: out}, nil
}

func extractIndexableEventContent(ev *session.Event) (string, *genai.Content, bool) {
	if ev == nil || ev.Content == nil || len(ev.Content.Parts) == 0 {
		return "", nil, false
	}

	var texts []string
	var visibleParts []*genai.Part
	for _, part := range ev.Content.Parts {
		if part == nil || part.Thought {
			continue
		}
		visibleParts = append(visibleParts, part)
		if trimmed := strings.TrimSpace(part.Text); trimmed != "" {
			texts = append(texts, trimmed)
		}
	}
	if len(texts) == 0 {
		return "", nil, false
	}

	contentCopy := *ev.Content
	contentCopy.Parts = visibleParts
	return strings.Join(texts, "\n"), &contentCopy, true
}

func decodeMemoryEntry(row sqlc.AdkMemory) (memory.Entry, error) {
	var content *genai.Content
	if len(row.ContentJson) > 0 {
		var c genai.Content
		if err := json.Unmarshal(row.ContentJson, &c); err == nil {
			content = &c
		}
	}
	if content == nil {
		content = genai.NewContentFromText(row.ContentText, genai.RoleUser)
	}

	var customMeta map[string]any
	if len(row.CustomMetadata) > 0 {
		decoded, err := unmarshalStateMap(row.CustomMetadata)
		if err != nil {
			return memory.Entry{}, fmt.Errorf("adkruntime: decode memory metadata: %w", err)
		}
		if len(decoded) > 0 {
			customMeta = decoded
		}
	}

	id := cmp.Or(row.EventID, strconv.FormatInt(row.ID, 10))
	return memory.Entry{
		ID:             id,
		Content:        content,
		Author:         row.Author,
		Timestamp:      row.EventTimestamp.Time.UTC(),
		CustomMetadata: customMeta,
	}, nil
}

// tokenizeMemoryText splits text into normalized searchable tokens, separating mixed ASCII/Latin
// runs from CJK runs so mixed queries like "订单ORD-1001退款" match both "订单", "ord-1001", and "退款".
func tokenizeMemoryText(text string) []string {
	seen := make(map[string]struct{})
	var out []string
	add := func(tok string) {
		tok = strings.ToLower(strings.TrimSpace(tok))
		if tok == "" {
			return
		}
		if _, exists := seen[tok]; exists {
			return
		}
		seen[tok] = struct{}{}
		out = append(out, tok)
	}

	words := strings.FieldsFunc(text, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsNumber(r) && r != '_' && r != '-'
	})
	for _, w := range words {
		add(w)
		// Split mixed Latin/non-Latin tokens into script runs.
		if hasNonASCII(w) {
			start := 0
			prevASCII := false
			for i, r := range w {
				currASCII := r <= unicode.MaxASCII
				if i > 0 && currASCII != prevASCII {
					add(w[start:i])
					start = i
				}
				prevASCII = currASCII
			}
			add(w[start:])
		}
	}
	return out
}

func scoreMemoryMatch(contentText string, queryTokens []string) int {
	lowerText := strings.ToLower(contentText)
	docTokenSet := make(map[string]struct{})
	for _, tok := range tokenizeMemoryText(contentText) {
		docTokenSet[tok] = struct{}{}
	}

	score := 0
	for _, q := range queryTokens {
		if _, exact := docTokenSet[q]; exact {
			score += 2
			continue
		}
		if hasNonASCII(q) && strings.Contains(lowerText, q) {
			score++
		} else if len(q) >= 3 && strings.Contains(lowerText, q) {
			score++
		}
	}
	return score
}

func hasNonASCII(s string) bool {
	return strings.IndexFunc(s, func(r rune) bool { return r > unicode.MaxASCII }) >= 0
}
