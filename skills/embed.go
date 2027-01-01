package skills

import "embed"

// FS embeds the playbooks discovered by the ADK skill source.
//
//go:embed */SKILL.md */references/*.md
var FS embed.FS
