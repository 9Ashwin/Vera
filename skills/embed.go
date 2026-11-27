package skills

import "embed"

// FS embeds all Operating Procedure SKILL.md playbooks for MAF fsskills discovery.
//
//go:embed */SKILL.md
var FS embed.FS
