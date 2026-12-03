//go:build windows

package system

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	gaRoot           uintptr = 2
	lnkHeaderSize            = 0x4C
	lnkHasIDList             = 0x01
	lnkHasLinkInfo           = 0x02
	lnkHasName               = 0x04
	lnkHasRelative           = 0x08
	lnkHasWorkingDir         = 0x10
	lnkHasArguments          = 0x20
	lnkHasIconLoc            = 0x40
	lnkIsUnicode             = 0x80
)

var (
	user32DLL                    = windows.NewLazySystemDLL("user32.dll")
	procGetCursorPos             = user32DLL.NewProc("GetCursorPos")
	procWindowFromPoint          = user32DLL.NewProc("WindowFromPoint")
	procGetAncestor              = user32DLL.NewProc("GetAncestor")
	procGetWindowThreadProcessId = user32DLL.NewProc("GetWindowThreadProcessId")
	procGetWindowTextW           = user32DLL.NewProc("GetWindowTextW")
	procIsWindowVisible          = user32DLL.NewProc("IsWindowVisible")
	procEnumWindows              = user32DLL.NewProc("EnumWindows")

	enumWinMu sync.Mutex
	enumWinCb = syscall.NewCallback(enumWindowTrampoline)
	enumState *enumWindowCollector
)

type enumWindowHit struct {
	pid   uint32
	title string
	exe   string
	mem   uint64
}

type enumWindowCollector struct {
	ownPID uint32
	byPID  map[uint32]uint64
	seen   map[string]struct{}
	hits   []enumWindowHit
}

func enumWindowTrampoline(hwnd uintptr, _ uintptr) uintptr {
	st := enumState
	if st == nil {
		return 0
	}
	visible, _, _ := procIsWindowVisible.Call(hwnd)
	if visible == 0 {
		return 1
	}
	title := readWindowTitle(hwnd)
	if title == "" {
		return 1
	}
	var pid uint32
	_, _, _ = procGetWindowThreadProcessId.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
	if pid == 0 || pid == st.ownPID {
		return 1
	}
	exePath, ok := queryProcessPath(pid)
	if !ok || exePath == "" {
		return 1
	}
	base := strings.ToLower(filepath.Base(exePath))
	if base == "applicationframehost.exe" {
		if hostedPID, hostedExe := findHostedUWPProcess(hwnd, pid, st.ownPID); hostedExe != "" {
			pid = hostedPID
			exePath = hostedExe
			base = strings.ToLower(filepath.Base(exePath))
		} else {
			return 1
		}
	}
	if base == "explorer.exe" || base == "textinputhost.exe" || base == "shellexperiencehost.exe" || base == "searchhost.exe" || base == "startmenuexperiencehost.exe" {
		return 1
	}
	norm := normalizeWinPath(exePath)
	if _, dup := st.seen[norm]; dup {
		return 1
	}
	st.seen[norm] = struct{}{}
	st.hits = append(st.hits, enumWindowHit{
		pid:   pid,
		title: title,
		exe:   exePath,
		mem:   st.byPID[pid],
	})
	return 1
}

type winPoint struct {
	X int32
	Y int32
}

func parseLnkLocalBasePath(data []byte) string {
	targetPath, _, _ := parseLnkMetadata(data)
	return targetPath
}

func parseLnkMetadata(data []byte) (localBasePath, arguments, iconLocation string) {
	if len(data) < lnkHeaderSize || binary.LittleEndian.Uint32(data[0:4]) != lnkHeaderSize {
		return "", "", ""
	}
	flags := binary.LittleEndian.Uint32(data[20:24])
	pos := lnkHeaderSize

	if flags&lnkHasIDList != 0 {
		if pos+2 > len(data) {
			return "", "", ""
		}
		idListSize := int(binary.LittleEndian.Uint16(data[pos : pos+2]))
		pos += 2 + idListSize
		if pos > len(data) {
			return "", "", ""
		}
	}

	if flags&lnkHasLinkInfo != 0 {
		if pos+28 > len(data) {
			return "", "", ""
		}
		linkInfoStart := pos
		linkInfoSize := int(binary.LittleEndian.Uint32(data[pos : pos+4]))
		linkInfoHdrSize := int(binary.LittleEndian.Uint32(data[pos+4 : pos+8]))
		if linkInfoSize < 28 || linkInfoStart+linkInfoSize > len(data) {
			return "", "", ""
		}
		if linkInfoHdrSize >= 36 && pos+36 <= len(data) {
			unicodeOff := int(binary.LittleEndian.Uint32(data[pos+28 : pos+32]))
			if unicodeOff > 0 && linkInfoStart+unicodeOff+2 <= linkInfoStart+linkInfoSize {
				localBasePath = readUTF16Z(data[linkInfoStart+unicodeOff : linkInfoStart+linkInfoSize])
			}
		}
		if localBasePath == "" {
			localOff := int(binary.LittleEndian.Uint32(data[pos+16 : pos+20]))
			if localOff > 0 && linkInfoStart+localOff < linkInfoStart+linkInfoSize {
				localBasePath = readCStr(data[linkInfoStart+localOff : linkInfoStart+linkInfoSize])
			}
		}
		pos = linkInfoStart + linkInfoSize
	}

	readStringData := func() (string, bool) {
		if pos+2 > len(data) {
			return "", false
		}
		charCount := int(binary.LittleEndian.Uint16(data[pos : pos+2]))
		pos += 2
		byteLen := charCount
		if flags&lnkIsUnicode != 0 {
			byteLen = charCount * 2
		}
		if charCount < 0 || pos+byteLen > len(data) {
			return "", false
		}
		raw := data[pos : pos+byteLen]
		pos += byteLen
		if flags&lnkIsUnicode != 0 {
			return readUTF16Z(raw), true
		}
		return readCStr(raw), true
	}

	if flags&lnkHasName != 0 {
		if _, ok := readStringData(); !ok {
			return localBasePath, arguments, iconLocation
		}
	}
	if flags&lnkHasRelative != 0 {
		if _, ok := readStringData(); !ok {
			return localBasePath, arguments, iconLocation
		}
	}
	if flags&lnkHasWorkingDir != 0 {
		if _, ok := readStringData(); !ok {
			return localBasePath, arguments, iconLocation
		}
	}
	if flags&lnkHasArguments != 0 {
		var ok bool
		if arguments, ok = readStringData(); !ok {
			return localBasePath, arguments, iconLocation
		}
	}
	if flags&lnkHasIconLoc != 0 {
		iconLocation, _ = readStringData()
	}
	return localBasePath, arguments, iconLocation
}

