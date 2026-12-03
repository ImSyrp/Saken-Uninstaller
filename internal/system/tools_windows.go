//go:build windows

package system

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
)

const (
	maxCustomWindowsTools = 50
	customToolIDPrefix    = "custom-"
)

var msSettingsURIRegexp = regexp.MustCompile(`(?i)^ms-settings:[a-z0-9_-]{1,64}$`)

type windowsToolSpec struct {
	tool       WindowsTool
	iconSource string
	iconIndex  int
	launcher   func() error
}

var (
	builtinToolsOnce   sync.Once
	cachedBuiltinTools []WindowsTool
)

func windowsToolSpecs() []windowsToolSpec {
	winDir := windowsRootDir()
	sys32 := filepath.Join(winDir, "System32")
	runExe := func(exe string, args ...string) func() error {
		return func() error {
			return exec.Command(exe, args...).Start()
		}
	}
	runSys32 := func(bin string, args ...string) func() error {
		return runExe(filepath.Join(sys32, bin), args...)
	}
	runMMC := func(msc string) func() error {
		return runSys32("mmc.exe", filepath.Join(sys32, msc))
	}

	return []windowsToolSpec{
		{
			tool: WindowsTool{
				ID:          "taskmgr",
				Name:        "Task Manager",
				Description: "Monitor live CPU, RAM, disk usage, processes, and startup apps",
				Category:    "Diagnostics",
			},
			iconSource: filepath.Join(sys32, "Taskmgr.exe"),
			launcher:   runSys32("Taskmgr.exe"),
		},
		{
			tool: WindowsTool{
				ID:          "resmon",
				Name:        "Resource Monitor",
				Description: "Inspect real-time disk I/O, network sockets, and memory handles",
				Category:    "Diagnostics",
			},
			iconSource: filepath.Join(sys32, "perfmon.exe"),
			launcher:   runSys32("resmon.exe"),
		},
		{
			tool: WindowsTool{
				ID:          "reliability",
				Name:        "Reliability Monitor",
				Description: "Inspect Windows crash, hardware error, and update stability timeline",
				Category:    "Diagnostics",
			},
			iconSource: filepath.Join(sys32, "perfmon.exe"),
			launcher:   runSys32("perfmon.exe", "/rel"),
		},
		{
			tool: WindowsTool{
				ID:          "msinfo32",
				Name:        "System Information",
				Description: "View hardware summary, drivers, and Windows environment details",
				Category:    "Diagnostics",
			},
			iconSource: filepath.Join(sys32, "msinfo32.exe"),
			launcher:   runSys32("msinfo32.exe"),
		},
		{
			tool: WindowsTool{
				ID:          "eventvwr",
				Name:        "Event Viewer",
				Description: "Browse Windows system, security, and application error logs",
				Category:    "Diagnostics",
			},
			iconSource: filepath.Join(sys32, "eventvwr.exe"),
			launcher:   runMMC("eventvwr.msc"),
		},
		{
			tool: WindowsTool{
				ID:          "services",
				Name:        "Services Manager",
				Description: "Configure Windows background services and startup types",
				Category:    "System",
			},
			iconSource: filepath.Join(sys32, "filemgmt.dll"),
			launcher:   runMMC("services.msc"),
		},
		{
			tool: WindowsTool{
				ID:          "taskschd",
				Name:        "Task Scheduler",
				Description: "Inspect and manage scheduled background triggers and automated tasks",
				Category:    "System",
			},
			iconSource: filepath.Join(sys32, "mmc.exe"),
			launcher:   runMMC("taskschd.msc"),
		},
		{
			tool: WindowsTool{
				ID:          "firewall",
				Name:        "Windows Firewall (Advanced)",
				Description: "Configure inbound and outbound network firewall rules directly",
				Category:    "System",
			},
			iconSource: filepath.Join(sys32, "FirewallControlPanel.dll"),
			launcher:   runMMC("wf.msc"),
		},
		{
			tool: WindowsTool{
				ID:          "regedit",
				Name:        "Registry Editor",
				Description: "Inspect and edit Windows Registry keys directly",
				Category:    "System",
			},
			iconSource: filepath.Join(winDir, "regedit.exe"),
			launcher:   runExe(filepath.Join(winDir, "regedit.exe")),
		},
		{
			tool: WindowsTool{
				ID:          "devmgmt",
				Name:        "Device Manager",
				Description: "Inspect hardware devices, drivers, and error codes",
				Category:    "System",
			},
			iconSource: filepath.Join(sys32, "devmgr.dll"),
			iconIndex:  4,
			launcher:   runMMC("devmgmt.msc"),
		},
		{
			tool: WindowsTool{
				ID:          "msconfig",
				Name:        "System Configuration",
				Description: "Manage boot options and diagnostic startup settings",
				Category:    "System",
			},
			iconSource: filepath.Join(sys32, "msconfig.exe"),
			launcher:   runSys32("msconfig.exe"),
		},
		{
			tool: WindowsTool{
				ID:          "diskmgmt",
				Name:        "Disk Management",
				Description: "View partitions, drive letters, and disk health status",
				Category:    "Storage & Recovery",
			},
			iconSource: filepath.Join(sys32, "dmdskres.dll"),
			launcher:   runMMC("diskmgmt.msc"),
		},
		{
			tool: WindowsTool{
				ID:          "cleanmgr",
				Name:        "Windows Disk Cleanup",
				Description: "Run Microsoft's built-in Disk Cleanup utility (including WinSxS)",
				Category:    "Storage & Recovery",
			},
			iconSource: filepath.Join(sys32, "cleanmgr.exe"),
			launcher:   runSys32("cleanmgr.exe"),
		},
		{
			tool: WindowsTool{
				ID:          "rstrui",
				Name:        "System Restore",
				Description: "Create or restore a Windows System Restore Point",
				Category:    "Storage & Recovery",
			},
			iconSource: filepath.Join(sys32, "rstrui.exe"),
			launcher:   runSys32("rstrui.exe"),
		},
		{
			tool: WindowsTool{
				ID:          "sysprops",
				Name:        "System Properties & Env Vars",
				Description: "Open Advanced System Settings, virtual memory, and Environment Variables",
				Category:    "Storage & Recovery",
			},
			iconSource: filepath.Join(sys32, "SystemPropertiesAdvanced.exe"),
			launcher:   runSys32("SystemPropertiesAdvanced.exe"),
		},
		{
			tool: WindowsTool{
				ID:          "defender",
				Name:        "Windows Security",
				Description: "Open Microsoft Defender Antivirus and protection status",
				Category:    "Storage & Recovery",
			},
			iconSource: filepath.Join(sys32, "SecurityHealthSystray.exe"),
			launcher: func() error {
				return hiddenCmd(context.Background(), systemExePath(`System32\cmd.exe`, "cmd.exe"), "/c", "start", "", "windowsdefender:").Start()
			},
		},
	}
}

