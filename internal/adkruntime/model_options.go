package adkruntime

import (
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/openai/openai-go/v3/option"

	"github.com/9Ashwin/vera/internal/config"
)

func buildProviderModelConfig(cfg config.Config, provider ProviderKind, modelName string, httpClient *http.Client) ModelConfig {
	return ModelConfig{
		Provider:        provider,
		ModelName:       modelName,
		APIKey:          cfg.LLMAPIKey,
		BaseURL:         cfg.LLMBaseURL,
		HTTPClient:      httpClient,
		DisableThinking: cfg.LLMDisableThinking,
	}
}

func buildOpenAIRequestOptions(cfg ModelConfig) []option.RequestOption {
	opts := make([]option.RequestOption, 0, 4+len(cfg.OpenAIOptions))
	opts = append(opts, option.WithMaxRetries(0))

	if strings.Contains(strings.ToLower(strings.TrimSpace(cfg.BaseURL)), "opencode.ai") {
		opts = append(opts,
			option.WithHeader("User-Agent", "vera-go/2.0 (openai-go)"),
			option.WithHeader("x-opencode-session", "vera-"+uuid.NewString()[:8]),
		)
	}

	if cfg.DisableThinking {
		if opt := disableThinkingOption(cfg.ModelName); opt != nil {
			opts = append(opts, opt)
		}
	}

	opts = append(opts, cfg.OpenAIOptions...)
	return opts
}

func disableThinkingOption(modelName string) option.RequestOption {
	lower := strings.ToLower(strings.TrimSpace(modelName))
	switch {
	case strings.Contains(lower, "deepseek"), strings.Contains(lower, "glm"), strings.Contains(lower, "mimo"):
		return option.WithJSONSet("thinking", map[string]string{"type": "disabled"})
	case strings.Contains(lower, "qwen"), strings.Contains(lower, "longcat"):
		return option.WithJSONSet("enable_thinking", false)
	default:
		return option.WithJSONSet("reasoning_effort", "none")
	}
}
