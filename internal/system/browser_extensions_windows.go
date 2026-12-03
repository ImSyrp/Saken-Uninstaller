//go:build windows

package system

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
)

var highRiskExtPermissions = map[string]struct{}{
	"<all_urls>":         {},
	"*://*/*":            {},
	"http://*/*":         {},
	"https://*/*":        {},
	"debugger":           {},
	"nativemessaging":    {},
	"proxy":              {},
	"webrequestblocking": {},
	"cookies":            {},
	"clipboardread":      {},
}

type chromiumExtPrefMeta struct {
	state    int
	hasState bool
	location int
}

type chromiumManifestJSON struct {
	Name            string            `json:"name"`
	Version         string            `json:"version"`
	Description     string            `json:"description"`
	DefaultLocale   string            `json:"default_locale"`
	Icons           map[string]string `json:"icons"`
	Permissions     []json.RawMessage `json:"permissions"`
	HostPermissions []string          `json:"host_permissions"`
}

type geckoExtensionsJSON struct {
	Addons []struct {
		ID            string `json:"id"`
		Type          string `json:"type"`
		Version       string `json:"version"`
		Active        bool   `json:"active"`
		Location      string `json:"location"`
		Path          string `json:"path"`
		DefaultLocale struct {
			Name        string `json:"name"`
			Description string `json:"description"`
		} `json:"defaultLocale"`
		UserPermissions struct {
			Permissions []string `json:"permissions"`
			Origins     []string `json:"origins"`
		} `json:"userPermissions"`
	} `json:"addons"`
}

func listBrowserExtensions(ctx context.Context) ([]BrowserExtension, error) {
	return listBrowserExtensionsForCatalog(ctx, hostBrowserCatalog(), runningProcessNames())
}

func listBrowserExtensionsForCatalog(ctx context.Context, browsers []browserDef, running map[string]bool) ([]BrowserExtension, error) {
	var collected []BrowserExtension

	for _, b := range browsers {
		if ctx != nil && ctx.Err() != nil {
			return nil, ctx.Err()
		}
		userDir := strings.TrimSpace(b.userDataDir)
		if !dirExists(userDir) {
			continue
		}
		isRunning := b.exeName != "" && running[strings.ToLower(b.exeName)]
		browserIcon := resolveBrowserIconURI(b)

		switch b.engine {
		case engineChromium:
			profileDirs := resolveChromiumProfileDirs(userDir, b.singleProfile)
			for _, profileDir := range profileDirs {
				if ctx != nil && ctx.Err() != nil {
					return nil, ctx.Err()
				}
				collected = append(collected, scanChromiumProfileExtensions(ctx, b, browserIcon, isRunning, profileDir)...)
			}
		case engineGecko:
			profileDirs := listMatchingSubdirs(userDir, func(string) bool { return true })
			for _, profileDir := range profileDirs {
				if ctx != nil && ctx.Err() != nil {
					return nil, ctx.Err()
				}
				collected = append(collected, scanGeckoProfileExtensions(b, browserIcon, isRunning, profileDir)...)
			}
		}
	}

	if len(collected) > 0 {
		workers := runtime.NumCPU()
		if workers < 4 {
			workers = 4
		}
		if workers > 8 {
			workers = 8
		}
		sizes := runIndexedWorkers(ctx, workers, len(collected), func(idx int) int64 {
			ext := collected[idx]
			if ext.InstallPath == "" {
				return 0
			}
			if ext.Engine == string(engineGecko) && strings.HasSuffix(strings.ToLower(ext.InstallPath), ".xpi") {
				if info, err := os.Stat(ext.InstallPath); err == nil && !info.IsDir() {
					return info.Size()
				}
				return 0
			}
			return computeDirSize(ctx, ext.InstallPath, 4000)
		})
		for idx, sz := range sizes {
			collected[idx].SizeBytes = sz
		}
	}

	sort.Slice(collected, func(i, j int) bool {
		if collected[i].BrowserName != collected[j].BrowserName {
			return collected[i].BrowserName < collected[j].BrowserName
		}
		if collected[i].HighPrivilege != collected[j].HighPrivilege {
			return collected[i].HighPrivilege
		}
		ni := strings.ToLower(collected[i].Name)
		nj := strings.ToLower(collected[j].Name)
		if ni != nj {
			return ni < nj
		}
		return collected[i].ID < collected[j].ID
	})

	if collected == nil {
		collected = []BrowserExtension{}
	}
	return collected, nil
}

