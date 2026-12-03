//go:build windows

package system

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const (
	sherbNoConfirmation = 0x00000001
	sherbNoProgressUI   = 0x00000002
	sherbNoSound        = 0x00000004
	hresultUnexpected   = 0x8000FFFF
)

var (
	shell32DLL            = windows.NewLazySystemDLL("shell32.dll")
	procSHQueryRecycleBin = shell32DLL.NewProc("SHQueryRecycleBinW")
	procSHEmptyRecycleBin = shell32DLL.NewProc("SHEmptyRecycleBinW")
)

type shQueryRBInfo struct {
	cbSize      uint32
	i64Size     int64
	i64NumItems int64
}

type junkSpec struct {
	id             string
	name           string
	description    string
	group          string
	browserName    string
	browserExe     string
	browserIcon    string
	browserRunning bool
	orphaned       bool
	risk           RiskLevel
	paths          func() []string
	filePaths      func() []string
	isRecycle      bool
	isRunMRU       bool
}

type junkScanScope uint8

const (
	junkScopeAll junkScanScope = iota
	junkScopeSystem
	junkScopeBrowser
)

func buildJunkSpecs(settings AppSettings) []junkSpec {
	return buildJunkSpecsForScope(settings, junkScopeAll)
}

func buildJunkSpecsForScope(settings AppSettings, scope junkScanScope) []junkSpec {
	if scope == junkScopeBrowser {
		return buildSmartBrowserJunkSpecs()
	}

	localApp := strings.TrimSpace(os.Getenv("LOCALAPPDATA"))
	roamingApp := strings.TrimSpace(os.Getenv("APPDATA"))
	progData := strings.TrimSpace(os.Getenv("ProgramData"))

	specs := []junkSpec{
		{
			id:          "user_temp",
			name:        "User Temporary Files",
			description: "Temporary files and installer leftovers in %TEMP%",
			group:       "system",
			risk:        RiskSafe,
			paths: func() []string {
				return uniqueExistingDirs(os.Getenv("TEMP"), os.Getenv("TMP"))
			},
		},
		{
			id:          "windows_temp",
			name:        "Windows System Temp",
			description: "System-wide temporary files in Windows\\Temp",
			group:       "system",
			risk:        RiskSafe,
			paths: func() []string {
				return uniqueExistingDirs(filepath.Join(windowsRootDir(), "Temp"))
			},
		},
		{
			id:          "windows_update",
			name:        "Windows Update Cache",
			description: "Downloaded update packages in SoftwareDistribution\\Download",
			group:       "system",
			risk:        RiskReview,
			paths: func() []string {
				return uniqueExistingDirs(filepath.Join(windowsRootDir(), "SoftwareDistribution", "Download"))
			},
		},
		{
			id:          "recycle_bin",
			name:        "Recycle Bin",
			description: "Deleted files waiting to be permanently purged from Recycle Bin",
			group:       "system",
			risk:        RiskSafe,
			isRecycle:   true,
		},
	}

	if len(settings.JunkIncludedFolders) > 0 {
		var custom []string
		for _, raw := range settings.JunkIncludedFolders {
			trimmed := strings.TrimSpace(raw)
			if trimmed == "" || hasUnsafePathChars(trimmed) {
				continue
			}
			cleaned := filepath.Clean(stripExtendedWinPrefix(trimmed))
			if !filepath.IsAbs(cleaned) || isProtectedPath(cleaned) {
				continue
			}
			info, err := os.Lstat(toExtendedWinPath(cleaned))
			if err != nil || !info.IsDir() || info.Mode()&(os.ModeSymlink|fs.ModeIrregular) != 0 {
				continue
			}
			custom = append(custom, cleaned)
		}
		validCustom := uniqueExistingDirs(custom...)
		if len(validCustom) > 0 {
			specs = append(specs, junkSpec{
				id:          "custom_junk",
				name:        "Custom Junk Folders",
				description: "User-configured folders from Options -> Quick Clean -> Include",
				group:       "system",
				risk:        RiskReview,
				paths: func() []string {
					return validCustom
				},
			})
		}
	}

	if scope == junkScopeAll {
		// Smart Browser Residual Detector (installed + orphaned browsers).
		specs = append(specs, buildSmartBrowserJunkSpecs()...)
	}

	// Windows Cleaner categories.
	specs = append(specs,
		junkSpec{
			id:          "win_thumbnails",
			name:        "Windows Thumbnail Cache",
			description: "Explorer thumbnail & icon cache databases (rebuilt automatically when needed)",
			group:       "windows",
			risk:        RiskSafe,
			filePaths: func() []string {
				return globExistingFiles(filepath.Join(localApp, "Microsoft", "Windows", "Explorer"), "thumbcache_*.db", "iconcache_*.db")
			},
		},
		junkSpec{
			id:          "win_crash_dumps",
			name:        "Crash Dumps & Error Reports",
			description: "Application crash dumps and Windows Error Reporting (WER) archives",
			group:       "windows",
			risk:        RiskSafe,
			paths: func() []string {
				return uniqueExistingDirs(
					filepath.Join(localApp, "CrashDumps"),
					filepath.Join(progData, "Microsoft", "Windows", "WER", "ReportArchive"),
					filepath.Join(progData, "Microsoft", "Windows", "WER", "ReportQueue"),
				)
			},
		},
		junkSpec{
			id:          "win_directx_cache",
			name:        "DirectX Shader Cache",
			description: "Compiled DirectX shaders (deleting may cause brief stuttering on next game launch while shaders rebuild)",
			group:       "windows",
			risk:        RiskReview,
			paths: func() []string {
				return uniqueExistingDirs(filepath.Join(localApp, "D3DSCache"))
			},
		},
		junkSpec{
			id:          "win_recent_docs",
			name:        "Recent Documents History",
			description: "Shortcuts to recently opened files in Explorer Recent Items",
			group:       "windows",
			risk:        RiskReview,
			filePaths: func() []string {
				return listDirRegularFiles(filepath.Join(roamingApp, "Microsoft", "Windows", "Recent"), "desktop.ini")
			},
		},
		junkSpec{
			id:          "win_run_mru",
			name:        "Run Dialog (Win+R) History",
			description: "Command history stored under HKCU\\...\\Explorer\\RunMRU",
			group:       "windows",
			risk:        RiskReview,
			isRunMRU:    true,
		},
	)

	return specs
}

