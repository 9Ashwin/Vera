package memory

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/9Ashwin/vera/internal/adkruntime"
	"github.com/9Ashwin/vera/internal/db/sqlc"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

const (
	extractBatchMessages = 40
	extractMaxOpsPerRun  = 8
	extractMaxLineRunes  = 500
	extractLLMTimeout    = 15 * time.Second
)

var (
	emailRe        = regexp.MustCompile(`[A-Za-z0-9._%+\-]+@[A-Za-z0-9.\-]+\.[A-Za-z]{2,}`)
	phoneRe        = regexp.MustCompile(`1[3-9]\d{9}`)
	taxRe          = regexp.MustCompile(`[0-9A-Z]{15,20}`)
	orderIDTokenRe = regexp.MustCompile(`(?i)\b(?:ORD|GLB)-[A-Z0-9-]+\b`)
)

// OnConversationResolved flushes any pending debounced extraction job for convID so short
// conversations distill durable memories immediately upon resolution instead of waiting 60s.
func (s *Service) OnConversationResolved(ctx context.Context, workspaceID, convID uuid.UUID) {
	if s == nil || s.queries == nil || workspaceID == uuid.Nil || convID == uuid.Nil {
		return
	}
	wsCfg := s.workspaceConfig(ctx, workspaceID)
	if wsCfg.Mode != ModeAuto {
		return
	}
	conv, err := s.queries.GetConversationByID(ctx, sqlc.GetConversationByIDParams{
		ID:          pgtype.UUID{Bytes: convID, Valid: true},
		WorkspaceID: pgtype.UUID{Bytes: workspaceID, Valid: true},
	})
	if err != nil || !conv.VisitorID.Valid {
		return
	}
	visID := uuid.UUID(conv.VisitorID.Bytes)
	visEnabled, gen := s.visitorState(ctx, workspaceID, visID)
	if !visEnabled {
		return
	}
	if flusher, ok := s.queries.(memoryJobFlusher); ok {
		_ = flusher.FlushMemoryExtractionJob(ctx, sqlc.FlushMemoryExtractionJobParams{
			ConversationID: pgtype.UUID{Bytes: convID, Valid: true},
			WorkspaceID:    pgtype.UUID{Bytes: workspaceID, Valid: true},
			VisitorID:      pgtype.UUID{Bytes: visID, Valid: true},
			Generation:     gen,
		})
	} else {
		_ = s.queries.EnqueueMemoryExtractionJob(ctx, sqlc.EnqueueMemoryExtractionJobParams{
			ConversationID: pgtype.UUID{Bytes: convID, Valid: true},
			WorkspaceID:    pgtype.UUID{Bytes: workspaceID, Valid: true},
			VisitorID:      pgtype.UUID{Bytes: visID, Valid: true},
			Generation:     gen,
			Column5:        0,
		})
	}
	_, _ = s.ProcessDueExtractions(ctx, 5)
}

// OnVisitorMessage runs immediate bilingual rule capture (for instant invoice/logistics/risk facts)
// and, when workspace memory_mode == "auto", enqueues a debounced LLM distillation job on convID.
func (s *Service) OnVisitorMessage(
	ctx context.Context,
	workspaceID, convID, visitorID uuid.UUID,
	text string,
	agentMemoryEnabled bool,
) {
	if s == nil || workspaceID == uuid.Nil || visitorID == uuid.Nil || !agentMemoryEnabled {
		return
	}
	wsCfg := s.workspaceConfig(ctx, workspaceID)
	if wsCfg.Mode == ModeOff {
		return
	}
	visEnabled, gen := s.visitorState(ctx, workspaceID, visitorID)
	if !visEnabled {
		return
	}

	s.ExtractAndSave(ctx, workspaceID, visitorID, text)

	if wsCfg.Mode == ModeAuto && convID != uuid.Nil {
		_ = s.queries.EnqueueMemoryExtractionJob(ctx, sqlc.EnqueueMemoryExtractionJobParams{
			ConversationID: pgtype.UUID{Bytes: convID, Valid: true},
			WorkspaceID:    pgtype.UUID{Bytes: workspaceID, Valid: true},
			VisitorID:      pgtype.UUID{Bytes: visitorID, Valid: true},
			Generation:     gen,
			Column5:        wsCfg.ExtractDelaySeconds,
		})
	}
}

