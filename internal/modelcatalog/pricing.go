package modelcatalog

import "strings"

type modelRate struct {
	prefixOrSubstr string
	inputPer1MUSD  float64
	outputPer1MUSD float64
}

// Curated USD pricing per 1M tokens (most specific prefixes/names ordered first).
var curatedModelRates = []modelRate{
	{prefixOrSubstr: "gpt-4.1-nano", inputPer1MUSD: 0.10, outputPer1MUSD: 0.40},
	{prefixOrSubstr: "gpt-4.1-mini", inputPer1MUSD: 0.40, outputPer1MUSD: 1.60},
	{prefixOrSubstr: "gpt-4.1", inputPer1MUSD: 2.00, outputPer1MUSD: 8.00},
	{prefixOrSubstr: "gpt-4o-mini", inputPer1MUSD: 0.15, outputPer1MUSD: 0.60},
	{prefixOrSubstr: "gpt-4o", inputPer1MUSD: 2.50, outputPer1MUSD: 10.00},
	{prefixOrSubstr: "gpt-5-mini", inputPer1MUSD: 0.25, outputPer1MUSD: 2.00},
	{prefixOrSubstr: "gpt-5", inputPer1MUSD: 1.25, outputPer1MUSD: 10.00},
	{prefixOrSubstr: "gemini-2.5-flash-lite", inputPer1MUSD: 0.10, outputPer1MUSD: 0.40},
	{prefixOrSubstr: "gemini-2.5-flash", inputPer1MUSD: 0.30, outputPer1MUSD: 2.50},
	{prefixOrSubstr: "gemini-2.5-pro", inputPer1MUSD: 1.25, outputPer1MUSD: 10.00},
	{prefixOrSubstr: "claude-3-5-haiku", inputPer1MUSD: 0.80, outputPer1MUSD: 4.00},
	{prefixOrSubstr: "claude-3.5-haiku", inputPer1MUSD: 0.80, outputPer1MUSD: 4.00},
	{prefixOrSubstr: "claude-haiku", inputPer1MUSD: 0.80, outputPer1MUSD: 4.00},
	{prefixOrSubstr: "claude-sonnet", inputPer1MUSD: 3.00, outputPer1MUSD: 15.00},
	{prefixOrSubstr: "claude-opus", inputPer1MUSD: 15.00, outputPer1MUSD: 75.00},
	{prefixOrSubstr: "deepseek-reasoner", inputPer1MUSD: 0.55, outputPer1MUSD: 2.19},
	{prefixOrSubstr: "deepseek-chat", inputPer1MUSD: 0.27, outputPer1MUSD: 1.10},
	{prefixOrSubstr: "deepseek-v3", inputPer1MUSD: 0.27, outputPer1MUSD: 1.10},
	{prefixOrSubstr: "deepseek-r1", inputPer1MUSD: 0.55, outputPer1MUSD: 2.19},
	{prefixOrSubstr: "qwen-turbo", inputPer1MUSD: 0.05, outputPer1MUSD: 0.20},
	{prefixOrSubstr: "qwen-plus", inputPer1MUSD: 0.40, outputPer1MUSD: 1.20},
	{prefixOrSubstr: "qwen-max", inputPer1MUSD: 1.60, outputPer1MUSD: 6.40},
	{prefixOrSubstr: "qwen2.5", inputPer1MUSD: 0.35, outputPer1MUSD: 1.05},
	{prefixOrSubstr: "qwen3", inputPer1MUSD: 0.35, outputPer1MUSD: 1.20},
	{prefixOrSubstr: "glm-4-flash", inputPer1MUSD: 0.02, outputPer1MUSD: 0.02},
	{prefixOrSubstr: "glm-4", inputPer1MUSD: 0.70, outputPer1MUSD: 0.70},
	{prefixOrSubstr: "kimi", inputPer1MUSD: 0.60, outputPer1MUSD: 2.50},
}

var defaultFallbackRate = modelRate{inputPer1MUSD: 0.50, outputPer1MUSD: 1.50}

// EstimateCostUSD calculates estimated run cost in USD from curated model rates and token counts.
func EstimateCostUSD(modelName string, promptTokens, completionTokens int) float64 {
	if promptTokens <= 0 && completionTokens <= 0 {
		return 0
	}
	rate := resolveModelRate(modelName)
	in := max(promptTokens, 0)
	out := max(completionTokens, 0)
	return (float64(in)*rate.inputPer1MUSD + float64(out)*rate.outputPer1MUSD) / 1_000_000.0
}

func resolveModelRate(modelName string) modelRate {
	norm := strings.ToLower(strings.TrimSpace(modelName))
	if norm == "" || norm == "semantic_cache" || norm == "deterministic_fallback" || norm == "input-guardrail" || norm == "quota-guard" {
		return modelRate{}
	}
	// Strip provider namespaces like "deepseek-ai/DeepSeek-V3" or "openai/gpt-4o".
	if idx := strings.LastIndex(norm, "/"); idx >= 0 && idx+1 < len(norm) {
		norm = norm[idx+1:]
	}
	for _, r := range curatedModelRates {
		if strings.Contains(norm, r.prefixOrSubstr) {
			return r
		}
	}
	return defaultFallbackRate
}
