package system

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// AutoPilotTaskName identifies the root-level standard-user Windows scheduled task for Saken Auto-Pilot.
const AutoPilotTaskName = "SakenAutoPilot"

var xmlWeekdayTags = [7]string{
	"Sunday",
	"Monday",
	"Tuesday",
	"Wednesday",
	"Thursday",
	"Friday",
	"Saturday",
}

// DefaultAutoPilotConfig returns conservative defaults (weekly Sunday 10:00 audit, battery-safe).
func DefaultAutoPilotConfig() AutoPilotConfig {
	return AutoPilotConfig{
		Enabled:                   false,
		Mode:                      "audit",
		Frequency:                 "weekly",
		DayOfWeek:                 0,
		DayOfMonth:                1,
		TimeOfDay:                 "10:00",
		IncludeSystemTemp:         true,
		IncludeObsoleteInstallers: true,
		SkipOnBattery:             true,
		MinReclaimMB:              100,
	}
}

// NormalizeAutoPilotConfig clamps schedule fields to valid bounds while keeping user choices intact.
func NormalizeAutoPilotConfig(cfg AutoPilotConfig) AutoPilotConfig {
	switch strings.ToLower(strings.TrimSpace(cfg.Mode)) {
	case "clean":
		cfg.Mode = "clean"
	default:
		cfg.Mode = "audit"
	}

	switch strings.ToLower(strings.TrimSpace(cfg.Frequency)) {
	case "daily":
		cfg.Frequency = "daily"
	case "monthly":
		cfg.Frequency = "monthly"
	default:
		cfg.Frequency = "weekly"
	}

	if cfg.DayOfWeek < 0 || cfg.DayOfWeek > 6 {
		cfg.DayOfWeek = 0
	}
	if cfg.DayOfMonth < 1 {
		cfg.DayOfMonth = 1
	} else if cfg.DayOfMonth > 28 {
		// Clamp to 28 so monthly tasks fire reliably in February.
		cfg.DayOfMonth = 28
	}

	h, m := parseAutoPilotTimeOfDay(cfg.TimeOfDay)
	cfg.TimeOfDay = fmt.Sprintf("%02d:%02d", h, m)

	if cfg.MinReclaimMB < 0 {
		cfg.MinReclaimMB = 0
	} else if cfg.MinReclaimMB > 102400 {
		cfg.MinReclaimMB = 102400
	}

	if !cfg.Enabled {
		cfg.Paused = false
	}

	if !cfg.IncludeSystemTemp && !cfg.IncludeObsoleteInstallers {
		cfg.IncludeSystemTemp = true
	}
	return cfg
}

func parseAutoPilotTimeOfDay(raw string) (int, int) {
	parts := strings.Split(strings.TrimSpace(raw), ":")
	if len(parts) != 2 {
		return 10, 0
	}
	h, hErr := strconv.Atoi(parts[0])
	m, mErr := strconv.Atoi(parts[1])
	if hErr != nil || mErr != nil || h < 0 || h > 23 || m < 0 || m > 59 {
		return 10, 0
	}
	return h, m
}

// ComputeNextAutoPilotRun computes the next local fire timestamp for an active AutoPilotConfig.
func ComputeNextAutoPilotRun(cfg AutoPilotConfig, now time.Time) time.Time {
	norm := NormalizeAutoPilotConfig(cfg)
	if !norm.Enabled || norm.Paused {
		return time.Time{}
	}
	h, m := parseAutoPilotTimeOfDay(norm.TimeOfDay)
	loc := now.Location()

	switch norm.Frequency {
	case "daily":
		candidate := time.Date(now.Year(), now.Month(), now.Day(), h, m, 0, 0, loc)
		if !candidate.After(now) {
			candidate = candidate.AddDate(0, 0, 1)
		}
		return candidate

	case "monthly":
		candidate := time.Date(now.Year(), now.Month(), norm.DayOfMonth, h, m, 0, 0, loc)
		if !candidate.After(now) {
			candidate = candidate.AddDate(0, 1, 0)
		}
		return candidate

	default:
		daysAhead := (norm.DayOfWeek - int(now.Weekday()) + 7) % 7
		candidate := time.Date(now.Year(), now.Month(), now.Day(), h, m, 0, 0, loc).AddDate(0, 0, daysAhead)
		if !candidate.After(now) {
			candidate = candidate.AddDate(0, 0, 7)
		}
		return candidate
	}
}

func escapeXMLText(val string) string {
	var buf bytes.Buffer
	_ = xml.EscapeText(&buf, []byte(val))
	return buf.String()
}

