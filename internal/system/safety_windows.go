//go:build windows

package system

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"
	"unicode/utf16"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

var (
	msiGUIDRegexp    = regexp.MustCompile(`\{[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}\}`)
	innoExeRegexp    = regexp.MustCompile(`^unins\d+\.exe$`)
	versionRegexp    = regexp.MustCompile(`^v?\d+(\.\d+)*$`)
	serviceNameRegex = regexp.MustCompile(`^[A-Za-z0-9._\-\s]{1,128}$`)
)

var tokenStopWords = map[string]struct{}{
	"windows": {}, "microsoft": {}, "system": {}, "common": {}, "program": {},
	"files": {}, "software": {}, "update": {}, "updater": {}, "setup": {},
	"installer": {}, "helper": {}, "runtime": {}, "redistributable": {},
	"driver": {}, "drivers": {}, "intel": {}, "amd": {}, "nvidia": {},
	"google": {}, "adobe": {}, "apple": {}, "oracle": {}, "data": {},
	"temp": {}, "users": {}, "default": {}, "public": {}, "local": {},
	"roaming": {}, "version": {}, "client": {}, "server": {}, "service": {},
	"tools": {}, "utilities": {}, "corporation": {}, "corp": {}, "inc": {},
	"ltd": {}, "llc": {}, "gmbh": {}, "labs": {}, "technologies": {},
	"technology": {}, "application": {}, "apps": {}, "edition": {}, "home": {},
	"pro": {}, "plus": {}, "free": {}, "core": {}, "pack": {},
	"classes": {}, "policies": {}, "clients": {}, "wow6432node": {},
	"odbc": {}, "registeredapplications": {}, "packages": {}, "programs": {},
	"windowsapps": {},
}