// ExtractAndSave inspects a single visitor message with fast deterministic bilingual rules:
// durable identifiers/preferences use keyed stable entries, while one-off urgency becomes 7-day ephemeral memory.
func (s *Service) ExtractAndSave(ctx context.Context, workspaceID, visitorID uuid.UUID, text string) {
	text = strings.TrimSpace(text)
	if text == "" || visitorID == uuid.Nil {
		return
	}

	en := adkruntime.IsLikelyEnglish(text)
	lower := strings.ToLower(text)
	isOneOff := strings.Contains(text, "这次") ||
		strings.Contains(text, "本次") ||
		strings.Contains(text, "临时") ||
		strings.Contains(lower, "this time") ||
		strings.Contains(lower, "just this order")

	if email := emailRe.FindString(text); email != "" {
		content := "常用接收邮箱：" + email
		if en {
			content = "Preferred contact/invoice email: " + email
		}
		_, _ = s.AddGoverned(ctx, workspaceID, visitorID, AddMemoryInput{
			Category:  CategoryInvoice,
			Content:   content,
			Source:    "auto",
			MemoryKey: "email",
			Tier:      TierStable,
		})
	}

	if phone := phoneRe.FindString(text); phone != "" {
		content := "联系电话：" + phone
		if en {
			content = "Contact phone: " + phone
		}
		_, _ = s.AddGoverned(ctx, workspaceID, visitorID, AddMemoryInput{
			Category:  CategoryFact,
			Content:   content,
			Source:    "auto",
			MemoryKey: "phone",
			Tier:      TierStable,
		})
	}

	if strings.Contains(text, "抬头") ||
		(strings.Contains(text, "公司") && strings.Contains(text, "发票")) ||
		strings.Contains(lower, "vat invoice") ||
		strings.Contains(lower, "tax id") {
		if tax := taxRe.FindString(text); tax != "" {
			content := "企业税号：" + tax
			if en {
				content = "Company tax ID: " + tax
			}
			_, _ = s.AddGoverned(ctx, workspaceID, visitorID, AddMemoryInput{
				Category:  CategoryInvoice,
				Content:   content,
				Source:    "auto",
				MemoryKey: "tax_id",
				Tier:      TierStable,
			})
		}
		content := "曾要求企业发票抬头（" + truncateRunes(text, 48) + "）"
		if en {
			content = "Invoice preference: " + truncateRunes(text, 64)
		}
		_, _ = s.AddGoverned(ctx, workspaceID, visitorID, AddMemoryInput{
			Category:  CategoryInvoice,
			Content:   content,
			Source:    "auto",
			MemoryKey: "invoice_title",
			Tier:      TierStable,
		})
	}

	if strings.Contains(text, "顺丰") ||
		strings.Contains(text, "不要放驿站") ||
		strings.Contains(text, "送货上门") ||
		strings.Contains(lower, "leave at door") ||
		strings.Contains(lower, "doorstep delivery") ||
		strings.Contains(lower, "preferred carrier") {
		tier := TierStable
		memKey := "shipping_pref"
		if isOneOff {
			tier = TierEphemeral
			memKey = "shipping_temp"
		}
		content := "配送偏好：" + truncateRunes(text, 48)
		if en {
			content = "Delivery preference: " + truncateRunes(text, 64)
		}
		_, _ = s.AddGoverned(ctx, workspaceID, visitorID, AddMemoryInput{
			Category:  CategoryPreference,
			Content:   content,
			Source:    "auto",
			MemoryKey: memKey,
			Tier:      tier,
		})
	}

	if strings.Contains(text, "急用") ||
		strings.Contains(text, "出差") ||
		strings.Contains(text, "投诉") ||
		strings.Contains(text, "12315") ||
		strings.Contains(lower, "urgent") ||
		strings.Contains(lower, "chargeback") ||
		strings.Contains(lower, "dispute") {
		content := "高时效/敏感诉求：" + truncateRunes(text, 48)
		if en {
			content = "Time-sensitive / escalation context: " + truncateRunes(text, 64)
		}
		_, _ = s.AddGoverned(ctx, workspaceID, visitorID, AddMemoryInput{
			Category:  CategoryRisk,
			Content:   content,
			Source:    "auto",
			MemoryKey: "temp_urgency",
			Tier:      TierEphemeral,
			TTL:       defaultEphemeralTT,
		})
	}
}

