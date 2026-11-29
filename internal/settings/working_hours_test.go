package settings

import (
	"testing"
	"time"
)

func TestIsWithinWorkingHours(t *testing.T) {
	shanghai, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		t.Fatalf("load Asia/Shanghai: %v", err)
	}

	t.Run("disabled always returns true", func(t *testing.T) {
		cfg := WorkingHoursConfig{Enabled: false}
		sundayMidnight := time.Date(2026, 6, 7, 2, 0, 0, 0, shanghai) // Sunday 02:00
		if !IsWithinWorkingHours(cfg, sundayMidnight) {
			t.Fatalf("expected always open when disabled")
		}
	})

	t.Run("weekday inside and outside window", func(t *testing.T) {
		cfg := WorkingHoursConfig{
			Enabled:  true,
			Timezone: "Asia/Shanghai",
			Schedule: DefaultWorkingHours(),
		}
		// 2026-06-08 is Monday
		inWindow := time.Date(2026, 6, 8, 10, 30, 0, 0, shanghai)
		if !IsWithinWorkingHours(cfg, inWindow) {
			t.Fatalf("expected Monday 10:30 to be within working hours")
		}
		atStart := time.Date(2026, 6, 8, 9, 0, 0, 0, shanghai)
		if !IsWithinWorkingHours(cfg, atStart) {
			t.Fatalf("expected Monday 09:00 to be within working hours")
		}
		atEnd := time.Date(2026, 6, 8, 18, 0, 0, 0, shanghai)
		if IsWithinWorkingHours(cfg, atEnd) {
			t.Fatalf("expected Monday 18:00 (exclusive end) to be outside working hours")
		}
		lateNight := time.Date(2026, 6, 8, 22, 15, 0, 0, shanghai)
		if IsWithinWorkingHours(cfg, lateNight) {
			t.Fatalf("expected Monday 22:15 to be outside working hours")
		}
	})

	t.Run("weekend disabled returns false", func(t *testing.T) {
		cfg := WorkingHoursConfig{
			Enabled:  true,
			Timezone: "Asia/Shanghai",
			Schedule: DefaultWorkingHours(),
		}
		saturdayNoon := time.Date(2026, 6, 6, 12, 0, 0, 0, shanghai) // Saturday
		if IsWithinWorkingHours(cfg, saturdayNoon) {
			t.Fatalf("expected Saturday 12:00 to be off-hours by default")
		}
	})

	t.Run("timezone conversion from UTC", func(t *testing.T) {
		cfg := WorkingHoursConfig{
			Enabled:  true,
			Timezone: "Asia/Shanghai",
			Schedule: DefaultWorkingHours(),
		}
		// Monday 02:00 UTC == Monday 10:00 Asia/Shanghai
		utcMorning := time.Date(2026, 6, 8, 2, 0, 0, 0, time.UTC)
		if !IsWithinWorkingHours(cfg, utcMorning) {
			t.Fatalf("expected Monday 02:00 UTC (10:00 Shanghai) to be within working hours")
		}
	})

	t.Run("overnight shift window", func(t *testing.T) {
		sched := DefaultWorkingHours()
		sched["mon"] = WorkingDaySchedule{Enabled: true, Start: "22:00", End: "06:00"}
		cfg := WorkingHoursConfig{
			Enabled:  true,
			Timezone: "UTC",
			Schedule: sched,
		}
		if !IsWithinWorkingHours(cfg, time.Date(2026, 6, 8, 23, 30, 0, 0, time.UTC)) {
			t.Fatalf("expected 23:30 inside overnight window")
		}
		if IsWithinWorkingHours(cfg, time.Date(2026, 6, 8, 12, 0, 0, 0, time.UTC)) {
			t.Fatalf("expected 12:00 outside overnight window")
		}
	})
}
