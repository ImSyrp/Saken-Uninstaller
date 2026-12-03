//go:build windows

package system

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const (
	regValTargetPrefix = "regval::"
	muiCacheRegPath    = `HKCU\Software\Classes\Local Settings\Software\Microsoft\Windows\Shell\MuiCache`
)

var orphanRegistryVendorWhitelist = map[string]struct{}{
	"classes": {}, "clients": {}, "policies": {}, "registeredapplications": {},
	"wow6432node": {}, "odbc": {}, "appdatalow": {}, "internet settings": {},
	"security": {}, "cryptography": {}, "certificates": {}, "fonts": {},
	"ime": {}, "multimedia": {}, "speech": {}, "drm": {}, "media": {},
	"network": {}, "shell": {}, "explorer": {}, "active setup": {},
	"apple computer, inc.": {}, "apple inc.": {},
	"hp": {}, "hewlett-packard": {}, "dell": {}, "lenovo": {}, "asus": {},
	"msi": {}, "gigabyte": {}, "logitech": {}, "razer": {}, "corsair": {},
	"steelseries": {}, "khronos": {}, "vulkan": {}, "opengl": {}, "directx": {},
	"javasoft": {}, "gitforwindows": {}, "vmware": {}, "virtualbox": {},
	"wails": {}, "webview2": {}, "edge": {}, "chromium": {},
}

var pathBearingRegValueNames = map[string]struct{}{
	"":                     {},
	"installlocation":      {},
	"installdir":           {},
	"installpath":          {},
	"install_dir":          {},
	"install_path":         {},
	"path":                 {},
	"apppath":              {},
	"appdir":               {},
	"exepath":              {},
	"executable":           {},
	"directory":            {},
	"uninstallstring":      {},
	"quietuninstallstring": {},
	"displayicon":          {},
	"target":               {},
	"bindir":               {},
	"home":                 {},
	"rootdir":              {},
	"folder":               {},
	"workdir":              {},
}

