//go:build windows

package system

import (
	"strings"
	"testing"
	"time"
)

func TestNormalizeAutoPilotConfig(t *testing.T) {
	cfg := NormalizeAutoPilotConfig(AutoPilotConfig{
		Enabled:                   true,
		Mode:                      "INVALID",
		Frequency:                 "hourly",
		DayOfWeek:                 9,
		DayOfMonth:                31,
		TimeOfDay:                 "99:99",
		IncludeSystemTemp:         false,
		IncludeObsoleteInstallers: false,
		MinReclaimMB:              -50,
	})

	if cfg.Mode != "audit" {
		t.Fatalf("expected invalid mode to fallback to audit, got %q", cfg.Mode)
	}
	if cfg.Frequency != "weekly" {
		t.Fatalf("expected invalid frequency to fallback to weekly, got %q", cfg.Frequency)
	}
	if cfg.DayOfWeek != 0 {
		t.Fatalf("expected out-of-range dayOfWeek clamped to 0, got %d", cfg.DayOfWeek)
	}
	if cfg.DayOfMonth != 28 {
		t.Fatalf("expected dayOfMonth=31 clamped to 28, got %d", cfg.DayOfMonth)
	}
	if cfg.TimeOfDay != "10:00" {
		t.Fatalf("expected invalid time fallback to 10:00, got %q", cfg.TimeOfDay)
	}
	if !cfg.IncludeSystemTemp {
		t.Fatal("expected IncludeSystemTemp re-enabled when both scopes are false")
	}
	if cfg.MinReclaimMB != 0 {
		t.Fatalf("expected negative MinReclaimMB clamped to 0, got %d", cfg.MinReclaimMB)
	}
}

func TestComputeNextAutoPilotRun(t *testing.T) {
	loc := time.FixedZone("UTC-6", -6*3600)
	now := time.Date(2026, 6, 15, 11, 0, 0, 0, loc) // Monday 11:00

	daily := ComputeNextAutoPilotRun(AutoPilotConfig{
		Enabled:   true,
		Frequency: "daily",
		TimeOfDay: "10:00",
	}, now)
	if daily.Day() != 16 || daily.Hour() != 10 {
		t.Fatalf("expected daily past-10:00 to roll to next day 10:00, got %v", daily)
	}

	weekly := ComputeNextAutoPilotRun(AutoPilotConfig{
		Enabled:   true,
		Frequency: "weekly",
		DayOfWeek: int(time.Sunday),
		TimeOfDay: "09:30",
	}, now)
	if weekly.Weekday() != time.Sunday || weekly.Day() != 21 || weekly.Hour() != 9 || weekly.Minute() != 30 {
		t.Fatalf("expected next Sunday June 21 09:30, got %v", weekly)
	}

	monthly := ComputeNextAutoPilotRun(AutoPilotConfig{
		Enabled:    true,
		Frequency:  "monthly",
		DayOfMonth: 5,
		TimeOfDay:  "08:15",
	}, now)
	if monthly.Month() != time.July || monthly.Day() != 5 || monthly.Hour() != 8 || monthly.Minute() != 15 {
		t.Fatalf("expected next month July 5 08:15, got %v", monthly)
	}
}

func TestBuildAndParseAutoPilotTaskXML(t *testing.T) {
	exe := `C:\Tools & Utils\saken.exe`
	doc, err := BuildAutoPilotTaskXML(exe, AutoPilotConfig{
		Enabled:       true,
		Mode:          "clean",
		Frequency:     "weekly",
		DayOfWeek:     0,
		TimeOfDay:     "10:30",
		SkipOnBattery: true,
	})
	if err != nil {
		t.Fatalf("BuildAutoPilotTaskXML: %v", err)
	}

	for _, needle := range []string{
		`<RunLevel>LeastPrivilege</RunLevel>`,
		`<DisallowStartIfOnBatteries>true</DisallowStartIfOnBatteries>`,
		`<Arguments>cli autopilot run --scheduled --no-elevate</Arguments>`,
		`C:\Tools &amp; Utils\saken.exe`,
		`<Sunday />`,
	} {
		if !strings.Contains(doc, needle) {
			t.Fatalf("expected generated XML to contain %q, got:\n%s", needle, doc)
		}
	}

	utf16Bytes := encodeUTF16LEWithBOM(doc)
	enabled, mismatch := parseAutoPilotTaskXML(utf16Bytes, exe)
	if !enabled || mismatch {
		t.Fatalf("expected enabled=true mismatch=false for matching exe, got enabled=%v mismatch=%v", enabled, mismatch)
	}

	enabled2, mismatch2 := parseAutoPilotTaskXML([]byte(doc), `D:\Moved\saken.exe`)
	if !enabled2 || !mismatch2 {
		t.Fatalf("expected mismatch=true when exe moved, got enabled=%v mismatch=%v", enabled2, mismatch2)
	}

	pausedDoc, err := BuildAutoPilotTaskXML(exe, AutoPilotConfig{
		Enabled:   true,
		Paused:    true,
		Frequency: "daily",
		TimeOfDay: "08:00",
	})
	if err != nil {
		t.Fatalf("BuildAutoPilotTaskXML paused: %v", err)
	}
	if !strings.Contains(pausedDoc, `<Enabled>false</Enabled>`) {
		t.Fatalf("expected <Enabled>false</Enabled> when Paused=true, got:\n%s", pausedDoc)
	}
	pausedNext := ComputeNextAutoPilotRun(AutoPilotConfig{Enabled: true, Paused: true, Frequency: "daily"}, time.Now())
	if !pausedNext.IsZero() {
		t.Fatalf("expected zero next run when Paused=true, got %v", pausedNext)
	}
}

func TestDetectAutoPilotDrift(t *testing.T) {
	if got := DetectAutoPilotDrift(AutoPilotConfig{Enabled: true}, true, true); got != "" {
		t.Fatalf("expected empty drift when in sync, got %q", got)
	}
	if got := DetectAutoPilotDrift(AutoPilotConfig{Enabled: true}, false, false); got != "missing_externally" {
		t.Fatalf("expected missing_externally, got %q", got)
	}
	if got := DetectAutoPilotDrift(AutoPilotConfig{Enabled: true, Paused: false}, true, false); got != "disabled_externally" {
		t.Fatalf("expected disabled_externally, got %q", got)
	}
	if got := DetectAutoPilotDrift(AutoPilotConfig{Enabled: true, Paused: true}, true, true); got != "enabled_externally" {
		t.Fatalf("expected enabled_externally, got %q", got)
	}
	if got := DetectAutoPilotDrift(AutoPilotConfig{Enabled: false}, true, true); got != "orphaned_task" {
		t.Fatalf("expected orphaned_task, got %q", got)
	}
}