func getWindowsTools() []WindowsTool {
	builtinToolsOnce.Do(func() {
		specs := windowsToolSpecs()
		cached := make([]WindowsTool, len(specs))
		for i, s := range specs {
			tool := s.tool
			if s.iconSource != "" && fileExists(s.iconSource) {
				tool.IconDataURI = extractIconDataURI(s.iconSource, s.iconIndex)
			}
			cached[i] = tool
		}
		cachedBuiltinTools = cached
	})
	out := make([]WindowsTool, len(cachedBuiltinTools))
	copy(out, cachedBuiltinTools)
	return out
}

func launchWindowsTool(toolID string) error {
	for _, spec := range windowsToolSpecs() {
		if spec.tool.ID == toolID {
			return spec.launcher()
		}
	}
	return fmt.Errorf("unknown Windows tool: %s", toolID)
}

func containsShellMetachars(raw string) bool {
	return strings.ContainsAny(raw, "|&;><`\x00\r\n")
}

func isAllowedCustomToolExt(ext string) bool {
	switch strings.ToLower(strings.TrimSpace(ext)) {
	case ".exe", ".msc", ".cpl", ".lnk":
		return true
	default:
		return false
	}
}

func resolveCustomCommandTarget(rawCmd string) (cleaned string, isURI bool, err error) {
	trimmed := strings.TrimSpace(strings.Trim(rawCmd, `"`))
	if trimmed == "" {
		return "", false, fmt.Errorf("tool command or target path is required")
	}
	if containsShellMetachars(trimmed) {
		return "", false, fmt.Errorf("command contains unsupported control characters")
	}
	if msSettingsURIRegexp.MatchString(trimmed) {
		return strings.ToLower(trimmed), true, nil
	}
	if strings.Contains(trimmed, "://") {
		return "", false, fmt.Errorf("only local executables (.exe, .msc, .cpl, .lnk) or ms-settings: URIs are supported")
	}

	expanded := strings.TrimSpace(expandWindowsEnv(trimmed))
	if expanded == "" || hasUnsafePathChars(expanded) || containsShellMetachars(expanded) || isUNCPath(trimmed) || isUNCPath(expanded) {
		return "", false, fmt.Errorf("invalid executable or network tool path")
	}
	cleaned = filepath.Clean(stripExtendedWinPrefix(expanded))
	if !filepath.IsAbs(cleaned) || isUNCPath(cleaned) {
		return "", false, fmt.Errorf("tool target path must be a local absolute path")
	}
	if !isAllowedCustomToolExt(filepath.Ext(cleaned)) {
		return "", false, fmt.Errorf("only .exe, .msc, .cpl, .lnk targets or ms-settings: URIs are supported")
	}
	info, statErr := os.Lstat(toExtendedWinPath(cleaned))
	if statErr != nil || info.IsDir() || !info.Mode().IsRegular() || isReparseOrSymlinkMode(info.Mode()) || isPathReparsePoint(cleaned) {
		return "", false, fmt.Errorf("tool target file does not exist or is a reparse point: %s", cleaned)
	}
	return cleaned, false, nil
}