func isRegistryOrphanKey(raw string) bool {
	trimmed := strings.ToLower(strings.TrimSpace(raw))
	return strings.HasPrefix(trimmed, `hkcu\`) ||
		strings.HasPrefix(trimmed, `hklm\`) ||
		strings.HasPrefix(trimmed, `hkey_current_user\`) ||
		strings.HasPrefix(trimmed, `hkey_local_machine\`)
}

func parseRegValTarget(raw string) (keyPath, valName string, ok bool) {
	trimmed := strings.TrimSpace(raw)
	if !strings.HasPrefix(trimmed, regValTargetPrefix) {
		return "", "", false
	}
	rest := trimmed[len(regValTargetPrefix):]
	idx := strings.Index(rest, "|")
	if idx <= 0 {
		return "", "", false
	}
	k := strings.TrimSpace(rest[:idx])
	v := rest[idx+1:]
	if !isRegistryOrphanKey(k) || strings.TrimSpace(v) == "" {
		return "", "", false
	}
	return k, v, true
}

func isRegistryOrphanTarget(raw string) bool {
	_, _, ok := parseRegValTarget(raw)
	return ok || isRegistryOrphanKey(raw)
}

func normalizeOrphanTargetKey(raw string) string {
	if keyPath, valName, ok := parseRegValTarget(raw); ok {
		return regValTargetPrefix + normalizeRegKeyPath(keyPath) + "|" + strings.ToLower(strings.TrimSpace(valName))
	}
	if isRegistryOrphanKey(raw) {
		return normalizeRegKeyPath(raw)
	}
	return normalizeWinPath(raw)
}

func isOrphanRegistryWhitelisted(name string) bool {
	if isOrphanWhitelistedName(name) {
		return true
	}
	lower := strings.ToLower(strings.TrimSpace(name))
	_, ok := orphanRegistryVendorWhitelist[lower]
	return ok
}

var logicalDriveCache struct {
	mu        sync.Mutex
	mask      uint32
	fetchedAt time.Time
}

func cachedLogicalDriveMask() uint32 {
	logicalDriveCache.mu.Lock()
	defer logicalDriveCache.mu.Unlock()
	if logicalDriveCache.mask != 0 && time.Since(logicalDriveCache.fetchedAt) < 5*time.Second {
		return logicalDriveCache.mask
	}
	mask, err := windows.GetLogicalDrives()
	if err != nil {
		return 0
	}
	logicalDriveCache.mask = mask
	logicalDriveCache.fetchedAt = time.Now()
	return mask
}

func isMountedDrivePath(cleanPath string) bool {
	if len(cleanPath) < 3 || cleanPath[1] != ':' || (cleanPath[2] != '\\' && cleanPath[2] != '/') {
		return false
	}
	ch := cleanPath[0]
	var bit uint32
	switch {
	case ch >= 'a' && ch <= 'z':
		bit = 1 << (ch - 'a')
	case ch >= 'A' && ch <= 'Z':
		bit = 1 << (ch - 'A')
	default:
		return false
	}
	if mask := cachedLogicalDriveMask(); mask != 0 {
		return mask&bit != 0
	}
	_, err := os.Stat(strings.ToUpper(cleanPath[:1]) + `:\`)
	return err == nil
}

func extractDiskPathsFromRegValue(raw string) []string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil
	}
	lower := strings.ToLower(trimmed)
	if strings.HasPrefix(lower, "http://") ||
		strings.HasPrefix(lower, "https://") ||
		strings.HasPrefix(lower, "ms-appx:") ||
		strings.HasPrefix(lower, "ms-windows-store:") ||
		strings.HasPrefix(lower, "shell:") ||
		isWindowsAppsOrMSIXPath(trimmed) {
		return nil
	}

	candidates := make([]string, 0, 2)
	addCandidate := func(rawCand string) {
		expanded := strings.TrimSpace(strings.Trim(expandWindowsEnv(rawCand), `"`))
		if idx := strings.LastIndex(expanded, ","); idx > 2 {
			tail := strings.TrimSpace(expanded[idx+1:])
			if tail != "" && tail != "-" {
				allDigits := true
				for i := 0; i < len(tail); i++ {
					if tail[i] < '0' || tail[i] > '9' {
						allDigits = false
						break
					}
				}
				if allDigits {
					expanded = strings.TrimSpace(strings.Trim(expanded[:idx], `"`))
				}
			}
		}
		if len(expanded) < 4 || expanded[1] != ':' || (expanded[2] != '\\' && expanded[2] != '/') {
			return
		}
		if isWindowsAppsOrMSIXPath(expanded) {
			return
		}
		cleaned := filepath.Clean(expanded)
		if !filepath.IsAbs(cleaned) || !isMountedDrivePath(cleaned) || isProtectedPath(cleaned) {
			return
		}
		candidates = append(candidates, cleaned)
	}

	addCandidate(trimmed)
	if exe, _ := parseWindowsCommand(trimmed); exe != "" && !strings.EqualFold(exe, trimmed) {
		addCandidate(exe)
	}

	seen := make(map[string]struct{}, len(candidates))
	out := make([]string, 0, len(candidates))
	for _, c := range candidates {
		norm := normalizeWinPath(c)
		if norm == "" {
			continue
		}
		if _, dup := seen[norm]; dup {
			continue
		}
		seen[norm] = struct{}{}
		out = append(out, c)
	}
	return out
}

