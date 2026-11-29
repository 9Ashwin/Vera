package settings

import (
	"cmp"
	"encoding/json"
	"strconv"
	"strings"
	"time"
)

// WorkingDaySchedule defines business hours for one weekday in 24-hour HH:MM format.
type WorkingDaySchedule struct {
	Enabled bool   `json:"enabled"`
	Start   string `json:"start"` // "09:00"
	End     string `json:"end"`   // "18:00"
}

// WorkingHoursConfig controls off-hours detection and visitor auto-response during human handoff.
type WorkingHoursConfig struct {
	Enabled         bool                          `json:"working_hours_enabled"`
	Timezone        string                        `json:"working_timezone"`
	Schedule        map[string]WorkingDaySchedule `json:"working_hours"`
	OffHoursMessage string                        `json:"off_hours_message"`
}

// DefaultWorkingHours returns standard Monday–Friday 09:00–18:00 working hours.
func DefaultWorkingHours() map[string]WorkingDaySchedule {
	return map[string]WorkingDaySchedule{
		"mon": {Enabled: true, Start: "09:00", End: "18:00"},
		"tue": {Enabled: true, Start: "09:00", End: "18:00"},
		"wed": {Enabled: true, Start: "09:00", End: "18:00"},
		"thu": {Enabled: true, Start: "09:00", End: "18:00"},
		"fri": {Enabled: true, Start: "09:00", End: "18:00"},
		"sat": {Enabled: false, Start: "10:00", End: "16:00"},
		"sun": {Enabled: false, Start: "10:00", End: "16:00"},
	}
}

const (
	defaultOffHoursMessageZH = "当前为非人工服务时段，我已为您记录留言并创建优先跟进工单，人工客服将在下一个工作日上线后第一时间联系您。"
	defaultOffHoursMessageEN = "Our live support team is currently offline. We have logged your request and created a priority follow-up ticket so a specialist can reach out as soon as working hours resume."
)

// NormalizeWorkingHours fills missing weekday entries and normalizes HH:MM defaults.
func NormalizeWorkingHours(in map[string]WorkingDaySchedule) map[string]WorkingDaySchedule {
	base := DefaultWorkingHours()
	if len(in) == 0 {
		return base
	}
	out := make(map[string]WorkingDaySchedule, 7)
	for day, def := range base {
		sched, ok := in[day]
		if !ok {
			out[day] = def
			continue
		}
		if _, valid := parseHHMM(sched.Start); !valid {
			sched.Start = def.Start
		}
		if _, valid := parseHHMM(sched.End); !valid {
			sched.End = def.End
		}
		out[day] = sched
	}
	return out
}

func parseWorkingHoursJSON(raw []byte) map[string]WorkingDaySchedule {
	if len(raw) == 0 {
		return DefaultWorkingHours()
	}
	var parsed map[string]WorkingDaySchedule
	if err := json.Unmarshal(raw, &parsed); err != nil || len(parsed) == 0 {
		return DefaultWorkingHours()
	}
	return NormalizeWorkingHours(parsed)
}

func weekdayKey(wd time.Weekday) string {
	switch wd {
	case time.Monday:
		return "mon"
	case time.Tuesday:
		return "tue"
	case time.Wednesday:
		return "wed"
	case time.Thursday:
		return "thu"
	case time.Friday:
		return "fri"
	case time.Saturday:
		return "sat"
	default:
		return "sun"
	}
}

func parseHHMM(s string) (int, bool) {
	parts := strings.Split(strings.TrimSpace(s), ":")
	if len(parts) != 2 {
		return 0, false
	}
	h, err1 := strconv.Atoi(parts[0])
	m, err2 := strconv.Atoi(parts[1])
	if err1 != nil || err2 != nil || h < 0 || h > 24 || m < 0 || m > 59 || (h == 24 && m > 0) {
		return 0, false
	}
	return h*60 + m, true
}

// IsWithinWorkingHours evaluates whether now falls inside cfg's configured working schedule.
// When cfg.Enabled is false, workspaces are treated as always open (24/7).
func IsWithinWorkingHours(cfg WorkingHoursConfig, now time.Time) bool {
	if !cfg.Enabled {
		return true
	}
	tz := cmp.Or(strings.TrimSpace(cfg.Timezone), "Asia/Shanghai")
	loc, err := time.LoadLocation(tz)
	if err != nil {
		loc = time.UTC
	}
	local := now.In(loc)
	schedule := NormalizeWorkingHours(cfg.Schedule)
	dayCfg, ok := schedule[weekdayKey(local.Weekday())]
	if !ok || !dayCfg.Enabled {
		return false
	}
	startMin, ok1 := parseHHMM(dayCfg.Start)
	endMin, ok2 := parseHHMM(dayCfg.End)
	if !ok1 || !ok2 {
		return true
	}
	curMin := local.Hour()*60 + local.Minute()
	if startMin == endMin {
		return false
	}
	if startMin < endMin {
		return curMin >= startMin && curMin < endMin
	}
	// Overnight window (e.g., 22:00 to 06:00).
	return curMin >= startMin || curMin < endMin
}
