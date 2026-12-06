package adkruntime

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"iter"
	"log/slog"
	"net/http"
	"strings"

	"github.com/openai/openai-go/v3/option"
	"google.golang.org/adk/v2/model"
	"google.golang.org/adk/v2/model/anthropicmodel"
	"google.golang.org/adk/v2/model/gemini"
	"google.golang.org/adk/v2/model/openaimodel"
	"google.golang.org/genai"

	"github.com/9Ashwin/vera/internal/config"
)

// ProviderKind selects which native ADK model.LLM connector to construct.
type ProviderKind string

const (
	ProviderOpenAICompletions ProviderKind = "openai_completions"
	ProviderOpenAIResponses   ProviderKind = "openai_responses"
	ProviderAnthropic         ProviderKind = "anthropic"
	ProviderGemini            ProviderKind = "gemini"
)

// ModelConfig configures construction of a single native ADK model.LLM.
type ModelConfig struct {
	Provider        ProviderKind
	ModelName       string
	APIKey          string
	BaseURL         string
	HTTPClient      *http.Client
	MaxTokens       int
	DisableThinking bool
	OpenAIOptions   []option.RequestOption
}

// NewProviderModel constructs a native ADK model.LLM for OpenAI-compatible, Anthropic, or Gemini providers.
// SDK retries are explicitly disabled (0) so ResilientRouter fails over immediately on transient errors.
func NewProviderModel(ctx context.Context, cfg ModelConfig) (model.LLM, error) {
	modelName := strings.TrimSpace(cfg.ModelName)
	if modelName == "" {
		return nil, errors.New("adkruntime: model name is required")
	}

	kind := normalizeProviderKind(cfg.Provider)
	apiKey := strings.TrimSpace(cfg.APIKey)
	baseURL := strings.TrimSpace(cfg.BaseURL)
	if apiKey == "" && baseURL != "" {
		// OpenAI-compatible local endpoints (Ollama, vLLM, httptest mocks) and Anthropic custom base URLs
		// require an explicit credential value so SDKs do not fall back to ambient env vars or error out.
		apiKey = "sk-placeholder"
	}

	var (
		llm model.LLM
		err error
	)
	switch kind {
	case ProviderAnthropic:
		llm, err = anthropicmodel.NewModel(ctx, modelName, anthropicmodel.ClientConfig{
			APIKey:     apiKey,
			BaseURL:    baseURL,
			HTTPClient: cfg.HTTPClient,
			MaxTokens:  cfg.MaxTokens,
			MaxRetries: new(0),
		})

	case ProviderGemini:
		gcfg := &genai.ClientConfig{
			APIKey:     apiKey,
			HTTPClient: cfg.HTTPClient,
		}
		if apiKey != "" {
			gcfg.Backend = genai.BackendGeminiAPI
		}
		if baseURL != "" {
			gcfg.HTTPOptions = genai.HTTPOptions{BaseURL: baseURL}
		}
		llm, err = gemini.NewModel(ctx, modelName, gcfg)

	case ProviderOpenAIResponses:
		llm, err = openaimodel.NewModel(ctx, modelName, &openaimodel.ClientConfig{
			API:        openaimodel.APIResponses,
			APIKey:     apiKey,
			BaseURL:    baseURL,
			HTTPClient: cfg.HTTPClient,
			Options:    buildOpenAIRequestOptions(cfg),
		})

	default:
		llm, err = openaimodel.NewModel(ctx, modelName, &openaimodel.ClientConfig{
			API:        openaimodel.APIChatCompletions,
			APIKey:     apiKey,
			BaseURL:    baseURL,
			HTTPClient: cfg.HTTPClient,
			Options:    buildOpenAIRequestOptions(cfg),
		})
	}
	if err != nil {
		return nil, err
	}
	return NewStreamHygieneModel(llm), nil
}

func normalizeProviderKind(raw ProviderKind) ProviderKind {
	switch strings.ToLower(strings.TrimSpace(string(raw))) {
	case "anthropic", "claude":
		return ProviderAnthropic
	case "gemini", "google", "google_ai", "google_genai":
		return ProviderGemini
	case "openai_responses", "responses":
		return ProviderOpenAIResponses
	default:
		return ProviderOpenAICompletions
	}
}

