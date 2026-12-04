package channel

import "strings"

// Supported IM slash command identifiers.
const (
	CmdHelp  = "help"
	CmdInfo  = "info"
	CmdClear = "clear"
	CmdStop  = "stop"
	CmdHuman = "human"
)

// ParseCommand parses known IM bot slash commands (/help, /info, /clear, /stop, /human)
// while intentionally ignoring non-command slash strings such as URLs or file paths (e.g. /api/v1/orders).
func ParseCommand(text string) (cmd string, args string, ok bool) {
	trimmed := strings.TrimSpace(text)
	if !strings.HasPrefix(trimmed, "/") {
		return "", "", false
	}

	rest := trimmed[1:]
	token := rest
	if idx := strings.IndexAny(rest, " \t\r\n"); idx >= 0 {
		token = rest[:idx]
		args = strings.TrimSpace(rest[idx+1:])
	}
	if token == "" || strings.Contains(token, "/") {
		return "", "", false
	}

	switch strings.ToLower(token) {
	case CmdHelp, CmdInfo, CmdClear, CmdStop, CmdHuman:
		return strings.ToLower(token), args, true
	default:
		return "", "", false
	}
}

// LooksLikeCommand reports whether text invokes a recognized IM bot slash command.
func LooksLikeCommand(text string) bool {
	_, _, ok := ParseCommand(text)
	return ok
}

// CommandHelpText returns localized usage instructions for IM bot slash commands.
func CommandHelpText(locale string) string {
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(locale)), "en") {
		return "Available commands:\n" +
			"/help - Show command usage\n" +
			"/info - Show current conversation & channel info\n" +
			"/clear - Reset current session context\n" +
			"/stop - Stop the current AI response\n" +
			"/human - Escalate to a human support agent"
	}
	return "可用快捷指令：\n" +
		"/help - 查看指令帮助\n" +
		"/info - 查看当前会话与渠道状态\n" +
		"/clear - 开启全新对话上下文\n" +
		"/stop - 中断当前正在生成的回复\n" +
		"/human - 立即转接人工客服"
}