func windowsRootDir() string {
	if root := strings.TrimSpace(os.Getenv("SystemRoot")); root != "" {
		return filepath.Clean(root)
	}
	return `C:\Windows`
}

func uniqueExistingDirs(candidates ...string) []string {
	seen := make(map[string]struct{}, len(candidates))
	out := make([]string, 0, len(candidates))
	for _, raw := range candidates {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			continue
		}
		cleaned := filepath.Clean(trimmed)
		norm := strings.ToLower(cleaned)
		if _, exists := seen[norm]; exists {
			continue
		}
		if info, err := os.Stat(cleaned); err == nil && info.IsDir() {
			seen[norm] = struct{}{}
			out = append(out, cleaned)
		}
	}
	return out
}

func globExistingFiles(dir string, patterns ...string) []string {
	if !dirExists(dir) {
		return nil
	}
	seen := make(map[string]struct{})
	var out []string
	for _, pat := range patterns {
		matches, err := filepath.Glob(filepath.Join(dir, pat))
		if err != nil {
			continue
		}
		for _, m := range matches {
			lower := strings.ToLower(m)
			if _, ok := seen[lower]; ok {
				continue
			}
			if fileExists(m) {
				seen[lower] = struct{}{}
				out = append(out, m)
			}
		}
	}
	return out
}

func listDirRegularFiles(dir string, skipNames ...string) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	skip := make(map[string]struct{}, len(skipNames))
	for _, s := range skipNames {
		skip[strings.ToLower(s)] = struct{}{}
	}
	var out []string
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		if _, ignored := skip[strings.ToLower(entry.Name())]; ignored {
			continue
		}
		out = append(out, filepath.Join(dir, entry.Name()))
	}
	return out
}

const runMRUKeyPath = `SOFTWARE\Microsoft\Windows\CurrentVersion\Explorer\RunMRU`

func countRunMRUEntries() int {
	k, err := registry.OpenKey(registry.CURRENT_USER, runMRUKeyPath, registry.QUERY_VALUE)
	if err != nil {
		return 0
	}
	defer k.Close()

	names, err := k.ReadValueNames(0)
	if err != nil {
		return 0
	}
	count := 0
	for _, name := range names {
		if !strings.EqualFold(name, "MRUList") && strings.TrimSpace(name) != "" {
			count++
		}
	}
	return count
}

func clearRunMRUEntries() (int, error) {
	k, err := registry.OpenKey(registry.CURRENT_USER, runMRUKeyPath, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		if err == registry.ErrNotExist {
			return 0, nil
		}
		return 0, err
	}
	defer k.Close()

	names, err := k.ReadValueNames(0)
	if err != nil {
		return 0, err
	}
	removed := 0
	for _, name := range names {
		if delErr := k.DeleteValue(name); delErr == nil && !strings.EqualFold(name, "MRUList") {
			removed++
		}
	}
	return removed, nil
}

func queryRecycleBin() (int64, int) {
	var info shQueryRBInfo
	info.cbSize = uint32(unsafe.Sizeof(info))
	ret, _, _ := procSHQueryRecycleBin.Call(0, uintptr(unsafe.Pointer(&info)))
	if ret != 0 {
		return 0, 0
	}
	return info.i64Size, int(info.i64NumItems)
}

func emptyRecycleBin() error {
	sizeBytes, count := queryRecycleBin()
	if sizeBytes == 0 && count == 0 {
		return nil
	}
	flags := uintptr(sherbNoConfirmation | sherbNoProgressUI | sherbNoSound)
	ret, _, _ := procSHEmptyRecycleBin.Call(0, 0, flags)
	if ret != 0 && uint32(ret) != hresultUnexpected {
		return fmt.Errorf("SHEmptyRecycleBinW failed with HRESULT 0x%x", uint32(ret))
	}
	return nil
}

type removeOutcome uint8

const (
	removeDeleted removeOutcome = iota
	removeGone
	removeSkipped
	removeFailed
)