func isPathOwnedByActiveSoftware(normPath string, ownedDirs []string) bool {
	for _, od := range ownedDirs {
		if normPath == od || strings.HasPrefix(normPath, od+`\`) {
			return true
		}
	}
	return false
}

func inspectKeyForOrphanPaths(
	ctx context.Context,
	k registry.Key,
	depth int,
	ownedDirs []string,
) (missing []string, anyAlive bool, truncated bool, totalItems int, lastMod int64) {
	var subKeyCount uint32
	if ki, err := k.Stat(); err == nil {
		subKeyCount = ki.SubKeyCount
		totalItems += int(ki.SubKeyCount) + int(ki.ValueCount)
		if mt := ki.ModTime(); mt.Year() >= 1995 && mt.Year() <= 2100 {
			lastMod = mt.Unix()
		}
	}

	if valNames, err := k.ReadValueNames(0); err == nil {
		for _, vName := range valNames {
			_, listedForPaths := pathBearingRegValueNames[strings.ToLower(strings.TrimSpace(vName))]
			val, _, valErr := k.GetStringValue(vName)
			if valErr != nil || strings.TrimSpace(val) == "" {
				continue
			}
			if !listedForPaths && !strings.Contains(val, `:\`) {
				continue
			}
			for _, diskPath := range extractDiskPathsFromRegValue(val) {
				if isPathOwnedByActiveSoftware(normalizeWinPath(diskPath), ownedDirs) {
					return nil, true, false, totalItems, lastMod
				}
				if _, statErr := os.Stat(diskPath); statErr == nil {
					return nil, true, false, totalItems, lastMod
				} else if os.IsNotExist(statErr) && listedForPaths {
					// Only flag missing targets for known install/executable path value names (not stale MRU paths).
					missing = append(missing, diskPath)
				}
			}
		}
	}

	if depth >= 1 {
		if subKeyCount > 0 {
			truncated = true
		}
		return missing, anyAlive, truncated, totalItems, lastMod
	}

	if subNames, err := k.ReadSubKeyNames(0); err == nil {
		limit := len(subNames)
		if limit > 20 {
			limit = 20
			truncated = true
		}
		for i := 0; i < limit; i++ {
			if ctx.Err() != nil {
				break
			}
			child, openErr := registry.OpenKey(k, subNames[i], registry.QUERY_VALUE|registry.ENUMERATE_SUB_KEYS)
			if openErr != nil {
				continue
			}
			cMissing, cAlive, cTrunc, cTotal, cMod := inspectKeyForOrphanPaths(ctx, child, depth+1, ownedDirs)
			_ = child.Close()
			totalItems += cTotal
			if cMod > lastMod {
				lastMod = cMod
			}
			if cTrunc {
				truncated = true
			}
			if cAlive {
				return nil, true, false, totalItems, lastMod
			}
			missing = append(missing, cMissing...)
		}
	}
	return missing, anyAlive, truncated, totalItems, lastMod
}

func scanOrphanedRegistryKeys(
	ctx context.Context,
	ownedDirs []string,
	ownedTokens map[string]struct{},
	ignoredPaths map[string]struct{},
	settings AppSettings,
) []OrphanedFolderItem {
	type hiveTarget struct {
		root       registry.Key
		subKey     string
		displayKey string
		label      string
		accessFlag uint32
		risk       RiskLevel
	}

	targets := []hiveTarget{
		{
			root:       registry.CURRENT_USER,
			subKey:     `Software`,
			displayKey: `HKCU\Software`,
			label:      `HKCU\Software`,
			accessFlag: 0,
			risk:       RiskSafe,
		},
		{
			root:       registry.LOCAL_MACHINE,
			subKey:     `SOFTWARE`,
			displayKey: `HKLM\SOFTWARE`,
			label:      `HKLM\SOFTWARE`,
			accessFlag: registry.WOW64_64KEY,
			risk:       RiskReview,
		},
		{
			root:       registry.LOCAL_MACHINE,
			subKey:     `SOFTWARE`,
			displayKey: `HKLM\SOFTWARE\WOW6432Node`,
			label:      `HKLM\WOW6432Node`,
			accessFlag: registry.WOW64_32KEY,
			risk:       RiskReview,
		},
	}

	seen := make(map[string]struct{})
	out := make([]OrphanedFolderItem, 0, 16)

	for _, target := range targets {
		parent, err := registry.OpenKey(target.root, target.subKey, registry.ENUMERATE_SUB_KEYS|registry.QUERY_VALUE|target.accessFlag)
		if err != nil {
			continue
		}
		names, err := parent.ReadSubKeyNames(0)
		if err != nil {
			_ = parent.Close()
			continue
		}

		for _, subName := range names {
			if ctx.Err() != nil {
				_ = parent.Close()
				return out
			}
			if isOrphanRegistryWhitelisted(subName) {
				continue
			}
			if isFolderOwned("", subName, nil, ownedTokens) {
				continue
			}

			fullKey := target.displayKey + `\` + subName
			normKey := normalizeRegKeyPath(fullKey)
			if _, dup := seen[normKey]; dup {
				continue
			}
			if _, ignored := ignoredPaths[normKey]; ignored {
				continue
			}
			if isLeftoverExcluded(LeftoverItem{Kind: LeftoverRegistry, Path: fullKey}, settings) {
				continue
			}

			sub, openErr := registry.OpenKey(parent, subName, registry.QUERY_VALUE|registry.ENUMERATE_SUB_KEYS|target.accessFlag)
			if openErr != nil {
				continue
			}
			missing, anyAlive, truncated, totalItems, lastMod := inspectKeyForOrphanPaths(ctx, sub, 0, ownedDirs)
			_ = sub.Close()

			if anyAlive || len(missing) == 0 {
				continue
			}
			seen[normKey] = struct{}{}

			risk := target.risk
			if truncated {
				risk = RiskReview
			}

			out = append(out, OrphanedFolderItem{
				ID:               normKey,
				Kind:             "registry",
				Path:             fullKey,
				Name:             subName,
				RootLabel:        target.label,
				FileCount:        max(1, totalItems),
				LastModifiedUnix: lastMod,
				Risk:             risk,
				Reason:           fmt.Sprintf("Orphaned Registry key — missing path on disk: %s", missing[0]),
			})
		}
		_ = parent.Close()
	}

	return out
}

func scanOrphanedMuiCacheEntries(
	ctx context.Context,
	ownedDirs []string,
	ownedTokens map[string]struct{},
	ignoredPaths map[string]struct{},
	settings AppSettings,
) []OrphanedFolderItem {
	const muiSubKey = `Software\Classes\Local Settings\Software\Microsoft\Windows\Shell\MuiCache`
	if isLeftoverExcluded(LeftoverItem{Kind: LeftoverRegistry, Path: muiCacheRegPath}, settings) {
		return nil
	}

	k, err := registry.OpenKey(registry.CURRENT_USER, muiSubKey, registry.QUERY_VALUE)
	if err != nil {
		return nil
	}
	defer k.Close()

	valNames, err := k.ReadValueNames(0)
	if err != nil {
		return nil
	}

	out := make([]OrphanedFolderItem, 0, 12)
	seen := make(map[string]struct{})
	for _, valName := range valNames {
		if ctx.Err() != nil || len(out) >= 25 {
			break
		}
		lowerName := strings.ToLower(strings.TrimSpace(valName))
		if lowerName == "" || lowerName == "langid" {
			continue
		}
		exePath := valName
		if idx := strings.LastIndex(lowerName, ".exe"); idx > 0 {
			exePath = strings.TrimSpace(valName[:idx+4])
		} else {
			continue
		}
		if len(exePath) < 6 || exePath[1] != ':' || exePath[2] != '\\' || !isMountedDrivePath(exePath) {
			continue
		}
		if isWindowsAppsOrMSIXPath(exePath) || isProtectedPath(filepath.Dir(exePath)) {
			continue
		}
		normExe := normalizeWinPath(exePath)
		if strings.Contains(normExe, `\temp\`) || strings.Contains(normExe, `\downloads\`) {
			continue
		}
		if isPathOwnedByActiveSoftware(normExe, ownedDirs) {
			continue
		}

		topFolder := inferTopAppFolderName(exePath)
		if topFolder != "" && (isOrphanRegistryWhitelisted(topFolder) || isFolderOwned("", topFolder, nil, ownedTokens)) {
			continue
		}
		if _, statErr := os.Stat(exePath); !os.IsNotExist(statErr) {
			continue
		}

		id := regValTargetPrefix + normalizeRegKeyPath(muiCacheRegPath) + "|" + strings.ToLower(strings.TrimSpace(valName))
		if _, ignored := ignoredPaths[id]; ignored {
			continue
		}
		if _, dup := seen[normExe]; dup {
			continue
		}
		seen[normExe] = struct{}{}

		friendlyName, _, _ := k.GetStringValue(valName)
		displayName := strings.TrimSpace(friendlyName)
		if displayName == "" || strings.HasPrefix(displayName, "@") {
			displayName = filepath.Base(exePath)
		}

		out = append(out, OrphanedFolderItem{
			ID:        regValTargetPrefix + muiCacheRegPath + "|" + valName,
			Kind:      "registry_value",
			Path:      muiCacheRegPath,
			ValueName: valName,
			Name:      displayName,
			RootLabel: "MuiCache",
			FileCount: 1,
			Risk:      RiskSafe,
			Reason:    fmt.Sprintf("Orphaned MuiCache trace — missing executable: %s", exePath),
		})
	}
	return out
}

func inferTopAppFolderName(exePath string) string {
	norm := normalizeWinPath(exePath)
	for _, marker := range []string{
		`\program files\`,
		`\program files (x86)\`,
		`\programdata\`,
		`\appdata\local\`,
		`\appdata\roaming\`,
	} {
		if idx := strings.Index(norm, marker); idx >= 0 {
			rest := norm[idx+len(marker):]
			if slash := strings.Index(rest, `\`); slash > 0 {
				return rest[:slash]
			}
		}
	}
	return ""
}

func listIgnoredOrphanedRegistryItem(rawTarget string) (OrphanedFolderItem, bool) {
	if keyPath, valName, ok := parseRegValTarget(rawTarget); ok {
		name := filepath.Base(valName)
		if root, _, subKey, err := parseRegistryPath(keyPath); err == nil {
			if k, openErr := registry.OpenKey(root, subKey, registry.QUERY_VALUE); openErr == nil {
				if v, _, vErr := k.GetStringValue(valName); vErr == nil && strings.TrimSpace(v) != "" && !strings.HasPrefix(v, "@") {
					name = strings.TrimSpace(v)
				}
				_ = k.Close()
			}
		}
		return OrphanedFolderItem{
			ID:        regValTargetPrefix + keyPath + "|" + valName,
			Kind:      "registry_value",
			Path:      keyPath,
			ValueName: valName,
			Name:      name,
			RootLabel: "MuiCache",
			FileCount: 1,
			Risk:      RiskSafe,
			Reason:    "Ignored orphaned MuiCache Registry value",
		}, true
	}

	if !isRegistryOrphanKey(rawTarget) {
		return OrphanedFolderItem{}, false
	}

	trimmed := strings.TrimSpace(rawTarget)
	parts := strings.Split(trimmed, `\`)
	name := parts[len(parts)-1]
	rootLabel := `HKCU\Software`
	risk := RiskSafe
	upper := strings.ToUpper(trimmed)
	if strings.HasPrefix(upper, `HKLM\`) || strings.HasPrefix(upper, `HKEY_LOCAL_MACHINE\`) {
		rootLabel = `HKLM\SOFTWARE`
		risk = RiskReview
	}
	if strings.Contains(upper, `\WOW6432NODE\`) {
		rootLabel = `HKLM\WOW6432Node`
	}

	count := 1
	var modUnix int64
	if root, _, subKey, err := parseRegistryPath(trimmed); err == nil {
		if k, openErr := registry.OpenKey(root, subKey, registry.QUERY_VALUE|registry.ENUMERATE_SUB_KEYS); openErr == nil {
			if ki, statErr := k.Stat(); statErr == nil {
				count = max(1, int(ki.SubKeyCount)+int(ki.ValueCount))
				if mt := ki.ModTime(); mt.Year() >= 1995 && mt.Year() <= 2100 {
					modUnix = mt.Unix()
				}
			}
			_ = k.Close()
		}
	}

	return OrphanedFolderItem{
		ID:               normalizeRegKeyPath(trimmed),
		Kind:             "registry",
		Path:             trimmed,
		Name:             name,
		RootLabel:        rootLabel,
		FileCount:        count,
		LastModifiedUnix: modUnix,
		Risk:             risk,
		Reason:           "Ignored orphaned Registry key",
	}, true
}

func inspectOrphanedRegistryTarget(ctx context.Context, rawTarget string) (OrphanedFolderInspection, error) {
	if keyPath, valName, ok := parseRegValTarget(rawTarget); ok {
		root, _, subKey, err := parseRegistryPath(keyPath)
		if err != nil {
			return OrphanedFolderInspection{}, err
		}
		k, err := registry.OpenKey(root, subKey, registry.QUERY_VALUE)
		if err != nil {
			return OrphanedFolderInspection{}, err
		}
		defer k.Close()

		data := readRegValuePreview(k, valName)
		return OrphanedFolderInspection{
			FolderPath: rawTarget,
			TotalFiles: 1,
			Files: []OrphanedFileEntry{
				{
					Name:         valName,
					RelativePath: fmt.Sprintf("[%s] = %s", valName, data),
					Extension:    "REG",
				},
			},
		}, nil
	}

	root, _, subKey, err := parseRegistryPath(rawTarget)
	if err != nil {
		return OrphanedFolderInspection{}, err
	}
	k, err := registry.OpenKey(root, subKey, registry.QUERY_VALUE|registry.ENUMERATE_SUB_KEYS)
	if err != nil {
		return OrphanedFolderInspection{}, err
	}
	defer k.Close()

	entries := make([]OrphanedFileEntry, 0, 16)
	if valNames, valErr := k.ReadValueNames(0); valErr == nil {
		for _, vName := range valNames {
			if ctx.Err() != nil {
				break
			}
			label := vName
			if label == "" {
				label = "(Default)"
			}
			entries = append(entries, OrphanedFileEntry{
				Name:         label,
				RelativePath: fmt.Sprintf("%s = %s", label, readRegValuePreview(k, vName)),
				Extension:    "VAL",
			})
		}
	}
	if subNames, subErr := k.ReadSubKeyNames(0); subErr == nil {
		for _, sub := range subNames {
			if ctx.Err() != nil {
				break
			}
			entries = append(entries, OrphanedFileEntry{
				Name:         sub,
				RelativePath: rawTarget + `\` + sub,
				Extension:    "KEY",
			})
		}
	}

	total := len(entries)
	truncated := false
	if len(entries) > orphanInspectMaxReturnedFiles {
		entries = entries[:orphanInspectMaxReturnedFiles]
		truncated = true
	}

	return OrphanedFolderInspection{
		FolderPath: rawTarget,
		TotalFiles: total,
		Truncated:  truncated,
		Files:      entries,
	}, nil
}

func isSafeOrphanRegistryDeleteTarget(rawKey string) bool {
	norm := normalizeRegKeyPath(rawKey)
	if !strings.HasPrefix(norm, `hkcu\software\`) && !strings.HasPrefix(norm, `hklm\software\`) {
		return false
	}
	parts := strings.Split(norm, `\`)
	if len(parts) < 3 {
		return false
	}
	vendorIdx := 2
	if strings.EqualFold(parts[2], "wow6432node") {
		if len(parts) < 4 {
			return false
		}
		vendorIdx = 3
	}
	return !isOrphanRegistryWhitelisted(parts[vendorIdx])
}
