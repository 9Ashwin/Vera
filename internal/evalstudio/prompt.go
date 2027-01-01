package evalstudio

import _ "embed"

//go:embed prompts/reflector.md
var reflectorSystemPrompt string

//go:embed prompts/customer_simulator.md
var simSysPrompt string
