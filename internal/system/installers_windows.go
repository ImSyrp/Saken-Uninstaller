//go:build windows

package system

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	minInstallerFileBytes  int64 = 512 * 1024
	minTempInstallerBytes  int64 = 2 * 1024 * 1024
	minInstallerAge              = 10 * time.Minute
	staleInstallerMinDays        = 30
	maxInstallerScanPerDir       = 4000
)

type installerScanRoot struct {
	source   string
	path     string
	maxDepth int
	minBytes int64
	minAge   time.Duration
}

type installerCandidate struct {
	root           installerScanRoot
	path           string
	fileName       string
	folder         string
	ext            string
	sizeBytes      int64
	modTime        time.Time
	ageDays        int
	productKey     string
	version        string
	hasCue         bool
	isPackageImage bool
}

var (
	installerVersionRe    = regexp.MustCompile(`(?i)^v?(\d+(?:\.\d+){1,3})$`)
	installerInlineVerRe  = regexp.MustCompile(`(?i)[-_.\s]v?(\d+(?:\.\d+){1,3})(?:[-_.\s]|$)`)
	installerCopySuffixRe = regexp.MustCompile(`\(\d+\)\s*$`)
)

var installerEligibleExts = map[string]bool{
	".exe":        true,
	".msi":        true,
	".msix":       true,
	".msixbundle": true,
	".appx":       true,
}

var installerStopTokens = map[string]struct{}{
	"setup": {}, "installer": {}, "install": {}, "uninstaller": {},
	"user": {}, "system": {}, "machine": {}, "full": {}, "offline": {},
	"standalone": {}, "latest": {}, "release": {}, "final": {}, "stable": {},
	"redist": {}, "bootstrapper": {}, "webinstaller": {}, "web": {},
	"downloader": {}, "download": {}, "update": {}, "updater": {}, "package": {},
	"x64": {}, "x86": {}, "x86_64": {}, "win64": {}, "win32": {}, "amd64": {},
	"arm64": {}, "64bit": {}, "32bit": {}, "64": {}, "32": {}, "win": {},
	"windows": {}, "en": {}, "us": {}, "en-us": {}, "es": {}, "multilang": {},
}

var installerCompoundSuffixes = []string{
	"webinstaller", "bootstrapper", "usersetup", "systemsetup",
	"downloader", "installer", "uninstaller", "updater", "install", "setup",
}

var installerProductAliases = map[string]string{
	"vscode":   "visual studio code",
	"npp":      "notepad++",
	"7z":       "7-zip",
	"7zip":     "7-zip",
	"chrome":   "google chrome",
	"edge":     "microsoft edge",
	"obs":      "obs studio",
	"vlc":      "vlc media player",
	"node":     "node js",
	"nodejs":   "node js",
	"git":      "git",
	"python":   "python",
	"steam":    "steam",
	"discord":  "discord",
	"spotify":  "spotify",
	"telegram": "telegram desktop",
	"postman":  "postman",
	"docker":   "docker desktop",
}

func defaultObsoleteInstallerRoots() []installerScanRoot {
	var raw []installerScanRoot
	if homeDir, err := os.UserHomeDir(); err == nil && strings.TrimSpace(homeDir) != "" {
		raw = append(raw,
			installerScanRoot{
				source:   "downloads",
				path:     filepath.Join(homeDir, "Downloads"),
				maxDepth: 2,
				minBytes: minInstallerFileBytes,
				minAge:   minInstallerAge,
			},
			installerScanRoot{
				source:   "desktop",
				path:     filepath.Join(homeDir, "Desktop"),
				maxDepth: 1,
				minBytes: minInstallerFileBytes,
				minAge:   minInstallerAge,
			},
			installerScanRoot{
				source:   "package_cache",
				path:     filepath.Join(homeDir, "scoop", "cache"),
				maxDepth: 2,
				minBytes: minInstallerFileBytes,
				minAge:   minInstallerAge,
			},
		)
	}
	if tempDir := strings.TrimSpace(os.TempDir()); tempDir != "" {
		raw = append(raw,
			installerScanRoot{
				source:   "package_cache",
				path:     filepath.Join(tempDir, "WinGet"),
				maxDepth: 2,
				minBytes: minInstallerFileBytes,
				minAge:   minInstallerAge,
			},
			installerScanRoot{
				source:   "temp",
				path:     tempDir,
				maxDepth: 2,
				minBytes: minTempInstallerBytes,
				minAge:   24 * time.Hour,
			},
		)
	}

	seen := make(map[string]struct{}, len(raw))
	out := make([]installerScanRoot, 0, len(raw))
	for _, r := range raw {
		cleaned := filepath.Clean(strings.TrimSpace(r.path))
		if cleaned == "" || isForbiddenInstallerPath(cleaned) || !dirExists(cleaned) {
			continue
		}
		key := strings.ToLower(cleaned)
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		r.path = cleaned
		out = append(out, r)
	}
	return out
}