// ValidateCustomWindowsTool validates and normalizes a user-defined tool shortcut.
func ValidateCustomWindowsTool(tool CustomWindowsTool) (CustomWindowsTool, error) {
	name := strings.TrimSpace(tool.Name)
	if name == "" {
		return CustomWindowsTool{}, fmt.Errorf("tool name is required")
	}
	if len([]rune(name)) > 80 {
		return CustomWindowsTool{}, fmt.Errorf("tool name exceeds 80 characters")
	}

	desc := strings.TrimSpace(tool.Description)
	if len([]rune(desc)) > 200 {
		desc = string([]rune(desc)[:200])
	}

	args := strings.TrimSpace(tool.Args)
	if len([]rune(args)) > 512 {
		return CustomWindowsTool{}, fmt.Errorf("arguments exceed 512 characters")
	}
	if containsShellMetachars(args) {
		return CustomWindowsTool{}, fmt.Errorf("arguments contain unsupported shell characters")
	}

	cleanedCmd, isURI, err := resolveCustomCommandTarget(tool.Command)
	if err != nil {
		return CustomWindowsTool{}, err
	}
	if isURI && args != "" {
		return CustomWindowsTool{}, fmt.Errorf("ms-settings URIs cannot accept additional command-line arguments")
	}

	id := strings.TrimSpace(tool.ID)
	if !strings.HasPrefix(id, customToolIDPrefix) || len(id) <= len(customToolIDPrefix) || strings.ContainsAny(id, `/\ `) {
		id = customToolIDPrefix + strconv.FormatInt(time.Now().UnixNano(), 36)
	}

	return CustomWindowsTool{
		ID:          id,
		Name:        name,
		Description: desc,
		Command:     cleanedCmd,
		Args:        args,
	}, nil
}

// NormalizeCustomWindowsTools cleans persisted custom tool entries without probing disk availability.
func NormalizeCustomWindowsTools(tools []CustomWindowsTool) []CustomWindowsTool {
	if len(tools) == 0 {
		return []CustomWindowsTool{}
	}
	out := make([]CustomWindowsTool, 0, minInt(len(tools), maxCustomWindowsTools))
	seen := make(map[string]struct{}, len(tools))
	for _, raw := range tools {
		name := strings.TrimSpace(raw.Name)
		cmd := strings.TrimSpace(raw.Command)
		id := strings.TrimSpace(raw.ID)
		if name == "" || cmd == "" || !strings.HasPrefix(id, customToolIDPrefix) {
			continue
		}
		if containsShellMetachars(cmd) || containsShellMetachars(raw.Args) || hasUnsafePathChars(cmd) || isUNCPath(cmd) {
			continue
		}
		if strings.Contains(cmd, "://") && !msSettingsURIRegexp.MatchString(cmd) {
			continue
		}
		if !msSettingsURIRegexp.MatchString(cmd) && !isAllowedCustomToolExt(filepath.Ext(strings.Trim(cmd, `"`))) {
			continue
		}
		lowerID := strings.ToLower(id)
		if _, dup := seen[lowerID]; dup {
			continue
		}
		seen[lowerID] = struct{}{}
		out = append(out, CustomWindowsTool{
			ID:          id,
			Name:        name,
			Description: strings.TrimSpace(raw.Description),
			Command:     cmd,
			Args:        strings.TrimSpace(raw.Args),
		})
		if len(out) >= maxCustomWindowsTools {
			break
		}
	}
	return out
}

// SplitToolCommandArgs parses optional CLI arguments into argv tokens without invoking a shell.
func SplitToolCommandArgs(raw string) []string {
	var args []string
	var cur strings.Builder
	inToken := false
	inQuote := false

	for _, r := range raw {
		switch {
		case r == '"':
			inQuote = !inQuote
			inToken = true
		case unicode.IsSpace(r) && !inQuote:
			if inToken {
				args = append(args, cur.String())
				cur.Reset()
				inToken = false
			}
		default:
			cur.WriteRune(r)
			inToken = true
		}
	}
	if inToken {
		args = append(args, cur.String())
	}
	return args
}

