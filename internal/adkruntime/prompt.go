package adkruntime

import _ "embed"

//go:embed prompts/input_guard.md
var guardrailClassifierSystemPrompt string

//go:embed prompts/skill_usage.md
var safeSkillSystemInstruction string