func resolveChromiumProfileDirs(userDir string, singleProfile bool) []string {
	if singleProfile {
		if dirExists(userDir) {
			return []string{userDir}
		}
		return nil
	}
	return listMatchingSubdirs(userDir, func(name string) bool {
		return name == "Default" || strings.HasPrefix(name, "Profile ")
	})
}

func readChromiumProfileExtPrefs(profileDir string) map[string]chromiumExtPrefMeta {
	out := make(map[string]chromiumExtPrefMeta)
	for _, fileName := range []string{"Preferences", "Secure Preferences"} {
		raw, err := os.ReadFile(filepath.Join(profileDir, fileName))
		if err != nil {
			continue
		}
		var doc struct {
			Extensions struct {
				Settings map[string]struct {
					State    *int `json:"state"`
					Location int  `json:"location"`
				} `json:"settings"`
			} `json:"extensions"`
		}
		if err := json.Unmarshal(raw, &doc); err != nil {
			continue
		}
		for extID, meta := range doc.Extensions.Settings {
			normID := strings.ToLower(strings.TrimSpace(extID))
			if normID == "" {
				continue
			}
			prev := out[normID]
			if meta.State != nil {
				prev.state = *meta.State
				prev.hasState = true
			}
			if meta.Location != 0 {
				prev.location = meta.Location
			}
			out[normID] = prev
		}
	}
	return out
}

func classifyChromiumExtSource(location int) (source string, removable bool) {
	switch location {
	case 2, 8, 9:
		return "policy", false
	case 4, 5:
		return "sideload", true
	default:
		return "store", true
	}
}

func scanChromiumProfileExtensions(ctx context.Context, b browserDef, browserIcon string, isRunning bool, profileDir string) []BrowserExtension {
	extRoot := filepath.Join(profileDir, "Extensions")
	entries, err := os.ReadDir(extRoot)
	if err != nil {
		return nil
	}

	prefs := readChromiumProfileExtPrefs(profileDir)
	profileName := filepath.Base(filepath.Clean(profileDir))
	if b.singleProfile {
		profileName = "Default"
	}

	var out []BrowserExtension
	for _, entry := range entries {
		if ctx != nil && ctx.Err() != nil {
			break
		}
		if !entry.IsDir() || isReparseOrSymlinkMode(entry.Type()) {
			continue
		}
		extID := entry.Name()
		if strings.EqualFold(extID, "Temp") {
			continue
		}
		extDir := filepath.Join(extRoot, extID)
		versionDir, folderVer := pickLatestChromiumExtVersionDir(extDir)
		if versionDir == "" {
			continue
		}

		manifestRaw, err := os.ReadFile(filepath.Join(versionDir, "manifest.json"))
		if err != nil {
			continue
		}
		var manifest chromiumManifestJSON
		if err := json.Unmarshal(manifestRaw, &manifest); err != nil {
			continue
		}

		locales := loadChromiumLocaleMessages(versionDir, manifest.DefaultLocale)
		name := strings.TrimSpace(resolveChromeMSG(manifest.Name, locales))
		if name == "" || strings.HasPrefix(name, "__MSG_") {
			name = extID
		}
		desc := strings.TrimSpace(resolveChromeMSG(manifest.Description, locales))
		if strings.HasPrefix(desc, "__MSG_") {
			desc = ""
		}
		version := strings.TrimSpace(manifest.Version)
		if version == "" {
			version = folderVer
		}

		iconURI := resolveChromiumExtIconURI(versionDir, manifest.Icons)
		perms, highPriv := collectChromiumPermissions(manifest.Permissions, manifest.HostPermissions)

		prefMeta := prefs[strings.ToLower(extID)]
		enabled := true
		if prefMeta.hasState {
			enabled = prefMeta.state == 1
		}
		source, removable := classifyChromiumExtSource(prefMeta.location)
		if isProtectedPath(extDir) {
			removable = false
		}

		out = append(out, BrowserExtension{
			ID:             fmt.Sprintf("%s|%s|%s", b.id, strings.ToLower(profileName), extID),
			ExtensionID:    extID,
			Name:           name,
			Version:        version,
			Description:    desc,
			BrowserID:      b.id,
			BrowserName:    b.name,
			BrowserExe:     b.exeName,
			BrowserIcon:    browserIcon,
			BrowserRunning: isRunning,
			Engine:         string(b.engine),
			ProfileName:    profileName,
			ProfilePath:    profileDir,
			InstallPath:    extDir,
			IconDataURI:    iconURI,
			Enabled:        enabled,
			Source:         source,
			Removable:      removable,
			Permissions:    perms,
			HighPrivilege:  highPriv,
		})
	}
	return out
}