// StartWorker launches the background debounced LLM memory extraction ticker until ctx is canceled.
func (s *Service) StartWorker(ctx context.Context, interval time.Duration) {
	if s == nil {
		return
	}
	if interval <= 0 {
		interval = 5 * time.Second
	}
	s.workerMu.Lock()
	if s.workerCancel != nil {
		s.workerMu.Unlock()
		return
	}
	wCtx, cancel := context.WithCancel(ctx)
	s.workerCancel = cancel
	s.workerMu.Unlock()

	s.workerWG.Go(func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-wCtx.Done():
				return
			case <-ticker.C:
				_, _ = s.ProcessDueExtractions(wCtx, 10)
			}
		}
	})
}

// StopWorker stops the background worker and waits for in-flight jobs to drain.
func (s *Service) StopWorker() {
	if s == nil {
		return
	}
	s.workerMu.Lock()
	cancel := s.workerCancel
	s.workerCancel = nil
	s.workerMu.Unlock()
	if cancel != nil {
		cancel()
	}
	s.workerWG.Wait()
}

// ProcessDueExtractions claims up to limit due debounced extraction jobs and distills durable
// visitor memories via the configured FastModel LLM, returning the count of processed jobs.
func (s *Service) ProcessDueExtractions(ctx context.Context, limit int32) (int, error) {
	if s == nil {
		return 0, nil
	}
	if limit <= 0 {
		limit = 10
	}
	jobs, err := s.queries.ClaimDueMemoryExtractionJobs(ctx, limit)
	if err != nil {
		return 0, err
	}
	processed := 0
	for _, job := range jobs {
		s.processSingleExtractionJob(ctx, job)
		processed++
	}
	return processed, nil
}

