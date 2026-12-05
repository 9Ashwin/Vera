package attachments

import (
	"bytes"
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/9Ashwin/vera/internal/apperror"
	"github.com/9Ashwin/vera/internal/db/sqlc"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

const MaxUploadBytes = 10 << 20 // 10 MB

// VisionConfig configures optional OpenAI-compatible multimodal vision analysis.
type VisionConfig struct {
	BaseURL         string
	APIKey          string
	Model           string
	DisableThinking bool
}

// Service manages multimodal image/evidence uploads and AI visual inspection.
type Service struct {
	queries    *sqlc.Queries
	uploadDir  string
	visionCfg  VisionConfig
	httpClient *http.Client
}

func NewService(queries *sqlc.Queries, uploadDir string, visionCfg VisionConfig) *Service {
	uploadDir = cmp.Or(strings.TrimSpace(uploadDir), "data/uploads")
	_ = os.MkdirAll(uploadDir, 0o755)
	return &Service{
		queries:   queries,
		uploadDir: uploadDir,
		visionCfg: visionCfg,
		httpClient: &http.Client{
			Timeout: 35 * time.Second,
		},
	}
}

// UploadedAttachment is the API representation returned to clients.
type UploadedAttachment struct {
	ID           string `json:"id"`
	Filename     string `json:"filename"`
	MimeType     string `json:"mime_type"`
	SizeBytes    int64  `json:"size_bytes"`
	URL          string `json:"url"`
	AnalysisText string `json:"analysis_text"`
}

// StoreImage validates, writes to disk, and persists an image attachment row without
// blocking on vision model inference. Use AnalyzeAttachment during the chat turn when AI
// inspection is actually needed.
func (s *Service) StoreImage(
	ctx context.Context,
	workspaceID uuid.UUID,
	conversationID *uuid.UUID,
	uploaderType, uploaderID, filename string,
	raw []byte,
) (UploadedAttachment, error) {
	if len(raw) == 0 {
		return UploadedAttachment{}, apperror.BadRequest("empty_file", "上传文件为空")
	}
	if len(raw) > MaxUploadBytes {
		return UploadedAttachment{}, apperror.BadRequest("file_too_large", "图片大小不能超过 10MB")
	}

	mimeType := http.DetectContentType(raw)
	if !strings.HasPrefix(mimeType, "image/") {
		return UploadedAttachment{}, apperror.BadRequest("unsupported_media", "仅支持上传 JPG/PNG/WebP/GIF 图片凭证")
	}

	ext := extensionForMIME(mimeType, filename)
	fileID := uuid.NewString()
	relPath := filepath.Join(workspaceID.String(), fileID+ext)
	fullPath := filepath.Join(s.uploadDir, relPath)
	if err := os.MkdirAll(filepath.Dir(fullPath), 0o755); err != nil {
		return UploadedAttachment{}, apperror.Internal("mkdir upload dir", err)
	}
	if err := os.WriteFile(fullPath, raw, 0o644); err != nil {
		return UploadedAttachment{}, apperror.Internal("write attachment", err)
	}

	var convPG pgtype.UUID
	if conversationID != nil && *conversationID != uuid.Nil {
		convPG = pgtype.UUID{Bytes: *conversationID, Valid: true}
	}

	row, err := s.queries.CreateAttachment(ctx, sqlc.CreateAttachmentParams{
		WorkspaceID:    pgtype.UUID{Bytes: workspaceID, Valid: true},
		ConversationID: convPG,
		UploaderType:   cmp.Or(uploaderType, "visitor"),
		UploaderID:     uploaderID,
		Filename:       cmp.Or(filepath.Base(filename), fileID+ext),
		MimeType:       mimeType,
		SizeBytes:      int64(len(raw)),
		StoragePath:    relPath,
		AnalysisText:   "",
	})
	if err != nil {
		return UploadedAttachment{}, apperror.Internal("persist attachment", err)
	}
	idStr := uuid.UUID(row.ID.Bytes).String()
	return UploadedAttachment{
		ID:           idStr,
		Filename:     row.Filename,
		MimeType:     row.MimeType,
		SizeBytes:    row.SizeBytes,
		URL:          "/api/v1/attachments/" + idStr,
		AnalysisText: row.AnalysisText,
	}, nil
}

// AnalyzeAttachment inspects an already-stored image attachment via the configured vision
// model, caching the resulting summary in PostgreSQL. Enforces workspace ownership.
func (s *Service) AnalyzeAttachment(
	ctx context.Context,
	workspaceID, attachmentID uuid.UUID,
	overrideVision *VisionConfig,
) (string, error) {
	row, raw, err := s.GetFile(ctx, attachmentID)
	if err != nil {
		return "", err
	}
	if !row.WorkspaceID.Valid || uuid.UUID(row.WorkspaceID.Bytes) != workspaceID {
		return "", apperror.NotFound("attachment_not_found", "附件不存在")
	}
	if existing := strings.TrimSpace(row.AnalysisText); existing != "" {
		return existing, nil
	}

	vcfg := s.effectiveVisionConfig(overrideVision)
	analysis := s.analyzeImage(ctx, vcfg, row.Filename, row.MimeType, raw)
	if s.queries != nil && strings.TrimSpace(analysis) != "" {
		_ = s.queries.UpdateAttachmentAnalysis(ctx, sqlc.UpdateAttachmentAnalysisParams{
			ID:           row.ID,
			AnalysisText: analysis,
			WorkspaceID:  row.WorkspaceID,
		})
	}
	return analysis, nil
}

// UploadImage stores and synchronously inspects an image attachment (used by IM channel ingestion).
func (s *Service) UploadImage(
	ctx context.Context,
	workspaceID uuid.UUID,
	conversationID *uuid.UUID,
	uploaderType, uploaderID, filename string,
	raw []byte,
	overrideVision *VisionConfig,
) (UploadedAttachment, error) {
	stored, err := s.StoreImage(ctx, workspaceID, conversationID, uploaderType, uploaderID, filename, raw)
	if err != nil {
		return UploadedAttachment{}, err
	}
	attID, err := uuid.Parse(stored.ID)
	if err != nil {
		return stored, nil
	}
	if analysis, aErr := s.AnalyzeAttachment(ctx, workspaceID, attID, overrideVision); aErr == nil {
		stored.AnalysisText = analysis
	}
	return stored, nil
}

func (s *Service) effectiveVisionConfig(overrideVision *VisionConfig) VisionConfig {
	vcfg := s.visionCfg
	if overrideVision != nil {
		if overrideVision.BaseURL != "" {
			vcfg.BaseURL = overrideVision.BaseURL
		}
		if overrideVision.APIKey != "" {
			vcfg.APIKey = overrideVision.APIKey
		}
		if overrideVision.Model != "" {
			vcfg.Model = overrideVision.Model
		}
	}
	return vcfg
}

// GetFile returns metadata and bytes for serving an attachment image.
func (s *Service) GetFile(ctx context.Context, id uuid.UUID) (sqlc.Attachment, []byte, error) {
	row, err := s.queries.GetAttachmentByID(ctx, pgtype.UUID{Bytes: id, Valid: true})
	if err != nil {
		return sqlc.Attachment{}, nil, apperror.NotFound("attachment_not_found", "附件不存在")
	}
	fullPath := filepath.Join(s.uploadDir, row.StoragePath)
	raw, err := os.ReadFile(fullPath)
	if err != nil {
		return sqlc.Attachment{}, nil, apperror.NotFound("attachment_file_missing", "附件文件不存在")
	}
	return row, raw, nil
}

// analyzeImage calls an OpenAI-compatible vision chat completion if configured; falls back gracefully if text-only.
func (s *Service) analyzeImage(ctx context.Context, cfg VisionConfig, filename, mimeType string, raw []byte) string {
	if strings.TrimSpace(cfg.BaseURL) != "" && strings.TrimSpace(cfg.Model) != "" {
		if text, ok := s.callVisionModel(ctx, cfg, mimeType, raw); ok {
			return text
		}
	}
	return fmt.Sprintf("已接收图片凭证「%s」（%s，%.1f KB）。请结合客户描述核实商品破损/外包装面单/发票等细节，必要时转人工定损处理。", filename, mimeType, float64(len(raw))/1024.0)
}

func buildVisionRequest(ctx context.Context, cfg VisionConfig, mimeType string, raw []byte) (*http.Request, error) {
	dataURI := "data:" + mimeType + ";base64," + base64.StdEncoding.EncodeToString(raw)
	payload := map[string]any{
		"model": cfg.Model,
		"messages": []map[string]any{
			{
				"role": "user",
				"content": []map[string]any{
					{
						"type": "text",
						"text": "你是电商售后图片核验助手。请用简洁中文总结图片内容（100字以内）：若为商品/包装照片，指出是否破损、少件或异常；若为快递面单/订单/发票截图，提取可见单号、金额或关键文字。",
					},
					{
						"type": "image_url",
						"image_url": map[string]string{
							"url": dataURI,
						},
					},
				},
			},
		},
		"max_tokens": 400,
	}
	if cfg.DisableThinking {
		applyDisableThinkingPayload(payload, cfg.Model)
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	endpoint := strings.TrimRight(cfg.BaseURL, "/") + "/chat/completions"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if cfg.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+cfg.APIKey)
	}
	if strings.Contains(strings.ToLower(strings.TrimSpace(cfg.BaseURL)), "opencode.ai") {
		req.Header.Set("User-Agent", "vera-go/2.0 (openai-go)")
		req.Header.Set("x-opencode-session", "vera-"+uuid.NewString()[:8])
	}
	return req, nil
}