func defaultObsoleteInstallerRootPaths() []string {
	roots := defaultObsoleteInstallerRoots()
	paths := make([]string, 0, len(roots))
	for _, r := range roots {
		paths = append(paths, r.path)
	}
	return paths
}

func isForbiddenInstallerPath(cleanPath string) bool {
	if isProtectedPath(cleanPath) || isForbiddenTrashTarget(cleanPath) {
		return true
	}
	lower := strings.ToLower(filepath.Clean(cleanPath))
	winDir := strings.ToLower(windowsRootDir())
	if strings.HasPrefix(lower, winDir+`\installer`) || strings.HasPrefix(lower, winDir+`\winsxs`) {
		return true
	}
	for _, envVar := range []string{"ProgramFiles", "ProgramFiles(x86)", "ProgramW6432"} {
		if val := strings.TrimSpace(os.Getenv(envVar)); val != "" {
			if isSameOrSubpath(val, cleanPath) {
				return true
			}
		}
	}
	return false
}

func scanObsoleteInstallers(ctx context.Context, apps []InstalledApp) ([]ObsoleteInstallerItem, error) {
	return scanObsoleteInstallersInDirs(ctx, defaultObsoleteInstallerRoots(), apps, time.Now())
}

func scanObsoleteInstallersInDirs(
	ctx context.Context,
	roots []installerScanRoot,
	apps []InstalledApp,
	now time.Time,
) ([]ObsoleteInstallerItem, error) {
	candidates := collectInstallerCandidates(ctx, roots, now)
	if ctx != nil && ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if len(candidates) == 0 {
		return []ObsoleteInstallerItem{}, nil
	}

	results := make([]ObsoleteInstallerItem, 0, len(candidates))
	consumed := make([]bool, len(candidates))

	// Pass 1: Flag older or duplicate installer versions in the same folder.
	type folderProductKey struct {
		folder string
		key    string
	}
	groups := make(map[folderProductKey][]int)
	for i, c := range candidates {
		if len(c.productKey) < 2 {
			continue
		}
		gk := folderProductKey{folder: strings.ToLower(c.folder), key: c.productKey}
		groups[gk] = append(groups[gk], i)
	}

	for _, idxs := range groups {
		if len(idxs) < 2 {
			continue
		}
		groupCue := false
		for _, idx := range idxs {
			if candidates[idx].hasCue || candidates[idx].isPackageImage {
				groupCue = true
				break
			}
			if _, matched := matchInstalledAppByKey(candidates[idx].productKey, apps); matched {
				groupCue = true
				break
			}
		}
		if !groupCue {
			continue
		}

		sort.SliceStable(idxs, func(a, b int) bool {
			ca, cb := candidates[idxs[a]], candidates[idxs[b]]
			if cmp := compareInstallerVersions(ca.version, cb.version); cmp != 0 {
				return cmp > 0
			}
			if !ca.modTime.Equal(cb.modTime) {
				return ca.modTime.After(cb.modTime)
			}
			return ca.fileName < cb.fileName
		})

		newest := candidates[idxs[0]]
		for _, idx := range idxs[1:] {
			c := candidates[idx]
			consumed[idx] = true
			results = append(results, buildObsoleteInstallerItem(
				c,
				"superseded",
				true,
				InstalledApp{},
				newest.fileName,
				fmt.Sprintf("Older or duplicate installer superseded by %s", newest.fileName),
			))
		}
	}

	// Pass 2 & 3: Match remaining installers against installed software or stale age.
	for i, c := range candidates {
		if consumed[i] {
			continue
		}
		if !c.hasCue && !c.isPackageImage {
			continue
		}
		if matchedApp, ok := matchInstalledAppByKey(c.productKey, apps); ok {
			reason := fmt.Sprintf("%s is already installed", matchedApp.Name)
			if strings.TrimSpace(matchedApp.Version) != "" {
				reason = fmt.Sprintf("%s (%s) is already installed", matchedApp.Name, matchedApp.Version)
			}
			results = append(results, buildObsoleteInstallerItem(c, "already_installed", true, matchedApp, "", reason))
			continue
		}
		if c.ageDays >= staleInstallerMinDays {
			results = append(results, buildObsoleteInstallerItem(
				c,
				"stale_installer",
				false,
				InstalledApp{},
				"",
				fmt.Sprintf("Unused setup package kept on disk for %d days", c.ageDays),
			))
		}
	}

	sort.Slice(results, func(i, j int) bool {
		if results[i].Recommended != results[j].Recommended {
			return results[i].Recommended
		}
		if results[i].SizeBytes != results[j].SizeBytes {
			return results[i].SizeBytes > results[j].SizeBytes
		}
		return strings.ToLower(results[i].FileName) < strings.ToLower(results[j].FileName)
	})

	return results, nil
}

