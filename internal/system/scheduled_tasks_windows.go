//go:build windows

package system

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/xml"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf16"

	"golang.org/x/sys/windows"
)

type rawScheduledTaskXML struct {
	RegistrationInfo struct {
		Author      string `xml:"Author"`
		Description string `xml:"Description"`
		URI         string `xml:"URI"`
	} `xml:"RegistrationInfo"`
	Triggers struct {
		Boot         []struct{} `xml:"BootTrigger"`
		Logon        []struct{} `xml:"LogonTrigger"`
		Calendar     []struct{} `xml:"CalendarTrigger"`
		Time         []struct{} `xml:"TimeTrigger"`
		Idle         []struct{} `xml:"IdleTrigger"`
		Event        []struct{} `xml:"EventTrigger"`
		Registration []struct{} `xml:"RegistrationTrigger"`
		Session      []struct{} `xml:"SessionStateChangeTrigger"`
	} `xml:"Triggers"`
	Settings struct {
		Enabled string `xml:"Enabled"`
	} `xml:"Settings"`
	Actions struct {
		Exec []struct {
			Command   string `xml:"Command"`
			Arguments string `xml:"Arguments"`
		} `xml:"Exec"`
	} `xml:"Actions"`
}

func decodeTaskXMLToUTF8(raw []byte) []byte {
	if len(raw) >= 2 && raw[0] == 0xFF && raw[1] == 0xFE {
		body := raw[2:]
		u16 := make([]uint16, len(body)/2)
		for i := 0; i < len(u16); i++ {
			u16[i] = binary.LittleEndian.Uint16(body[i*2:])
		}
		text := string(utf16.Decode(u16))
		text = strings.Replace(text, `encoding="UTF-16"`, `encoding="UTF-8"`, 1)
		text = strings.Replace(text, `encoding="utf-16"`, `encoding="UTF-8"`, 1)
		return []byte(text)
	}
	if len(raw) >= 3 && raw[0] == 0xEF && raw[1] == 0xBB && raw[2] == 0xBF {
		raw = raw[3:]
	}
	return bytes.ReplaceAll(raw, []byte(`encoding="UTF-16"`), []byte(`encoding="UTF-8"`))
}

func summarizeTaskTriggers(tr rawScheduledTaskXML) string {
	var parts []string
	if len(tr.Triggers.Logon) > 0 {
		parts = append(parts, "Logon")
	}
	if len(tr.Triggers.Boot) > 0 {
		parts = append(parts, "Startup")
	}
	if len(tr.Triggers.Calendar) > 0 || len(tr.Triggers.Time) > 0 {
		parts = append(parts, "Schedule")
	}
	if len(tr.Triggers.Event) > 0 {
		parts = append(parts, "Event")
	}
	if len(tr.Triggers.Idle) > 0 {
		parts = append(parts, "Idle")
	}
	if len(tr.Triggers.Session) > 0 {
		parts = append(parts, "Session")
	}
	if len(tr.Triggers.Registration) > 0 {
		parts = append(parts, "Registration")
	}
	if len(parts) == 0 {
		return "Manual"
	}
	return strings.Join(parts, " · ")
}

func isProtectedTaskPath(taskPath string) bool {
	return !isSafeScheduledTaskDeleteTarget(taskPath)
}