func (s *Service) processSingleExtractionJob(ctx context.Context, job sqlc.VisitorMemoryExtractionJob) {
	wsID := uuid.UUID(job.WorkspaceID.Bytes)
	visID := uuid.UUID(job.VisitorID.Bytes)
	convID := uuid.UUID(job.ConversationID.Bytes)
	watermark := job.LastProcessedMessageAt.Time

	markComplete := func(until time.Time) {
		ts := until
		if ts.IsZero() {
			ts = s.now()
		}
		_ = s.queries.CompleteMemoryExtractionJob(ctx, sqlc.CompleteMemoryExtractionJobParams{
			ConversationID: job.ConversationID,
			Column2:        pgtype.Timestamptz{Time: ts.UTC(), Valid: true},
		})
	}

	wsCfg := s.workspaceConfig(ctx, wsID)
	visEnabled, currentGen := s.visitorState(ctx, wsID, visID)
	if wsCfg.Mode != ModeAuto || !visEnabled || job.Generation != currentGen {
		markComplete(s.now())
		return
	}

	conv, err := s.queries.GetConversationByID(ctx, sqlc.GetConversationByIDParams{
		ID:          job.ConversationID,
		WorkspaceID: job.WorkspaceID,
	})
	if err == nil && conv.ContextClearedAt.Valid && conv.ContextClearedAt.Time.After(watermark) {
		watermark = conv.ContextClearedAt.Time
	}

	msgs, err := s.queries.ListConversationMessagesSince(ctx, sqlc.ListConversationMessagesSinceParams{
		ConversationID: job.ConversationID,
		WorkspaceID:    job.WorkspaceID,
		Column3:        pgtype.Timestamptz{Time: watermark, Valid: true},
		Limit:          extractBatchMessages,
	})
	if err != nil {
		_ = s.queries.FailMemoryExtractionJob(ctx, sqlc.FailMemoryExtractionJobParams{
			ConversationID: job.ConversationID,
			LastError:      truncateRunes(err.Error(), 240),
			Column3:        pgtype.Timestamptz{Time: watermark, Valid: true},
		})
		return
	}
	if len(msgs) == 0 {
		markComplete(watermark)
		return
	}

	latestTS := msgs[len(msgs)-1].CreatedAt.Time
	var dialogueLines []string
	var combinedVisitorQuery strings.Builder
	hasVisitorTurn := false
	for _, m := range msgs {
		if adkruntime.IsInternalNoteMeta(m.Metadata) || adkruntime.IsContextClearBarrierMeta(m.Metadata) {
			continue
		}
		content := strings.TrimSpace(m.Content)
		if content == "" {
			continue
		}
		switch m.Role {
		case "visitor":
			hasVisitorTurn = true
			combinedVisitorQuery.WriteString(content)
			combinedVisitorQuery.WriteByte(' ')
			dialogueLines = append(dialogueLines, "Customer: "+truncateRunes(content, extractMaxLineRunes))
		case "operator":
			dialogueLines = append(dialogueLines, "Operator: "+truncateRunes(content, extractMaxLineRunes))
		case "assistant":
			dialogueLines = append(dialogueLines, "Assistant: "+truncateRunes(content, extractMaxLineRunes))
		}
	}
	if !hasVisitorTurn || len(dialogueLines) == 0 {
		markComplete(latestTS)
		return
	}

	if s.router == nil || s.router.FastModel() == nil {
		markComplete(latestTS)
		return
	}

	existingActive, _ := s.listActiveRows(ctx, wsID, visID)
	relevantExisting := s.rankHybridCandidates(
		ctx, wsID, visID, existingActive, combinedVisitorQuery.String(),
		15, 2400, wsCfg.VectorRecall, true,
	)

	ops, callErr := s.distillWithFastLLM(ctx, dialogueLines, relevantExisting, wsCfg.Instructions)
	if callErr != nil {
		if s.logger != nil {
			s.logger.WarnContext(ctx, "memory distillation llm failed",
				"conversation_id", convID.String(), "error", callErr)
		}
		_ = s.queries.FailMemoryExtractionJob(ctx, sqlc.FailMemoryExtractionJobParams{
			ConversationID: job.ConversationID,
			LastError:      truncateRunes(callErr.Error(), 240),
			Column3:        pgtype.Timestamptz{Time: latestTS, Valid: true},
		})
		return
	}

	s.applyExtractionOperations(ctx, wsID, visID, currentGen, ops, existingActive)
	_ = s.queries.TouchVisitorMemoryExtractedAt(ctx, sqlc.TouchVisitorMemoryExtractedAtParams{
		WorkspaceID: job.WorkspaceID,
		VisitorID:   job.VisitorID,
	})
	markComplete(latestTS)
}

type extractionOperation struct {
	Action    string `json:"action"`    // add | update | supersede | noop
	TargetID  string `json:"target_id"` // optional existing ID when action == update | supersede
	Category  string `json:"category"`  // profile | preference | fact | invoice | risk
	Tier      string `json:"tier"`      // stable | ephemeral
	MemoryKey string `json:"memory_key"`
	Content   string `json:"content"`
	Certainty string `json:"certainty"` // stated | inferred
}

type extractionResponse struct {
	Operations []extractionOperation `json:"operations"`
}