func readCStr(buf []byte) string {
	if idx := bytes.IndexByte(buf, 0); idx >= 0 {
		buf = buf[:idx]
	}
	return strings.TrimSpace(string(buf))
}

func readUTF16Z(buf []byte) string {
	u16 := make([]uint16, 0, len(buf)/2)
	for i := 0; i+1 < len(buf); i += 2 {
		v := binary.LittleEndian.Uint16(buf[i : i+2])
		if v == 0 {
			break
		}
		u16 = append(u16, v)
	}
	if len(u16) == 0 {
		return ""
	}
	return strings.TrimSpace(string(utf16.Decode(u16)))
}

func resolveLnkShortcutInfo(ctx context.Context, lnkPath string) (targetPath, args, iconLocation string) {
	cleanLnk := strings.TrimSpace(stripControlChars(lnkPath))
	if cleanLnk == "" || hasUnsafePathChars(cleanLnk) || isUNCPath(cleanLnk) {
		return "", "", ""
	}
	if info, statErr := os.Lstat(toExtendedWinPath(cleanLnk)); statErr == nil && info.Mode().IsRegular() && info.Size() <= 512*1024 {
		if data, err := os.ReadFile(toExtendedWinPath(cleanLnk)); err == nil {
			parsedTarget, parsedArgs, parsedIcon := parseLnkMetadata(data)
			args = strings.TrimSpace(parsedArgs)
			if expandedIcon := strings.TrimSpace(expandWindowsEnv(parsedIcon)); expandedIcon != "" && !isUNCPath(expandedIcon) {
				iconLocation = expandedIcon
			}
			if parsedTarget != "" && !isUNCPath(parsedTarget) && (fileExists(parsedTarget) || dirExists(parsedTarget)) {
				targetPath = filepath.Clean(parsedTarget)
			}
		}
	}
	if targetPath == "" {
		if resolved, err := resolveLnkTargetCOM(ctx, cleanLnk); err == nil && !isUNCPath(resolved) {
			targetPath = resolved
		}
	}
	return targetPath, args, iconLocation
}

func resolveLnkTargetPath(ctx context.Context, lnkPath string) string {
	targetPath, _, _ := resolveLnkShortcutInfo(ctx, lnkPath)
	return targetPath
}

func parseURLShortcutFile(urlPath string) (urlValue, iconFile string) {
	cleanPath := filepath.Clean(strings.TrimSpace(stripControlChars(urlPath)))
	if cleanPath == "" || hasUnsafePathChars(cleanPath) || isUNCPath(cleanPath) {
		return "", ""
	}
	info, err := os.Lstat(toExtendedWinPath(cleanPath))
	if err != nil || !info.Mode().IsRegular() || isReparseOrSymlinkMode(info.Mode()) || info.Size() <= 0 || info.Size() > 64*1024 {
		return "", ""
	}
	raw, err := os.ReadFile(toExtendedWinPath(cleanPath))
	if err != nil {
		return "", ""
	}
	for _, line := range strings.Split(string(raw), "\n") {
		trimmed := strings.TrimSpace(line)
		lower := strings.ToLower(trimmed)
		if strings.HasPrefix(lower, "url=") {
			urlValue = strings.TrimSpace(trimmed[4:])
		} else if strings.HasPrefix(lower, "iconfile=") {
			val := strings.TrimSpace(strings.Trim(expandWindowsEnv(trimmed[9:]), `"`))
			if val != "" && !isUNCPath(val) {
				iconFile = val
			}
		}
	}
	return urlValue, iconFile
}