func applyDisableThinkingPayload(payload map[string]any, modelName string) {
	lower := strings.ToLower(strings.TrimSpace(modelName))
	switch {
	case strings.Contains(lower, "deepseek"), strings.Contains(lower, "glm"), strings.Contains(lower, "mimo"):
		payload["thinking"] = map[string]string{"type": "disabled"}
	case strings.Contains(lower, "qwen"), strings.Contains(lower, "longcat"):
		payload["enable_thinking"] = false
	default:
		payload["reasoning_effort"] = "none"
	}
}

func (s *Service) callVisionModel(ctx context.Context, cfg VisionConfig, mimeType string, raw []byte) (string, bool) {
	req, err := buildVisionRequest(ctx, cfg, mimeType, raw)
	if err != nil {
		return "", false
	}
	resp, err := s.httpClient.Do(req)
	if err != nil {
		return "", false
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", false
	}
	var parsed struct {
		Choices []struct {
			Message struct {
				Content          string `json:"content"`
				ReasoningContent string `json:"reasoning_content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil || len(parsed.Choices) == 0 {
		return "", false
	}
	out := strings.TrimSpace(parsed.Choices[0].Message.Content)
	if out == "" {
		out = strings.TrimSpace(parsed.Choices[0].Message.ReasoningContent)
	}
	if out == "" {
		return "", false
	}
	return out, true
}

func extensionForMIME(mimeType, filename string) string {
	switch mimeType {
	case "image/png":
		return ".png"
	case "image/jpeg":
		return ".jpg"
	case "image/webp":
		return ".webp"
	case "image/gif":
		return ".gif"
	default:
		ext := strings.ToLower(filepath.Ext(filename))
		if ext != "" {
			return ext
		}
		return ".bin"
	}
}