func pickLatestChromiumExtVersionDir(extDir string) (string, string) {
	entries, err := os.ReadDir(extDir)
	if err != nil {
		return "", ""
	}
	var dirs []string
	for _, e := range entries {
		if e.IsDir() {
			dirs = append(dirs, e.Name())
		}
	}
	if len(dirs) == 0 {
		return "", ""
	}
	sort.Slice(dirs, func(i, j int) bool {
		return compareNumericVersionDesc(dirs[i], dirs[j])
	})
	for _, ver := range dirs {
		cand := filepath.Join(extDir, ver)
		if fileExists(filepath.Join(cand, "manifest.json")) {
			return cand, ver
		}
	}
	return "", ""
}

func compareNumericVersionDesc(a, b string) bool {
	pa := strings.Split(strings.Split(a, "_")[0], ".")
	pb := strings.Split(strings.Split(b, "_")[0], ".")
	maxLen := len(pa)
	if len(pb) > maxLen {
		maxLen = len(pb)
	}
	for i := 0; i < maxLen; i++ {
		var va, vb int
		if i < len(pa) {
			va, _ = strconv.Atoi(pa[i])
		}
		if i < len(pb) {
			vb, _ = strconv.Atoi(pb[i])
		}
		if va != vb {
			return va > vb
		}
	}
	return a > b
}

func isRegularOrDirNoReparse(target string) bool {
	clean := filepath.Clean(stripExtendedWinPrefix(strings.TrimSpace(target)))
	if clean == "" || hasUnsafePathChars(clean) || isUNCPath(clean) {
		return false
	}
	info, err := os.Lstat(toExtendedWinPath(clean))
	if err != nil {
		return false
	}
	return !isReparseOrSymlinkMode(info.Mode()) && !isPathReparsePoint(clean)
}

func loadChromiumLocaleMessages(versionDir, defaultLocale string) map[string]string {
	var candidates []string
	if dl := strings.TrimSpace(defaultLocale); dl != "" && isSafeSinglePathSegment(dl) {
		candidates = append(candidates, dl)
	}
	candidates = append(candidates, "en", "en_US", "es")

	localesRoot := filepath.Join(versionDir, "_locales")
	for _, loc := range candidates {
		if !isSafeSinglePathSegment(loc) {
			continue
		}
		msgPath := filepath.Join(localesRoot, loc, "messages.json")
		if !isStrictSubpath(localesRoot, msgPath) {
			continue
		}
		info, statErr := os.Lstat(toExtendedWinPath(msgPath))
		if statErr != nil || info.IsDir() || !info.Mode().IsRegular() || isReparseOrSymlinkMode(info.Mode()) || isPathReparsePoint(msgPath) {
			continue
		}
		raw, err := os.ReadFile(msgPath)
		if err != nil {
			continue
		}
		var parsed map[string]struct {
			Message string `json:"message"`
		}
		if err := json.Unmarshal(raw, &parsed); err != nil {
			continue
		}
		out := make(map[string]string, len(parsed))
		for k, v := range parsed {
			out[strings.ToLower(k)] = v.Message
		}
		return out
	}
	return nil
}