func classifyTargetSafety(exePath string) (string, string) {
	norm := normalizeWinPath(exePath)
	if norm == "" {
		return "caution", "Could not verify executable path"
	}
	if ownExe, err := os.Executable(); err == nil && normalizeWinPath(ownExe) == norm {
		return "protected", "Cannot terminate or delete the running Saken Uninstaller executable"
	}

	winDir := strings.ToLower(windowsRootDir())
	sys32 := winDir + `\system32\`
	sysWow := winDir + `\syswow64\`
	base := strings.ToLower(filepath.Base(norm))

	if isProtectedPath(norm) ||
		strings.HasPrefix(norm, sys32) ||
		strings.HasPrefix(norm, sysWow) ||
		norm == winDir+`\explorer.exe` ||
		base == "explorer.exe" ||
		base == "msmpeng.exe" ||
		base == "securityhealthsystray.exe" {
		return "protected", "Critical Windows core or security binary — terminate/delete actions locked"
	}

	lower := strings.ToLower(norm)
	for _, k := range []string{"nvidia", "amd", "realtek", "vanguard", "easyanticheat", "battleye", "intel\\"} {
		if strings.Contains(lower, k) {
			return "caution", "Hardware driver or anti-cheat component — stopping or deleting may affect hardware or games"
		}
	}

	return "safe", "Third-party application or desktop shortcut"
}

func listTargetCandidates(ctx context.Context) ([]TargetCandidate, error) {
	out := make([]TargetCandidate, 0, 32)
	byPath, byPID := runningProcessMetrics()
	ownPID := uint32(os.Getpid())

	var desktopDirs []string
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		desktopDirs = append(desktopDirs, filepath.Join(home, "Desktop"))
	}
	if pub := strings.TrimSpace(os.Getenv("PUBLIC")); pub != "" {
		desktopDirs = append(desktopDirs, filepath.Join(pub, "Desktop"))
	}

	seenShortcuts := make(map[string]struct{})
	for _, dir := range desktopDirs {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			if ctx.Err() != nil {
				return out, ctx.Err()
			}
			if entry.IsDir() {
				continue
			}
			ext := strings.ToLower(filepath.Ext(entry.Name()))
			if ext != ".lnk" && ext != ".exe" && ext != ".url" {
				continue
			}
			full := filepath.Join(dir, entry.Name())
			norm := normalizeWinPath(full)
			if _, dup := seenShortcuts[norm]; dup {
				continue
			}
			seenShortcuts[norm] = struct{}{}

			targetExe := full
			shortcutPath := ""
			shortcutIcon := ""
			candidateName := strings.TrimSuffix(entry.Name(), filepath.Ext(entry.Name()))
			candidateIcon := ""
			isUWPCandidate := false
			isURLCandidate := false
			switch ext {
			case ".lnk":
				shortcutPath = full
				targetExe, _, shortcutIcon = resolveLnkShortcutInfo(ctx, full)
				if targetExe == "" {
					if fam := extractUWPFamilyFromLnk(full); fam != "" {
						isUWPCandidate = true
						if uwpName, _, uwpIcon, okUWP := resolveUWPQuickMeta(full, 0); okUWP {
							if uwpName != "" {
								candidateName = uwpName
							}
							candidateIcon = uwpIcon
						}
						targetExe = full
					} else {
						continue
					}
				}
			case ".url":
				parsedURL, iconFile := parseURLShortcutFile(full)
				if !isSupportedLauncherURI(parsedURL) {
					continue
				}
				shortcutPath = full
				targetExe = parsedURL
				shortcutIcon = iconFile
				isURLCandidate = true
			}

			if !isUWPCandidate && !isURLCandidate {
				lowerExt := strings.ToLower(filepath.Ext(targetExe))
				if lowerExt != ".exe" && !dirExists(targetExe) {
					continue
				}
			}

			var mem uint64
			if !isURLCandidate {
				if usage, ok := byPath[normalizeWinPath(targetExe)]; ok {
					mem = usage.MemoryBytes
				}
			}
			if candidateIcon == "" {
				iconSrc := targetExe
				if isURLCandidate || isSharedLauncherExe(targetExe) {
					if shortcutIcon != "" && !isUNCPath(shortcutIcon) && fileExists(shortcutIcon) {
						iconSrc = shortcutIcon
					} else {
						iconSrc = full
					}
				} else if dirExists(targetExe) || !fileExists(iconSrc) {
					iconSrc = full
				}
				candidateIcon = registerIconRef(iconSrc, 0)
			}

			out = append(out, TargetCandidate{
				ID:           "desktop|" + norm,
				Name:         candidateName,
				Source:       "desktop",
				ShortcutPath: shortcutPath,
				ExePath:      targetExe,
				MemoryBytes:  mem,
				IconDataURI:  candidateIcon,
			})
		}
	}

	windowCandidates := enumerateVisibleWindows(ownPID, byPID)
	out = append(out, windowCandidates...)

	sort.Slice(out, func(i, j int) bool {
		if out[i].Source != out[j].Source {
			return out[i].Source == "window"
		}
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out, nil
}

func enumerateVisibleWindows(ownPID uint32, byPID map[uint32]uint64) []TargetCandidate {
	collector := &enumWindowCollector{
		ownPID: ownPID,
		byPID:  byPID,
		seen:   make(map[string]struct{}),
	}

	enumWinMu.Lock()
	enumState = collector
	_, _, _ = procEnumWindows.Call(enumWinCb, 0)
	enumState = nil
	enumWinMu.Unlock()

	out := make([]TargetCandidate, 0, len(collector.hits))
	for _, h := range collector.hits {
		name := strings.TrimSuffix(filepath.Base(h.exe), filepath.Ext(h.exe))
		iconURI := ""
		if uwpName, _, uwpIcon, isUWP := resolveUWPQuickMeta(h.exe, h.pid); isUWP {
			if uwpName != "" {
				name = uwpName
			}
			iconURI = uwpIcon
		}
		if iconURI == "" {
			iconURI = registerIconRef(h.exe, 0)
		}
		out = append(out, TargetCandidate{
			ID:          fmt.Sprintf("window|%d|%s", h.pid, normalizeWinPath(h.exe)),
			Name:        name,
			Source:      "window",
			ExePath:     h.exe,
			WindowTitle: h.title,
			PID:         h.pid,
			MemoryBytes: h.mem,
			IconDataURI: iconURI,
		})
	}
	return out
}

func readWindowTitle(hwnd uintptr) string {
	buf := make([]uint16, 256)
	n, _, _ := procGetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if n == 0 {
		return ""
	}
	return strings.TrimSpace(syscall.UTF16ToString(buf[:n]))
}

func inspectTargetPath(ctx context.Context, rawPath string, settings AppSettings) (TargetInspection, error) {
	return inspectTargetPathWithCache(ctx, rawPath, settings, nil)
}

func isSupportedLauncherURI(raw string) bool {
	if strings.ContainsAny(raw, "\x00\r\n") {
		return false
	}
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || strings.ContainsAny(trimmed, "\t ") {
		return false
	}
	lower := strings.ToLower(trimmed)
	switch {
	case strings.HasPrefix(lower, "steam://rungameid/"):
		idPart := trimmed[len("steam://rungameid/"):]
		if cut := strings.IndexAny(idPart, "/?#"); cut >= 0 {
			idPart = idPart[:cut]
		}
		return isAllDigits(idPart)
	case strings.HasPrefix(lower, "uplay://launch/"):
		idPart := trimmed[len("uplay://launch/"):]
		if cut := strings.IndexAny(idPart, "/?#"); cut >= 0 {
			idPart = idPart[:cut]
		}
		return isAllDigits(idPart)
	case strings.HasPrefix(lower, "com.epicgames.launcher://apps/"):
		appPart := trimmed[len("com.epicgames.launcher://apps/"):]
		if cut := strings.IndexAny(appPart, "?#"); cut >= 0 {
			appPart = appPart[:cut]
		}
		return appPart != "" && !strings.Contains(appPart, "..") && !hasUnsafePathChars(appPart)
	default:
		return false
	}
}

func inspectTargetPathWithCache(ctx context.Context, rawPath string, settings AppSettings, cache *systemCache) (TargetInspection, error) {
	trimmedRaw := strings.TrimSpace(rawPath)
	if isSupportedLauncherURI(trimmedRaw) {
		return inspectTargetDetailsWithShortcutCache(
			ctx,
			"",
			"",
			"",
			0,
			"",
			"",
			"",
			trimmedRaw,
			settings,
			cache,
		)
	}

	cleaned := filepath.Clean(stripExtendedWinPrefix(trimmedRaw))
	if cleaned == "" || cleaned == "." || hasUnsafePathChars(cleaned) || isUNCPath(cleaned) {
		return TargetInspection{}, fmt.Errorf("empty or unsafe target path")
	}

	shortcutPath := ""
	shortcutName := ""
	shortcutArgs := ""
	shortcutIcon := ""
	shortcutURL := ""
	targetPath := cleaned
	ext := strings.ToLower(filepath.Ext(cleaned))
	switch ext {
	case ".lnk":
		shortcutPath = cleaned
		shortcutName = strings.TrimSuffix(filepath.Base(cleaned), filepath.Ext(cleaned))
		resolved, args, iconLoc := resolveLnkShortcutInfo(ctx, cleaned)
		shortcutArgs = args
		shortcutIcon = iconLoc
		if resolved != "" {
			targetPath = resolved
		} else if extractUWPFamilyFromLnk(cleaned) != "" {
			targetPath = cleaned
		} else {
			return TargetInspection{}, fmt.Errorf("could not resolve shortcut target: %s", cleaned)
		}
	case ".url":
		shortcutPath = cleaned
		shortcutName = strings.TrimSuffix(filepath.Base(cleaned), filepath.Ext(cleaned))
		parsedURL, iconLoc := parseURLShortcutFile(cleaned)
		if parsedURL == "" || !isSupportedLauncherURI(parsedURL) {
			return TargetInspection{}, fmt.Errorf("could not resolve supported launcher shortcut target: %s", cleaned)
		}
		shortcutURL = parsedURL
		shortcutIcon = iconLoc
		targetPath = ""
	}

	return inspectTargetDetailsWithShortcutCache(
		ctx,
		targetPath,
		shortcutPath,
		"",
		0,
		shortcutName,
		shortcutArgs,
		shortcutIcon,
		shortcutURL,
		settings,
		cache,
	)
}

func inspectTargetDetails(
	ctx context.Context,
	targetPath string,
	shortcutPath string,
	windowTitle string,
	pid uint32,
	settings AppSettings,
) (TargetInspection, error) {
	return inspectTargetDetailsWithCache(ctx, targetPath, shortcutPath, windowTitle, pid, settings, nil)
}

func inspectTargetDetailsWithCache(
	ctx context.Context,
	targetPath string,
	shortcutPath string,
	windowTitle string,
	pid uint32,
	settings AppSettings,
	cache *systemCache,
) (TargetInspection, error) {
	shortcutName := ""
	shortcutArgs := ""
	shortcutIcon := ""
	if shortcutPath != "" && strings.EqualFold(filepath.Ext(shortcutPath), ".lnk") {
		shortcutName = strings.TrimSuffix(filepath.Base(shortcutPath), filepath.Ext(shortcutPath))
		_, shortcutArgs, shortcutIcon = resolveLnkShortcutInfo(ctx, shortcutPath)
	}
	return inspectTargetDetailsWithShortcutCache(
		ctx,
		targetPath,
		shortcutPath,
		windowTitle,
		pid,
		shortcutName,
		shortcutArgs,
		shortcutIcon,
		"",
		settings,
		cache,
	)
}

func inspectTargetDetailsWithShortcutCache(
	ctx context.Context,
	targetPath string,
	shortcutPath string,
	windowTitle string,
	pid uint32,
	shortcutName string,
	shortcutArgs string,
	shortcutIcon string,
	shortcutURL string,
	settings AppSettings,
	cache *systemCache,
) (TargetInspection, error) {
	exePath := ""
	installFolder := ""
	var fileSize int64

	if targetPath != "" {
		if dirExists(targetPath) {
			installFolder = targetPath
			exePath = findBestExeInFolder(targetPath)
		} else {
			exePath = targetPath
			parent := filepath.Dir(targetPath)
			if !isProtectedPath(parent) {
				installFolder = parent
			}
			if info, err := os.Stat(targetPath); err == nil && info.Mode().IsRegular() {
				fileSize = info.Size()
			}
		}
	}

	displayName := shortcutName
	if displayName == "" && targetPath != "" {
		displayName = filepath.Base(targetPath)
	}
	if exePath != "" && !isSharedLauncherExe(exePath) {
		displayName = strings.TrimSuffix(filepath.Base(exePath), filepath.Ext(exePath))
	} else if shortcutPath != "" && displayName == "" {
		displayName = strings.TrimSuffix(filepath.Base(shortcutPath), filepath.Ext(shortcutPath))
	}

	safety, safetyReason := classifyTargetSafety(exePath)
	if exePath == "" && shortcutURL != "" {
		safety = "safe"
		safetyReason = "Desktop launcher shortcut"
	}
	iconSrc := exePath
	if (isSharedLauncherExe(exePath) || iconSrc == "" || !fileExists(iconSrc)) &&
		shortcutIcon != "" && !isUNCPath(shortcutIcon) && fileExists(shortcutIcon) {
		iconSrc = shortcutIcon
	} else if iconSrc == "" || !fileExists(iconSrc) {
		iconSrc = shortcutPath
	}

	var (
		wg      sync.WaitGroup
		byPath  map[string]processUsage
		apps    []InstalledApp
		startup []StartupItem
		uwpApp  *WindowsApp
		isUWP   bool
	)

	wg.Add(4)
	go func() {
		defer wg.Done()
		byPath, _ = runningProcessMetrics()
	}()
	go func() {
		defer wg.Done()
		apps, _ = cache.getAppsLight(ctx, func(c context.Context) ([]InstalledApp, error) {
			return listInstalledAppsLight(c, settings)
		})
	}()
	go func() {
		defer wg.Done()
		if cache != nil {
			if cached, ok := cache.startup.get(); ok {
				startup = cloneStartupItems(cached)
				return
			}
		}
		startup, _ = listStartupItemsLight(ctx)
	}()
	go func() {
		defer wg.Done()
		uwpApp, isUWP = resolveUWPTargetPackage(ctx, exePath, installFolder, shortcutPath, pid)
	}()
	wg.Wait()

	var usage processUsage
	if exePath != "" {
		usage = byPath[normalizeWinPath(exePath)]
	}
	if pid > 0 && usage.ProcessCount == 0 {
		usage.ProcessCount = 1
	}

	matchedApp := findMatchingInstalledAppForShortcut(apps, exePath, installFolder, shortcutName, shortcutArgs, shortcutURL)
	if matchedApp == nil && shortcutURL != "" {
		return TargetInspection{}, fmt.Errorf("could not match installed game for launcher shortcut: %s", shortcutURL)
	}
	if matchedApp != nil {
		matchedApp.IsOrphaned = detectOrphanedApp(*matchedApp)
		enrichSingleInstalledApp(ctx, matchedApp)
		if matchedApp.Name != "" {
			displayName = matchedApp.Name
		}
		if exePath == "" || isSharedLauncherExe(exePath) {
			if resolvedFolder := resolveAppFolderFromMatchedApp(matchedApp); resolvedFolder != "" {
				installFolder = resolvedFolder
			}
			resolvedExe := ""
			if installFolder != "" {
				resolvedExe = findBestExeInFolder(installFolder)
			}
			if resolvedExe == "" && matchedApp.DisplayIcon != "" {
				iconExe, _ := parseDisplayIconSpec(matchedApp.DisplayIcon)
				iconExe = filepath.Clean(strings.TrimSpace(filepath.FromSlash(expandWindowsEnv(iconExe))))
				if iconExe != "" && !isUNCPath(iconExe) && strings.EqualFold(filepath.Ext(iconExe), ".exe") && fileExists(iconExe) && !isSharedLauncherExe(iconExe) {
					resolvedExe = iconExe
				}
			}
			if resolvedExe != "" {
				exePath = resolvedExe
				iconSrc = resolvedExe
				usage = byPath[normalizeWinPath(exePath)]
				if pid > 0 && usage.ProcessCount == 0 {
					usage.ProcessCount = 1
				}
				if info, err := os.Stat(exePath); err == nil && info.Mode().IsRegular() {
					fileSize = info.Size()
				}
				safety, safetyReason = classifyTargetSafety(exePath)
			}
		}
	}
	matchedStartup := findMatchingStartupItem(startup, exePath)
	if matchedStartup != nil && matchedStartup.IconDataURI == "" {
		populateStartupItemIcon(matchedStartup)
	}
	iconDataURI := ""
	if matchedApp != nil && (isSharedLauncherExe(exePath) || iconSrc == "" || shortcutURL != "") && matchedApp.IconDataURI != "" {
		iconDataURI = matchedApp.IconDataURI
	}
	if iconDataURI == "" && iconSrc != "" {
		iconDataURI = registerIconRef(iconSrc, 0)
	}

	var pkgFullName, pkgFamilyName string
	if isUWP && uwpApp != nil {
		pkgFullName = uwpApp.PackageFullName
		pkgFamilyName = uwpApp.PackageFamilyName
		if uwpApp.Name != "" {
			displayName = uwpApp.Name
		}
		if uwpApp.InstallLocation != "" {
			installFolder = uwpApp.InstallLocation
			if exePath == "" || strings.EqualFold(filepath.Ext(exePath), ".lnk") {
				if bestExe := findBestExeInFolder(uwpApp.InstallLocation); bestExe != "" {
					exePath = bestExe
					usage = byPath[normalizeWinPath(exePath)]
					if pid > 0 && usage.ProcessCount == 0 {
						usage.ProcessCount = 1
					}
				}
			}
		}
		if uwpApp.IconDataURI != "" {
			iconDataURI = uwpApp.IconDataURI
		}
		if uwpApp.SizeBytes > 0 {
			fileSize = uwpApp.SizeBytes
		}
		if safety != "protected" && uwpApp.Safety != "" {
			safety = uwpApp.Safety
			safetyReason = uwpApp.SafetyReason
		}
	}

	return TargetInspection{
		Name:              displayName,
		ShortcutPath:      shortcutPath,
		ExePath:           exePath,
		InstallFolder:     installFolder,
		FileSizeBytes:     fileSize,
		IconDataURI:       iconDataURI,
		Running:           usage.ProcessCount > 0,
		ProcessCount:      usage.ProcessCount,
		MemoryBytes:       usage.MemoryBytes,
		PID:               pid,
		WindowTitle:       windowTitle,
		Safety:            safety,
		SafetyReason:      safetyReason,
		IsUWPApp:          isUWP && uwpApp != nil,
		PackageFullName:   pkgFullName,
		PackageFamilyName: pkgFamilyName,
		MatchedApp:        matchedApp,
		MatchedStartup:    matchedStartup,
		MatchedWindowsApp: uwpApp,
	}, nil
}

func findBestExeInFolder(dir string) string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	dirBase := strings.ToLower(filepath.Base(dir))
	var best string
	var bestSize int64
	for _, entry := range entries {
		if entry.IsDir() || !strings.EqualFold(filepath.Ext(entry.Name()), ".exe") {
			continue
		}
		lowerName := strings.ToLower(entry.Name())
		if strings.Contains(lowerName, "unins") || strings.Contains(lowerName, "setup") {
			continue
		}
		full := filepath.Join(dir, entry.Name())
		if strings.TrimSuffix(lowerName, ".exe") == dirBase {
			return full
		}
		if info, err := entry.Info(); err == nil && info.Size() > bestSize {
			bestSize = info.Size()
			best = full
		}
	}
	return best
}

func isGenericWrapperExe(baseName string) bool {
	switch strings.ToLower(baseName) {
	case "msiexec.exe", "rundll32.exe", "cmd.exe", "powershell.exe", "pwsh.exe", "wscript.exe", "cscript.exe":
		return true
	default:
		return false
	}
}

func isSharedLauncherExe(exePath string) bool {
	base := strings.ToLower(strings.TrimSpace(filepath.Base(exePath)))
	switch base {
	case "overwolflauncher.exe", "overwolf.exe", "riotclientservices.exe",
		"steam.exe", "epicgameslauncher.exe", "update.exe",
		"chrome_proxy.exe", "msedge_proxy.exe", "upc.exe", "eadesktop.exe":
		return true
	default:
		return false
	}
}

func resolveAppFolderFromMatchedApp(app *InstalledApp) string {
	if app == nil {
		return ""
	}
	if loc := strings.TrimSpace(strings.Trim(filepath.FromSlash(app.InstallLocation), `"`)); loc != "" && !isUNCPath(loc) && !isProtectedPath(loc) && dirExists(loc) {
		return filepath.Clean(loc)
	}

	iconPath, _ := parseDisplayIconSpec(app.DisplayIcon)
	iconPath = strings.TrimSpace(filepath.FromSlash(expandWindowsEnv(iconPath)))
	if iconPath != "" && !isUNCPath(iconPath) {
		dir := filepath.Dir(filepath.Clean(iconPath))
		for depth := 0; depth < 3; depth++ {
			base := strings.ToLower(filepath.Base(dir))
			if base == "assets" || base == "icons" || base == "icon" || base == "images" || base == "resources" {
				parent := filepath.Dir(dir)
				if parent == dir || isProtectedPath(parent) {
					break
				}
				dir = parent
				continue
			}
			break
		}
		if !isProtectedPath(dir) && dirExists(dir) && !isSharedLauncherDir(dir) {
			return dir
		}
	}

	if openLoc := strings.TrimSpace(strings.Trim(filepath.FromSlash(app.OpenLocation), `"`)); openLoc != "" && !isUNCPath(openLoc) && !isProtectedPath(openLoc) && dirExists(openLoc) {
		return filepath.Clean(openLoc)
	}
	return ""
}