func toExtendedWinPath(path string) string {
	cleaned := filepath.Clean(strings.TrimSpace(path))
	if cleaned == "" || strings.HasPrefix(cleaned, `\\?\`) {
		return cleaned
	}
	if len(cleaned) < 240 {
		return cleaned
	}
	if strings.HasPrefix(cleaned, `\\`) {
		return `\\?\UNC\` + strings.TrimPrefix(cleaned, `\\`)
	}
	if len(cleaned) >= 3 && cleaned[1] == ':' && (cleaned[2] == '\\' || cleaned[2] == '/') {
		return `\\?\` + cleaned
	}
	return cleaned
}

func isFileGoneErr(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, os.ErrNotExist) {
		return true
	}
	var errno syscall.Errno
	if errors.As(err, &errno) {
		return errno == windows.ERROR_FILE_NOT_FOUND || errno == windows.ERROR_PATH_NOT_FOUND
	}
	return false
}

func isFileLockedOrAccessErr(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, os.ErrPermission) {
		return true
	}
	var errno syscall.Errno
	if errors.As(err, &errno) {
		return errno == windows.ERROR_SHARING_VIOLATION ||
			errno == windows.ERROR_LOCK_VIOLATION ||
			errno == windows.ERROR_ACCESS_DENIED ||
			errno == windows.ERROR_SHARING_BUFFER_EXCEEDED
	}
	return false
}

func clearReadOnlyAttr(extPath string) {
	ptr, err := windows.UTF16PtrFromString(extPath)
	if err != nil {
		return
	}
	attrs, err := windows.GetFileAttributes(ptr)
	if err != nil || attrs == windows.INVALID_FILE_ATTRIBUTES {
		return
	}
	if attrs&windows.FILE_ATTRIBUTE_READONLY != 0 {
		_ = windows.SetFileAttributes(ptr, attrs&^windows.FILE_ATTRIBUTE_READONLY)
	}
}

type pathDeletePolicy uint8

const (
	deletePolicyStandard pathDeletePolicy = iota
	deletePolicyAllowWinJunkChild
	deletePolicyAllowRecycleBinChild
)

func isDeletePathAllowed(path string, policy pathDeletePolicy) bool {
	switch policy {
	case deletePolicyAllowRecycleBinChild:
		return isAllowedRecycleBinChild(path)
	case deletePolicyAllowWinJunkChild:
		return !isProtectedPath(path) || isAllowedWindowsJunkChild(path)
	default:
		return !isProtectedPath(path)
	}
}

func removeFileBestEffort(filePath string, toBin bool) removeOutcome {
	return removeFileBestEffortMode(filePath, toBin, deletePolicyStandard)
}

func removeFileBestEffortWithPolicy(filePath string, toBin bool, allowWinJunkChild bool) removeOutcome {
	if allowWinJunkChild {
		return removeFileBestEffortMode(filePath, toBin, deletePolicyAllowWinJunkChild)
	}
	return removeFileBestEffortMode(filePath, toBin, deletePolicyStandard)
}

func removeFileBestEffortMode(filePath string, toBin bool, policy pathDeletePolicy) removeOutcome {
	if hasUnsafePathChars(filePath) || isUNCPath(filePath) {
		return removeSkipped
	}
	if !isDeletePathAllowed(filePath, policy) {
		return removeSkipped
	}
	extPath := toExtendedWinPath(filePath)
	if info, lstatErr := os.Lstat(extPath); lstatErr == nil {
		if isReparseOrSymlinkMode(info.Mode()) || isPathReparsePoint(filePath) {
			return removeSkipped
		}
	} else if isFileGoneErr(lstatErr) {
		return removeGone
	}
	if toBin {
		err := deletePathToRecycleBinWithPolicy(filePath, policy == deletePolicyAllowWinJunkChild && isAllowedWindowsJunkChild(filePath))
		if err == nil {
			return removeDeleted
		}
		if isFileGoneErr(err) {
			return removeGone
		}
		if isFileLockedOrAccessErr(err) {
			return removeSkipped
		}
		return removeFailed
	}

	err := os.Remove(extPath)
	if err == nil {
		return removeDeleted
	}
	if isFileGoneErr(err) {
		return removeGone
	}
	if isFileLockedOrAccessErr(err) {
		clearReadOnlyAttr(extPath)
		retryErr := os.Remove(extPath)
		if retryErr == nil {
			return removeDeleted
		}
		if isFileGoneErr(retryErr) {
			return removeGone
		}
		if isFileLockedOrAccessErr(retryErr) {
			return removeSkipped
		}
		return removeFailed
	}
	return removeFailed
}

func removeEmptyDirBestEffort(dirPath string) {
	removeEmptyDirBestEffortMode(dirPath, deletePolicyStandard)
}

func removeEmptyDirBestEffortWithPolicy(dirPath string, allowWinJunkChild bool) {
	if allowWinJunkChild {
		removeEmptyDirBestEffortMode(dirPath, deletePolicyAllowWinJunkChild)
		return
	}
	removeEmptyDirBestEffortMode(dirPath, deletePolicyStandard)
}

func removeEmptyDirBestEffortMode(dirPath string, policy pathDeletePolicy) {
	if hasUnsafePathChars(dirPath) || isUNCPath(dirPath) || !isDeletePathAllowed(dirPath, policy) {
		return
	}
	extPath := toExtendedWinPath(dirPath)
	info, err := os.Lstat(extPath)
	if err != nil || !info.IsDir() || isReparseOrSymlinkMode(info.Mode()) || isPathReparsePoint(dirPath) {
		return
	}
	if err := os.Remove(extPath); err != nil && isFileLockedOrAccessErr(err) {
		clearReadOnlyAttr(extPath)
		_ = os.Remove(extPath)
	}
}

func removeReparsePointInRecycleBin(path string) removeOutcome {
	if hasUnsafePathChars(path) || !isAllowedRecycleBinChild(path) {
		return removeSkipped
	}
	extPath := toExtendedWinPath(path)
	err := os.Remove(extPath)
	if err == nil {
		return removeDeleted
	}
	if isFileGoneErr(err) {
		return removeGone
	}
	if isFileLockedOrAccessErr(err) {
		clearReadOnlyAttr(extPath)
		retryErr := os.Remove(extPath)
		if retryErr == nil {
			return removeDeleted
		}
		if isFileGoneErr(retryErr) {
			return removeGone
		}
		if isFileLockedOrAccessErr(retryErr) {
			return removeSkipped
		}
		return removeFailed
	}
	return removeFailed
}

func currentUserSIDString() (string, error) {
	token := windows.GetCurrentProcessToken()
	tu, err := token.GetTokenUser()
	if err != nil {
		return "", err
	}
	return tu.User.Sid.String(), nil
}

func fixedDriveRoots() []string {
	bufLen, err := windows.GetLogicalDriveStrings(0, nil)
	if err != nil || bufLen == 0 {
		return []string{`C:\`}
	}
	buf := make([]uint16, bufLen+1)
	if _, err := windows.GetLogicalDriveStrings(uint32(len(buf)), &buf[0]); err != nil {
		return []string{`C:\`}
	}
	var roots []string
	start := 0
	for i, c := range buf {
		if c != 0 {
			continue
		}
		if i == start {
			break
		}
		drive := windows.UTF16ToString(buf[start:i])
		if ptr, ptrErr := windows.UTF16PtrFromString(drive); ptrErr == nil {
			if windows.GetDriveType(ptr) == windows.DRIVE_FIXED {
				roots = append(roots, drive)
			}
		}
		start = i + 1
	}
	if len(roots) == 0 {
		return []string{`C:\`}
	}
	return roots
}

func removeRecycleSubtree(ctx context.Context, rootDir string, removed, skipped, failed *int, freed *int64, onTick func()) {
	if info, err := os.Lstat(toExtendedWinPath(rootDir)); err != nil {
		return
	} else if isReparseOrSymlinkMode(info.Mode()) {
		switch removeReparsePointInRecycleBin(rootDir) {
		case removeDeleted:
			*removed++
		case removeSkipped:
			*skipped++
		case removeFailed:
			*failed++
		}
		return
	}

	var subDirs []string
	_ = filepath.WalkDir(toExtendedWinPath(rootDir), func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if isReparseOrSymlinkMode(d.Type()) {
			// Unlink junctions/symlinks without descending into targets outside $Recycle.Bin.
			_ = removeReparsePointInRecycleBin(path)
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			subDirs = append(subDirs, path)
			return nil
		}
		var fileSize int64
		if info, statErr := d.Info(); statErr == nil && info.Mode().IsRegular() {
			fileSize = info.Size()
		}
		switch removeFileBestEffortMode(path, false, deletePolicyAllowRecycleBinChild) {
		case removeDeleted:
			*removed++
			*freed += fileSize
		case removeSkipped:
			*skipped++
		case removeFailed:
			*failed++
		}
		if onTick != nil {
			onTick()
		}
		return nil
	})
	if ctx.Err() != nil {
		return
	}
	sort.Slice(subDirs, func(i, j int) bool {
		return len(subDirs[i]) > len(subDirs[j])
	})
	for _, dir := range subDirs {
		if ctx.Err() != nil {
			return
		}
		removeEmptyDirBestEffortMode(dir, deletePolicyAllowRecycleBinChild)
	}
}

func emptyRecycleBinSilent(ctx context.Context, onTick func(removed, skipped int, freed int64)) (removed, skipped, failed int, freed int64, err error) {
	sizeBefore, countBefore := queryRecycleBin()
	if sizeBefore == 0 && countBefore == 0 {
		return 0, 0, 0, 0, nil
	}

	sid, sidErr := currentUserSIDString()
	if sidErr != nil || sid == "" {
		if ctx.Err() != nil {
			return 0, 0, 0, 0, ctx.Err()
		}
		if fallbackErr := emptyRecycleBin(); fallbackErr != nil {
			return 0, 0, 1, 0, fallbackErr
		}
		fallbackCount := countBefore
		if fallbackCount == 0 && sizeBefore > 0 {
			fallbackCount = 1
		}
		return fallbackCount, 0, 0, sizeBefore, nil
	}

	var lastEmit time.Time
	emitProgress := func() {
		if onTick == nil {
			return
		}
		if time.Since(lastEmit) >= 150*time.Millisecond {
			lastEmit = time.Now()
			onTick(removed, skipped, freed)
		}
	}

	visitedAnyBin := false
	for _, root := range fixedDriveRoots() {
		if ctx.Err() != nil {
			return removed, skipped, failed, freed, ctx.Err()
		}
		userBin := filepath.Join(root, `$Recycle.Bin`, sid)
		entries, readErr := os.ReadDir(userBin)
		if readErr != nil {
			continue
		}
		visitedAnyBin = true
		for _, entry := range entries {
			if ctx.Err() != nil {
				return removed, skipped, failed, freed, ctx.Err()
			}
			name := entry.Name()
			if strings.EqualFold(name, "desktop.ini") || !strings.HasPrefix(name, "$") {
				continue
			}
			fullPath := filepath.Join(userBin, name)
			isMetadata := strings.HasPrefix(strings.ToUpper(name), "$I")
			if isReparseOrSymlinkMode(entry.Type()) {
				switch removeReparsePointInRecycleBin(fullPath) {
				case removeDeleted:
					if !isMetadata {
						removed++
					}
				case removeSkipped:
					if !isMetadata {
						skipped++
					}
				case removeFailed:
					if !isMetadata {
						failed++
					}
				}
				continue
			}
			if entry.IsDir() {
				removeRecycleSubtree(ctx, fullPath, &removed, &skipped, &failed, &freed, emitProgress)
				continue
			}
			var fileSize int64
			if !isMetadata {
				if info, infoErr := entry.Info(); infoErr == nil && info.Mode().IsRegular() {
					fileSize = info.Size()
				}
			}
			switch removeFileBestEffortMode(fullPath, false, deletePolicyAllowRecycleBinChild) {
			case removeDeleted:
				if !isMetadata {
					removed++
					freed += fileSize
				}
			case removeSkipped:
				if !isMetadata {
					skipped++
				}
			case removeFailed:
				if !isMetadata {
					failed++
				}
			}
			emitProgress()
		}
	}

	if !visitedAnyBin && ctx.Err() == nil {
		if fallbackErr := emptyRecycleBin(); fallbackErr != nil {
			return 0, 0, 1, 0, fallbackErr
		}
		fallbackCount := countBefore
		if fallbackCount == 0 && sizeBefore > 0 {
			fallbackCount = 1
		}
		return fallbackCount, 0, 0, sizeBefore, nil
	}

	// Refresh Explorer's Recycle Bin icon/state once entries are deleted, avoiding Item Not Found dialogs.
	if ctx.Err() == nil && skipped == 0 && failed == 0 {
		_ = emptyRecycleBin()
		if freed == 0 && sizeBefore > 0 {
			freed = sizeBefore
		}
	}
	return removed, skipped, failed, freed, ctx.Err()
}

func isJunkPathExcluded(path string, excluded []string) bool {
	if len(excluded) == 0 {
		return false
	}
	norm := normalizeWinPath(path)
	for _, raw := range excluded {
		normEx := normalizeWinPath(raw)
		if normEx == "" {
			continue
		}
		if norm == normEx || strings.HasPrefix(norm, normEx+`\`) {
			return true
		}
	}
	return false
}

func scanJunkCategories(ctx context.Context, settings AppSettings) ([]JunkCategory, error) {
	return scanJunkCategoriesForScope(ctx, settings, junkScopeAll)
}

func scanJunkCategoriesForScope(ctx context.Context, settings AppSettings, scope junkScanScope) ([]JunkCategory, error) {
	specs := buildJunkSpecsForScope(settings, scope)
	results := make([]*JunkCategory, len(specs))

	workers := runtime.NumCPU()
	if workers < 4 {
		workers = 4
	}
	if workers > 8 {
		workers = 8
	}
	if len(specs) > 0 && workers > len(specs) {
		workers = len(specs)
	}
	if workers < 1 {
		workers = 1
	}

	jobs := make(chan int)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for idx := range jobs {
				if ctx.Err() != nil {
					return
				}
				spec := specs[idx]
				switch {
				case spec.isRecycle:
					sizeBytes, count := queryRecycleBin()
					results[idx] = &JunkCategory{
						ID:          spec.id,
						Name:        spec.name,
						Description: spec.description,
						Group:       spec.group,
						Paths:       []string{"Windows Recycle Bin"},
						SizeBytes:   sizeBytes,
						FileCount:   count,
						Risk:        spec.risk,
					}
				case spec.isRunMRU:
					count := countRunMRUEntries()
					results[idx] = &JunkCategory{
						ID:          spec.id,
						Name:        spec.name,
						Description: spec.description,
						Group:       spec.group,
						Paths:       []string{`HKCU\` + runMRUKeyPath},
						SizeBytes:   0,
						FileCount:   count,
						Risk:        spec.risk,
					}
				default:
					var dirs []string
					if spec.paths != nil {
						dirs = spec.paths()
					}
					var files []string
					if spec.filePaths != nil {
						files = spec.filePaths()
					}

					scanSettings := settings
					if spec.group == "browser" {
						// Active browser databases and caches are updated continuously, so 24h age gating would mask real size.
						scanSettings.JunkIgnoreRecent24h = false
						scanSettings.JunkIgnoreRecentHours = 0
					}

					var totalBytes int64
					var totalFiles int
					for _, dir := range dirs {
						if isJunkPathExcluded(dir, settings.JunkExcludedFolders) {
							continue
						}
						b, c := computeDirStats(ctx, dir, scanSettings)
						totalBytes += b
						totalFiles += c
					}
					for _, f := range files {
						if isJunkPathExcluded(f, settings.JunkExcludedFolders) {
							continue
						}
						b, c := computeSingleFileStats(f, scanSettings)
						totalBytes += b
						totalFiles += c
					}

					displayPaths := append([]string{}, dirs...)
					if len(displayPaths) == 0 && len(files) > 0 {
						displayPaths = []string{filepath.Dir(files[0])}
					}
					if len(displayPaths) == 0 {
						displayPaths = []string{}
					}

					results[idx] = &JunkCategory{
						ID:             spec.id,
						Name:           spec.name,
						Description:    spec.description,
						Group:          spec.group,
						BrowserName:    spec.browserName,
						BrowserExe:     spec.browserExe,
						BrowserIcon:    spec.browserIcon,
						BrowserRunning: spec.browserRunning,
						Orphaned:       spec.orphaned,
						Paths:          displayPaths,
						SizeBytes:      totalBytes,
						FileCount:      totalFiles,
						Risk:           spec.risk,
					}
				}
			}
		}()
	}

	for i := range specs {
		select {
		case jobs <- i:
		case <-ctx.Done():
			close(jobs)
			wg.Wait()
			return nil, ctx.Err()
		}
	}
	close(jobs)
	wg.Wait()

	out := make([]JunkCategory, 0, len(specs))
	for _, cat := range results {
		if cat != nil {
			out = append(out, *cat)
		}
	}
	return out, nil
}

func effectiveJunkIgnoreHours(settings AppSettings) int {
	if settings.JunkIgnoreRecentHours > 0 {
		return settings.JunkIgnoreRecentHours
	}
	if settings.JunkIgnoreRecent24h {
		return 24
	}
	return 0
}

func junkRecentCutoff(settings AppSettings) (time.Time, bool) {
	hours := effectiveJunkIgnoreHours(settings)
	if hours <= 0 {
		return time.Time{}, false
	}
	return time.Now().Add(-time.Duration(hours) * time.Hour), true
}

func computeSingleFileStats(filePath string, settings AppSettings) (int64, int) {
	info, err := os.Stat(filePath)
	if err != nil || !info.Mode().IsRegular() {
		return 0, 0
	}
	if cutoff, ok := junkRecentCutoff(settings); ok && info.ModTime().After(cutoff) {
		return 0, 0
	}
	return info.Size(), 1
}

func computeDirStats(ctx context.Context, root string, settings AppSettings) (int64, int) {
	if isJunkPathExcluded(root, settings.JunkExcludedFolders) {
		return 0, 0
	}
	if rootInfo, err := os.Lstat(toExtendedWinPath(root)); err != nil || !rootInfo.IsDir() || isReparseOrSymlinkMode(rootInfo.Mode()) {
		return 0, 0
	}
	var totalBytes int64
	var fileCount int
	cutoff, useCutoff := junkRecentCutoff(settings)
	cutoffNano := cutoff.UnixNano()

	fastWalkSingle(ctx, root, fastWalkSingleOptions{
		onDir: func(fullPath, _ string, _ fastDirEntry) bool {
			return !isJunkPathExcluded(fullPath, settings.JunkExcludedFolders)
		},
		onFile: func(fullPath, _ string, e fastDirEntry) bool {
			if isJunkPathExcluded(fullPath, settings.JunkExcludedFolders) {
				return true
			}
			if useCutoff && e.modTimeNano > cutoffNano {
				return true
			}
			totalBytes += e.size
			fileCount++
			return true
		},
	})
	return totalBytes, fileCount
}

func cleanJunkCategories(ctx context.Context, categoryIDs []string, settings AppSettings) (CleanResult, error) {
	return cleanJunkCategoriesWithProgress(ctx, categoryIDs, settings, nil)
}

func cleanJunkCategoriesWithProgress(ctx context.Context, categoryIDs []string, settings AppSettings, onProgress func(JunkProgressEvent)) (CleanResult, error) {
	result := CleanResult{
		Errors: make([]string, 0),
	}
	if len(categoryIDs) == 0 {
		return result, nil
	}

	selected := make(map[string]struct{}, len(categoryIDs))
	for _, id := range categoryIDs {
		selected[id] = struct{}{}
	}

	var targets []junkSpec
	for _, spec := range buildJunkSpecs(settings) {
		if _, ok := selected[spec.id]; ok {
			targets = append(targets, spec)
		}
	}
	total := len(targets)
	if total == 0 {
		return result, nil
	}

	emit := func(ev JunkProgressEvent) {
		if onProgress != nil {
			ev.Operation = "quickClean"
			onProgress(ev)
		}
	}

	for idx, spec := range targets {
		if ctx.Err() != nil {
			result.Cancelled = true
			emit(JunkProgressEvent{
				Stage:          "cancelled",
				CategoryID:     spec.id,
				CategoryName:   spec.name,
				Index:          idx,
				Total:          total,
				CompletedCount: idx,
				RemovedCount:   result.RemovedCount,
				SkippedCount:   result.SkippedCount,
				FailedCount:    result.FailedCount,
				FreedBytes:     result.FreedBytes,
			})
			break
		}

		emit(JunkProgressEvent{
			Stage:          "cleaning",
			CategoryID:     spec.id,
			CategoryName:   spec.name,
			Index:          idx,
			Total:          total,
			CompletedCount: idx,
			RemovedCount:   result.RemovedCount,
			SkippedCount:   result.SkippedCount,
			FailedCount:    result.FailedCount,
			FreedBytes:     result.FreedBytes,
		})

		var catRemoved, catSkipped, catFailed int
		var catFreed int64
		var catErrMsg string

		switch {
		case spec.isRecycle:
			r, s, f, fb, rbErr := emptyRecycleBinSilent(ctx, func(curRemoved, curSkipped int, curFreed int64) {
				emit(JunkProgressEvent{
					Stage:              "cleaning",
					CategoryID:         spec.id,
					CategoryName:       spec.name,
					Index:              idx,
					Total:              total,
					CompletedCount:     idx,
					RemovedCount:       result.RemovedCount + curRemoved,
					SkippedCount:       result.SkippedCount + curSkipped,
					FailedCount:        result.FailedCount,
					FreedBytes:         result.FreedBytes + curFreed,
					CategoryRemoved:    curRemoved,
					CategorySkipped:    curSkipped,
					CategoryFreedBytes: curFreed,
				})
			})
			catRemoved, catSkipped, catFailed, catFreed = r, s, f, fb
			if rbErr != nil && !errors.Is(rbErr, context.Canceled) && !errors.Is(rbErr, context.DeadlineExceeded) {
				catErrMsg = fmt.Sprintf("Recycle Bin: %v", rbErr)
				result.Errors = append(result.Errors, catErrMsg)
			}

		case spec.isRunMRU:
			removed, err := clearRunMRUEntries()
			if err != nil {
				catFailed++
				catErrMsg = fmt.Sprintf("RunMRU: %v", err)
				result.Errors = append(result.Errors, catErrMsg)
			} else {
				catRemoved = removed
			}

		default:
			if spec.group == "browser" && !strings.HasSuffix(spec.id, "_cache") {
				catFailed++
				catErrMsg = fmt.Sprintf("refused direct delete on sensitive browser category %s; use CleanBrowserCategories", spec.id)
				result.Errors = append(result.Errors, catErrMsg)
				break
			}
			if spec.paths != nil {
				for _, dir := range spec.paths() {
					if ctx.Err() != nil {
						break
					}
					if isJunkPathExcluded(dir, settings.JunkExcludedFolders) {
						continue
					}
					r, s, f, fb := cleanDirContentsWithProgress(ctx, dir, settings, func(curRemoved, curSkipped int, curFreed int64) {
						emit(JunkProgressEvent{
							Stage:              "cleaning",
							CategoryID:         spec.id,
							CategoryName:       spec.name,
							Index:              idx,
							Total:              total,
							CompletedCount:     idx,
							RemovedCount:       result.RemovedCount + catRemoved + curRemoved,
							SkippedCount:       result.SkippedCount + catSkipped + curSkipped,
							FailedCount:        result.FailedCount + catFailed,
							FreedBytes:         result.FreedBytes + catFreed + curFreed,
							CategoryRemoved:    catRemoved + curRemoved,
							CategorySkipped:    catSkipped + curSkipped,
							CategoryFreedBytes: catFreed + curFreed,
						})
					})
					catRemoved += r
					catSkipped += s
					catFailed += f
					catFreed += fb
				}
			}

			if spec.filePaths != nil {
				for _, f := range spec.filePaths() {
					if ctx.Err() != nil {
						break
					}
					if isJunkPathExcluded(f, settings.JunkExcludedFolders) {
						continue
					}
					r, s, fail, fb := cleanSingleFileWithProgress(f, settings)
					catRemoved += r
					catSkipped += s
					catFailed += fail
					catFreed += fb
				}
			}
		}

		result.RemovedCount += catRemoved
		result.SkippedCount += catSkipped
		result.FailedCount += catFailed
		result.FreedBytes += catFreed

		if ctx.Err() != nil {
			result.Cancelled = true
			emit(JunkProgressEvent{
				Stage:              "cancelled",
				CategoryID:         spec.id,
				CategoryName:       spec.name,
				Index:              idx,
				Total:              total,
				CompletedCount:     idx,
				RemovedCount:       result.RemovedCount,
				SkippedCount:       result.SkippedCount,
				FailedCount:        result.FailedCount,
				FreedBytes:         result.FreedBytes,
				CategoryRemoved:    catRemoved,
				CategorySkipped:    catSkipped,
				CategoryFailed:     catFailed,
				CategoryFreedBytes: catFreed,
			})
			break
		}

		emit(JunkProgressEvent{
			Stage:              "category_done",
			CategoryID:         spec.id,
			CategoryName:       spec.name,
			Index:              idx,
			Total:              total,
			CompletedCount:     idx + 1,
			RemovedCount:       result.RemovedCount,
			SkippedCount:       result.SkippedCount,
			FailedCount:        result.FailedCount,
			FreedBytes:         result.FreedBytes,
			CategoryRemoved:    catRemoved,
			CategorySkipped:    catSkipped,
			CategoryFailed:     catFailed,
			CategoryFreedBytes: catFreed,
			Error:              catErrMsg,
		})
	}

	if !result.Cancelled {
		emit(JunkProgressEvent{
			Stage:          "done",
			Total:          total,
			CompletedCount: total,
			RemovedCount:   result.RemovedCount,
			SkippedCount:   result.SkippedCount,
			FailedCount:    result.FailedCount,
			FreedBytes:     result.FreedBytes,
		})
	}

	return result, nil
}

func cleanSingleFileBestEffort(filePath string, settings AppSettings) (int, int, int64) {
	removed, _, failed, freed := cleanSingleFileWithProgress(filePath, settings)
	return removed, failed, freed
}

func cleanSingleFileWithProgress(filePath string, settings AppSettings) (int, int, int, int64) {
	if hasUnsafePathChars(filePath) {
		return 0, 0, 0, 0
	}
	info, err := os.Lstat(toExtendedWinPath(filePath))
	if err != nil || !info.Mode().IsRegular() {
		return 0, 0, 0, 0
	}
	if cutoff, ok := junkRecentCutoff(settings); ok && info.ModTime().After(cutoff) {
		return 0, 0, 0, 0
	}
	size := info.Size()
	allowWin := isAllowedWindowsJunkChild(filePath)
	switch removeFileBestEffortWithPolicy(filePath, settings.JunkDeleteToBin, allowWin) {
	case removeDeleted:
		return 1, 0, 0, size
	case removeSkipped:
		return 0, 1, 0, 0
	case removeFailed:
		return 0, 0, 1, 0
	default:
		return 0, 0, 0, 0
	}
}

func cleanDirContentsBestEffort(ctx context.Context, rootDir string, settings AppSettings) (removed int, failed int, freed int64) {
	removed, _, failed, freed = cleanDirContentsWithProgress(ctx, rootDir, settings, nil)
	return removed, failed, freed
}

func cleanDirContentsWithProgress(ctx context.Context, rootDir string, settings AppSettings, onTick func(removed, skipped int, freed int64)) (removed int, skipped int, failed int, freed int64) {
	if hasUnsafePathChars(rootDir) {
		return 0, 0, 0, 0
	}
	cleanRoot := filepath.Clean(stripExtendedWinPrefix(rootDir))
	if !filepath.IsAbs(cleanRoot) {
		return 0, 0, 0, 0
	}
	allowWinJunkChild := isAllowedWindowsJunkRoot(cleanRoot)
	if isProtectedPath(cleanRoot) && !allowWinJunkChild {
		return 0, 0, 0, 0
	}
	rootInfo, rootErr := os.Lstat(toExtendedWinPath(cleanRoot))
	if rootErr != nil || !rootInfo.IsDir() || isReparseOrSymlinkMode(rootInfo.Mode()) || isPathReparsePoint(cleanRoot) || hasReparseAncestor(cleanRoot) {
		return 0, 0, 0, 0
	}

	var subDirs []string
	cutoff, useCutoff := junkRecentCutoff(settings)
	lastEmit := time.Now()

	_ = filepath.WalkDir(toExtendedWinPath(cleanRoot), func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if strings.EqualFold(filepath.Clean(stripExtendedWinPrefix(path)), cleanRoot) {
			return nil
		}
		if isJunkPathExcluded(path, settings.JunkExcludedFolders) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if isReparseOrSymlinkMode(d.Type()) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			subDirs = append(subDirs, path)
			return nil
		}

		info, statErr := d.Info()
		if statErr != nil || !info.Mode().IsRegular() {
			return nil
		}
		if useCutoff && info.ModTime().After(cutoff) {
			return nil
		}
		fileSize := info.Size()

		switch removeFileBestEffortWithPolicy(path, settings.JunkDeleteToBin, allowWinJunkChild) {
		case removeDeleted:
			removed++
			freed += fileSize
		case removeSkipped:
			skipped++
		case removeFailed:
			failed++
		}

		if onTick != nil && time.Since(lastEmit) >= 150*time.Millisecond {
			lastEmit = time.Now()
			onTick(removed, skipped, freed)
		}
		return nil
	})

	if ctx.Err() != nil {
		return removed, skipped, failed, freed
	}

	sort.Slice(subDirs, func(i, j int) bool {
		return len(subDirs[i]) > len(subDirs[j])
	})
	for _, dir := range subDirs {
		if ctx.Err() != nil {
			break
		}
		if useCutoff {
			if info, err := os.Lstat(toExtendedWinPath(dir)); err != nil || info.ModTime().After(cutoff) {
				continue
			}
		}
		removeEmptyDirBestEffortWithPolicy(dir, allowWinJunkChild)
	}

	return removed, skipped, failed, freed
}