func resolveChromeMSG(val string, locales map[string]string) string {
	trimmed := strings.TrimSpace(val)
	if len(trimmed) > 8 && strings.HasPrefix(trimmed, "__MSG_") && strings.HasSuffix(trimmed, "__") {
		key := strings.ToLower(trimmed[6 : len(trimmed)-2])
		if msg, ok := locales[key]; ok && strings.TrimSpace(msg) != "" {
			return msg
		}
	}
	return trimmed
}

func resolveChromiumExtIconURI(versionDir string, icons map[string]string) string {
	for _, sizeKey := range []string{"128", "96", "64", "48", "32", "16"} {
		rel := strings.TrimSpace(icons[sizeKey])
		if rel == "" {
			continue
		}
		abs := filepath.Clean(filepath.Join(versionDir, filepath.FromSlash(rel)))
		if !isSameOrSubpath(versionDir, abs) {
			continue
		}
		if strings.EqualFold(filepath.Ext(abs), ".png") && fileExists(abs) {
			return registerIconFileRef(abs)
		}
	}
	return ""
}

func collectChromiumPermissions(rawPerms []json.RawMessage, hostPerms []string) ([]string, bool) {
	seen := make(map[string]struct{})
	perms := make([]string, 0, len(rawPerms)+len(hostPerms))
	high := false

	addPerm := func(p string) {
		trimmed := strings.TrimSpace(p)
		if trimmed == "" {
			return
		}
		lower := strings.ToLower(trimmed)
		if _, ok := highRiskExtPermissions[lower]; ok {
			high = true
		}
		if _, dup := seen[lower]; dup {
			return
		}
		seen[lower] = struct{}{}
		perms = append(perms, trimmed)
	}

	for _, raw := range rawPerms {
		var s string
		if json.Unmarshal(raw, &s) == nil {
			addPerm(s)
		}
	}
	for _, h := range hostPerms {
		addPerm(h)
	}
	return perms, high
}

func scanGeckoProfileExtensions(b browserDef, browserIcon string, isRunning bool, profileDir string) []BrowserExtension {
	raw, err := os.ReadFile(filepath.Join(profileDir, "extensions.json"))
	if err != nil {
		return nil
	}
	var doc geckoExtensionsJSON
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil
	}

	profileName := filepath.Base(filepath.Clean(profileDir))
	extensionsRoot := filepath.Join(profileDir, "extensions")
	var out []BrowserExtension

	for _, addon := range doc.Addons {
		if addon.Type != "extension" {
			continue
		}
		if addon.Location == "app-builtin" || addon.Location == "app-system-defaults" {
			continue
		}
		extID := strings.TrimSpace(addon.ID)
		if !isSafeSinglePathSegment(extID) {
			continue
		}
		name := strings.TrimSpace(addon.DefaultLocale.Name)
		if name == "" {
			name = extID
		}
		installPath := strings.TrimSpace(addon.Path)
		removable := installPath != "" &&
			!isUNCPath(installPath) &&
			isStrictSubpath(extensionsRoot, installPath) &&
			!isProtectedPath(installPath) &&
			isRegularOrDirNoReparse(installPath)

		var perms []string
		high := false
		seen := make(map[string]struct{})
		for _, p := range append(append([]string{}, addon.UserPermissions.Permissions...), addon.UserPermissions.Origins...) {
			trimmed := strings.TrimSpace(p)
			if trimmed == "" {
				continue
			}
			lower := strings.ToLower(trimmed)
			if _, ok := highRiskExtPermissions[lower]; ok {
				high = true
			}
			if _, dup := seen[lower]; !dup {
				seen[lower] = struct{}{}
				perms = append(perms, trimmed)
			}
		}

		source := "store"
		if addon.Location != "app-profile" && addon.Location != "" {
			source = "sideload"
		}

		out = append(out, BrowserExtension{
			ID:             fmt.Sprintf("%s|%s|%s", b.id, strings.ToLower(profileName), extID),
			ExtensionID:    extID,
			Name:           name,
			Version:        strings.TrimSpace(addon.Version),
			Description:    strings.TrimSpace(addon.DefaultLocale.Description),
			BrowserID:      b.id,
			BrowserName:    b.name,
			BrowserExe:     b.exeName,
			BrowserIcon:    browserIcon,
			BrowserRunning: isRunning,
			Engine:         string(b.engine),
			ProfileName:    profileName,
			ProfilePath:    profileDir,
			InstallPath:    installPath,
			Enabled:        addon.Active,
			Source:         source,
			Removable:      removable,
			Permissions:    perms,
			HighPrivilege:  high,
		})
	}
	return out
}

