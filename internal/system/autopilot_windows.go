//go:build windows

package system

import (
	"context"
	"encoding/xml"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func parseAutoPilotTaskXML(raw []byte, currentExePath string) (enabled bool, exeMismatch bool) {
	utf8Data := decodeTaskXMLToUTF8(raw)
	var parsed rawScheduledTaskXML
	if err := xml.Unmarshal(utf8Data, &parsed); err != nil {
		return false, false
	}

	enabled = !strings.EqualFold(strings.TrimSpace(parsed.Settings.Enabled), "false")
	curr := strings.TrimSpace(currentExePath)
	if curr != "" && len(parsed.Actions.Exec) > 0 {
		cmd := strings.Trim(strings.TrimSpace(parsed.Actions.Exec[0].Command), `"`)
		if cmd != "" && !strings.EqualFold(filepath.Clean(cmd), filepath.Clean(curr)) {
			exeMismatch = true
		}
	}
	return enabled, exeMismatch
}

// SyncAutoPilotScheduledTask creates, updates, or deletes the Windows Task Scheduler entry for Auto-Pilot.
func SyncAutoPilotScheduledTask(ctx context.Context, exePath string, cfg AutoPilotConfig) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if !cfg.Enabled {
		return DeleteAutoPilotTask(ctx)
	}

	cleanExe := filepath.Clean(stripExtendedWinPrefix(strings.TrimSpace(strings.Trim(exePath, `"`))))
	if cleanExe == "" || hasUnsafePathChars(cleanExe) || isUNCPath(cleanExe) {
		return fmt.Errorf("invalid executable path for Auto-Pilot task")
	}
	exeInfo, exeErr := os.Lstat(toExtendedWinPath(cleanExe))
	if exeErr != nil || exeInfo.IsDir() || !exeInfo.Mode().IsRegular() || isReparseOrSymlinkMode(exeInfo.Mode()) || isPathReparsePoint(cleanExe) {
		return fmt.Errorf("Saken executable path is missing or invalid: %s", cleanExe)
	}

	schtasks := systemExePath(`System32\schtasks.exe`, "schtasks.exe")
	xmlDoc, err := BuildAutoPilotTaskXML(cleanExe, cfg)
	if err != nil {
		return err
	}
	privateTmp := filepath.Join(ResolveAppDataDir(), "tmp")
	if hasReparseAncestor(privateTmp) || isPathReparsePoint(privateTmp) {
		return fmt.Errorf("refusing symlink or NTFS junction temp dir for Auto-Pilot XML: %s", privateTmp)
	}
	if mkErr := os.MkdirAll(privateTmp, 0o700); mkErr != nil {
		return fmt.Errorf("create private temp dir for Auto-Pilot XML: %w", mkErr)
	}
	if isPathReparsePoint(privateTmp) {
		return fmt.Errorf("refusing symlink or NTFS junction temp dir for Auto-Pilot XML: %s", privateTmp)
	}
	tmp, err := os.CreateTemp(privateTmp, "saken-autopilot-*.xml")
	if err != nil {
		return fmt.Errorf("create temp task XML: %w", err)
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)

	if _, writeErr := tmp.Write(encodeUTF16LEWithBOM(xmlDoc)); writeErr != nil {
		_ = tmp.Close()
		return fmt.Errorf("write temp task XML: %w", writeErr)
	}
	_ = tmp.Close()

	out, runErr := hiddenCmd(ctx, schtasks, "/Create", "/TN", AutoPilotTaskName, "/XML", tmpPath, "/F").CombinedOutput()
	if runErr != nil {
		return fmt.Errorf("register Auto-Pilot scheduled task: %w (%s)", runErr, strings.TrimSpace(string(out)))
	}
	return nil
}

func autoPilotTaskExists(ctx context.Context, schtasks string) bool {
	_, err := hiddenCmd(ctx, schtasks, "/Query", "/TN", AutoPilotTaskName).CombinedOutput()
	return err == nil
}

// DeleteAutoPilotTask deletes SakenAutoPilot from Windows Task Scheduler if present.
func DeleteAutoPilotTask(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	schtasks := systemExePath(`System32\schtasks.exe`, "schtasks.exe")
	// Query first so absence of the task on any OS locale never produces a false deletion error.
	if !autoPilotTaskExists(ctx, schtasks) {
		return nil
	}
	out, err := hiddenCmd(ctx, schtasks, "/Delete", "/TN", AutoPilotTaskName, "/F").CombinedOutput()
	if err != nil {
		return fmt.Errorf("remove Auto-Pilot scheduled task: %w (%s)", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// SetAutoPilotTaskPaused enables or disables SakenAutoPilot without deleting its schedule definition.
func SetAutoPilotTaskPaused(ctx context.Context, paused bool) error {
	if ctx == nil {
		ctx = context.Background()
	}
	schtasks := systemExePath(`System32\schtasks.exe`, "schtasks.exe")
	if !autoPilotTaskExists(ctx, schtasks) {
		return fmt.Errorf("Auto-Pilot task %s is not registered in Windows Task Scheduler", AutoPilotTaskName)
	}
	flag := "/ENABLE"
	if paused {
		flag = "/DISABLE"
	}
	out, err := hiddenCmd(ctx, schtasks, "/Change", "/TN", AutoPilotTaskName, flag).CombinedOutput()
	if err != nil {
		return fmt.Errorf("update Auto-Pilot task state: %w (%s)", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// StopAutoPilotTask terminates a currently executing SakenAutoPilot Windows task instance if running.
func StopAutoPilotTask(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	schtasks := systemExePath(`System32\schtasks.exe`, "schtasks.exe")
	if !autoPilotTaskExists(ctx, schtasks) {
		return nil
	}
	// /End succeeds if stopped and returns non-zero when already idle; ignore idle noise.
	_, _ = hiddenCmd(ctx, schtasks, "/End", "/TN", AutoPilotTaskName).CombinedOutput()
	return nil
}

// QueryAutoPilotTaskStatus inspects whether SakenAutoPilot exists in Windows Task Scheduler and matches currentExePath.
func QueryAutoPilotTaskStatus(ctx context.Context, currentExePath string) (installed bool, enabled bool, exeMismatch bool) {
	if ctx == nil {
		ctx = context.Background()
	}
	schtasks := systemExePath(`System32\schtasks.exe`, "schtasks.exe")
	out, err := hiddenCmd(ctx, schtasks, "/Query", "/TN", AutoPilotTaskName, "/XML").Output()
	if err != nil {
		return false, false, false
	}
	enabled, exeMismatch = parseAutoPilotTaskXML(out, currentExePath)
	return true, enabled, exeMismatch
}