func buildObsoleteInstallerItem(
	c installerCandidate,
	category string,
	recommended bool,
	matchedApp InstalledApp,
	supersededBy string,
	reason string,
) ObsoleteInstallerItem {
	sum := sha256.Sum256([]byte(strings.ToLower(c.path)))
	return ObsoleteInstallerItem{
		ID:                hex.EncodeToString(sum[:10]),
		Path:              c.path,
		FileName:          c.fileName,
		Folder:            c.folder,
		SourceLocation:    c.root.source,
		Extension:         c.ext,
		SizeBytes:         c.sizeBytes,
		ModifiedUnix:      c.modTime.Unix(),
		AgeDays:           c.ageDays,
		Category:          category,
		Recommended:       recommended,
		ProductKey:        c.productKey,
		DetectedVersion:   c.version,
		MatchedAppName:    strings.TrimSpace(matchedApp.Name),
		MatchedAppVersion: strings.TrimSpace(matchedApp.Version),
		SupersededBy:      supersededBy,
		Reason:            reason,
	}
}

func collectInstallerCandidates(ctx context.Context, roots []installerScanRoot, now time.Time) []installerCandidate {
	out := make([]installerCandidate, 0)
	seenPaths := make(map[string]struct{})

	for _, root := range roots {
		cleanRoot := filepath.Clean(strings.TrimSpace(root.path))
		if cleanRoot == "" || isForbiddenInstallerPath(cleanRoot) || !dirExists(cleanRoot) {
			continue
		}
		minBytes := root.minBytes
		if minBytes <= 0 {
			minBytes = minInstallerFileBytes
		}
		minAge := root.minAge
		if minAge <= 0 {
			minAge = minInstallerAge
		}

		type dirLevel struct {
			path  string
			depth int
		}
		queue := []dirLevel{{path: cleanRoot, depth: 0}}
		visited := 0

		for len(queue) > 0 && visited < maxInstallerScanPerDir {
			if ctx != nil && ctx.Err() != nil {
				return out
			}
			cur := queue[0]
			queue = queue[1:]

			entries, err := os.ReadDir(cur.path)
			if err != nil {
				continue
			}
			for _, entry := range entries {
				visited++
				if visited > maxInstallerScanPerDir {
					break
				}
				fullPath := filepath.Clean(filepath.Join(cur.path, entry.Name()))
				if isForbiddenInstallerPath(fullPath) {
					continue
				}
				if entry.IsDir() {
					if cur.depth < root.maxDepth {
						if lstat, lErr := os.Lstat(fullPath); lErr == nil && !isReparseOrSymlinkMode(lstat.Mode()) {
							queue = append(queue, dirLevel{path: fullPath, depth: cur.depth + 1})
						}
					}
					continue
				}

				ext := strings.ToLower(filepath.Ext(entry.Name()))
				if !installerEligibleExts[ext] {
					continue
				}
				lowerPath := strings.ToLower(fullPath)
				if _, dup := seenPaths[lowerPath]; dup {
					continue
				}

				info, lErr := os.Lstat(fullPath)
				if lErr != nil || isReparseOrSymlinkMode(info.Mode()) || !info.Mode().IsRegular() {
					continue
				}
				if info.Size() < minBytes || now.Sub(info.ModTime()) < minAge {
					continue
				}

				productKey, version, hasCue := parseInstallerIdentity(entry.Name())
				ageDays := int(now.Sub(info.ModTime()).Hours() / 24)
				if ageDays < 0 {
					ageDays = 0
				}

				seenPaths[lowerPath] = struct{}{}
				out = append(out, installerCandidate{
					root:           root,
					path:           fullPath,
					fileName:       entry.Name(),
					folder:         cur.path,
					ext:            ext,
					sizeBytes:      info.Size(),
					modTime:        info.ModTime(),
					ageDays:        ageDays,
					productKey:     productKey,
					version:        version,
					hasCue:         hasCue,
					isPackageImage: ext != ".exe",
				})
			}
		}
	}

	return out
}