func isUNCPath(raw string) bool {
	trimmed := strings.TrimSpace(strings.Trim(raw, `"`))
	if trimmed == "" {
		return false
	}
	slashed := strings.ReplaceAll(trimmed, `/`, `\`)
	lower := strings.ToLower(slashed)
	if strings.HasPrefix(lower, `\\?\unc\`) || strings.HasPrefix(lower, `\\.\unc\`) {
		return true
	}
	if strings.HasPrefix(lower, `\\?\`) || strings.HasPrefix(lower, `\\.\`) {
		rest := lower[4:]
		if len(rest) >= 3 && rest[0] >= 'a' && rest[0] <= 'z' && rest[1] == ':' && rest[2] == '\\' {
			return false
		}
		return true
	}
	return strings.HasPrefix(slashed, `\\`)
}

var isProcessElevatedFunc = func() bool {
	return windows.GetCurrentProcessToken().IsElevated()
}

func systemProtectedBinaryRoots() []string {
	winDir, sysDrive := normalizedWinDirAndDrive()
	candidates := []string{
		winDir,
		normalizeWinPath(os.Getenv("ProgramFiles")),
		normalizeWinPath(os.Getenv("ProgramFiles(x86)")),
		sysDrive + `\program files`,
		sysDrive + `\program files (x86)`,
	}
	seen := make(map[string]struct{}, len(candidates))
	out := make([]string, 0, len(candidates))
	for _, root := range candidates {
		if root == "" {
			continue
		}
		if _, ok := seen[root]; ok {
			continue
		}
		seen[root] = struct{}{}
		out = append(out, root)
	}
	return out
}

func isSystemProtectedBinaryLocation(rawPath string) bool {
	trimmed := strings.TrimSpace(strings.Trim(rawPath, `"`))
	if trimmed == "" || hasUnsafePathChars(trimmed) || isUNCPath(trimmed) {
		return false
	}
	clean := filepath.Clean(stripExtendedWinPrefix(trimmed))
	if !filepath.IsAbs(clean) || isPathReparsePoint(clean) {
		return false
	}
	info, err := os.Lstat(toExtendedWinPath(clean))
	if err != nil || info.IsDir() || !info.Mode().IsRegular() || isReparseOrSymlinkMode(info.Mode()) {
		return false
	}
	norm := normalizeWinPath(clean)
	if norm == "" {
		return false
	}
	for _, root := range systemProtectedBinaryRoots() {
		if norm == root || strings.HasPrefix(norm, root+`\`) {
			return true
		}
	}
	return false
}

var blockedElevatedInterpreters = map[string]struct{}{
	"powershell.exe": {},
	"pwsh.exe":       {},
	"cmd.exe":        {},
	"wscript.exe":    {},
	"cscript.exe":    {},
	"mshta.exe":      {},
	"rundll32.exe":   {},
	"regsvr32.exe":   {},
	"certutil.exe":   {},
	"bitsadmin.exe":  {},
	"msiexec.exe":    {},
	"forfiles.exe":   {},
	"pcalua.exe":     {},
	"wmic.exe":       {},
	"conhost.exe":    {},
	"bash.exe":       {},
	"wsl.exe":        {},
}

func isBlockedElevatedInterpreter(exePath string) bool {
	base := strings.ToLower(strings.TrimSpace(filepath.Base(strings.Trim(exePath, `"`))))
	_, blocked := blockedElevatedInterpreters[base]
	return blocked
}

func removePathNoFollowReparse(root string) error {
	clean := filepath.Clean(stripExtendedWinPrefix(strings.TrimSpace(root)))
	if clean == "" || hasUnsafePathChars(clean) || isUNCPath(clean) || isProtectedPath(clean) || hasReparseAncestor(clean) {
		return fmt.Errorf("refusing unsafe or protected path: %s", root)
	}
	return removeNodeNoFollowReparse(clean)
}

func removeNodeNoFollowReparse(target string) error {
	ext := toExtendedWinPath(target)
	info, err := os.Lstat(ext)
	if err != nil {
		if isFileGoneErr(err) {
			return nil
		}
		return err
	}
	if isReparseOrSymlinkMode(info.Mode()) || isPathReparsePoint(target) {
		return fmt.Errorf("refusing to traverse symlink or NTFS junction: %s", target)
	}
	if !info.IsDir() {
		return os.Remove(ext)
	}
	entries, readErr := os.ReadDir(ext)
	if readErr != nil {
		return readErr
	}
	for _, entry := range entries {
		child := filepath.Join(target, entry.Name())
		if isReparseOrSymlinkMode(entry.Type()) || isPathReparsePoint(child) {
			return fmt.Errorf("refusing nested symlink or NTFS junction: %s", child)
		}
		if err := removeNodeNoFollowReparse(child); err != nil {
			return err
		}
	}
	return os.Remove(ext)
}

func hasUnsafePathChars(raw string) bool {
	if strings.ContainsAny(raw, "\x00\r\n") {
		return true
	}
	trimmed := strings.TrimSpace(strings.Trim(raw, `"`))
	rest := stripExtendedWinPrefix(trimmed)
	return strings.ContainsAny(rest, "*?")
}

func stripExtendedWinPrefix(path string) string {
	lower := strings.ToLower(path)
	switch {
	case strings.HasPrefix(lower, `\\?\unc\`):
		return `\\` + path[len(`\\?\unc\`):]
	case strings.HasPrefix(lower, `\\?\`), strings.HasPrefix(lower, `\\.\`):
		return path[4:]
	default:
		return path
	}
}

func isAbsoluteWinPath(norm string) bool {
	if len(norm) >= 3 && norm[0] >= 'a' && norm[0] <= 'z' && norm[1] == ':' && norm[2] == '\\' {
		return true
	}
	return strings.HasPrefix(norm, `\\`)
}

const maxShortPathCacheEntries = 4096

var (
	shortPathCache      sync.Map
	shortPathCacheCount atomic.Int64

	protectedSnapOnce sync.Once
	protectedSnapVal  protectedPathSnapshot
)

type protectedPathSnapshot struct {
	winDir         string
	sysDrive       string
	protectedExact map[string]struct{}
}

func buildProtectedPathSnapshot() protectedPathSnapshot {
	winDir := normalizeWinPath(os.Getenv("SystemRoot"))
	if winDir == "" {
		winDir = `c:\windows`
	}
	sysDrive := normalizeWinPath(os.Getenv("SystemDrive"))
	if sysDrive == "" {
		sysDrive = `c:`
	}

	protectedExact := map[string]struct{}{
		sysDrive + `\program files`:                  {},
		sysDrive + `\program files (x86)`:            {},
		sysDrive + `\program files\common files`:     {},
		sysDrive + `\program files (x86)\common files`: {},
		sysDrive + `\program files\windowsapps`:      {},
		sysDrive + `\programdata`:                    {},
		sysDrive + `\programdata\microsoft`:          {},
		sysDrive + `\users`:                          {},
		sysDrive + `\users\public`:                   {},
		sysDrive + `\users\default`:                  {},
	}

	for _, envName := range []string{
		"ProgramFiles",
		"ProgramFiles(x86)",
		"ProgramW6432",
		"ProgramData",
		"USERPROFILE",
		"APPDATA",
		"LOCALAPPDATA",
		"PUBLIC",
		"TEMP",
		"TMP",
	} {
		if val := normalizeWinPath(os.Getenv(envName)); val != "" {
			protectedExact[val] = struct{}{}
		}
	}

	if userProf := normalizeWinPath(os.Getenv("USERPROFILE")); userProf != "" {
		for _, rel := range []string{
			`appdata`,
			`appdata\locallow`,
			`appdata\local\programs`,
			`appdata\local\packages`,
			`appdata\local\microsoft`,
			`appdata\roaming\microsoft`,
			`desktop`,
			`documents`,
			`downloads`,
			`pictures`,
			`videos`,
			`music`,
			`onedrive`,
			`favorites`,
			`contacts`,
			`links`,
			`saved games`,
			`searches`,
		} {
			protectedExact[userProf+`\`+rel] = struct{}{}
		}
	}

	if pubDir := normalizeWinPath(os.Getenv("PUBLIC")); pubDir != "" {
		for _, rel := range []string{`desktop`, `documents`, `downloads`, `pictures`, `videos`, `music`} {
			protectedExact[pubDir+`\`+rel] = struct{}{}
		}
	}

	return protectedPathSnapshot{
		winDir:         winDir,
		sysDrive:       sysDrive,
		protectedExact: protectedExact,
	}
}

func getProtectedPathSnapshot() *protectedPathSnapshot {
	protectedSnapOnce.Do(func() {
		protectedSnapVal = buildProtectedPathSnapshot()
	})
	return &protectedSnapVal
}

func getLongPathNameWin32(path string) (string, bool) {
	src, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return "", false
	}
	buf := make([]uint16, windows.MAX_LONG_PATH)
	n, err := windows.GetLongPathName(src, &buf[0], uint32(len(buf)))
	if err != nil || n == 0 {
		return "", false
	}
	if n >= uint32(len(buf)) {
		buf = make([]uint16, n+1)
		n, err = windows.GetLongPathName(src, &buf[0], uint32(len(buf)))
		if err != nil || n == 0 || n >= uint32(len(buf)) {
			return "", false
		}
	}
	return windows.UTF16ToString(buf[:n]), true
}

func cacheShortPathMapping(shortPath, longPath string) {
	if shortPathCacheCount.Load() < maxShortPathCacheEntries {
		if _, loaded := shortPathCache.LoadOrStore(shortPath, longPath); !loaded {
			shortPathCacheCount.Add(1)
		}
	}
}

func resolveShortPathBestEffort(cleaned string) string {
	if !strings.Contains(cleaned, "~") {
		return cleaned
	}
	if cached, ok := shortPathCache.Load(cleaned); ok {
		return cached.(string)
	}
	if resolved, ok := getLongPathNameWin32(cleaned); ok {
		cacheShortPathMapping(cleaned, resolved)
		return resolved
	}

	// Expand the deepest existing 8.3 ancestor when child segments do not yet exist on disk.
	var tail []string
	cur := cleaned
	for strings.Contains(cur, "~") {
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		tail = append(tail, filepath.Base(cur))
		cur = parent

		var resolvedAncestor string
		if cached, ok := shortPathCache.Load(cur); ok {
			resolvedAncestor = cached.(string)
		} else if expanded, ok := getLongPathNameWin32(cur); ok {
			cacheShortPathMapping(cur, expanded)
			resolvedAncestor = expanded
		} else {
			continue
		}

		parts := make([]string, 0, 1+len(tail))
		parts = append(parts, resolvedAncestor)
		for i := len(tail) - 1; i >= 0; i-- {
			parts = append(parts, tail[i])
		}
		resolved := filepath.Join(parts...)
		cacheShortPathMapping(cleaned, resolved)
		return resolved
	}

	return cleaned
}

func normalizeWinPath(path string) string {
	trimmed := strings.TrimSpace(strings.Trim(path, `"`))
	if trimmed == "" || hasUnsafePathChars(trimmed) {
		return ""
	}
	trimmed = stripExtendedWinPrefix(trimmed)
	if trimmed == "" {
		return ""
	}
	if len(trimmed) == 2 && trimmed[1] == ':' {
		return strings.ToLower(trimmed)
	}
	cleaned := filepath.Clean(trimmed)
	cleaned = resolveShortPathBestEffort(cleaned)
	lower := strings.ToLower(cleaned)
	if len(lower) > 3 {
		lower = strings.TrimRight(lower, `\`)
	}
	return lower
}

func normalizedWinDirAndDrive() (winDir string, sysDrive string) {
	snap := getProtectedPathSnapshot()
	return snap.winDir, snap.sysDrive
}

func isAllowedWindowsJunkRoot(path string) bool {
	if hasUnsafePathChars(path) {
		return false
	}
	p := normalizeWinPath(path)
	if p == "" {
		return false
	}
	winDir, _ := normalizedWinDirAndDrive()
	return p == winDir+`\temp` || p == winDir+`\softwaredistribution\download`
}

func isAllowedWindowsJunkChild(path string) bool {
	if hasUnsafePathChars(path) {
		return false
	}
	p := normalizeWinPath(path)
	if p == "" {
		return false
	}
	winDir, _ := normalizedWinDirAndDrive()
	return strings.HasPrefix(p, winDir+`\temp\`) || strings.HasPrefix(p, winDir+`\softwaredistribution\download\`)
}

// isReparseOrSymlinkMode treats both symlinks and Go 1.23+ NTFS directory junctions (ModeIrregular) as reparse points.
func isReparseOrSymlinkMode(m fs.FileMode) bool {
	return m&(os.ModeSymlink|fs.ModeIrregular) != 0
}

func isAllowedRecycleBinChild(path string) bool {
	if hasUnsafePathChars(path) {
		return false
	}
	p := normalizeWinPath(path)
	if len(p) < 3 || p[0] < 'a' || p[0] > 'z' || p[1] != ':' || p[2] != '\\' {
		return false
	}
	rest := p[3:]
	const binPrefix = `$recycle.bin\`
	if !strings.HasPrefix(rest, binPrefix) {
		return false
	}
	afterBin := rest[len(binPrefix):]
	idx := strings.IndexByte(afterBin, '\\')
	if idx <= 0 || idx+1 >= len(afterBin) {
		return false
	}
	sid := afterBin[:idx]
	child := afterBin[idx+1:]
	if !strings.HasPrefix(sid, "s-1-") || strings.EqualFold(child, "desktop.ini") {
		return false
	}
	return true
}

func isProtectedPath(path string) bool {
	if hasUnsafePathChars(path) {
		return true
	}
	p := normalizeWinPath(path)
	if p == "" || p == "." || p == `\` {
		return true
	}
	// Drive root (e.g. "c:", "c:\") or any relative path.
	if len(p) == 2 && p[1] == ':' {
		return true
	}
	if len(p) == 3 && p[1] == ':' && p[2] == '\\' {
		return true
	}
	if !isAbsoluteWinPath(p) || isUNCPath(path) || isUNCPath(p) {
		return true
	}

	winDir, sysDrive := normalizedWinDirAndDrive()
	if len(p) >= 3 && p[1] == ':' && p[2] == '\\' {
		rest := p[3:]
		for _, perDrive := range []string{`$recycle.bin`, `system volume information`} {
			if rest == perDrive || strings.HasPrefix(rest, perDrive+`\`) {
				return true
			}
		}
	}
	for _, tree := range []string{
		winDir,
		sysDrive + `\recovery`,
		sysDrive + `\boot`,
		sysDrive + `\efi`,
	} {
		if p == tree || strings.HasPrefix(p, tree+`\`) {
			return true
		}
	}

	// Block any immediate user profile root (e.g. C:\Users\Alice, C:\Users\OtherUser)
	// and top-level shell / AppData folders inside any user profile.
	if usersRoot := sysDrive + `\users\`; strings.HasPrefix(p, usersRoot) {
		afterUsers := p[len(usersRoot):]
		if slashIdx := strings.IndexByte(afterUsers, '\\'); slashIdx < 0 {
			return true
		} else if isProtectedUserProfileSubdir(afterUsers[slashIdx+1:]) {
			return true
		}
	}

	_, blocked := getProtectedPathSnapshot().protectedExact[p]
	return blocked
}

var protectedUserProfileSubdirs = map[string]struct{}{
	"appdata": {},
	`appdata\roaming`: {},
	`appdata\local`: {},
	`appdata\locallow`: {},
	`appdata\local\temp`: {},
	`appdata\local\packages`: {},
	`appdata\local\programs`: {},
	`appdata\roaming\microsoft`: {},
	`appdata\roaming\microsoft\windows`: {},
	`appdata\roaming\microsoft\windows\start menu`: {},
	`appdata\roaming\microsoft\windows\start menu\programs`: {},
	"desktop":     {},
	"documents":   {},
	"downloads":   {},
	"pictures":    {},
	"videos":      {},
	"music":       {},
	"favorites":   {},
	"contacts":    {},
	"links":       {},
	"saved games": {},
	"searches":    {},
	"onedrive":    {},
	".ssh":        {},
	".gnupg":      {},
	".aws":        {},
	".kube":       {},
	".azure":      {},
}

func isProtectedUserProfileSubdir(rel string) bool {
	if _, blocked := protectedUserProfileSubdirs[rel]; blocked {
		return true
	}
	for _, secretDir := range []string{".ssh", ".gnupg", ".aws", ".kube", ".azure"} {
		if strings.HasPrefix(rel, secretDir+`\`) {
			return true
		}
	}
	return false
}

func hasReparseAncestor(path string) bool {
	trimmed := strings.TrimSpace(strings.Trim(path, `"`))
	if trimmed == "" || isUNCPath(trimmed) {
		return false
	}
	clean := filepath.Clean(stripExtendedWinPrefix(trimmed))
	if !filepath.IsAbs(clean) {
		return false
	}
	vol := filepath.VolumeName(clean)
	curr := filepath.Dir(clean)
	for len(curr) > len(vol)+1 {
		if isPathReparsePoint(curr) {
			return true
		}
		next := filepath.Dir(curr)
		if next == curr {
			break
		}
		curr = next
	}
	return false
}

var protectedClassRootSubkeys = map[string]struct{}{
	"clsid":                  {},
	"interface":              {},
	"typelib":                {},
	"appid":                  {},
	"installer":              {},
	"wow6432node":            {},
	"directshow":             {},
	"media type":             {},
	"mime":                   {},
	"systemfileassociations": {},
	"*":                      {},
	"directory":              {},
	"drive":                  {},
	"folder":                 {},
	"allfilesystemobjects":   {},
	"http":                   {},
	"https":                  {},
	"mailto":                 {},
	"ftp":                    {},
	"file":                   {},
	"ms-settings":            {},
	"ms-windows-store":       {},
	"microsoft-edge":         {},
	"search-ms":              {},
	"tel":                    {},
	"news":                   {},
	"exefile":                {},
	"lnkfile":                {},
	"txtfile":                {},
	"htmlfile":               {},
	"batfile":                {},
	"cmdfile":                {},
	"comfile":                {},
	"piffile":                {},
	"regfile":                {},
	"mscfile":                {},
	"inifile":                {},
	"inffile":                {},
	"dllfile":                {},
	"sysfile":                {},
	"vxdfile":                {},
	"compressedfolder":       {},
	"cabfolder":              {},
	"unknown":                {},
	"applications":           {},
}

var protectedFileExtensions = map[string]struct{}{
	".pdf": {}, ".html": {}, ".htm": {}, ".txt": {},
	".jpg": {}, ".jpeg": {}, ".png": {}, ".gif": {}, ".webp": {}, ".svg": {}, ".bmp": {}, ".ico": {},
	".mp3": {}, ".mp4": {}, ".mkv": {}, ".avi": {}, ".wav": {}, ".flac": {},
	".zip": {}, ".rar": {}, ".7z": {}, ".tar": {}, ".gz": {},
	".doc": {}, ".docx": {}, ".xls": {}, ".xlsx": {}, ".ppt": {}, ".pptx": {},
	".exe": {}, ".msi": {}, ".lnk": {}, ".bat": {}, ".cmd": {}, ".ps1": {},
	".reg": {}, ".xml": {}, ".json": {}, ".csv": {}, ".ini": {}, ".log": {},
	".dll": {}, ".sys": {},
}

func isProtectedClassRootEntry(subName string) bool {
	lower := strings.ToLower(strings.TrimSpace(subName))
	if _, blocked := protectedClassRootSubkeys[lower]; blocked {
		return true
	}
	_, blockedExt := protectedFileExtensions[lower]
	return blockedExt
}

// mapHKUToHKCUForProtection translates HKU\<SID>\<subkey> into HKCU\<subkey> for policy checks
// and blocks system/service/classes SIDs as well as bare SID roots.
func mapHKUToHKCUForProtection(norm string) (string, bool) {
	if !strings.HasPrefix(norm, `hku\`) {
		return norm, false
	}
	rest := norm[len(`hku\`):]
	sid, sub, hasSub := strings.Cut(rest, `\`)
	if !hasSub || strings.TrimSpace(sub) == "" {
		return "", true
	}
	if !isInteractiveUserSID(sid) {
		return "", true
	}
	return `hkcu\` + sub, false
}

var protectedCriticalRegistryPrefixes = []string{
	`hklm\sam`,
	`hklm\security`,
	`hklm\hardware`,
	`hklm\bcd00000000`,
	`hklm\system\currentcontrolset\control`,
	`hklm\system\currentcontrolset\services`,
	`hklm\system\controlset001`,
	`hklm\system\controlset002`,
	`hklm\software\microsoft\windows nt\currentversion\winlogon`,
	`hklm\software\wow6432node\microsoft\windows nt\currentversion\winlogon`,
	`hklm\software\microsoft\windows nt\currentversion\image file execution options`,
	`hklm\software\wow6432node\microsoft\windows nt\currentversion\image file execution options`,
	`hklm\software\microsoft\windows defender`,
	`hklm\software\wow6432node\microsoft\windows defender`,
	`hklm\software\policies\microsoft\windows defender`,
	`hklm\software\wow6432node\policies\microsoft\windows defender`,
	`hklm\software\microsoft\windows\currentversion\policies\system`,
}

func canonicalizeRegKeyForProtection(norm string) (string, bool) {
	mapped, blocked := mapHKUToHKCUForProtection(norm)
	if blocked {
		return "", true
	}
	if mapped == "hkcr" {
		return "", true
	}
	if strings.HasPrefix(mapped, `hkcr\`) {
		sub := strings.TrimSpace(mapped[len(`hkcr\`):])
		if sub == "" {
			return "", true
		}
		return `hklm\software\classes\` + sub, false
	}
	return mapped, false
}

func isProtectedRegistryKey(fullPath string) bool {
	if hasUnsafePathChars(fullPath) {
		return true
	}
	_, _, subKey, err := parseRegistryPath(fullPath)
	if err != nil || strings.TrimSpace(subKey) == "" {
		return true
	}
	norm := normalizeRegKeyPath(fullPath)
	if norm == "" {
		return true
	}
	var blocked bool
	norm, blocked = canonicalizeRegKeyForProtection(norm)
	if blocked {
		return true
	}

	for _, prefix := range protectedCriticalRegistryPrefixes {
		if norm == prefix || strings.HasPrefix(norm, prefix+`\`) || strings.HasPrefix(prefix, norm+`\`) {
			return true
		}
	}

	for _, prefix := range []string{
		`hklm\software\microsoft\windows\currentversion\run`,
		`hklm\software\microsoft\windows\currentversion\runonce`,
		`hkcu\software\microsoft\windows\currentversion\run`,
		`hkcu\software\microsoft\windows\currentversion\runonce`,
		`hklm\software\wow6432node\microsoft\windows\currentversion\run`,
		`hklm\software\wow6432node\microsoft\windows\currentversion\runonce`,
		`hklm\software\microsoft\windows\currentversion\uninstall`,
		`hkcu\software\microsoft\windows\currentversion\uninstall`,
		`hklm\software\wow6432node\microsoft\windows\currentversion\uninstall`,
	} {
		// Allow deleting an individual uninstall child key (e.g. ...\Uninstall\MyApp),
		// while blocking ancestors, the container itself, and Run keys/children.
		if strings.HasPrefix(prefix, norm+`\`) {
			return true
		}
		if strings.HasSuffix(prefix, `\uninstall`) {
			if norm == prefix {
				return true
			}
			continue
		}
		if norm == prefix || strings.HasPrefix(norm, prefix+`\`) {
			return true
		}
	}

	for _, exact := range []string{
		`hkcu\software`,
		`hklm\software`,
		`hklm\software\wow6432node`,
		`hklm\system`,
		`hklm\system\currentcontrolset`,
		`hklm\system\currentcontrolset\services`,
		`hkcu\control panel`,
		`hkcu\environment`,
		`hkcu\network`,
		`hkcu\printers`,
		`hklm\software\classes`,
		`hklm\software\wow6432node\classes`,
		`hkcu\software\classes`,
		`hkcu\software\classes\local settings\software\microsoft\windows\currentversion\appmodel`,
		`hkcu\software\classes\local settings\software\microsoft\windows\currentversion\appmodel\mappings`,
		`hkcu\software\classes\local settings\software\microsoft\windows\currentversion\appmodel\systemappdata`,
		`hkcu\software\classes\local settings\software\microsoft\windows\currentversion\appmodel\repository`,
		`hkcu\software\classes\local settings\software\microsoft\windows\currentversion\appmodel\repository\packages`,
		`hkcu\software\classes\local settings\software\microsoft\windows\currentversion\appmodel\repository\families`,
		`hklm\software\microsoft`,
		`hkcu\software\microsoft`,
		`hklm\software\wow6432node\microsoft`,
		`hklm\software\policies`,
		`hkcu\software\policies`,
		`hklm\software\wow6432node\policies`,
		`hklm\software\clients`,
		`hkcu\software\clients`,
		`hklm\software\wow6432node\clients`,
		`hklm\software\odbc`,
		`hkcu\software\odbc`,
		`hklm\software\wow6432node\odbc`,
		`hklm\software\registeredapplications`,
		`hkcu\software\registeredapplications`,
	} {
		if norm == exact {
			return true
		}
	}

	if strings.HasPrefix(norm, `hklm\software\classes\`) || strings.HasPrefix(norm, `hkcu\software\classes\`) {
		parts := strings.Split(norm, `\`)
		if len(parts) >= 4 && isProtectedClassRootEntry(parts[3]) {
			return true
		}
	}
	if strings.HasPrefix(norm, `hklm\software\wow6432node\classes\`) {
		parts := strings.Split(norm, `\`)
		if len(parts) >= 5 && isProtectedClassRootEntry(parts[4]) {
			return true
		}
	}
	return false
}

func isProtectedRegistryValueKey(fullPath string) bool {
	if hasUnsafePathChars(fullPath) {
		return true
	}
	_, _, subKey, err := parseRegistryPath(fullPath)
	if err != nil || strings.TrimSpace(subKey) == "" {
		return true
	}
	norm := normalizeRegKeyPath(fullPath)
	if norm == "" {
		return true
	}
	var blocked bool
	norm, blocked = canonicalizeRegKeyForProtection(norm)
	if blocked {
		return true
	}
	if norm == strings.ToLower(firewallRulesRegPath) {
		return false
	}

	for _, prefix := range protectedCriticalRegistryPrefixes {
		if norm == prefix || strings.HasPrefix(norm, prefix+`\`) {
			return true
		}
	}
	return false
}

func isSafeScheduledTaskDeleteTarget(taskPath string) bool {
	trimmed := strings.TrimSpace(taskPath)
	if trimmed == "" || hasUnsafePathChars(trimmed) {
		return false
	}
	norm := strings.TrimLeft(strings.ReplaceAll(strings.ToLower(trimmed), `/`, `\`), `\`)
	if norm == "" || norm == "microsoft" {
		return false
	}
	if strings.HasPrefix(norm, `microsoft\windows\`) || norm == `microsoft\windows` ||
		strings.HasPrefix(norm, `microsoft\windows defender`) {
		return false
	}
	return true
}

var protectedCoreServiceNames = map[string]struct{}{
	"windefend": {}, "securityhealthservice": {}, "wdnisdrv": {}, "wdnissvc": {},
	"sense": {}, "mpssvc": {}, "bfe": {}, "rpcss": {}, "eventlog": {},
	"trustedinstaller": {}, "cryptsvc": {}, "wuauserv": {}, "bits": {},
	"dcomlaunch": {}, "lsm": {}, "samss": {}, "plugplay": {}, "power": {},
	"brokerinfrastructure": {}, "schedule": {}, "winmgmt": {}, "dhcp": {}, "dnscache": {},
}

func normalizeServiceImagePath(rawImgPath string) string {
	trimmed := strings.TrimSpace(rawImgPath)
	if trimmed == "" {
		return ""
	}
	exePath, _ := parseWindowsCommand(expandWindowsEnv(trimmed))
	cleaned := strings.TrimSpace(strings.Trim(stripExtendedWinPrefix(exePath), `"`))
	if cleaned == "" {
		return ""
	}
	lower := strings.ToLower(cleaned)
	winDir := windowsRootDir()
	switch {
	case strings.HasPrefix(lower, `\systemroot\`):
		cleaned = filepath.Join(winDir, cleaned[len(`\systemroot\`):])
	case strings.HasPrefix(lower, `\??\`):
		cleaned = cleaned[len(`\??\`):]
	case strings.HasPrefix(lower, `system32\`) || strings.HasPrefix(lower, `syswow64\`):
		cleaned = filepath.Join(winDir, cleaned)
	}
	return normalizeWinPath(cleaned)
}

func isSafeServiceDeleteTarget(serviceName string) bool {
	trimmed := strings.TrimSpace(serviceName)
	if trimmed == "" || hasUnsafePathChars(trimmed) || !serviceNameRegex.MatchString(trimmed) {
		return false
	}
	lower := strings.ToLower(trimmed)
	if _, blocked := protectedCoreServiceNames[lower]; blocked {
		return false
	}
	svcKey, err := registry.OpenKey(registry.LOCAL_MACHINE, `SYSTEM\CurrentControlSet\Services\`+trimmed, registry.QUERY_VALUE)
	if err != nil {
		return err == registry.ErrNotExist
	}
	defer svcKey.Close()
	if lp, _, lpErr := svcKey.GetIntegerValue("LaunchProtected"); lpErr == nil && lp > 0 {
		return false
	}
	if svcType, _, typeErr := svcKey.GetIntegerValue("Type"); typeErr == nil && (svcType&0x10) == 0 && (svcType&0x20) == 0 {
		return false
	}
	if imgPath, _, imgErr := svcKey.GetStringValue("ImagePath"); imgErr == nil && strings.TrimSpace(imgPath) != "" {
		normExe := normalizeServiceImagePath(imgPath)
		lowerWinDir := strings.ToLower(windowsRootDir())
		if normExe != "" && isCoreWindowsServicePath(normExe, lowerWinDir) {
			return false
		}
	}
	return true
}

func extractMatchTokens(name, publisher, installDir string) []string {
	seen := make(map[string]struct{})
	addToken := func(raw string) {
		tok := strings.TrimSpace(strings.ToLower(raw))
		if len(tok) < 4 || versionRegexp.MatchString(tok) {
			return
		}
		if _, isStop := tokenStopWords[tok]; isStop {
			return
		}
		seen[tok] = struct{}{}
	}

	// Add cleaned multi-word app name (without trailing version numbers) when specific.
	cleanedName := strings.TrimSpace(name)
	if cleanedName != "" {
		addToken(cleanedName)
		parts := strings.Fields(cleanedName)
		for len(parts) > 1 && versionRegexp.MatchString(strings.ToLower(parts[len(parts)-1])) {
			parts = parts[:len(parts)-1]
		}
		if len(parts) > 0 {
			addToken(strings.Join(parts, " "))
		}
	}

	if installDir != "" && !isProtectedPath(installDir) {
		base := filepath.Base(filepath.Clean(installDir))
		addToken(base)
	}

	splitFields := func(input string) {
		tokens := strings.FieldsFunc(input, func(r rune) bool {
			return !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_')
		})
		for _, tok := range tokens {
			addToken(tok)
		}
	}

	splitFields(name)
	// Include publisher only as a distinct full/word token if not a generic vendor.
	if publisher != "" {
		addToken(publisher)
		splitFields(publisher)
	}

	out := make([]string, 0, len(seen))
	for tok := range seen {
		out = append(out, tok)
	}
	sort.Slice(out, func(i, j int) bool {
		if len(out[i]) != len(out[j]) {
			return len(out[i]) > len(out[j])
		}
		return out[i] < out[j]
	})
	return out
}

var vendorSuffixSet = map[string]struct{}{
	"inc": {}, "inc.": {}, "llc": {}, "ltd": {}, "ltd.": {},
	"corp": {}, "corp.": {}, "corporation": {}, "gmbh": {},
	"s.r.o.": {}, "s.r.o": {}, "co.": {}, "limited": {},
	"software": {}, "technologies": {}, "technology": {}, "organization": {},
}

func cleanVendorName(publisher string) string {
	trimmed := strings.TrimSpace(strings.TrimRight(publisher, ",."))
	if trimmed == "" {
		return ""
	}
	fields := strings.Fields(trimmed)
	for len(fields) > 1 {
		last := strings.ToLower(strings.TrimRight(fields[len(fields)-1], ","))
		if _, isSuffix := vendorSuffixSet[last]; isSuffix {
			fields = fields[:len(fields)-1]
			continue
		}
		break
	}
	cleaned := strings.TrimRight(strings.Join(fields, " "), ", ")
	if len(cleaned) < 4 {
		return ""
	}
	if _, isStop := tokenStopWords[strings.ToLower(cleaned)]; isStop {
		return ""
	}
	return cleaned
}

func parseWindowsCommand(cmdLine string) (string, string) {
	trimmed := strings.TrimSpace(cmdLine)
	if trimmed == "" {
		return "", ""
	}

	if strings.HasPrefix(trimmed, `"`) {
		end := strings.Index(trimmed[1:], `"`)
		if end >= 0 {
			exe := strings.TrimSpace(trimmed[1 : 1+end])
			args := strings.TrimSpace(trimmed[2+end:])
			return exe, args
		}
	}

	// Unquoted command lines may contain spaces in paths (e.g. C:\Program Files\App\uninst.exe /S).
	lower := strings.ToLower(trimmed)
	for _, ext := range []string{".exe", ".msi", ".bat", ".cmd", ".ps1"} {
		searchFrom := 0
		var bestExe, bestArgs string
		var fallbackExe, fallbackArgs string
		for {
			idx := strings.Index(lower[searchFrom:], ext)
			if idx < 0 {
				break
			}
			endPos := searchFrom + idx + len(ext)
			if endPos == len(trimmed) || trimmed[endPos] == ' ' || trimmed[endPos] == '\t' {
				candidate := strings.TrimSpace(trimmed[:endPos])
				argsTail := strings.TrimSpace(trimmed[endPos:])
				expandedCandidate := strings.TrimSpace(expandWindowsEnv(candidate))
				if !isUNCPath(candidate) && !isUNCPath(expandedCandidate) && !hasUnsafePathChars(expandedCandidate) {
					if info, err := os.Lstat(toExtendedWinPath(filepath.Clean(stripExtendedWinPrefix(expandedCandidate)))); err == nil && !info.IsDir() {
						bestExe = candidate
						bestArgs = argsTail
					}
				}
				if fallbackExe == "" {
					fallbackExe = candidate
					fallbackArgs = argsTail
				}
			}
			searchFrom = endPos
		}
		if bestExe != "" {
			return bestExe, bestArgs
		}
		if fallbackExe != "" {
			return fallbackExe, fallbackArgs
		}
	}

	if spaceIdx := strings.IndexAny(trimmed, " \t"); spaceIdx > 0 {
		return trimmed[:spaceIdx], strings.TrimSpace(trimmed[spaceIdx+1:])
	}
	return trimmed, ""
}

func buildInnoSilentCommand(exe, args string) string {
	lowerArgs := strings.ToLower(args)
	parts := []string{fmt.Sprintf(`"%s"`, exe)}
	if trimmedArgs := strings.TrimSpace(args); trimmedArgs != "" {
		parts = append(parts, trimmedArgs)
	}
	for _, flag := range []string{"/VERYSILENT", "/SUPPRESSMSGBOXES", "/NORESTART"} {
		if !hasFlag(lowerArgs, strings.ToLower(flag)) {
			parts = append(parts, flag)
		}
	}
	return strings.Join(parts, " ")
}

func buildQuietUninstallCommand(app InstalledApp) (string, bool) {
	if quiet := strings.TrimSpace(app.QuietUninstallString); quiet != "" {
		return quiet, true
	}

	raw := strings.TrimSpace(app.UninstallString)
	if raw == "" {
		return "", false
	}

	lowerRaw := strings.ToLower(raw)
	if strings.EqualFold(app.Source, "chocolatey") || strings.HasPrefix(lowerRaw, "choco ") {
		if strings.HasPrefix(lowerRaw, "choco ") && !hasFlag(lowerRaw, "-y") && !hasFlag(lowerRaw, "--yes") {
			return raw + " -y", true
		}
		return raw, true
	}

	if strings.Contains(lowerRaw, "msiexec") {
		if guid := msiGUIDRegexp.FindString(raw); guid != "" {
			return fmt.Sprintf("msiexec.exe /X%s /qn /norestart", guid), true
		}
	}

	exe, args := parseWindowsCommand(raw)
	base := strings.ToLower(filepath.Base(exe))
	if innoExeRegexp.MatchString(base) {
		return buildInnoSilentCommand(exe, args), true
	}

	return "", false
}

// buildBestEffortQuietCommand appends /S for generic/NSIS .exe uninstallers when triggered from the context menu.
func buildBestEffortQuietCommand(app InstalledApp) (string, bool) {
	if cmd, ok := buildQuietUninstallCommand(app); ok {
		return cmd, true
	}

	raw := strings.TrimSpace(app.UninstallString)
	if raw == "" {
		return "", false
	}
	lowerRaw := strings.ToLower(raw)
	if strings.HasPrefix(lowerRaw, "steam://") ||
		strings.HasPrefix(lowerRaw, "com.epicgames.launcher://") ||
		strings.HasPrefix(lowerRaw, "uplay://") ||
		strings.HasPrefix(lowerRaw, "ms-appx://") {
		return "", false
	}

	exe, args := parseWindowsCommand(raw)
	if exe == "" || !strings.HasSuffix(strings.ToLower(exe), ".exe") {
		return "", false
	}
	switch strings.ToLower(filepath.Base(exe)) {
	case "msiexec.exe", "rundll32.exe", "cmd.exe", "powershell.exe", "pwsh.exe", "wscript.exe", "cscript.exe":
		return "", false
	}

	if hasFlag(strings.ToLower(args), "/s") {
		return raw, true
	}
	if args == "" {
		return fmt.Sprintf(`"%s" /S`, exe), true
	}
	return fmt.Sprintf(`"%s" %s /S`, exe, args), true
}

func hasFlag(argsLower, flag string) bool {
	for _, field := range strings.Fields(argsLower) {
		if field == flag {
			return true
		}
	}
	return false
}

func computeDirSize(ctx context.Context, root string, maxEntries int) int64 {
	if root == "" || isProtectedPath(root) {
		return 0
	}
	if info, err := os.Lstat(toExtendedWinPath(root)); err != nil || !info.IsDir() || isReparseOrSymlinkMode(info.Mode()) {
		return 0
	}
	var total int64
	fastWalkSingle(ctx, root, fastWalkSingleOptions{
		maxEntries:     int64(maxEntries),
		countDirsInCap: true,
		onFile: func(_ string, _ string, e fastDirEntry) bool {
			total += e.size
			return true
		},
	})
	return total
}

func parseRegistryPath(fullPath string) (registry.Key, string, string, error) {
	trimmed := strings.TrimSpace(fullPath)
	idx := strings.Index(trimmed, `\`)
	if idx <= 0 {
		return 0, "", "", fmt.Errorf("invalid registry path: %s", fullPath)
	}
	hiveStr := strings.ToUpper(trimmed[:idx])
	subKey := trimmed[idx+1:]

	switch hiveStr {
	case "HKLM", "HKEY_LOCAL_MACHINE":
		return registry.LOCAL_MACHINE, "HKEY_LOCAL_MACHINE", subKey, nil
	case "HKCU", "HKEY_CURRENT_USER":
		return registry.CURRENT_USER, "HKEY_CURRENT_USER", subKey, nil
	case "HKCR", "HKEY_CLASSES_ROOT":
		return registry.CLASSES_ROOT, "HKEY_CLASSES_ROOT", subKey, nil
	case "HKU", "HKEY_USERS":
		return registry.USERS, "HKEY_USERS", subKey, nil
	default:
		return 0, "", "", fmt.Errorf("unsupported registry hive: %s", hiveStr)
	}
}

type regValueBackupTarget struct {
	KeyPath   string
	ValueName string
}

func sanitizeBackupPrefix(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "saken_backup"
	}

	var b strings.Builder
	prevUnderscore := false
	for _, r := range trimmed {
		isInvalid := unicode.IsSpace(r) || r < 0x20 || strings.ContainsRune(`<>:"/\|?*`, r)
		if isInvalid {
			if !prevUnderscore && b.Len() > 0 {
				b.WriteRune('_')
				prevUnderscore = true
			}
			continue
		}
		if r == '_' {
			if prevUnderscore {
				continue
			}
			prevUnderscore = true
		} else {
			prevUnderscore = false
		}
		b.WriteRune(r)
	}

	cleaned := strings.Trim(b.String(), "_.")
	runes := []rune(cleaned)
	if len(runes) > 60 {
		cleaned = strings.TrimRight(string(runes[:60]), "_.")
	}
	if cleaned == "" {
		return "saken_backup"
	}
	return cleaned
}

func buildLeftoverBackupPrefix(subject string) string {
	if strings.TrimSpace(subject) == "" {
		return "saken_leftovers"
	}
	sanitized := sanitizeBackupPrefix(subject)
	if sanitized == "saken_backup" {
		return "saken_leftovers"
	}
	runes := []rune(sanitized)
	if len(runes) > 48 {
		sanitized = strings.TrimRight(string(runes[:48]), "_.")
	}
	if sanitized == "" {
		return "saken_leftovers"
	}
	return sanitized + "_leftovers"
}

func exportRegistryBackup(prefix string, regPaths []string, backupDir string) (string, error) {
	return exportRegistryBackupWithValues(prefix, regPaths, nil, backupDir)
}

func exportRegistryBackupWithValues(prefix string, regPaths []string, valueTargets []regValueBackupTarget, backupDir string) (string, error) {
	if len(regPaths) == 0 && len(valueTargets) == 0 {
		return "", nil
	}
	if err := os.MkdirAll(backupDir, 0o755); err != nil {
		return "", fmt.Errorf("create backup directory: %w", err)
	}

	var buf strings.Builder
	buf.WriteString("Windows Registry Editor Version 5.00\r\n\r\n")

	exportedAny := false
	var failedTargets []string
	seen := make(map[string]struct{})
	for _, rawPath := range regPaths {
		norm := strings.ToLower(strings.TrimSpace(rawPath))
		if norm == "" {
			continue
		}
		if _, ok := seen[norm]; ok {
			continue
		}
		seen[norm] = struct{}{}

		rootKey, rootName, subKey, err := parseRegistryPath(rawPath)
		if err != nil {
			failedTargets = append(failedTargets, fmt.Sprintf("%s (%v)", rawPath, err))
			continue
		}
		k, err := registry.OpenKey(rootKey, subKey, registry.QUERY_VALUE|registry.ENUMERATE_SUB_KEYS)
		if err != nil {
			if !errors.Is(err, registry.ErrNotExist) {
				failedTargets = append(failedTargets, fmt.Sprintf("%s (%v)", rawPath, err))
			}
			continue
		}
		writeErr := writeRegKeyRecursive(&buf, k, rootName+`\`+subKey)
		_ = k.Close()
		if writeErr != nil {
			failedTargets = append(failedTargets, fmt.Sprintf("%s (%v)", rawPath, writeErr))
			continue
		}
		exportedAny = true
	}

	// Group individual value backups by registry key so shared keys (e.g. FirewallRules) write cleanly once.
	type keyValuesGroup struct {
		keyPath string
		names   []string
		seenVal map[string]struct{}
	}
	groups := make(map[string]*keyValuesGroup)
	var groupOrder []string
	for _, vt := range valueTargets {
		normKey := strings.ToLower(strings.TrimSpace(vt.KeyPath))
		if normKey == "" || strings.TrimSpace(vt.ValueName) == "" {
			continue
		}
		if _, fullKeyExported := seen[normKey]; fullKeyExported {
			continue
		}
		g, exists := groups[normKey]
		if !exists {
			g = &keyValuesGroup{
				keyPath: strings.TrimSpace(vt.KeyPath),
				seenVal: make(map[string]struct{}),
			}
			groups[normKey] = g
			groupOrder = append(groupOrder, normKey)
		}
		normVal := strings.ToLower(vt.ValueName)
		if _, dup := g.seenVal[normVal]; dup {
			continue
		}
		g.seenVal[normVal] = struct{}{}
		g.names = append(g.names, vt.ValueName)
	}

	for _, normKey := range groupOrder {
		g := groups[normKey]
		rootKey, rootName, subKey, err := parseRegistryPath(g.keyPath)
		if err != nil {
			failedTargets = append(failedTargets, fmt.Sprintf("%s (%v)", g.keyPath, err))
			continue
		}
		k, err := registry.OpenKey(rootKey, subKey, registry.QUERY_VALUE)
		if err != nil {
			if !errors.Is(err, registry.ErrNotExist) {
				failedTargets = append(failedTargets, fmt.Sprintf("%s (%v)", g.keyPath, err))
			}
			continue
		}
		var wroteHeader bool
		for _, valName := range g.names {
			if _, _, valErr := k.GetValue(valName, nil); valErr != nil && valErr != registry.ErrShortBuffer {
				if !errors.Is(valErr, registry.ErrNotExist) {
					failedTargets = append(failedTargets, fmt.Sprintf("%s[%s] (%v)", g.keyPath, valName, valErr))
				}
				continue
			}
			if !wroteHeader {
				buf.WriteString("[")
				buf.WriteString(rootName + `\` + subKey)
				buf.WriteString("]\r\n")
				wroteHeader = true
			}
			writeRegValue(&buf, k, valName)
			exportedAny = true
		}
		if wroteHeader {
			buf.WriteString("\r\n")
		}
		_ = k.Close()
	}

	if len(failedTargets) > 0 {
		return "", fmt.Errorf("failed to export %d registry backup target(s): %s", len(failedTargets), failedTargets[0])
	}
	if !exportedAny {
		return "", nil
	}

	baseName := fmt.Sprintf("%s_%s", sanitizeBackupPrefix(prefix), time.Now().Format("20060102_150405"))
	encoded := encodeUTF16LEWithBOM(buf.String())
	for attempt := 0; attempt < 1000; attempt++ {
		fileName := baseName + ".reg"
		if attempt > 0 {
			fileName = fmt.Sprintf("%s_%d.reg", baseName, attempt)
		}
		outPath := filepath.Join(backupDir, fileName)
		f, openErr := os.OpenFile(outPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if openErr != nil {
			if os.IsExist(openErr) {
				continue
			}
			return "", fmt.Errorf("write registry backup: %w", openErr)
		}
		_, writeErr := f.Write(encoded)
		syncErr := f.Sync()
		closeErr := f.Close()
		if writeErr != nil {
			_ = os.Remove(outPath)
			return "", fmt.Errorf("write registry backup: %w", writeErr)
		}
		if syncErr != nil {
			_ = os.Remove(outPath)
			return "", fmt.Errorf("sync registry backup: %w", syncErr)
		}
		if closeErr != nil {
			_ = os.Remove(outPath)
			return "", fmt.Errorf("close registry backup: %w", closeErr)
		}
		return outPath, nil
	}
	return "", errors.New("write registry backup: too many same-second filename collisions")
}

func encodeUTF16LEWithBOM(s string) []byte {
	u16 := utf16.Encode([]rune(s))
	out := make([]byte, 2+len(u16)*2)
	out[0] = 0xFF
	out[1] = 0xFE
	for i, v := range u16 {
		binary.LittleEndian.PutUint16(out[2+i*2:], v)
	}
	return out
}

func writeRegKeyRecursive(buf *strings.Builder, key registry.Key, fullKeyName string) error {
	buf.WriteString("[")
	buf.WriteString(fullKeyName)
	buf.WriteString("]\r\n")

	valueNames, err := key.ReadValueNames(0)
	if err != nil {
		return err
	}
	sort.Strings(valueNames)
	for _, name := range valueNames {
		writeRegValue(buf, key, name)
	}
	buf.WriteString("\r\n")

	subKeys, err := key.ReadSubKeyNames(0)
	if err != nil {
		return err
	}
	sort.Strings(subKeys)
	for _, sub := range subKeys {
		child, openErr := registry.OpenKey(key, sub, registry.QUERY_VALUE|registry.ENUMERATE_SUB_KEYS)
		if openErr != nil {
			if errors.Is(openErr, registry.ErrNotExist) {
				continue
			}
			return openErr
		}
		subErr := writeRegKeyRecursive(buf, child, fullKeyName+`\`+sub)
		_ = child.Close()
		if subErr != nil {
			return subErr
		}
	}
	return nil
}

func formatRegSZValue(s string) string {
	for _, r := range s {
		if r < 0x20 {
			u16 := append(utf16.Encode([]rune(s)), 0)
			raw := make([]byte, len(u16)*2)
			for i, v := range u16 {
				binary.LittleEndian.PutUint16(raw[i*2:], v)
			}
			return "hex(1):" + formatRegHexBytes(raw)
		}
	}
	return `"` + escapeRegString(s) + `"`
}

func writeRegValue(buf *strings.Builder, key registry.Key, name string) {
	n, valType, err := key.GetValue(name, nil)
	if err != nil && err != registry.ErrShortBuffer {
		return
	}
	raw := make([]byte, n)
	if n > 0 {
		if _, valType, err = key.GetValue(name, raw); err != nil {
			return
		}
	}

	if name == "" {
		buf.WriteString("@=")
	} else {
		buf.WriteString(`"`)
		buf.WriteString(escapeRegString(name))
		buf.WriteString(`"=`)
	}

	switch valType {
	case registry.SZ:
		s, _, strErr := key.GetStringValue(name)
		if strErr != nil {
			s = ""
		}
		buf.WriteString(formatRegSZValue(s))
	case registry.DWORD:
		if len(raw) >= 4 {
			val := binary.LittleEndian.Uint32(raw[:4])
			buf.WriteString(fmt.Sprintf("dword:%08x", val))
		} else {
			buf.WriteString("dword:00000000")
		}
	case registry.BINARY:
		buf.WriteString("hex:")
		buf.WriteString(formatRegHexBytes(raw))
	default:
		buf.WriteString(fmt.Sprintf("hex(%x):", valType))
		buf.WriteString(formatRegHexBytes(raw))
	}
	buf.WriteString("\r\n")
}

func escapeRegString(s string) string {
	var b bytes.Buffer
	for _, r := range s {
		switch r {
		case '\\', '"':
			b.WriteByte('\\')
			b.WriteRune(r)
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

func formatRegHexBytes(raw []byte) string {
	if len(raw) == 0 {
		return ""
	}
	parts := make([]string, len(raw))
	for i, b := range raw {
		parts[i] = fmt.Sprintf("%02x", b)
	}
	return strings.Join(parts, ",")
}
