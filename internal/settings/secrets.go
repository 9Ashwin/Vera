package settings

import (
	"encoding/json"

	"github.com/9Ashwin/vera/internal/db/sqlc"
	"github.com/9Ashwin/vera/internal/redact"
)

func (s *Service) openSettingsSecrets(row sqlc.WorkspaceSetting) sqlc.WorkspaceSetting {
	if s.secrets == nil {
		return row
	}
	if row.LlmApiKey != "" {
		if opened, err := s.secrets.Open(row.LlmApiKey); err == nil {
			row.LlmApiKey = opened
			redact.Default().Register(opened)
		}
	}
	if len(row.McpServers) > 0 {
		var servers []MCPServerConfig
		if err := json.Unmarshal(row.McpServers, &servers); err == nil {
			changed := false
			for i := range servers {
				if servers[i].AuthHeader != "" {
					if opened, oErr := s.secrets.Open(servers[i].AuthHeader); oErr == nil {
						if opened != servers[i].AuthHeader {
							changed = true
						}
						servers[i].AuthHeader = opened
						redact.Default().Register(opened)
					}
				}
			}
			if changed {
				if raw, mErr := json.Marshal(servers); mErr == nil {
					row.McpServers = raw
				}
			}
		}
	}
	return row
}

func (s *Service) openChannelRecord(row sqlc.Channel) sqlc.Channel {
	if s.secrets == nil {
		return row
	}
	if row.WebhookSecret != "" {
		if opened, err := s.secrets.Open(row.WebhookSecret); err == nil {
			row.WebhookSecret = opened
			redact.Default().Register(opened)
		}
	}
	if len(row.Config) > 0 {
		var m map[string]any
		if err := json.Unmarshal(row.Config, &m); err == nil && len(m) > 0 {
			if openedMap, oErr := s.secrets.OpenJSONSensitiveKeys(m, redact.Default().Register); oErr == nil {
				if b, mErr := json.Marshal(openedMap); mErr == nil {
					row.Config = b
				}
			}
		}
	}
	return row
}