func parseScheduledTaskXML(raw []byte, taskPath string) (ScheduledTaskItem, error) {
	utf8XML := decodeTaskXMLToUTF8(raw)
	var doc rawScheduledTaskXML
	if err := xml.Unmarshal(utf8XML, &doc); err != nil {
		return ScheduledTaskItem{}, fmt.Errorf("parse task XML %s: %w", taskPath, err)
	}

	if strings.TrimSpace(taskPath) == "" && strings.TrimSpace(doc.RegistrationInfo.URI) != "" {
		taskPath = strings.TrimSpace(doc.RegistrationInfo.URI)
	}
	if !strings.HasPrefix(taskPath, `\`) {
		taskPath = `\` + taskPath
	}

	enabled := true
	if rawEnabled := strings.ToLower(strings.TrimSpace(doc.Settings.Enabled)); rawEnabled == "false" || rawEnabled == "0" {
		enabled = false
	}

	cmd := ""
	args := ""
	if len(doc.Actions.Exec) > 0 {
		cmd = strings.TrimSpace(doc.Actions.Exec[0].Command)
		args = strings.TrimSpace(doc.Actions.Exec[0].Arguments)
	}

	binPath := extractContextMenuBinary(cmd)
	if binPath == "" && cmd != "" {
		expanded := strings.TrimSpace(strings.Trim(expandWinEnvVars(cmd), `"`))
		if filepath.IsAbs(expanded) {
			binPath = filepath.Clean(expanded)
		}
	}
	orphaned := isLocalBinaryMissing(binPath)

	dir := filepath.Dir(taskPath)
	if dir == "." || dir == "" {
		dir = `\`
	}
	name := filepath.Base(taskPath)
	author := strings.TrimSpace(doc.RegistrationInfo.Author)

	safety := "safe"
	if isProtectedTaskPath(taskPath) {
		safety = "protected"
	} else if !orphaned && strings.Contains(strings.ToLower(author), "microsoft") {
		safety = "caution"
	}

	return ScheduledTaskItem{
		ID:             "task:" + strings.ToLower(taskPath),
		Name:           name,
		TaskPath:       taskPath,
		Folder:         dir,
		Author:         author,
		Description:    strings.TrimSpace(doc.RegistrationInfo.Description),
		Command:        cmd,
		Arguments:      args,
		BinaryPath:     binPath,
		TriggerSummary: summarizeTaskTriggers(doc),
		Enabled:        enabled,
		IsOrphaned:     orphaned,
		Safety:         safety,
	}, nil
}

func windowsTasksRootDir() string {
	sysRoot := strings.TrimSpace(os.Getenv("SystemRoot"))
	if sysRoot == "" {
		sysRoot = `C:\Windows`
	}
	return filepath.Join(sysRoot, "System32", "Tasks")
}

// ListScheduledTasks enumerates non-core scheduled tasks from System32\Tasks XML definitions.
func ListScheduledTasks(ctx context.Context) ([]ScheduledTaskItem, error) {
	report, err := ListScheduledTasksReport(ctx)
	return report.Tasks, err
}

// ListScheduledTasksReport enumerates non-core scheduled tasks and reports how many XML files failed ACL permission checks.
func ListScheduledTasksReport(ctx context.Context) (ScheduledTaskScanResult, error) {
	tasksDir := windowsTasksRootDir()
	if !dirExists(tasksDir) {
		return ScheduledTaskScanResult{Tasks: []ScheduledTaskItem{}}, nil
	}

	isElevated := windows.GetCurrentProcessToken().IsElevated()
	sigCache := make(map[string]FileSignatureInfo)
	items := make([]ScheduledTaskItem, 0, 64)
	skippedByACL := 0

	protectedRoot := normalizeWinPath(filepath.Join(tasksDir, "Microsoft", "Windows"))

	walkErr := filepath.WalkDir(tasksDir, func(path string, d fs.DirEntry, inErr error) error {
		if ctx != nil && ctx.Err() != nil {
			return ctx.Err()
		}
		if inErr != nil {
			if errors.Is(inErr, os.ErrPermission) || errors.Is(inErr, windows.ERROR_ACCESS_DENIED) {
				skippedByACL++
			}
			return nil
		}
		if d.IsDir() {
			if normalizeWinPath(path) == protectedRoot {
				return filepath.SkipDir
			}
			return nil
		}

		info, infoErr := d.Info()
		if infoErr != nil {
			if errors.Is(infoErr, os.ErrPermission) || errors.Is(infoErr, windows.ERROR_ACCESS_DENIED) {
				skippedByACL++
			}
			return nil
		}
		if !info.Mode().IsRegular() || info.Size() == 0 || info.Size() > 512*1024 {
			return nil
		}

		rel, relErr := filepath.Rel(tasksDir, path)
		if relErr != nil || rel == "." {
			return nil
		}
		taskPath := `\` + filepath.ToSlash(rel)
		taskPath = strings.ReplaceAll(taskPath, "/", `\`)

		raw, readErr := os.ReadFile(path)
		if readErr != nil {
			if errors.Is(readErr, os.ErrPermission) || errors.Is(readErr, windows.ERROR_ACCESS_DENIED) {
				skippedByACL++
			}
			return nil
		}
		item, parseErr := parseScheduledTaskXML(raw, taskPath)
		if parseErr != nil {
			return nil
		}
		if len(item.Command) == 0 {
			return nil
		}

		if item.BinaryPath != "" && !item.IsOrphaned && filepath.IsAbs(item.BinaryPath) {
			lowBin := strings.ToLower(item.BinaryPath)
			if cached, ok := sigCache[lowBin]; ok {
				item.SignatureStatus = cached.Status
				item.SignatureSigner = cached.Signer
			} else {
				sig := VerifyFileSignature(item.BinaryPath)
				sigCache[lowBin] = sig
				item.SignatureStatus = sig.Status
				item.SignatureSigner = sig.Signer
			}
		}
		item.NeedsAdmin = !isElevated
		items = append(items, item)
		return nil
	})
	if walkErr != nil {
		return ScheduledTaskScanResult{}, walkErr
	}

	sort.Slice(items, func(i, j int) bool {
		if items[i].IsOrphaned != items[j].IsOrphaned {
			return items[i].IsOrphaned
		}
		if items[i].Enabled != items[j].Enabled {
			return items[i].Enabled
		}
		li, lj := strings.ToLower(items[i].Name), strings.ToLower(items[j].Name)
		if li == lj {
			return items[i].TaskPath < items[j].TaskPath
		}
		return li < lj
	})
	return ScheduledTaskScanResult{
		Tasks:        items,
		SkippedByACL: skippedByACL,
	}, nil
}

func validateSafeTaskPath(rawPath string) (string, error) {
	trimmed := strings.TrimSpace(rawPath)
	if trimmed == "" || !strings.HasPrefix(trimmed, `\`) {
		return "", fmt.Errorf("invalid scheduled task path: %s", rawPath)
	}
	if hasUnsafePathChars(trimmed) || strings.ContainsAny(trimmed, "/:*?\"<>|`") || strings.Contains(trimmed, `\\`) || strings.Contains(trimmed, "..") {
		return "", fmt.Errorf("unsafe characters in scheduled task path: %s", rawPath)
	}
	if !isSafeScheduledTaskDeleteTarget(trimmed) {
		return "", fmt.Errorf("refusing to modify protected Windows system task: %s", trimmed)
	}
	return trimmed, nil
}