func (s *Service) distillWithFastLLM(
	ctx context.Context,
	dialogueLines []string,
	existing []memoryRow,
	customInstructions string,
) ([]extractionOperation, error) {
	llm := s.router.FastModel()
	if llm == nil {
		return nil, nil
	}

	var sys strings.Builder
	sys.WriteString(`You are a customer-support memory curator. Extract ONLY durable, cross-session customer traits, preferences, invoice details, profile facts, or ongoing risks useful in FUTURE separate orders/conversations.
Rules:
1. Return ONLY valid JSON (no markdown fences): {"operations":[{"action":"add|update|supersede|noop","target_id":"optional-existing-id","category":"profile|preference|fact|invoice|risk","tier":"stable|ephemeral","memory_key":"short_snake_key_or_empty","content":"concise single sentence in the customer's language","certainty":"stated|inferred"}]}
2. STRICTLY ignore or emit NO operations for: one-off/single-order instructions ("这单改发京东", "本次请写贺卡", "just this order", "only for ORD-..."), greetings, chitchat, bare order/tracking IDs without standing preference, or credentials/passwords.
3. Reserve "tier":"stable" strictly for standing preferences explicitly meant across future orders; use "tier":"ephemeral" only for short-lived 7-day incident urgency, never promoting single-order requests to "stable".
4. Mark explicit customer statements as "certainty":"stated", and cautious hypotheses from context as "certainty":"inferred".
5. When a new statement updates or contradicts an existing memory, prefer reusing its memory_key with "action":"supersede" (or "update") and target_id.
6. Output at most 8 operations; emit {"operations":[]} if nothing durable is worth storing.`)
	if trimmed := strings.TrimSpace(customInstructions); trimmed != "" {
		sys.WriteString("\n\nWorkspace Extraction Policy:\n")
		sys.WriteString(trimmed)
	}

	var userPrompt strings.Builder
	if len(existing) > 0 {
		userPrompt.WriteString("## Existing Customer Memories (Top Relevant)\n")
		for _, m := range existing {
			fmt.Fprintf(&userPrompt, "- id=%s key=%s category=%s tier=%s source=%s: %s\n",
				uuid.UUID(m.ID.Bytes).String(), cmp.Or(m.MemoryKey, "-"), m.Category, m.Tier, m.Source, m.Content)
		}
		userPrompt.WriteString("\n")
	}
	userPrompt.WriteString("## New Conversation Turns\n")
	for _, line := range dialogueLines {
		userPrompt.WriteString(line)
		userPrompt.WriteByte('\n')
	}

	ag, err := adkruntime.NewSingleTurnAgent(
		"vera_memory_extractor",
		"Distills governed cross-session customer support memories from conversation turns.",
		llm,
		sys.String(),
		true,
	)
	if err != nil {
		return nil, err
	}

	callCtx, cancel := context.WithTimeout(ctx, extractLLMTimeout)
	defer cancel()
	rawText, _, err := adkruntime.RunSingleTurnAgent(callCtx, ag, userPrompt.String())
	if err != nil {
		return nil, err
	}

	cleanedJSON := extractJSONBlock(rawText)
	if cleanedJSON == "" {
		return nil, nil
	}
	var parsed extractionResponse
	if err := json.Unmarshal([]byte(cleanedJSON), &parsed); err != nil {
		return nil, fmt.Errorf("parse extraction json: %w", err)
	}
	if len(parsed.Operations) > extractMaxOpsPerRun {
		return parsed.Operations[:extractMaxOpsPerRun], nil
	}
	return parsed.Operations, nil
}