// NewRouterFromAppConfig builds a ResilientRouter from Vera's application Config.
func NewRouterFromAppConfig(ctx context.Context, cfg config.Config, httpClient *http.Client) (*ResilientRouter, error) {
	provider := normalizeProviderKind(ProviderKind(cfg.LLMProvider))
	primaryName := cmp.Or(strings.TrimSpace(cfg.LLMPrimaryModel), "gpt-4o-mini")
	primary, err := NewProviderModel(ctx, buildProviderModelConfig(cfg, provider, primaryName, httpClient))
	if err != nil {
		return nil, fmt.Errorf("adkruntime: init primary model %q: %w", primaryName, err)
	}

	fast := primary
	if fastName := strings.TrimSpace(cfg.LLMFastModel); fastName != "" && fastName != primaryName {
		fast, err = NewProviderModel(ctx, buildProviderModelConfig(cfg, provider, fastName, httpClient))
		if err != nil {
			return nil, fmt.Errorf("adkruntime: init fast model %q: %w", fastName, err)
		}
	}

	var fallback model.LLM
	if fallbackName := strings.TrimSpace(cfg.LLMFallbackModel); fallbackName != "" {
		fallback, err = NewProviderModel(ctx, buildProviderModelConfig(cfg, provider, fallbackName, httpClient))
		if err != nil {
			return nil, fmt.Errorf("adkruntime: init fallback model %q: %w", fallbackName, err)
		}
	}

	return NewResilientRouter(ResilientRouterConfig{
		Provider: provider,
		Primary:  primary,
		Fast:     fast,
		Fallback: fallback,
	})
}

type streamHygieneModel struct {
	inner model.LLM
}

var (
	_ model.LLM                  = (*streamHygieneModel)(nil)
	_ model.RunHTTPOptionsFilter = (*streamHygieneModel)(nil)
	_ model.RunLabelsFilter      = (*streamHygieneModel)(nil)
)

// NewStreamHygieneModel decorates inner with model-agnostic stream output hygiene:
// strips leaked DSML marker parts and halts degenerate streamed repetition loops cleanly.
func NewStreamHygieneModel(inner model.LLM) model.LLM {
	if inner == nil {
		return nil
	}
	if existing, ok := inner.(*streamHygieneModel); ok {
		return existing
	}
	return &streamHygieneModel{inner: inner}
}

func (m *streamHygieneModel) Name() string {
	return m.inner.Name()
}

func (m *streamHygieneModel) Capabilities() model.Capabilities {
	return m.inner.Capabilities()
}

func (m *streamHygieneModel) RunHTTPOptions(opts *genai.HTTPOptions) *genai.HTTPOptions {
	if f, ok := m.inner.(model.RunHTTPOptionsFilter); ok {
		return f.RunHTTPOptions(opts)
	}
	return opts
}

func (m *streamHygieneModel) RunLabels(labels map[string]string) map[string]string {
	if f, ok := m.inner.(model.RunLabelsFilter); ok {
		return f.RunLabels(labels)
	}
	return labels
}

func (m *streamHygieneModel) GenerateContent(ctx context.Context, req *model.LLMRequest, stream bool) iter.Seq2[*model.LLMResponse, error] {
	return func(yield func(*model.LLMResponse, error) bool) {
		sentinel := newTextLoopSentinel()
		var accText strings.Builder

		for resp, err := range m.inner.GenerateContent(ctx, req, stream) {
			if err != nil {
				yield(nil, err)
				return
			}
			if resp == nil || resp.Content == nil {
				if !yield(resp, nil) {
					return
				}
				continue
			}

			filteredParts := make([]*genai.Part, 0, len(resp.Content.Parts))
			modified := false
			for _, p := range resp.Content.Parts {
				if p == nil {
					modified = true
					continue
				}
				if !p.Thought && (strings.Contains(p.Text, "<｜DSML｜") || strings.Contains(p.Text, "</｜DSML｜")) {
					modified = true
					continue
				}
				if resp.Partial && !p.Thought && p.Text != "" {
					if sentinel.Observe(p.Text) {
						slog.WarnContext(ctx, "adkruntime: text repetition loop detected, halting model stream",
							"model", m.inner.Name())
						var finalContent *genai.Content
						if accText.Len() > 0 {
							finalContent = genai.NewContentFromText(accText.String(), genai.RoleModel)
						}
						yield(&model.LLMResponse{
							Content:      finalContent,
							Partial:      false,
							TurnComplete: true,
						}, nil)
						return
					}
					accText.WriteString(p.Text)
				}
				filteredParts = append(filteredParts, p)
			}
			if len(filteredParts) != len(resp.Content.Parts) {
				modified = true
			}
			if resp.Partial && !resp.TurnComplete && len(filteredParts) == 0 {
				continue
			}

			outResp := resp
			needNormalizedFinish := !stream && resp.FinishReason == genai.FinishReasonUnspecified && hasNonThoughtTextParts(filteredParts)
			if modified || needNormalizedFinish {
				clonedResp := *resp
				if modified {
					clonedContent := *resp.Content
					clonedContent.Parts = filteredParts
					clonedResp.Content = &clonedContent
				}
				if needNormalizedFinish {
					clonedResp.FinishReason = genai.FinishReasonStop
				}
				outResp = &clonedResp
			}
			if !yield(outResp, nil) {
				return
			}
		}
	}
}

func hasNonThoughtTextParts(parts []*genai.Part) bool {
	for _, p := range parts {
		if p != nil && !p.Thought && strings.TrimSpace(p.Text) != "" {
			return true
		}
	}
	return false
}