// BuildAutoPilotTaskXML renders a Task Scheduler 1.2 XML definition executing Saken CLI under LeastPrivilege.
func BuildAutoPilotTaskXML(exePath string, cfg AutoPilotConfig) (string, error) {
	cleanExe := strings.TrimSpace(strings.Trim(exePath, `"`))
	if cleanExe == "" {
		return "", fmt.Errorf("missing Saken executable path for Auto-Pilot task")
	}
	if strings.ContainsAny(cleanExe, "\x00\r\n*?<>|\"") || strings.HasPrefix(cleanExe, `\\`) || strings.HasPrefix(cleanExe, `//`) {
		return "", fmt.Errorf("unsafe or network Saken executable path for Auto-Pilot task")
	}
	isWinDriveExe := len(cleanExe) >= 3 &&
		((cleanExe[0] >= 'A' && cleanExe[0] <= 'Z') || (cleanExe[0] >= 'a' && cleanExe[0] <= 'z')) &&
		cleanExe[1] == ':' && (cleanExe[2] == '\\' || cleanExe[2] == '/')
	isPosixExe := strings.HasPrefix(cleanExe, "/")
	if !isWinDriveExe && !isPosixExe {
		return "", fmt.Errorf("Saken executable path must be an absolute local path")
	}
	if isWinDriveExe && !strings.EqualFold(filepath.Ext(cleanExe), ".exe") {
		return "", fmt.Errorf("Saken executable path must point to a .exe binary")
	}
	norm := NormalizeAutoPilotConfig(cfg)
	nextRun := ComputeNextAutoPilotRun(norm, time.Now())
	if nextRun.IsZero() {
		h, m := parseAutoPilotTimeOfDay(norm.TimeOfDay)
		now := time.Now()
		nextRun = time.Date(now.Year(), now.Month(), now.Day(), h, m, 0, 0, now.Location())
	}

	var scheduleBlock string
	switch norm.Frequency {
	case "daily":
		scheduleBlock = `      <ScheduleByDay>
        <DaysInterval>1</DaysInterval>
      </ScheduleByDay>`
	case "monthly":
		scheduleBlock = fmt.Sprintf(`      <ScheduleByMonth>
        <DaysOfMonth>
          <Day>%d</Day>
        </DaysOfMonth>
        <Months>
          <January /><February /><March /><April /><May /><June />
          <July /><August /><September /><October /><November /><December />
        </Months>
      </ScheduleByMonth>`, norm.DayOfMonth)
	default:
		dayTag := xmlWeekdayTags[norm.DayOfWeek]
		scheduleBlock = fmt.Sprintf(`      <ScheduleByWeek>
        <DaysOfWeek>
          <%s />
        </DaysOfWeek>
        <WeeksInterval>1</WeeksInterval>
      </ScheduleByWeek>`, dayTag)
	}

	disallowBattery := "false"
	if norm.SkipOnBattery {
		disallowBattery = "true"
	}

	taskEnabled := "true"
	if norm.Paused {
		taskEnabled = "false"
	}

	doc := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-16"?>
<Task version="1.2" xmlns="http://schemas.microsoft.com/windows/2004/02/mit/task">
  <RegistrationInfo>
    <Author>Saken Uninstaller</Author>
    <Description>Zero-RAM scheduled maintenance via Saken Uninstaller CLI (audit or safe temp/installer cleanup).</Description>
  </RegistrationInfo>
  <Triggers>
    <CalendarTrigger>
      <StartBoundary>%s</StartBoundary>
      <Enabled>true</Enabled>
%s
    </CalendarTrigger>
  </Triggers>
  <Principals>
    <Principal id="Author">
      <LogonType>InteractiveToken</LogonType>
      <RunLevel>LeastPrivilege</RunLevel>
    </Principal>
  </Principals>
  <Settings>
    <MultipleInstancesPolicy>IgnoreNew</MultipleInstancesPolicy>
    <DisallowStartIfOnBatteries>%s</DisallowStartIfOnBatteries>
    <StopIfGoingOnBatteries>false</StopIfGoingOnBatteries>
    <AllowHardTerminate>true</AllowHardTerminate>
    <StartWhenAvailable>true</StartWhenAvailable>
    <RunOnlyIfNetworkAvailable>false</RunOnlyIfNetworkAvailable>
    <AllowStartOnDemand>true</AllowStartOnDemand>
    <Enabled>%s</Enabled>
    <Hidden>true</Hidden>
    <ExecutionTimeLimit>PT15M</ExecutionTimeLimit>
    <Priority>7</Priority>
  </Settings>
  <Actions Context="Author">
    <Exec>
      <Command>%s</Command>
      <Arguments>cli autopilot run --scheduled --no-elevate</Arguments>
    </Exec>
  </Actions>
</Task>
`, nextRun.Format("2006-01-02T15:04:05"), scheduleBlock, disallowBattery, taskEnabled, escapeXMLText(cleanExe))

	return doc, nil
}

// DetectAutoPilotDrift compares Saken's saved config against live Windows Task Scheduler state.
func DetectAutoPilotDrift(cfg AutoPilotConfig, taskInstalled bool, taskEnabled bool) string {
	norm := NormalizeAutoPilotConfig(cfg)
	switch {
	case norm.Enabled && !taskInstalled:
		return "missing_externally"
	case norm.Enabled && !norm.Paused && taskInstalled && !taskEnabled:
		return "disabled_externally"
	case norm.Enabled && norm.Paused && taskInstalled && taskEnabled:
		return "enabled_externally"
	case !norm.Enabled && taskInstalled:
		return "orphaned_task"
	default:
		return ""
	}
}