func parseInstallerIdentity(fileName string) (productKey string, version string, hasInstallerCue bool) {
	ext := strings.ToLower(filepath.Ext(fileName))
	if ext != "" && ext != ".exe" {
		hasInstallerCue = true
	}
	base := strings.TrimSpace(strings.TrimSuffix(fileName, filepath.Ext(fileName)))
	if base == "" {
		return "", "", hasInstallerCue
	}

	if installerCopySuffixRe.MatchString(base) {
		hasInstallerCue = true
		base = strings.TrimSpace(installerCopySuffixRe.ReplaceAllString(base, ""))
	}

	if m := installerInlineVerRe.FindStringSubmatch(base); len(m) == 2 {
		version = m[1]
	}

	rawTokens := strings.FieldsFunc(base, func(r rune) bool {
		return r == '-' || r == '_' || r == ' '
	})

	var expanded []string
	for _, tok := range rawTokens {
		lower := strings.ToLower(strings.TrimSpace(tok))
		if lower == "" {
			continue
		}
		if m := installerVersionRe.FindStringSubmatch(lower); len(m) == 2 {
			if version == "" {
				version = m[1]
			}
			continue
		}
		for _, sub := range strings.Split(lower, ".") {
			sub = strings.TrimSpace(sub)
			if sub != "" {
				expanded = append(expanded, sub)
			}
		}
	}

	kept := make([]string, 0, len(expanded))
	for _, lower := range expanded {
		if m := installerVersionRe.FindStringSubmatch(lower); len(m) == 2 {
			if version == "" {
				version = m[1]
			}
			continue
		}

		// Handle compact versioned setup names like 7z2408 or python312.
		if strings.HasPrefix(lower, "7z") && len(lower) > 2 && isAllDigits(lower[2:]) {
			if version == "" {
				version = lower[2:]
			}
			lower = "7z"
		}

		if _, stop := installerStopTokens[lower]; stop {
			if isCueWord(lower) {
				hasInstallerCue = true
			}
			continue
		}

		for _, suffix := range installerCompoundSuffixes {
			if len(lower) > len(suffix)+1 && strings.HasSuffix(lower, suffix) {
				hasInstallerCue = true
				lower = strings.TrimRight(strings.TrimSuffix(lower, suffix), "-_")
				break
			}
		}

		if lower == "" {
			continue
		}
		if _, stop := installerStopTokens[lower]; stop {
			continue
		}
		kept = append(kept, lower)
	}

	rawKey := strings.Join(kept, " ")
	if alias, ok := installerProductAliases[rawKey]; ok {
		productKey = alias
	} else {
		productKey = rawKey
	}
	return productKey, version, hasInstallerCue
}

func isCueWord(tok string) bool {
	switch tok {
	case "setup", "installer", "install", "bootstrapper", "webinstaller", "downloader", "redist", "package":
		return true
	default:
		return false
	}
}

func isAllDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func compareInstallerVersions(a, b string) int {
	aParts := parseVersionSegments(a)
	bParts := parseVersionSegments(b)
	if len(aParts) == 0 && len(bParts) == 0 {
		return 0
	}
	if len(aParts) == 0 {
		return -1
	}
	if len(bParts) == 0 {
		return 1
	}
	maxLen := len(aParts)
	if len(bParts) > maxLen {
		maxLen = len(bParts)
	}
	for i := 0; i < maxLen; i++ {
		va, vb := 0, 0
		if i < len(aParts) {
			va = aParts[i]
		}
		if i < len(bParts) {
			vb = bParts[i]
		}
		if va < vb {
			return -1
		}
		if va > vb {
			return 1
		}
	}
	return 0
}

func parseVersionSegments(v string) []int {
	trimmed := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(v)), "v")
	if trimmed == "" {
		return nil
	}
	fields := strings.Split(trimmed, ".")
	out := make([]int, 0, len(fields))
	for _, f := range fields {
		n, err := strconv.Atoi(f)
		if err != nil {
			return nil
		}
		out = append(out, n)
	}
	return out
}