func isSharedLauncherDir(dir string) bool {
	base := strings.ToLower(filepath.Base(filepath.Clean(dir)))
	return base == "overwolf" || base == "riot client" || base == "steam" || base == "epic games"
}

func extractLauncherAppTokens(shortcutArgs, shortcutURL string) []string {
	var tokens []string
	seen := make(map[string]struct{})
	addToken := func(tok string, minLen int) {
		trimmed := strings.Trim(strings.TrimSpace(tok), `"'`)
		if len(trimmed) < minLen {
			return
		}
		low := strings.ToLower(trimmed)
		if _, ok := seen[low]; ok {
			return
		}
		seen[low] = struct{}{}
		tokens = append(tokens, trimmed)
	}

	args := SplitToolCommandArgs(shortcutArgs)
	for i := 0; i < len(args); i++ {
		arg := args[i]
		low := strings.ToLower(arg)
		switch {
		case (low == "-launchapp" || low == "--launchapp" || low == "--launch-app") && i+1 < len(args):
			addToken(args[i+1], 4)
			i++
		case strings.HasPrefix(low, "-launchapp="):
			addToken(arg[len("-launchapp="):], 4)
		case strings.HasPrefix(low, "--launch-app="):
			addToken(arg[len("--launch-app="):], 4)
		case strings.HasPrefix(low, "--launch-product="):
			if val := arg[len("--launch-product="):]; val != "" {
				addToken("--uninstall-product="+val, 6)
				addToken(val, 4)
			}
		case strings.HasPrefix(low, "--app-id="):
			addToken(arg[len("--app-id="):], 4)
		case low == "-applaunch" && i+1 < len(args):
			appID := strings.TrimSpace(args[i+1])
			if isAllDigits(appID) {
				addToken("steam://uninstall/"+appID, 12)
				addToken("steam app "+appID, 10)
			}
			i++
		}
	}

	lowURL := strings.ToLower(strings.TrimSpace(shortcutURL))
	if strings.HasPrefix(lowURL, "steam://rungameid/") {
		appID := strings.TrimSpace(strings.TrimPrefix(lowURL, "steam://rungameid/"))
		if slash := strings.IndexAny(appID, "/?#"); slash >= 0 {
			appID = appID[:slash]
		}
		if isAllDigits(appID) {
			addToken("steam://uninstall/"+appID, 12)
			addToken("steam app "+appID, 10)
		}
	} else if strings.HasPrefix(lowURL, "com.epicgames.launcher://apps/") {
		appSpec := strings.TrimPrefix(strings.TrimSpace(shortcutURL), "com.epicgames.launcher://apps/")
		if cut := strings.IndexAny(appSpec, "?#&"); cut >= 0 {
			appSpec = appSpec[:cut]
		}
		if unescaped, err := url.PathUnescape(appSpec); err == nil {
			appSpec = unescaped
		} else {
			appSpec = strings.ReplaceAll(strings.ReplaceAll(appSpec, "%3a", ":"), "%3A", ":")
		}
		if colon := strings.LastIndex(appSpec, ":"); colon >= 0 {
			tail := strings.TrimSpace(appSpec[colon+1:])
			if tail != "" {
				addToken("com.epicgames.launcher://apps/"+tail+"?action=uninstall", 16)
				addToken(tail, 4)
			}
		}
		if strings.TrimSpace(appSpec) != "" {
			addToken(appSpec, 4)
		}
	} else if strings.HasPrefix(lowURL, "uplay://launch/") {
		appID := strings.TrimSpace(strings.TrimPrefix(lowURL, "uplay://launch/"))
		if slash := strings.IndexAny(appID, "/?#"); slash >= 0 {
			appID = appID[:slash]
		}
		if isAllDigits(appID) {
			addToken("uplay://uninstall/"+appID, 12)
		}
	}
	return tokens
}