func removeBrowserExtensionsWithProgress(
	ctx context.Context,
	req BrowserExtensionRemoveRequest,
	settings AppSettings,
	onProgress func(JunkProgressEvent),
) (CleanResult, error) {
	return removeBrowserExtensionsForCatalog(ctx, req, hostBrowserCatalog(), settings, onProgress)
}

func removeBrowserExtensionsForCatalog(
	ctx context.Context,
	req BrowserExtensionRemoveRequest,
	browsers []browserDef,
	settings AppSettings,
	onProgress func(JunkProgressEvent),
) (CleanResult, error) {
	result := CleanResult{Errors: make([]string, 0)}
	if len(req.ExtensionIDs) == 0 {
		return result, nil
	}

	// Re-scan host catalog so deletion targets are strictly server-validated.
	inventory, err := listBrowserExtensionsForCatalog(ctx, browsers, runningProcessNames())
	if err != nil {
		return result, err
	}
	byID := make(map[string]BrowserExtension, len(inventory))
	for _, ext := range inventory {
		byID[ext.ID] = ext
	}

	var targets []BrowserExtension
	seen := make(map[string]struct{}, len(req.ExtensionIDs))
	for _, id := range req.ExtensionIDs {
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		if ext, ok := byID[id]; ok {
			targets = append(targets, ext)
		}
	}

	if len(targets) == 0 {
		return result, nil
	}

	for _, exe := range req.CloseBrowserExes {
		if ctx.Err() != nil {
			break
		}
		if strings.TrimSpace(exe) != "" {
			_ = closeBrowserProcess(ctx, exe)
		}
	}

	emit := func(ev JunkProgressEvent) {
		if onProgress != nil {
			ev.Operation = "browserExtensions"
			onProgress(ev)
		}
	}

	total := len(targets)
	prefRemovedChromium := make(map[string][]string)
	prefRemovedGecko := make(map[string][]string)
	var prefMu sync.Mutex

	for idx, ext := range targets {
		if ctx.Err() != nil {
			result.Cancelled = true
			emit(JunkProgressEvent{
				Stage:          "cancelled",
				CategoryID:     ext.ID,
				CategoryName:   ext.Name,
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
			CategoryID:     ext.ID,
			CategoryName:   ext.Name,
			Index:          idx,
			Total:          total,
			CompletedCount: idx,
			RemovedCount:   result.RemovedCount,
			SkippedCount:   result.SkippedCount,
			FailedCount:    result.FailedCount,
			FreedBytes:     result.FreedBytes,
		})

		if !ext.Removable {
			result.SkippedCount++
			result.Errors = append(result.Errors, fmt.Sprintf("%s: policy-managed or protected extension skipped", ext.Name))
			emit(JunkProgressEvent{
				Stage:          "category_done",
				CategoryID:     ext.ID,
				CategoryName:   ext.Name,
				Index:          idx,
				Total:          total,
				CompletedCount: idx + 1,
				RemovedCount:   result.RemovedCount,
				SkippedCount:   result.SkippedCount,
				FailedCount:    result.FailedCount,
				FreedBytes:     result.FreedBytes,
				CategorySkipped: 1,
			})
			continue
		}

		var candidatePaths []string
		safeExtID := isSafeSinglePathSegment(ext.ExtensionID)
		if strings.TrimSpace(ext.InstallPath) != "" {
			candidatePaths = append(candidatePaths, ext.InstallPath)
		}
		if safeExtID {
			if ext.Engine == string(engineChromium) {
				candidatePaths = append(candidatePaths,
					filepath.Join(ext.ProfilePath, "Local Extension Settings", ext.ExtensionID),
					filepath.Join(ext.ProfilePath, "Sync Extension Settings", ext.ExtensionID),
				)
			} else {
				candidatePaths = append(candidatePaths,
					filepath.Join(ext.ProfilePath, "browser-extension-data", ext.ExtensionID),
				)
			}
		}

		var extRemoved, extFailed int
		var extFreed int64
		for _, targetPath := range candidatePaths {
			trimmed := strings.TrimSpace(targetPath)
			if trimmed == "" || hasUnsafePathChars(trimmed) || isUNCPath(trimmed) {
				continue
			}
			cleaned := filepath.Clean(stripExtendedWinPrefix(trimmed))
			if cleaned == "" || !isStrictSubpath(ext.ProfilePath, cleaned) || isProtectedPath(cleaned) {
				continue
			}
			info, statErr := os.Lstat(toExtendedWinPath(cleaned))
			if statErr != nil {
				continue
			}
			if isReparseOrSymlinkMode(info.Mode()) || isPathReparsePoint(cleaned) {
				extFailed++
				result.Errors = append(result.Errors, fmt.Sprintf("%s (%s): refused symlink or reparse point", ext.Name, filepath.Base(cleaned)))
				continue
			}
			itemBytes := info.Size()
			if info.IsDir() {
				itemBytes = computeDirSize(ctx, cleaned, 4000)
			}
			var delErr error
			if settings.JunkDeleteToBin {
				delErr = deletePathToRecycleBin(cleaned)
			} else {
				delErr = removePathNoFollowReparse(cleaned)
			}
			if delErr != nil {
				extFailed++
				result.Errors = append(result.Errors, fmt.Sprintf("%s (%s): %v", ext.Name, filepath.Base(cleaned), delErr))
			} else {
				extRemoved++
				extFreed += itemBytes
			}
		}

		if extRemoved > 0 && extFailed == 0 {
			prefMu.Lock()
			if ext.Engine == string(engineChromium) {
				prefRemovedChromium[ext.ProfilePath] = append(prefRemovedChromium[ext.ProfilePath], ext.ExtensionID)
			} else {
				prefRemovedGecko[ext.ProfilePath] = append(prefRemovedGecko[ext.ProfilePath], ext.ExtensionID)
			}
			prefMu.Unlock()
		}

		result.RemovedCount += extRemoved
		result.FailedCount += extFailed
		result.FreedBytes += extFreed
		if extRemoved > 0 {
			extLabel := strings.TrimSpace(ext.Name)
			if bName := strings.TrimSpace(ext.BrowserName); bName != "" {
				extLabel = fmt.Sprintf("%s (%s)", extLabel, bName)
			}
			result.RemovedItems = append(result.RemovedItems, HistoryRemovedItem{
				Kind:      "extension",
				Path:      ext.ExtensionID,
				Label:     extLabel,
				SizeBytes: extFreed,
			})
		}

		emit(JunkProgressEvent{
			Stage:              "category_done",
			CategoryID:         ext.ID,
			CategoryName:       ext.Name,
			Index:              idx,
			Total:              total,
			CompletedCount:     idx + 1,
			RemovedCount:       result.RemovedCount,
			SkippedCount:       result.SkippedCount,
			FailedCount:        result.FailedCount,
			FreedBytes:         result.FreedBytes,
			CategoryRemoved:    extRemoved,
			CategoryFailed:     extFailed,
			CategoryFreedBytes: extFreed,
		})
	}

	for profileDir, extIDs := range prefRemovedChromium {
		_ = pruneChromiumPreferencesExtensions(profileDir, extIDs)
	}
	for profileDir, extIDs := range prefRemovedGecko {
		_ = pruneGeckoExtensionsJSON(profileDir, extIDs)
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

func pruneChromiumPreferencesExtensions(profileDir string, extIDs []string) error {
	if len(extIDs) == 0 {
		return nil
	}
	prefPath := filepath.Join(profileDir, "Preferences")
	raw, err := os.ReadFile(prefPath)
	if err != nil {
		return err
	}

	var root map[string]json.RawMessage
	if err := json.Unmarshal(raw, &root); err != nil {
		return err
	}
	rawExt, ok := root["extensions"]
	if !ok {
		return nil
	}
	var extSection map[string]json.RawMessage
	if err := json.Unmarshal(rawExt, &extSection); err != nil {
		return err
	}
	rawSettings, ok := extSection["settings"]
	if !ok {
		return nil
	}
	var settingsMap map[string]json.RawMessage
	if err := json.Unmarshal(rawSettings, &settingsMap); err != nil {
		return err
	}

	changed := false
	for _, id := range extIDs {
		for existingKey := range settingsMap {
			if strings.EqualFold(existingKey, id) {
				delete(settingsMap, existingKey)
				changed = true
			}
		}
	}
	if !changed {
		return nil
	}

	updatedSettings, err := json.Marshal(settingsMap)
	if err != nil {
		return err
	}
	extSection["settings"] = updatedSettings
	updatedExt, err := json.Marshal(extSection)
	if err != nil {
		return err
	}
	root["extensions"] = updatedExt

	outBytes, err := json.Marshal(root)
	if err != nil {
		return err
	}
	return WriteFileAtomic(prefPath, outBytes, 0o600)
}

func pruneGeckoExtensionsJSON(profileDir string, extIDs []string) error {
	if len(extIDs) == 0 {
		return nil
	}
	jsonPath := filepath.Join(profileDir, "extensions.json")
	raw, err := os.ReadFile(jsonPath)
	if err != nil {
		return err
	}
	var root map[string]json.RawMessage
	if err := json.Unmarshal(raw, &root); err != nil {
		return err
	}
	rawAddons, ok := root["addons"]
	if !ok {
		return nil
	}
	var addons []json.RawMessage
	if err := json.Unmarshal(rawAddons, &addons); err != nil {
		return err
	}

	removeSet := make(map[string]struct{}, len(extIDs))
	for _, id := range extIDs {
		removeSet[strings.ToLower(strings.TrimSpace(id))] = struct{}{}
	}

	kept := make([]json.RawMessage, 0, len(addons))
	changed := false
	for _, itemRaw := range addons {
		var hdr struct {
			ID string `json:"id"`
		}
		if json.Unmarshal(itemRaw, &hdr) == nil {
			if _, drop := removeSet[strings.ToLower(strings.TrimSpace(hdr.ID))]; drop {
				changed = true
				continue
			}
		}
		kept = append(kept, itemRaw)
	}
	if !changed {
		return nil
	}

	updatedAddons, err := json.Marshal(kept)
	if err != nil {
		return err
	}
	root["addons"] = updatedAddons
	outBytes, err := json.Marshal(root)
	if err != nil {
		return err
	}
	return WriteFileAtomic(jsonPath, outBytes, 0o600)
}
