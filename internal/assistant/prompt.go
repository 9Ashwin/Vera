package assistant

import (
	"crypto/sha256"
	_ "embed"
	"fmt"
	"strings"
)

//go:embed prompts/support.md
var defaultSystemInstructions string

//go:embed prompts/copilot.md
var copilotSystemPrompt string

//go:embed prompts/judge.md
var judgeSystemPrompt string

//go:embed prompts/binary_judge.md
var binaryJudgeSystemPrompt string

//go:embed prompts/recommendation.md
var recommendationFormat string

// Keep volatile turn facts and customer content out of the revision identifier.
func supportInstructions(override string) string {
	if extra := strings.TrimSpace(override); extra != "" {
		return defaultSystemInstructions + "\n\n[Workspace / Experiment Instructions]\n" + extra
	}
	return defaultSystemInstructions
}

func promptDigest(text string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(text))) }