// SetScheduledTaskEnabled enables or disables a non-core Windows Scheduled Task via schtasks.exe.
func SetScheduledTaskEnabled(ctx context.Context, taskPath string, enabled bool) error {
	cleanPath, err := validateSafeTaskPath(taskPath)
	if err != nil {
		return err
	}
	if ctx == nil {
		ctx = context.Background()
	}

	modeFlag := "/DISABLE"
	if enabled {
		modeFlag = "/ENABLE"
	}

	schtasks := systemExePath(`System32\schtasks.exe`, "schtasks.exe")
	out, runErr := hiddenCmd(ctx, schtasks, "/Change", "/TN", cleanPath, modeFlag).CombinedOutput()
	if runErr != nil {
		msg := strings.TrimSpace(string(out))
		if msg == "" {
			return fmt.Errorf("schtasks change failed: %w", runErr)
		}
		return fmt.Errorf("%s", msg)
	}
	return nil
}

func resolveSafeTaskXMLFile(taskPath string) (string, error) {
	return resolveSafeTaskXMLFileUnder(windowsTasksRootDir(), taskPath)
}

func resolveSafeTaskXMLFileUnder(tasksRoot, taskPath string) (string, error) {
	cleanRoot := filepath.Clean(strings.TrimSpace(tasksRoot))
	if cleanRoot == "" || isUNCPath(cleanRoot) {
		return "", fmt.Errorf("invalid tasks root directory")
	}
	trimmed := strings.TrimSpace(taskPath)
	if trimmed == "" || hasUnsafePathChars(trimmed) || isUNCPath(trimmed) || strings.ContainsAny(trimmed, `/:*?<>|"`) {
		return "", fmt.Errorf("invalid scheduled task path: %s", taskPath)
	}
	rel := strings.TrimLeft(trimmed, `\`)
	if rel == "" {
		return "", fmt.Errorf("empty scheduled task path")
	}
	parts := strings.Split(rel, `\`)
	for _, seg := range parts {
		if seg == "" || seg == "." || seg == ".." {
			return "", fmt.Errorf("unsafe scheduled task path segment: %s", taskPath)
		}
	}
	xmlFile := filepath.Clean(filepath.Join(append([]string{cleanRoot}, parts...)...))
	if !isStrictSubpath(cleanRoot, xmlFile) {
		return "", fmt.Errorf("scheduled task path escapes Tasks root: %s", taskPath)
	}
	info, err := os.Lstat(toExtendedWinPath(xmlFile))
	if err != nil {
		return "", err
	}
	if info.IsDir() || !info.Mode().IsRegular() || isReparseOrSymlinkMode(info.Mode()) || isPathReparsePoint(xmlFile) {
		return "", fmt.Errorf("refusing non-regular or reparse-point task XML: %s", xmlFile)
	}
	return xmlFile, nil
}

// DeleteScheduledTask backs up the task's XML definition to backupDir and deletes the task via schtasks.exe.
func DeleteScheduledTask(ctx context.Context, taskPath string, backupDir string) (string, error) {
	cleanPath, err := validateSafeTaskPath(taskPath)
	if err != nil {
		return "", err
	}
	if ctx == nil {
		ctx = context.Background()
	}

	var backupPath string
	if strings.TrimSpace(backupDir) != "" {
		xmlFile, xmlErr := resolveSafeTaskXMLFile(cleanPath)
		if xmlErr != nil {
			if !os.IsNotExist(xmlErr) {
				return "", fmt.Errorf("resolve scheduled task XML for backup: %w", xmlErr)
			}
		} else {
			raw, readErr := os.ReadFile(xmlFile)
			if readErr != nil {
				return "", fmt.Errorf("read scheduled task XML for backup: %w", readErr)
			}
			if len(raw) > 0 {
				if mkErr := os.MkdirAll(backupDir, 0o755); mkErr != nil {
					return "", fmt.Errorf("create task backup dir: %w", mkErr)
				}
				prefix := sanitizeBackupPrefix("task_" + filepath.Base(cleanPath))
				baseName := fmt.Sprintf("%s_%s", prefix, time.Now().Format("20060102_150405"))
				var saved bool
				for attempt := 0; attempt < 1000; attempt++ {
					fileName := baseName + ".xml"
					if attempt > 0 {
						fileName = fmt.Sprintf("%s_%d.xml", baseName, attempt)
					}
					candidate := filepath.Join(backupDir, fileName)
					f, openErr := os.OpenFile(candidate, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
					if openErr != nil {
						if os.IsExist(openErr) {
							continue
						}
						return "", fmt.Errorf("save scheduled task backup: %w", openErr)
					}
					_, writeErr := f.Write(raw)
					closeErr := f.Close()
					if writeErr != nil {
						_ = os.Remove(candidate)
						return "", fmt.Errorf("save scheduled task backup: %w", writeErr)
					}
					if closeErr != nil {
						_ = os.Remove(candidate)
						return "", fmt.Errorf("save scheduled task backup: %w", closeErr)
					}
					backupPath = candidate
					saved = true
					break
				}
				if !saved {
					return "", fmt.Errorf("save scheduled task backup: could not allocate unique backup filename")
				}
			}
		}
	}

	schtasks := systemExePath(`System32\schtasks.exe`, "schtasks.exe")
	out, runErr := hiddenCmd(ctx, schtasks, "/Delete", "/TN", cleanPath, "/F").CombinedOutput()
	if runErr != nil {
		msg := strings.TrimSpace(string(out))
		if msg == "" {
			return backupPath, fmt.Errorf("schtasks delete failed: %w", runErr)
		}
		return backupPath, fmt.Errorf("%s", msg)
	}
	return backupPath, nil
}