func isASCIIAlphaNum(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9')
}

func containsBoundedToken(haystack, tok string) bool {
	if tok == "" || haystack == "" {
		return false
	}
	offset := 0
	for offset <= len(haystack)-len(tok) {
		idx := strings.Index(haystack[offset:], tok)
		if idx < 0 {
			return false
		}
		start := offset + idx
		end := start + len(tok)
		prevOK := start == 0 || !isASCIIAlphaNum(haystack[start-1])
		nextOK := end == len(haystack) || !isASCIIAlphaNum(haystack[end])
		if prevOK && nextOK {
			return true
		}
		offset = start + 1
	}
	return false
}

func findMatchingInstalledApp(apps []InstalledApp, exePath, installFolder string) *InstalledApp {
	return findMatchingInstalledAppForShortcut(apps, exePath, installFolder, "", "", "")
}

func findMatchingInstalledAppForShortcut(
	apps []InstalledApp,
	exePath string,
	installFolder string,
	shortcutName string,
	shortcutArgs string,
	shortcutURL string,
) *InstalledApp {
	// Pass 1: exact bounded launcher identifier match (Overwolf -launchapp, Riot --launch-product, Steam App ID, Epic app).
	for _, tok := range extractLauncherAppTokens(shortcutArgs, shortcutURL) {
		lowTok := strings.ToLower(tok)
		for i := range apps {
			app := &apps[i]
			haystack := strings.ToLower(strings.Join([]string{
				app.ID,
				app.UninstallString,
				app.QuietUninstallString,
				app.DisplayIcon,
			}, " "))
			if containsBoundedToken(haystack, lowTok) {
				copyApp := *app
				return &copyApp
			}
		}
	}

	// Pass 2: exact app name match for shared wrapper launchers or supported launcher URLs so parent launchers don't shadow child apps.
	trimmedName := strings.TrimSpace(shortcutName)
	if trimmedName != "" && (isSharedLauncherExe(exePath) || isSupportedLauncherURI(shortcutURL)) {
		for i := range apps {
			if strings.EqualFold(strings.TrimSpace(apps[i].Name), trimmedName) {
				copyApp := apps[i]
				return &copyApp
			}
		}
	}

	normExe := normalizeWinPath(exePath)
	normFolder := normalizeWinPath(installFolder)
	if isProtectedPath(normExe) {
		normExe = ""
	}
	if isProtectedPath(normFolder) {
		normFolder = ""
	}
	for i := range apps {
		app := &apps[i]
		appLoc := normalizeWinPath(app.InstallLocation)
		if appLoc != "" && !isProtectedPath(appLoc) && normFolder != "" {
			if normFolder == appLoc || strings.HasPrefix(normFolder, appLoc+`\`) || (normExe != "" && strings.HasPrefix(normExe, appLoc+`\`)) {
				copyApp := *app
				return &copyApp
			}
		}
		if normExe != "" {
			iconSpec, _ := parseDisplayIconSpec(app.DisplayIcon)
			if iconSpec != "" && normalizeWinPath(expandWindowsEnv(iconSpec)) == normExe {
				copyApp := *app
				return &copyApp
			}
			if app.UninstallString != "" && normFolder != "" {
				unExe, _ := parseWindowsCommand(expandWindowsEnv(app.UninstallString))
				normUnExe := normalizeWinPath(unExe)
				if normUnExe != "" && !isGenericWrapperExe(filepath.Base(normUnExe)) && filepath.Dir(normUnExe) == normFolder {
					copyApp := *app
					return &copyApp
				}
			}
		}
	}
	return nil
}

func findMatchingStartupItem(items []StartupItem, exePath string) *StartupItem {
	normExe := normalizeWinPath(exePath)
	if normExe == "" {
		return nil
	}
	for i := range items {
		cmdExe, _ := parseWindowsCommand(expandWindowsEnv(items[i].Command))
		if cmdExe != "" && normalizeWinPath(cmdExe) == normExe {
			copyItem := items[i]
			return &copyItem
		}
	}
	return nil
}

func killTargetProcess(exePath string) error {
	cleaned := filepath.Clean(strings.TrimSpace(exePath))
	if cleaned == "" || cleaned == "." {
		return fmt.Errorf("missing executable path")
	}
	if safety, reason := classifyTargetSafety(cleaned); safety == "protected" {
		return fmt.Errorf("%s", reason)
	}
	return stopProcessesByExePath(cleaned)
}

func killAndDeleteTarget(exePath string, shortcutPath string) (CleanResult, error) {
	result := CleanResult{Errors: make([]string, 0)}
	cleanedExe := filepath.Clean(strings.TrimSpace(exePath))
	if cleanedExe == "" || cleanedExe == "." {
		return result, fmt.Errorf("missing executable path")
	}
	if safety, reason := classifyTargetSafety(cleanedExe); safety == "protected" {
		return result, fmt.Errorf("%s", reason)
	}
	if isSharedLauncherExe(cleanedExe) {
		return result, fmt.Errorf("refusing to kill and delete shared launcher executable: %s", filepath.Base(cleanedExe))
	}
	if isForbiddenTrashTarget(cleanedExe) {
		return result, fmt.Errorf("refusing to delete system path: %s", cleanedExe)
	}

	_ = stopProcessesByExePath(cleanedExe)
	time.Sleep(250 * time.Millisecond)

	if info, err := os.Lstat(cleanedExe); err == nil && info.Mode().IsRegular() && !isReparseOrSymlinkMode(info.Mode()) && !isPathReparsePoint(cleanedExe) && !hasReparseAncestor(cleanedExe) {
		sz := info.Size()
		if err := deletePathToRecycleBin(cleanedExe); err != nil {
			result.FailedCount++
			result.Errors = append(result.Errors, fmt.Sprintf("%s: %v", cleanedExe, err))
		} else {
			result.RemovedCount++
			result.FreedBytes += sz
		}
	}

	trimmedShortcut := strings.TrimSpace(shortcutPath)
	if trimmedShortcut != "" {
		cleanShortcut := filepath.Clean(trimmedShortcut)
		if !isForbiddenTrashTarget(cleanShortcut) && !isPathReparsePoint(cleanShortcut) && !hasReparseAncestor(cleanShortcut) && strings.EqualFold(filepath.Ext(cleanShortcut), ".lnk") {
			if info, err := os.Lstat(cleanShortcut); err == nil && info.Mode().IsRegular() && !isReparseOrSymlinkMode(info.Mode()) {
				lnkTarget, _, _ := resolveLnkShortcutInfo(context.Background(), cleanShortcut)
				if lnkTarget != "" && normalizeWinPath(lnkTarget) == normalizeWinPath(cleanedExe) {
					sz := info.Size()
					if err := deletePathToRecycleBin(cleanShortcut); err == nil {
						result.RemovedCount++
						result.FreedBytes += sz
					}
				}
			}
		}
	}

	return result, nil
}