func (s *Service) applyExtractionOperations(
	ctx context.Context,
	workspaceID, visitorID uuid.UUID,
	expectedGen int32,
	ops []extractionOperation,
	existing []memoryRow,
) {
	byID := make(map[string]memoryRow, len(existing))
	for _, m := range existing {
		if m.ID.Valid {
			byID[uuid.UUID(m.ID.Bytes).String()] = m
		}
	}

	for _, op := range ops {
		action := strings.ToLower(strings.TrimSpace(op.Action))
		if action == "" || action == "noop" {
			continue
		}
		if strings.TrimSpace(op.Content) == "" {
			continue
		}
		enforceOneOffMemoryTier(&op)
		_, currentGen := s.visitorState(ctx, workspaceID, visitorID)
		if currentGen != expectedGen {
			return
		}

		status := StatusActive
		conf := confidenceAuto
		if strings.EqualFold(strings.TrimSpace(op.Certainty), "inferred") {
			status = StatusPending
			conf = confidenceInferred
		}

		memKey := strings.ToLower(strings.TrimSpace(op.MemoryKey))
		if target, ok := byID[strings.TrimSpace(op.TargetID)]; ok {
			if target.Source == "operator" || target.Confidence >= confidenceOperator {
				continue
			}
			if memKey == "" && target.MemoryKey != "" {
				memKey = target.MemoryKey
			}
			if (action == "update" || action == "supersede") && status == StatusActive && memKey == "" {
				cleaned, cErr := sanitizeMemoryContent(op.Content)
				if cErr != nil {
					continue
				}
				vec := s.computeEmbedding(ctx, cleaned)
				wsPG := pgtype.UUID{Bytes: workspaceID, Valid: true}
				tier := normalizeTier(op.Tier)
				var expTS pgtype.Timestamptz
				if tier == TierEphemeral {
					expTS = pgtype.Timestamptz{Time: s.now().Add(defaultEphemeralTT), Valid: true}
				}
				_ = s.withTx(ctx, func(q memoryStore) error {
					if err := q.MarkVisitorMemorySuperseded(ctx, sqlc.MarkVisitorMemorySupersededParams{
						ID:           target.ID,
						WorkspaceID:  wsPG,
						SupersededBy: pgtype.UUID{},
					}); err != nil {
						return err
					}
					created, cErr := q.CreateVisitorMemory(ctx, sqlc.CreateVisitorMemoryParams{
						WorkspaceID: wsPG,
						VisitorID:   pgtype.UUID{Bytes: visitorID, Valid: true},
						Category:    normalizeCategory(op.Category),
						Content:     cleaned,
						Source:      "auto",
						Confidence:  conf,
						MemoryKey:   memKey,
						Tier:        tier,
						ExpiresAt:   expTS,
						Status:      StatusActive,
						Embedding:   vec,
						Generation:  expectedGen,
					})
					if cErr != nil {
						return cErr
					}
					return q.MarkVisitorMemorySuperseded(ctx, sqlc.MarkVisitorMemorySupersededParams{
						ID:           target.ID,
						WorkspaceID:  wsPG,
						SupersededBy: created.ID,
					})
				})
				continue
			}
		}

		_, _ = s.AddGoverned(ctx, workspaceID, visitorID, AddMemoryInput{
			Category:   op.Category,
			Content:    op.Content,
			Source:     "auto",
			MemoryKey:  memKey,
			Tier:       op.Tier,
			Status:     status,
			Confidence: conf,
			Generation: expectedGen,
		})
	}
}

func extractJSONBlock(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if strings.HasPrefix(s, "```") {
		if idx := strings.Index(s, "\n"); idx >= 0 {
			s = s[idx+1:]
		}
		if end := strings.LastIndex(s, "```"); end >= 0 {
			s = s[:end]
		}
	}
	s = strings.TrimSpace(s)
	start := strings.IndexByte(s, '{')
	end := strings.LastIndexByte(s, '}')
	if start >= 0 && end > start {
		return s[start : end+1]
	}
	return s
}

func enforceOneOffMemoryTier(op *extractionOperation) {
	if op == nil || normalizeTier(op.Tier) != TierStable {
		return
	}
	if isOrderScopedOrOneOff(op.Content) {
		op.Tier = TierEphemeral
	}
}

func isOrderScopedOrOneOff(content string) bool {
	trimmed := strings.TrimSpace(content)
	if trimmed == "" {
		return false
	}
	lower := strings.ToLower(trimmed)
	standingCues := []string{
		"以后", "长期", "每次", "默认", "总是", "一直", "所有订单",
		"always", "every order", "default preference", "future orders",
	}
	for _, cue := range standingCues {
		if strings.Contains(lower, cue) {
			return false
		}
	}
	oneOffCues := []string{
		"这单", "此单", "该订单", "本单", "这次", "本次", "仅限", "临时", "单次",
		"this time", "just this order", "this order only", "for this order", "one-off", "temporarily",
	}
	for _, cue := range oneOffCues {
		if strings.Contains(lower, cue) {
			return true
		}
	}
	return orderIDTokenRe.MatchString(trimmed)
}
