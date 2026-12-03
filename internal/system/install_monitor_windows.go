//go:build windows

package system

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"golang.org/x/sys/windows/registry"
)

// InstallRunValue identifies an added Startup Run value captured by the install monitor.
type InstallRunValue struct {
	Key   string
	Value string
}

// InstallSnapshot captures a lightweight filesystem and registry baseline before/after an installation.
type InstallSnapshot struct {
	Folders   map[string]string
	Shortcuts map[string]string
	RegKeys   map[string]string
	RunValues map[string]InstallRunValue
}

// CaptureInstallSnapshot captures top-level application folders, shortcuts, software/uninstall keys, and Run values.
func CaptureInstallSnapshot(ctx context.Context) (*InstallSnapshot, error) {
	snap := &InstallSnapshot{
		Folders:   make(map[string]string, 512),
		Shortcuts: make(map[string]string, 256),
		RegKeys:   make(map[string]string, 1024),
		RunValues: make(map[string]InstallRunValue, 64),
	}

	var dirRoots []string
	for _, envName := range []string{"ProgramFiles", "ProgramFiles(x86)", "ProgramW6432", "ProgramData", "APPDATA", "LOCALAPPDATA"} {
		if val := strings.TrimSpace(os.Getenv(envName)); val != "" {
			dirRoots = append(dirRoots, filepath.Clean(val))
		}
	}
	if userProf := strings.TrimSpace(os.Getenv("USERPROFILE")); userProf != "" {
		dirRoots = append(dirRoots, filepath.Join(filepath.Clean(userProf), "AppData", "LocalLow"))
	}
	if localApp := strings.TrimSpace(os.Getenv("LOCALAPPDATA")); localApp != "" {
		dirRoots = append(dirRoots, filepath.Join(filepath.Clean(localApp), "Programs"))
	}

	for _, root := range uniqueExistingDirs(dirRoots...) {
		if ctx != nil && ctx.Err() != nil {
			return nil, ctx.Err()
		}
		_ = scanDirFast(root, func(entry fastDirEntry) bool {
			if ctx != nil && ctx.Err() != nil {
				return false
			}
			if !entry.isDir() || entry.isReparse() {
				return true
			}
			full := joinFastPath(root, entry.name)
			if norm := normalizeWinPath(full); norm != "" {
				snap.Folders[norm] = full
			}
			return true
		})
	}

	var shortcutRoots []string
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		shortcutRoots = append(shortcutRoots, filepath.Join(home, "Desktop"))
	}
	if pub := strings.TrimSpace(os.Getenv("PUBLIC")); pub != "" {
		shortcutRoots = append(shortcutRoots, filepath.Join(pub, "Desktop"))
	}
	if appData := strings.TrimSpace(os.Getenv("APPDATA")); appData != "" {
		shortcutRoots = append(shortcutRoots, filepath.Join(appData, "Microsoft", "Windows", "Start Menu", "Programs"))
	}
	if progData := strings.TrimSpace(os.Getenv("ProgramData")); progData != "" {
		shortcutRoots = append(shortcutRoots, filepath.Join(progData, "Microsoft", "Windows", "Start Menu", "Programs"))
	}
	for _, root := range uniqueExistingDirs(shortcutRoots...) {
		if ctx != nil && ctx.Err() != nil {
			return nil, ctx.Err()
		}
		fastWalkSingle(ctx, root, fastWalkSingleOptions{
			onFile: func(path, name string, _ fastDirEntry) bool {
				if strings.EqualFold(filepath.Ext(name), ".lnk") {
					if norm := normalizeWinPath(path); norm != "" {
						snap.Shortcuts[norm] = path
					}
				}
				return true
			},
		})
	}

	type regEnumSpec struct {
		root   registry.Key
		label  string
		subKey string
		flag   uint32
	}
	regSpecs := []regEnumSpec{
		{registry.LOCAL_MACHINE, `HKLM\SOFTWARE`, `SOFTWARE`, registry.WOW64_64KEY},
		{registry.LOCAL_MACHINE, `HKLM\SOFTWARE\WOW6432Node`, `SOFTWARE`, registry.WOW64_32KEY},
		{registry.CURRENT_USER, `HKCU\Software`, `Software`, 0},
		{registry.LOCAL_MACHINE, `HKLM\SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall`, `SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall`, registry.WOW64_64KEY},
		{registry.LOCAL_MACHINE, `HKLM\SOFTWARE\WOW6432Node\Microsoft\Windows\CurrentVersion\Uninstall`, `SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall`, registry.WOW64_32KEY},
		{registry.CURRENT_USER, `HKCU\Software\Microsoft\Windows\CurrentVersion\Uninstall`, `Software\Microsoft\Windows\CurrentVersion\Uninstall`, 0},
	}
	for _, spec := range regSpecs {
		if ctx != nil && ctx.Err() != nil {
			return nil, ctx.Err()
		}
		k, err := registry.OpenKey(spec.root, spec.subKey, registry.ENUMERATE_SUB_KEYS|spec.flag)
		if err != nil {
			continue
		}
		names, readErr := k.ReadSubKeyNames(0)
		_ = k.Close()
		if readErr != nil {
			continue
		}
		for _, sub := range names {
			full := spec.label + `\` + sub
			if norm := normalizeRegKeyPath(full); norm != "" {
				snap.RegKeys[norm] = full
			}
		}
	}

	runSpecs := []regEnumSpec{
		{registry.LOCAL_MACHINE, `HKLM\SOFTWARE\Microsoft\Windows\CurrentVersion\Run`, `SOFTWARE\Microsoft\Windows\CurrentVersion\Run`, registry.WOW64_64KEY},
		{registry.LOCAL_MACHINE, `HKLM\SOFTWARE\WOW6432Node\Microsoft\Windows\CurrentVersion\Run`, `SOFTWARE\Microsoft\Windows\CurrentVersion\Run`, registry.WOW64_32KEY},
		{registry.CURRENT_USER, `HKCU\Software\Microsoft\Windows\CurrentVersion\Run`, `Software\Microsoft\Windows\CurrentVersion\Run`, 0},
	}
	for _, spec := range runSpecs {
		if ctx != nil && ctx.Err() != nil {
			return nil, ctx.Err()
		}
		k, err := registry.OpenKey(spec.root, spec.subKey, registry.QUERY_VALUE|spec.flag)
		if err != nil {
			continue
		}
		vals, readErr := k.ReadValueNames(0)
		_ = k.Close()
		if readErr != nil {
			continue
		}
		for _, valName := range vals {
			if strings.TrimSpace(valName) == "" {
				continue
			}
			norm := normalizeRegKeyPath(spec.label) + "\x00" + strings.ToLower(strings.TrimSpace(valName))
			snap.RunValues[norm] = InstallRunValue{Key: spec.label, Value: valName}
		}
	}

	return snap, nil
}

// DiffInstallSnapshots computes deterministic safe additions between before and after snapshots.
func DiffInstallSnapshots(before, after *InstallSnapshot, maxItems int) ([]InstallTraceItem, int) {
	if after == nil {
		return nil, 0
	}
	if maxItems <= 0 {
		maxItems = 300
	}

	var selfDirNorm string
	if exePath, err := os.Executable(); err == nil && strings.TrimSpace(exePath) != "" {
		selfDirNorm = normalizeWinPath(filepath.Dir(exePath))
	}

	var items []InstallTraceItem
	for norm, orig := range after.Folders {
		if before != nil {
			if _, existed := before.Folders[norm]; existed {
				continue
			}
		}
		if selfDirNorm != "" && (norm == selfDirNorm || strings.HasPrefix(norm, selfDirNorm+`\`)) {
			continue
		}
		if isProtectedPath(orig) {
			continue
		}
		items = append(items, InstallTraceItem{Kind: string(LeftoverFolder), Path: orig})
	}

	for norm, orig := range after.Shortcuts {
		if before != nil {
			if _, existed := before.Shortcuts[norm]; existed {
				continue
			}
		}
		if isProtectedPath(orig) {
			continue
		}
		items = append(items, InstallTraceItem{Kind: string(LeftoverShortcut), Path: orig})
	}

	for norm, orig := range after.RegKeys {
		if before != nil {
			if _, existed := before.RegKeys[norm]; existed {
				continue
			}
		}
		if isProtectedRegistryKey(orig) {
			continue
		}
		items = append(items, InstallTraceItem{Kind: string(LeftoverRegistry), Path: orig})
	}

	for norm, rv := range after.RunValues {
		if before != nil {
			if _, existed := before.RunValues[norm]; existed {
				continue
			}
		}
		items = append(items, InstallTraceItem{
			Kind:      string(LeftoverRegistryValue),
			Path:      rv.Key,
			ValueName: rv.Value,
		})
	}

	sort.Slice(items, func(i, j int) bool {
		if items[i].Kind != items[j].Kind {
			return items[i].Kind < items[j].Kind
		}
		li := strings.ToLower(items[i].Path + "\x00" + items[i].ValueName)
		lj := strings.ToLower(items[j].Path + "\x00" + items[j].ValueName)
		return li < lj
	})

	if len(items) > maxItems {
		return items[:maxItems], len(items) - maxItems
	}
	return items, 0
}

// ConvertInstallTraceToLeftovers verifies persisted trace artifacts still exist and resolves metadata for safe cleanup.
func ConvertInstallTraceToLeftovers(ctx context.Context, trace InstallTraceRecord, settings AppSettings) []LeftoverItem {
	out := make([]LeftoverItem, 0, len(trace.Items))
	for _, item := range trace.Items {
		if ctx != nil && ctx.Err() != nil {
			break
		}
		switch LeftoverKind(item.Kind) {
		case LeftoverFolder:
			if isProtectedPath(item.Path) || !dirExists(item.Path) {
				continue
			}
			cand := LeftoverItem{
				Kind:   LeftoverFolder,
				Path:   filepath.Clean(item.Path),
				Risk:   RiskSafe,
				Reason: fmt.Sprintf("Folder created during monitored install (%s)", trace.Name),
			}
			if !isLeftoverExcluded(cand, settings) {
				out = append(out, cand)
			}
		case LeftoverShortcut:
			if isProtectedPath(item.Path) || !fileExists(item.Path) {
				continue
			}
			cand := LeftoverItem{
				Kind:   LeftoverShortcut,
				Path:   filepath.Clean(item.Path),
				Risk:   RiskSafe,
				Reason: fmt.Sprintf("Shortcut created during monitored install (%s)", trace.Name),
			}
			if !isLeftoverExcluded(cand, settings) {
				out = append(out, cand)
			}
		case LeftoverRegistry:
			if isProtectedRegistryKey(item.Path) {
				continue
			}
			root, _, subKey, err := parseRegistryPath(item.Path)
			if err != nil {
				continue
			}
			k, openErr := registry.OpenKey(root, subKey, registry.QUERY_VALUE)
			if openErr != nil {
				continue
			}
			_ = k.Close()

			risk := RiskReview
			if strings.Contains(strings.ToLower(item.Path), `\currentversion\uninstall\`) {
				risk = RiskSafe
			}
			cand := LeftoverItem{
				Kind:   LeftoverRegistry,
				Path:   item.Path,
				Risk:   risk,
				Reason: fmt.Sprintf("Registry key created during monitored install (%s)", trace.Name),
			}
			if !isLeftoverExcluded(cand, settings) {
				out = append(out, cand)
			}
		case LeftoverRegistryValue:
			root, _, subKey, err := parseRegistryPath(item.Path)
			if err != nil || strings.TrimSpace(item.ValueName) == "" {
				continue
			}
			k, openErr := registry.OpenKey(root, subKey, registry.QUERY_VALUE)
			if openErr != nil {
				continue
			}
			_, _, valErr := k.GetValue(item.ValueName, nil)
			_ = k.Close()
			if valErr != nil && valErr != registry.ErrShortBuffer {
				continue
			}
			cand := LeftoverItem{
				Kind:      LeftoverRegistryValue,
				Path:      item.Path,
				ValueName: item.ValueName,
				Risk:      RiskReview,
				Reason:    fmt.Sprintf("Startup value added during monitored install (%s)", trace.Name),
			}
			if !isLeftoverExcluded(cand, settings) {
				out = append(out, cand)
			}
		}
	}

	deduped := deduplicateLeftovers(out)
	populateLeftoverMetadata(ctx, deduped)
	return deduped
}

// LaunchMonitoredInstaller validates and executes an installer executable or MSI package safely without shell invocation.
func LaunchMonitoredInstaller(installerPath string) error {
	trimmed := strings.TrimSpace(strings.Trim(installerPath, `"`))
	if trimmed == "" || hasUnsafePathChars(trimmed) || containsShellMetachars(trimmed) || isUNCPath(trimmed) {
		return fmt.Errorf("invalid or network installer path")
	}
	expanded := strings.TrimSpace(expandWindowsEnv(trimmed))
	if isUNCPath(expanded) || hasUnsafePathChars(expanded) {
		return fmt.Errorf("network installer paths are not allowed")
	}
	cleaned := filepath.Clean(stripExtendedWinPrefix(expanded))
	if !filepath.IsAbs(cleaned) || isUNCPath(cleaned) {
		return fmt.Errorf("installer path must be a local absolute path")
	}
	info, err := os.Lstat(toExtendedWinPath(cleaned))
	if err != nil || info.IsDir() || !info.Mode().IsRegular() || isReparseOrSymlinkMode(info.Mode()) || isPathReparsePoint(cleaned) {
		return fmt.Errorf("installer file not found or invalid symlink: %s", cleaned)
	}
	switch strings.ToLower(filepath.Ext(cleaned)) {
	case ".msi":
		return exec.Command(systemExePath(`System32\msiexec.exe`, "msiexec.exe"), "/i", cleaned).Start()
	case ".exe":
		return exec.Command(cleaned).Start()
	default:
		return fmt.Errorf("only .exe and .msi installers are supported")
	}
}
