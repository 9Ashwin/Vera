package db

import "embed"

// MigrationsFS embeds all SQL migrations for idempotent startup execution.
//
//go:embed migrations/*.sql
var MigrationsFS embed.FS