// ResolveCustomWindowsTool converts a custom shortcut into a UI-ready WindowsTool with best-effort native icon extraction.
func ResolveCustomWindowsTool(tool CustomWindowsTool) WindowsTool {
	desc := strings.TrimSpace(tool.Description)
	if desc == "" {
		desc = tool.Command
		if tool.Args != "" {
			desc += " " + tool.Args
		}
	}

	resolved := WindowsTool{
		ID:          tool.ID,
		Name:        tool.Name,
		Description: desc,
		Category:    "Custom",
		Command:     tool.Command,
		Args:        tool.Args,
		IsCustom:    true,
	}

	trimmed := strings.TrimSpace(tool.Command)
	if msSettingsURIRegexp.MatchString(trimmed) {
		flows := filepath.Join(windowsRootDir(), "System32", "SystemSettingsAdminFlows.exe")
		if fileExists(flows) {
			resolved.IconDataURI = extractIconDataURI(flows, 0)
		}
		return resolved
	}

	expanded := strings.TrimSpace(expandWindowsEnv(trimmed))
	if expanded == "" || hasUnsafePathChars(expanded) || isUNCPath(trimmed) || isUNCPath(expanded) {
		return resolved
	}
	expanded = filepath.Clean(stripExtendedWinPrefix(expanded))
	switch strings.ToLower(filepath.Ext(expanded)) {
	case ".exe", ".cpl":
		if fileExists(expanded) {
			resolved.IconDataURI = extractIconDataURI(expanded, 0)
		}
	case ".lnk":
		if raw, err := readBoundedRegularFile(expanded, 512*1024); err == nil {
			if target := strings.TrimSpace(parseLnkLocalBasePath(raw)); target != "" && !isUNCPath(target) && fileExists(target) {
				resolved.IconDataURI = extractIconDataURI(target, 0)
			}
		}
	case ".msc":
		mmc := filepath.Join(windowsRootDir(), "System32", "mmc.exe")
		if fileExists(mmc) {
			resolved.IconDataURI = extractIconDataURI(mmc, 0)
		}
	}
	return resolved
}

func readBoundedRegularFile(path string, maxBytes int64) ([]byte, error) {
	info, err := os.Lstat(toExtendedWinPath(path))
	if err != nil {
		return nil, err
	}
	if info.IsDir() || !info.Mode().IsRegular() || isReparseOrSymlinkMode(info.Mode()) || isPathReparsePoint(path) {
		return nil, fmt.Errorf("refusing non-regular or reparse-point file: %s", path)
	}
	if info.Size() <= 0 || info.Size() > maxBytes {
		return nil, fmt.Errorf("file size out of bounds: %s", path)
	}
	return os.ReadFile(toExtendedWinPath(path))
}

// LaunchCustomWindowsTool validates and starts a user-defined tool shortcut without invoking a command shell.
func LaunchCustomWindowsTool(tool CustomWindowsTool) error {
	clean, err := ValidateCustomWindowsTool(tool)
	if err != nil {
		return err
	}
	if msSettingsURIRegexp.MatchString(clean.Command) {
		return exec.Command(SystemExplorerPath(), clean.Command).Start()
	}

	ext := strings.ToLower(filepath.Ext(clean.Command))
	if isProcessElevatedFunc() {
		if !isSystemProtectedBinaryLocation(clean.Command) || isBlockedElevatedInterpreter(clean.Command) {
			return fmt.Errorf("refusing un-protected or interpreter custom tool while elevated (%s): move non-interpreter tool into Program Files or Windows", clean.Command)
		}
		if ext == ".lnk" {
			raw, readErr := readBoundedRegularFile(clean.Command, 512*1024)
			if readErr != nil {
				return fmt.Errorf("refusing unreadable elevated custom shortcut (%s): %w", clean.Command, readErr)
			}
			lnkTarget := strings.TrimSpace(parseLnkLocalBasePath(raw))
			if lnkTarget == "" || isUNCPath(lnkTarget) || !isSystemProtectedBinaryLocation(lnkTarget) || isBlockedElevatedInterpreter(lnkTarget) {
				return fmt.Errorf("refusing elevated custom shortcut targeting un-protected binary: %s", clean.Command)
			}
		}
	}

	if ext == ".lnk" {
		return exec.Command(SystemExplorerPath(), clean.Command).Start()
	}

	sys32 := filepath.Join(windowsRootDir(), "System32")
	switch ext {
	case ".msc":
		return exec.Command(filepath.Join(sys32, "mmc.exe"), clean.Command).Start()
	case ".cpl":
		return exec.Command(filepath.Join(sys32, "control.exe"), clean.Command).Start()
	default:
		args := SplitToolCommandArgs(clean.Args)
		return exec.Command(clean.Command, args...).Start()
	}
}