func normalizeAppTitleTokens(raw string) string {
	lower := strings.ToLower(strings.TrimSpace(raw))
	if lower == "" {
		return ""
	}
	tokens := strings.FieldsFunc(lower, func(r rune) bool {
		return (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '+' && r != '#'
	})
	return strings.Join(tokens, " ")
}

func matchInstalledAppByKey(productKey string, apps []InstalledApp) (InstalledApp, bool) {
	if strings.TrimSpace(productKey) == "" || len(apps) == 0 {
		return InstalledApp{}, false
	}
	isKnownAlias := false
	for _, alias := range installerProductAliases {
		if alias == productKey {
			isKnownAlias = true
			break
		}
	}
	if len(productKey) < 4 && !isKnownAlias {
		return InstalledApp{}, false
	}

	paddedKey := " " + productKey + " "
	var best InstalledApp
	found := false
	for _, app := range apps {
		normName := normalizeAppTitleTokens(app.Name)
		if normName == "" {
			continue
		}
		if app.IsSystemComponent && normName != productKey {
			continue
		}
		if normName == productKey || strings.Contains(" "+normName+" ", paddedKey) {
			if !found || (!app.IsSystemComponent && best.IsSystemComponent) {
				best = app
				found = true
				if normName == productKey && !app.IsSystemComponent {
					return best, true
				}
			}
		}
	}
	return best, found
}

func cleanObsoleteInstallersWithProgress(
	ctx context.Context,
	req ObsoleteInstallerCleanRequest,
	allowedRoots []string,
	onProgress func(JunkProgressEvent),
) (CleanResult, error) {
	result := CleanResult{Errors: make([]string, 0)}
	total := len(req.Paths)
	if total == 0 {
		return result, nil
	}

	emit := func(ev JunkProgressEvent) {
		if onProgress != nil {
			ev.Operation = "obsoleteInstallers"
			onProgress(ev)
		}
	}

	isUnderAllowedRoot := func(cleanPath string) bool {
		for _, root := range allowedRoots {
			if strings.TrimSpace(root) != "" && isSameOrSubpath(root, cleanPath) {
				return true
			}
		}
		return false
	}

	type validatedInstaller struct {
		idx         int
		raw         string
		cleanPath   string
		displayName string
		size        int64
	}

	valid := make([]validatedInstaller, 0, total)
	batchPaths := make([]string, 0, total)
	seen := make(map[string]struct{}, total)

	for idx, raw := range req.Paths {
		if ctx.Err() != nil {
			result.Cancelled = true
			emit(JunkProgressEvent{
				Stage:          "cancelled",
				Index:          idx,
				Total:          total,
				CompletedCount: idx,
				RemovedCount:   result.RemovedCount,
				SkippedCount:   result.SkippedCount,
				FailedCount:    result.FailedCount,
				FreedBytes:     result.FreedBytes,
			})
			return result, nil
		}

		trimmed := strings.TrimSpace(raw)
		displayName := filepath.Base(trimmed)
		if displayName == "" || displayName == "." {
			displayName = trimmed
		}
		cleanPath := filepath.Clean(trimmed)
		ext := strings.ToLower(filepath.Ext(cleanPath))

		var rejectErr string
		if trimmed == "" {
			rejectErr = "empty installer path"
		} else if !installerEligibleExts[ext] {
			rejectErr = fmt.Sprintf("refused non-installer extension: %s", cleanPath)
		} else if isForbiddenInstallerPath(cleanPath) || !isUnderAllowedRoot(cleanPath) {
			rejectErr = fmt.Sprintf("refused protected or external path: %s", cleanPath)
		}

		if rejectErr != "" {
			result.FailedCount++
			result.Errors = append(result.Errors, rejectErr)
			emit(JunkProgressEvent{
				Stage:          "category_done",
				CategoryID:     raw,
				CategoryName:   displayName,
				Index:          idx,
				Total:          total,
				CompletedCount: idx + 1,
				RemovedCount:   result.RemovedCount,
				SkippedCount:   result.SkippedCount,
				FailedCount:    result.FailedCount,
				FreedBytes:     result.FreedBytes,
				CategoryFailed: 1,
				Error:          rejectErr,
			})
			continue
		}

		lowerKey := strings.ToLower(cleanPath)
		if _, dup := seen[lowerKey]; dup {
			continue
		}
		seen[lowerKey] = struct{}{}

		info, statErr := os.Lstat(cleanPath)
		if statErr != nil {
			if isFileGoneErr(statErr) {
				result.SkippedCount++
			} else {
				result.FailedCount++
				msg := fmt.Sprintf("%s: %v", cleanPath, statErr)
				result.Errors = append(result.Errors, msg)
			}
			emit(JunkProgressEvent{
				Stage:          "category_done",
				CategoryID:     raw,
				CategoryName:   displayName,
				Index:          idx,
				Total:          total,
				CompletedCount: idx + 1,
				RemovedCount:   result.RemovedCount,
				SkippedCount:   result.SkippedCount,
				FailedCount:    result.FailedCount,
				FreedBytes:     result.FreedBytes,
			})
			continue
		}
		if isReparseOrSymlinkMode(info.Mode()) || !info.Mode().IsRegular() {
			result.FailedCount++
			msg := fmt.Sprintf("refused non-regular file: %s", cleanPath)
			result.Errors = append(result.Errors, msg)
			emit(JunkProgressEvent{
				Stage:          "category_done",
				CategoryID:     raw,
				CategoryName:   displayName,
				Index:          idx,
				Total:          total,
				CompletedCount: idx + 1,
				RemovedCount:   result.RemovedCount,
				SkippedCount:   result.SkippedCount,
				FailedCount:    result.FailedCount,
				FreedBytes:     result.FreedBytes,
				CategoryFailed: 1,
				Error:          msg,
			})
			continue
		}

		valid = append(valid, validatedInstaller{
			idx:         idx,
			raw:         raw,
			cleanPath:   cleanPath,
			displayName: displayName,
			size:        info.Size(),
		})
		batchPaths = append(batchPaths, cleanPath)
	}

	if len(valid) > 0 {
		emit(JunkProgressEvent{
			Stage:          "cleaning",
			CategoryID:     valid[0].raw,
			CategoryName:   valid[0].displayName,
			Index:          valid[0].idx,
			Total:          total,
			CompletedCount: valid[0].idx,
			RemovedCount:   result.RemovedCount,
			SkippedCount:   result.SkippedCount,
			FailedCount:    result.FailedCount,
			FreedBytes:     result.FreedBytes,
		})

		var delErrs map[string]error
		if !req.Permanent {
			delErrs = deletePathsToRecycleBinBatch(ctx, batchPaths, false)
		}

		for _, entry := range valid {
			var catRemoved, catSkipped, catFailed int
			var catFreed int64
			var catErr string
			var delErr error
			if req.Permanent {
				preInfo, lstatErr := os.Lstat(toExtendedWinPath(entry.cleanPath))
				if lstatErr != nil {
					delErr = lstatErr
				} else if isReparseOrSymlinkMode(preInfo.Mode()) || isPathReparsePoint(entry.cleanPath) || !preInfo.Mode().IsRegular() {
					delErr = fmt.Errorf("refusing symlink or non-regular file: %s", entry.cleanPath)
				} else {
					delErr = os.Remove(toExtendedWinPath(entry.cleanPath))
				}
			} else if delErrs != nil {
				delErr = delErrs[entry.cleanPath]
			}

			if delErr != nil {
				if isFileLockedOrAccessErr(delErr) {
					catSkipped = 1
					catErr = fmt.Sprintf("%s: file is locked or in use", entry.displayName)
				} else if !isFileGoneErr(delErr) {
					catFailed = 1
					catErr = fmt.Sprintf("%s: %v", entry.cleanPath, delErr)
					result.Errors = append(result.Errors, catErr)
				}
			} else {
				catRemoved = 1
				catFreed = entry.size
				result.RemovedItems = append(result.RemovedItems, HistoryRemovedItem{
					Kind:      "installer",
					Path:      entry.cleanPath,
					Label:     entry.displayName,
					SizeBytes: entry.size,
				})
			}

			result.RemovedCount += catRemoved
			result.SkippedCount += catSkipped
			result.FailedCount += catFailed
			result.FreedBytes += catFreed

			emit(JunkProgressEvent{
				Stage:              "category_done",
				CategoryID:         entry.raw,
				CategoryName:       entry.displayName,
				Index:              entry.idx,
				Total:              total,
				CompletedCount:     entry.idx + 1,
				RemovedCount:       result.RemovedCount,
				SkippedCount:       result.SkippedCount,
				FailedCount:        result.FailedCount,
				FreedBytes:         result.FreedBytes,
				CategoryRemoved:    catRemoved,
				CategorySkipped:    catSkipped,
				CategoryFailed:     catFailed,
				CategoryFreedBytes: catFreed,
				Error:              catErr,
			})
		}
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
