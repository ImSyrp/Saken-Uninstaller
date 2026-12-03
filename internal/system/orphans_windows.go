//go:build windows

package system

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

var whitelistMu sync.Mutex

const (
	orphanMaxFilesPerFolder       = 5000
	orphanSafeAgeDays             = 90
	orphanInspectMaxReturnedFiles = 60
)

type orphanWhitelistFile struct {
	IgnoredFolders        []string `json:"ignoredFolders"`
	WhitelistedStartupIDs []string `json:"whitelistedStartupIds,omitempty"`
}

type orphanFolderStats struct {
	sizeBytes         int64
	fileCount         int
	hasBins           bool
	onlySafeLeftovers bool
	lastModified      time.Time
}

var orphanVendorWhitelist = map[string]struct{}{
	"microsoft": {}, "microsoft.net": {}, "windows": {}, "windowsapps": {},
	"windows defender": {}, "windows defender advanced threat protection": {},
	"windows mail": {}, "windows media player": {}, "windows nt": {},
	"windows photo viewer": {}, "windows portable devices": {}, "windows security": {},
	"windows sidebar": {}, "windows powershell": {}, "windowspowershell": {},
	"common files": {}, "internet explorer": {}, "msbuild": {}, "reference assemblies": {},
	"package cache": {}, "packages": {}, "temp": {}, "tmp": {},
	"uninstall information": {}, "modifiablewindowsapps": {},
	"intel": {}, "nvidia": {}, "nvidia corporation": {}, "amd": {}, "ati technologies": {},
	"realtek": {}, "qualcomm": {}, "broadcom": {}, "synaptics": {},
	"google": {}, "mozilla": {}, "bravesoftware": {}, "opera software": {}, "vivaldi": {},
	"steam": {}, "epic games": {}, "riot games": {}, "battle.net": {}, "blizzard": {},
	"ubisoft": {}, "electronic arts": {}, "ea games": {}, "rockstar games": {}, "oculus": {},
	"discord": {}, "docker": {}, "git": {}, "go": {}, "nodejs": {}, "python": {},
	"java": {}, "oracle": {}, "eclipse": {}, "jetbrains": {}, "xampp": {},
	"adobe": {}, "autodesk": {}, "corel": {},
	"saken": {}, "saken uninstaller": {}, "sakenuninstaller": {}, "7-zip": {}, "winrar": {}, "videolan": {}, "obs-studio": {},
	"squirreltemp": {}, "elevateddiagnostics": {}, "crashdumps": {}, "d3dscache": {},
	"publishers": {}, "peerdistrep": {}, "connecteddevicesplatform": {}, "comms": {},
	"themes": {}, "iconcache": {}, "speech": {}, "dbg": {}, "low": {}, "cache": {},
	"fontconfig": {}, "gtk": {},
	"programs": {}, "larian studios": {}, "fromsoftware": {}, "cd projekt red": {},
	"capcom": {}, "square enix": {}, "bandai namco": {}, "sega": {}, "bethesda": {},
	"activision": {}, "valve": {}, "unity": {}, "unity3d": {}, "unrealengine": {},
}

// Developer CLI tools & package manager caches mapped to their system PATH executables.
// Excluded when active in PATH; otherwise forced into RiskReview so they are never marked Safe to remove.
var orphanDevToolExecutables = map[string][]string{
	"npm":           {"npm", "node"},
	"npm-cache":     {"npm", "node"},
	"node-gyp":      {"node-gyp", "node"},
	"pnpm":          {"pnpm"},
	"pnpm-cache":    {"pnpm"},
	"yarn":          {"yarn"},
	"composer":      {"composer", "php"},
	"composersetup": {"composer", "php"},
	"pip":           {"pip", "python"},
	"intelephense":  {"intelephense", "node"},
	"chocolatey":    {"choco"},
	"scoop":         {"scoop"},
	"dotnet":        {"dotnet"},
	"cargo":         {"cargo"},
	"gradle":        {"gradle"},
	"nuget":         {"nuget", "dotnet"},
	"go-build":      {"go"},
}

var uwpGenericStopTokens = map[string]struct{}{
	"windows": {}, "microsoft": {}, "microsoftcorporationii": {}, "desktop": {},
	"store": {}, "app": {}, "apps": {}, "client": {}, "launcher": {},
	"runtime": {}, "framework": {}, "extension": {}, "extensions": {}, "tools": {},
	"viewer": {}, "player": {}, "manager": {}, "helper": {}, "service": {},
	"services": {}, "for": {}, "the": {}, "and": {}, "inc": {}, "llc": {},
	"corp": {}, "corporation": {}, "ltd": {}, "limited": {}, "group": {},
	"software": {}, "studio": {}, "studios": {}, "games": {}, "game": {},
	"digital": {}, "media": {}, "local": {}, "data": {}, "cache": {}, "temp": {},
}

func isOrphanWhitelistedName(name string) bool {
	lower := strings.ToLower(strings.TrimSpace(name))
	if lower == "" || strings.HasPrefix(lower, ".") || strings.HasPrefix(lower, "windows") || strings.HasPrefix(lower, "microsoft") {
		return true
	}
	if strings.Contains(lower, "guid") || (strings.HasPrefix(lower, "{") && strings.HasSuffix(lower, "}")) {
		return true
	}
	_, ok := orphanVendorWhitelist[lower]
	return ok
}

func checkDevToolFolder(folderName string, lookPath func(string) (string, error)) (isDevTool bool, activeInPath bool) {
	lower := strings.ToLower(strings.TrimSpace(folderName))
	norm := normalizeMatchToken(folderName)
	bins, ok := orphanDevToolExecutables[lower]
	if !ok && norm != "" {
		for key, candidateBins := range orphanDevToolExecutables {
			if normalizeMatchToken(key) == norm {
				bins = candidateBins
				ok = true
				break
			}
		}
	}
	if !ok {
		return false, false
	}
	if lookPath != nil {
		for _, bin := range bins {
			if _, err := lookPath(bin); err == nil {
				return true, true
			}
		}
	}
	return true, false
}

func defaultOrphanWhitelistPath() string {
	return filepath.Join(ResolveAppDataDir(), "whitelist.json")
}

func readWhitelistFileLocked(filePath string) orphanWhitelistFile {
	raw, err := os.ReadFile(filePath)
	if err != nil {
		return orphanWhitelistFile{}
	}
	var parsed orphanWhitelistFile
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return orphanWhitelistFile{}
	}
	return parsed
}

func readWhitelistFile(filePath string) orphanWhitelistFile {
	whitelistMu.Lock()
	defer whitelistMu.Unlock()
	return readWhitelistFileLocked(filePath)
}

func loadOrphanWhitelistPaths(filePath string) []string {
	return readWhitelistFile(filePath).IgnoredFolders
}

func loadOrphanWhitelist(filePath string) map[string]struct{} {
	paths := loadOrphanWhitelistPaths(filePath)
	set := make(map[string]struct{}, len(paths))
	for _, p := range paths {
		if norm := normalizeOrphanTargetKey(p); norm != "" {
			set[norm] = struct{}{}
		}
	}
	return set
}

func writeOrphanWhitelistFileLocked(filePath string, data orphanWhitelistFile) error {
	if data.IgnoredFolders == nil {
		data.IgnoredFolders = []string{}
	}
	encoded, err := json.MarshalIndent(data, "", "  ")
	if err != nil {
		return err
	}
	return WriteFileAtomic(filePath, encoded, 0o600)
}

func writeOrphanWhitelistFile(filePath string, data orphanWhitelistFile) error {
	whitelistMu.Lock()
	defer whitelistMu.Unlock()
	return writeOrphanWhitelistFileLocked(filePath, data)
}

func dedupeStringsCaseInsensitive(items []string) []string {
	out := make([]string, 0, len(items))
	seen := make(map[string]struct{}, len(items))
	for _, item := range items {
		trimmed := strings.TrimSpace(item)
		if trimmed == "" {
			continue
		}
		lower := strings.ToLower(trimmed)
		if _, dup := seen[lower]; dup {
			continue
		}
		seen[lower] = struct{}{}
		out = append(out, trimmed)
	}
	return out
}

// ReadWhitelistSnapshot returns deduplicated ignored folders and startup whitelist IDs under lock.
func ReadWhitelistSnapshot(filePath string) ([]string, []string) {
	data := readWhitelistFile(filePath)
	return dedupeStringsCaseInsensitive(data.IgnoredFolders), dedupeStringsCaseInsensitive(data.WhitelistedStartupIDs)
}

// WriteWhitelistSnapshot persists ignored folders and startup whitelist IDs atomically under lock.
func WriteWhitelistSnapshot(filePath string, ignoredFolders, startupIDs []string) error {
	whitelistMu.Lock()
	defer whitelistMu.Unlock()
	data := orphanWhitelistFile{
		IgnoredFolders:        dedupeStringsCaseInsensitive(ignoredFolders),
		WhitelistedStartupIDs: dedupeStringsCaseInsensitive(startupIDs),
	}
	return writeOrphanWhitelistFileLocked(filePath, data)
}

func addOrphanWhitelistPath(filePath, folderPath string) error {
	trimmed := strings.TrimSpace(folderPath)
	cleaned := trimmed
	if !isRegistryOrphanTarget(trimmed) {
		cleaned = filepath.Clean(trimmed)
	}
	normTarget := normalizeOrphanTargetKey(cleaned)
	if cleaned == "" || cleaned == "." || normTarget == "" {
		return fmt.Errorf("empty folder path")
	}

	whitelistMu.Lock()
	defer whitelistMu.Unlock()
	data := readWhitelistFileLocked(filePath)
	for _, p := range data.IgnoredFolders {
		if normalizeOrphanTargetKey(p) == normTarget {
			return nil
		}
	}
	data.IgnoredFolders = append(data.IgnoredFolders, cleaned)
	return writeOrphanWhitelistFileLocked(filePath, data)
}

func removeOrphanWhitelistPath(filePath, folderPath string) error {
	normTarget := normalizeOrphanTargetKey(strings.TrimSpace(folderPath))
	if normTarget == "" {
		return fmt.Errorf("empty folder path")
	}

	whitelistMu.Lock()
	defer whitelistMu.Unlock()
	data := readWhitelistFileLocked(filePath)
	filtered := make([]string, 0, len(data.IgnoredFolders))
	changed := false
	for _, p := range data.IgnoredFolders {
		if normalizeOrphanTargetKey(p) == normTarget {
			changed = true
			continue
		}
		filtered = append(filtered, p)
	}
	if !changed {
		return nil
	}
	data.IgnoredFolders = filtered
	return writeOrphanWhitelistFileLocked(filePath, data)
}

func ignoreOrphanedFolder(folderPath string) error {
	return addOrphanWhitelistPath(defaultOrphanWhitelistPath(), folderPath)
}

func restoreOrphanedFolder(folderPath string) error {
	return removeOrphanWhitelistPath(defaultOrphanWhitelistPath(), folderPath)
}

func loadStartupWhitelistIDs(filePath string) []string {
	return dedupeStringsCaseInsensitive(readWhitelistFile(filePath).WhitelistedStartupIDs)
}

func addStartupWhitelistID(filePath, id string) error {
	trimmed := strings.TrimSpace(id)
	lower := strings.ToLower(trimmed)
	if lower == "" {
		return fmt.Errorf("empty startup item id")
	}

	whitelistMu.Lock()
	defer whitelistMu.Unlock()
	data := readWhitelistFileLocked(filePath)
	for _, existing := range data.WhitelistedStartupIDs {
		if strings.ToLower(strings.TrimSpace(existing)) == lower {
			return nil
		}
	}
	data.WhitelistedStartupIDs = append(data.WhitelistedStartupIDs, trimmed)
	return writeOrphanWhitelistFileLocked(filePath, data)
}

func removeStartupWhitelistID(filePath, id string) error {
	lower := strings.ToLower(strings.TrimSpace(id))
	if lower == "" {
		return fmt.Errorf("empty startup item id")
	}

	whitelistMu.Lock()
	defer whitelistMu.Unlock()
	data := readWhitelistFileLocked(filePath)
	filtered := make([]string, 0, len(data.WhitelistedStartupIDs))
	changed := false
	for _, existing := range data.WhitelistedStartupIDs {
		if strings.ToLower(strings.TrimSpace(existing)) == lower {
			changed = true
			continue
		}
		filtered = append(filtered, existing)
	}
	if !changed {
		return nil
	}
	data.WhitelistedStartupIDs = filtered
	return writeOrphanWhitelistFileLocked(filePath, data)
}

func getWhitelistedStartupIDs() ([]string, error) {
	return loadStartupWhitelistIDs(defaultOrphanWhitelistPath()), nil
}

func whitelistStartupItem(id string) error {
	return addStartupWhitelistID(defaultOrphanWhitelistPath(), id)
}

func restoreStartupItem(id string) error {
	return removeStartupWhitelistID(defaultOrphanWhitelistPath(), id)
}

func inferOrphanRootLabel(fullPath string) string {
	norm := normalizeWinPath(fullPath)
	switch {
	case strings.Contains(norm, `\appdata\local\`):
		return `AppData\Local`
	case strings.Contains(norm, `\appdata\roaming\`):
		return `AppData\Roaming`
	case strings.Contains(norm, `\programdata\`):
		return "ProgramData"
	case strings.Contains(norm, `\program files (x86)\`):
		return "Program Files (x86)"
	case strings.Contains(norm, `\program files\`):
		return "Program Files"
	default:
		return filepath.Base(filepath.Dir(filepath.Clean(fullPath)))
	}
}

func listIgnoredOrphanedFolders(ctx context.Context) ([]OrphanedFolderItem, error) {
	return listIgnoredOrphanedFoldersFromFile(ctx, defaultOrphanWhitelistPath())
}

func listIgnoredOrphanedFoldersFromFile(ctx context.Context, filePath string) ([]OrphanedFolderItem, error) {
	data := readWhitelistFile(filePath)
	paths := data.IgnoredFolders
	out := make([]OrphanedFolderItem, 0, len(paths))
	seen := make(map[string]struct{}, len(paths))
	now := time.Now()

	for _, raw := range paths {
		if ctx.Err() != nil {
			return out, ctx.Err()
		}
		trimmed := strings.TrimSpace(raw)
		if isRegistryOrphanTarget(trimmed) {
			norm := normalizeOrphanTargetKey(trimmed)
			if norm == "" {
				continue
			}
			if _, dup := seen[norm]; dup {
				continue
			}
			seen[norm] = struct{}{}
			if regItem, ok := listIgnoredOrphanedRegistryItem(trimmed); ok {
				out = append(out, regItem)
			}
			continue
		}

		cleaned := filepath.Clean(trimmed)
		norm := normalizeWinPath(cleaned)
		if cleaned == "" || norm == "" {
			continue
		}
		if _, dup := seen[norm]; dup {
			continue
		}
		seen[norm] = struct{}{}
		if !dirExists(cleaned) {
			continue
		}

		isDevTool, _ := checkDevToolFolder(filepath.Base(cleaned), nil)
		stats := inspectOrphanCandidateFolder(ctx, cleaned)
		risk, reason := classifyOrphanFolderRisk(stats, isDevTool, now)
		var modUnix int64
		if !stats.lastModified.IsZero() {
			modUnix = stats.lastModified.Unix()
		}

		out = append(out, OrphanedFolderItem{
			ID:               norm,
			Kind:             "folder",
			Path:             cleaned,
			Name:             filepath.Base(cleaned),
			RootLabel:        inferOrphanRootLabel(cleaned),
			SizeBytes:        stats.sizeBytes,
			FileCount:        stats.fileCount,
			LastModifiedUnix: modUnix,
			HasExecutables:   stats.hasBins,
			Risk:             risk,
			Reason:           reason,
		})
	}

	sort.Slice(out, func(i, j int) bool {
		return out[i].SizeBytes > out[j].SizeBytes
	})
	return out, nil
}

func extractUWPPackageTokens(pkgKey, displayName string) []string {
	seen := make(map[string]struct{})
	addToken := func(raw string) {
		tok := normalizeMatchToken(raw)
		if len(tok) < 3 {
			return
		}
		if _, stop := uwpGenericStopTokens[tok]; stop {
			return
		}
		seen[tok] = struct{}{}
	}

	pkgIdentity := strings.TrimSpace(pkgKey)
	if idx := strings.Index(pkgIdentity, "_"); idx > 0 {
		pkgIdentity = pkgIdentity[:idx]
	}
	for _, seg := range strings.FieldsFunc(pkgIdentity, func(r rune) bool {
		return r == '.' || r == '-' || r == '_'
	}) {
		addToken(seg)
		lowerSeg := strings.ToLower(seg)
		for _, suffix := range []string{"uwp", "desktop", "win", "app", "store", "client"} {
			if strings.HasSuffix(lowerSeg, suffix) && len(lowerSeg) > len(suffix)+2 {
				addToken(lowerSeg[:len(lowerSeg)-len(suffix)])
			}
		}
	}

	dn := strings.TrimSpace(displayName)
	if dn != "" && !strings.HasPrefix(dn, "@") && !strings.HasPrefix(strings.ToLower(dn), "ms-resource:") {
		addToken(dn)
		for _, word := range strings.FieldsFunc(dn, func(r rune) bool {
			return !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9'))
		}) {
			addToken(word)
		}
	}

	out := make([]string, 0, len(seen))
	for tok := range seen {
		out = append(out, tok)
	}
	return out
}

func collectInstalledUWPApps() (dirs []string, tokens []string) {
	const uwpRepoPath = `Software\Classes\Local Settings\Software\Microsoft\Windows\CurrentVersion\AppModel\Repository\Packages`
	tokenSet := make(map[string]struct{})
	addTokens := func(list []string) {
		for _, t := range list {
			tokenSet[t] = struct{}{}
		}
	}

	if rootKey, err := registry.OpenKey(registry.CURRENT_USER, uwpRepoPath, registry.READ); err == nil {
		subNames, err := rootKey.ReadSubKeyNames(-1)
		if err == nil {
			for _, subName := range subNames {
				subKey, subErr := registry.OpenKey(rootKey, subName, registry.QUERY_VALUE)
				var displayName, rootFolder string
				if subErr == nil {
					displayName, _, _ = subKey.GetStringValue("DisplayName")
					rootFolder, _, _ = subKey.GetStringValue("PackageRootFolder")
					_ = subKey.Close()
				}
				if rootFolder != "" && !isProtectedPath(rootFolder) {
					dirs = append(dirs, normalizeWinPath(rootFolder))
				}
				addTokens(extractUWPPackageTokens(subName, displayName))
			}
		}
		_ = rootKey.Close()
	}

	if localApp := strings.TrimSpace(os.Getenv("LOCALAPPDATA")); localApp != "" {
		if entries, err := os.ReadDir(filepath.Join(localApp, "Packages")); err == nil {
			for _, entry := range entries {
				if entry.IsDir() {
					addTokens(extractUWPPackageTokens(entry.Name(), ""))
				}
			}
		}
	}

	tokens = make([]string, 0, len(tokenSet))
	for tok := range tokenSet {
		tokens = append(tokens, tok)
	}
	return dirs, tokens
}

func newCachedLookPath() func(string) (string, error) {
	var cache sync.Map
	return func(bin string) (string, error) {
		key := strings.ToLower(strings.TrimSpace(bin))
		if key == "" {
			return "", exec.ErrNotFound
		}
		if v, ok := cache.Load(key); ok {
			if found, isFound := v.(string); isFound && found != "" {
				return found, nil
			}
			return "", exec.ErrNotFound
		}
		found, err := exec.LookPath(bin)
		if err != nil {
			cache.Store(key, "")
			return "", err
		}
		cache.Store(key, found)
		return found, nil
	}
}

func scanOrphanedProgramFolders(ctx context.Context, settings AppSettings) ([]OrphanedFolderItem, error) {
	return scanOrphanedProgramFoldersWithCache(ctx, settings, nil)
}

func scanOrphanedProgramFoldersWithCache(ctx context.Context, settings AppSettings, cache *systemCache) ([]OrphanedFolderItem, error) {
	var (
		initWG        sync.WaitGroup
		allApps       []InstalledApp
		startup       []StartupItem
		runningByPath map[string]processUsage
		uwpDirs       []string
		uwpTokens     []string
		ignoredPaths  map[string]struct{}
	)

	initWG.Add(5)
	go func() {
		defer initWG.Done()
		allApps, _ = cache.getAppsLight(ctx, func(c context.Context) ([]InstalledApp, error) {
			return listInstalledAppsLight(c, settings)
		})
	}()
	go func() {
		defer initWG.Done()
		if cache != nil {
			if cached, ok := cache.startup.get(); ok {
				startup = cloneStartupItems(cached)
				return
			}
		}
		startup, _ = listStartupItemsLight(ctx)
	}()
	go func() {
		defer initWG.Done()
		runningByPath, _ = runningProcessMetrics()
	}()
	go func() {
		defer initWG.Done()
		uwpDirs, uwpTokens = collectInstalledUWPApps()
	}()
	go func() {
		defer initWG.Done()
		ignoredPaths = loadOrphanWhitelist(defaultOrphanWhitelistPath())
	}()
	initWG.Wait()

	ownedDirs := make([]string, 0, len(allApps)+len(startup)+len(uwpDirs))
	ownedTokens := make(map[string]struct{}, len(allApps)*2+len(startup)+len(uwpTokens))

	addOwnedDir := func(p string) {
		norm := normalizeWinPath(p)
		if norm != "" && !isProtectedPath(norm) {
			ownedDirs = append(ownedDirs, norm)
		}
	}
	addOwnedName := func(raw string) {
		if tok := normalizeMatchToken(raw); len(tok) >= 3 {
			ownedTokens[tok] = struct{}{}
		}
		for _, tok := range extractMatchTokens(raw, "", "") {
			if norm := normalizeMatchToken(tok); len(norm) >= 3 {
				ownedTokens[norm] = struct{}{}
			}
		}
	}

	for _, app := range allApps {
		addOwnedDir(app.InstallLocation)
		if exe, _ := parseWindowsCommand(expandWindowsEnv(app.UninstallString)); exe != "" {
			addOwnedDir(filepath.Dir(exe))
		}
		if icon, _ := parseDisplayIconSpec(app.DisplayIcon); icon != "" {
			addOwnedDir(filepath.Dir(expandWindowsEnv(icon)))
		}
		addOwnedName(app.Name)
		addOwnedName(app.Publisher)
	}
	for _, st := range startup {
		if exe, _ := parseWindowsCommand(expandWindowsEnv(st.Command)); exe != "" {
			addOwnedDir(filepath.Dir(exe))
		}
		addOwnedName(st.Name)
	}
	for exePath := range runningByPath {
		addOwnedDir(filepath.Dir(exePath))
	}
	for _, dir := range uwpDirs {
		addOwnedDir(dir)
	}
	for _, tok := range uwpTokens {
		if len(tok) >= 3 {
			ownedTokens[tok] = struct{}{}
		}
	}

	type scanRootSpec struct {
		label string
		path  string
	}
	var roots []scanRootSpec
	addRoot := func(label, raw string) {
		trimmed := strings.TrimSpace(raw)
		if trimmed != "" && dirExists(trimmed) {
			roots = append(roots, scanRootSpec{label: label, path: filepath.Clean(trimmed)})
		}
	}
	addRoot("Program Files", os.Getenv("ProgramFiles"))
	addRoot("Program Files (x86)", os.Getenv("ProgramFiles(x86)"))
	addRoot("AppData\\Roaming", os.Getenv("APPDATA"))
	addRoot("AppData\\Local", os.Getenv("LOCALAPPDATA"))
	addRoot("ProgramData", os.Getenv("ProgramData"))

	type orphanCandidate struct {
		rootLabel string
		fullPath  string
		name      string
		normPath  string
		isDevTool bool
	}

	lookPath := newCachedLookPath()
	seenFolders := make(map[string]struct{})
	candidates := make([]orphanCandidate, 0, 32)

	for _, root := range roots {
		entries, err := os.ReadDir(root.path)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			if ctx.Err() != nil {
				return make([]OrphanedFolderItem, 0), ctx.Err()
			}
			if !entry.IsDir() || entry.Type()&(os.ModeSymlink|fs.ModeIrregular) != 0 {
				continue
			}
			name := entry.Name()
			if isOrphanWhitelistedName(name) {
				continue
			}
			fullPath := filepath.Join(root.path, name)
			if isProtectedPath(fullPath) {
				continue
			}

			isDevTool, devActive := checkDevToolFolder(name, lookPath)
			if devActive {
				continue
			}

			normPath := normalizeWinPath(fullPath)
			if _, ignored := ignoredPaths[normPath]; ignored {
				continue
			}
			if isJunkPathExcluded(fullPath, settings.ExcludedFolders) {
				continue
			}
			if _, dup := seenFolders[normPath]; dup {
				continue
			}
			seenFolders[normPath] = struct{}{}

			if isHiddenOrSystemAttr(fullPath) {
				continue
			}
			if isFolderOwned(normPath, name, ownedDirs, ownedTokens) {
				continue
			}

			candidates = append(candidates, orphanCandidate{
				rootLabel: root.label,
				fullPath:  fullPath,
				name:      name,
				normPath:  normPath,
				isDevTool: isDevTool,
			})
		}
	}

	folderResults := make([]*OrphanedFolderItem, len(candidates))
	var (
		scanWG     sync.WaitGroup
		regOrphans []OrphanedFolderItem
		muiOrphans []OrphanedFolderItem
	)

	scanWG.Add(2)
	go func() {
		defer scanWG.Done()
		regOrphans = scanOrphanedRegistryKeys(ctx, ownedDirs, ownedTokens, ignoredPaths, settings)
	}()
	go func() {
		defer scanWG.Done()
		muiOrphans = scanOrphanedMuiCacheEntries(ctx, ownedDirs, ownedTokens, ignoredPaths, settings)
	}()

	if len(candidates) > 0 {
		workers := runtime.NumCPU()
		if workers < 4 {
			workers = 4
		}
		if workers > 8 {
			workers = 8
		}
		if workers > len(candidates) {
			workers = len(candidates)
		}

		jobs := make(chan int)
		now := time.Now()
		for i := 0; i < workers; i++ {
			scanWG.Add(1)
			go func() {
				defer scanWG.Done()
				for idx := range jobs {
					if ctx.Err() != nil {
						return
					}
					cand := candidates[idx]
					stats := inspectOrphanCandidateFolder(ctx, cand.fullPath)
					risk, reason := classifyOrphanFolderRisk(stats, cand.isDevTool, now)

					var modUnix int64
					if !stats.lastModified.IsZero() {
						modUnix = stats.lastModified.Unix()
					}

					folderResults[idx] = &OrphanedFolderItem{
						ID:               cand.normPath,
						Kind:             "folder",
						Path:             cand.fullPath,
						Name:             cand.name,
						RootLabel:        cand.rootLabel,
						SizeBytes:        stats.sizeBytes,
						FileCount:        stats.fileCount,
						LastModifiedUnix: modUnix,
						HasExecutables:   stats.hasBins,
						Risk:             risk,
						Reason:           reason,
					}
				}
			}()
		}

		for i := range candidates {
			if ctx.Err() != nil {
				break
			}
			select {
			case jobs <- i:
			case <-ctx.Done():
			}
			if ctx.Err() != nil {
				break
			}
		}
		close(jobs)
	}

	scanWG.Wait()

	out := make([]OrphanedFolderItem, 0, len(candidates)+len(regOrphans)+len(muiOrphans))
	for _, item := range folderResults {
		if item != nil {
			out = append(out, *item)
		}
	}
	if ctx.Err() != nil {
		return out, ctx.Err()
	}

	out = append(out, regOrphans...)
	out = append(out, muiOrphans...)

	sort.Slice(out, func(i, j int) bool {
		if out[i].Risk != out[j].Risk {
			return out[i].Risk == RiskSafe
		}
		if out[i].SizeBytes != out[j].SizeBytes {
			return out[i].SizeBytes > out[j].SizeBytes
		}
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out, nil
}

func isSafeLeftoverFile(fileName string) bool {
	lower := strings.ToLower(strings.TrimSpace(fileName))
	if lower == "" {
		return false
	}
	switch filepath.Ext(lower) {
	case ".log", ".tmp", ".temp", ".dmp", ".old", ".bak":
		return true
	}
	switch lower {
	case "install.log", "uninstall.log", "setup.log", "uninst.isu":
		return true
	}
	if strings.HasPrefix(lower, "unins") {
		ext := filepath.Ext(lower)
		return ext == ".dat" || ext == ".msg" || ext == ".log"
	}
	return false
}

func classifyOrphanFolderRisk(stats orphanFolderStats, isDevTool bool, now time.Time) (RiskLevel, string) {
	if isDevTool {
		return RiskReview, "Developer tool or package manager folder — review before deleting"
	}
	if stats.fileCount == 0 {
		return RiskSafe, "Empty leftover folder with no registered program"
	}

	isOldEnough := !stats.lastModified.IsZero() && !stats.lastModified.After(now.AddDate(0, 0, -orphanSafeAgeDays))
	if isOldEnough && !stats.hasBins && stats.onlySafeLeftovers {
		return RiskSafe, "Inactive leftover folder (> 90 days untouched) containing only logs, temp files, or uninstaller traces"
	}
	if stats.hasBins {
		if !isOldEnough {
			return RiskReview, "Recently active folder (< 90 days) containing executables or DLLs — review before deleting"
		}
		return RiskReview, "Unregistered folder containing executables or DLLs — review before deleting"
	}
	if !isOldEnough {
		return RiskReview, "Modified within the last 90 days — review before deleting"
	}
	return RiskReview, "Contains application data or configuration files — inspect before deleting"
}

func isHiddenOrSystemAttr(path string) bool {
	p16, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return false
	}
	attrs, err := windows.GetFileAttributes(p16)
	if err != nil {
		return false
	}
	return attrs&(windows.FILE_ATTRIBUTE_HIDDEN|windows.FILE_ATTRIBUTE_SYSTEM|windows.FILE_ATTRIBUTE_REPARSE_POINT) != 0
}

func isFolderOwned(normPath, folderName string, ownedDirs []string, ownedTokens map[string]struct{}) bool {
	for _, od := range ownedDirs {
		if normPath == od || strings.HasPrefix(od, normPath+`\`) || strings.HasPrefix(normPath, od+`\`) {
			return true
		}
	}
	if tok := normalizeMatchToken(folderName); tok != "" {
		if _, ok := ownedTokens[tok]; ok {
			return true
		}
	}
	return false
}

func inspectOrphanCandidateFolder(ctx context.Context, root string) orphanFolderStats {
	stats := orphanFolderStats{
		onlySafeLeftovers: true,
	}
	rootInfo, err := os.Lstat(root)
	if err != nil || !rootInfo.IsDir() || isReparseOrSymlinkMode(rootInfo.Mode()) {
		return stats
	}
	lastModNano := rootInfo.ModTime().UnixNano()

	fastWalkSingle(ctx, root, fastWalkSingleOptions{
		maxEntries: orphanMaxFilesPerFolder,
		onDir: func(_ string, _ string, e fastDirEntry) bool {
			if e.modTimeNano > lastModNano {
				lastModNano = e.modTimeNano
			}
			return true
		},
		onFile: func(_ string, name string, e fastDirEntry) bool {
			if e.modTimeNano > lastModNano {
				lastModNano = e.modTimeNano
			}
			stats.sizeBytes += e.size
			stats.fileCount++
			switch strings.ToLower(filepath.Ext(name)) {
			case ".exe", ".dll", ".msi", ".sys":
				stats.hasBins = true
			}
			if !isSafeLeftoverFile(name) {
				stats.onlySafeLeftovers = false
			}
			return true
		},
	})
	stats.lastModified = time.Unix(0, lastModNano)
	return stats
}

func inspectOrphanedFolder(ctx context.Context, folderPath string) (OrphanedFolderInspection, error) {
	if isRegistryOrphanTarget(folderPath) {
		return inspectOrphanedRegistryTarget(ctx, folderPath)
	}
	cleanPath := filepath.Clean(strings.TrimSpace(folderPath))
	if cleanPath == "" || isProtectedPath(cleanPath) || isForbiddenTrashTarget(cleanPath) {
		return OrphanedFolderInspection{}, fmt.Errorf("refusing to inspect protected path: %s", folderPath)
	}
	info, err := os.Lstat(cleanPath)
	if err != nil || !info.IsDir() || isReparseOrSymlinkMode(info.Mode()) {
		return OrphanedFolderInspection{}, fmt.Errorf("invalid folder: %s", cleanPath)
	}

	out := OrphanedFolderInspection{
		FolderPath: cleanPath,
		Files:      make([]OrphanedFileEntry, 0, 16),
	}

	fastWalkSingle(ctx, cleanPath, fastWalkSingleOptions{
		maxEntries: orphanMaxFilesPerFolder,
		onFile: func(fullPath, name string, e fastDirEntry) bool {
			rel, relErr := filepath.Rel(cleanPath, fullPath)
			if relErr != nil || rel == "." {
				rel = name
			}
			out.TotalFiles++
			out.TotalBytes += e.size
			out.Files = append(out.Files, OrphanedFileEntry{
				Name:         name,
				RelativePath: filepath.ToSlash(rel),
				Extension:    strings.ToLower(filepath.Ext(name)),
				SizeBytes:    e.size,
				ModifiedUnix: e.modTimeNano / int64(time.Second),
			})
			return true
		},
	})

	sort.Slice(out.Files, func(i, j int) bool {
		if out.Files[i].SizeBytes != out.Files[j].SizeBytes {
			return out.Files[i].SizeBytes > out.Files[j].SizeBytes
		}
		return strings.ToLower(out.Files[i].RelativePath) < strings.ToLower(out.Files[j].RelativePath)
	})
	if len(out.Files) > orphanInspectMaxReturnedFiles {
		out.Truncated = true
		out.Files = out.Files[:orphanInspectMaxReturnedFiles]
	}

	return out, nil
}

func orphanTargetDisplayName(trimmed string) string {
	if keyPath, valName, ok := parseRegValTarget(trimmed); ok {
		if strings.TrimSpace(valName) != "" {
			return valName
		}
		return keyPath
	}
	cleaned := strings.TrimRight(trimmed, `\/`)
	if base := filepath.Base(cleaned); base != "" && base != "." {
		return base
	}
	return trimmed
}

func isSafeOrphanRegistryValueDeleteTarget(keyPath string) bool {
	return normalizeRegKeyPath(keyPath) == strings.ToLower(muiCacheRegPath)
}

func isAllowedOrphanFolderDeleteTarget(rawPath string) bool {
	if hasUnsafePathChars(rawPath) {
		return false
	}
	cleanPath := filepath.Clean(stripExtendedWinPrefix(strings.TrimSpace(rawPath)))
	if !filepath.IsAbs(cleanPath) || isProtectedPath(cleanPath) || isOrphanWhitelistedName(filepath.Base(cleanPath)) {
		return false
	}
	parent := normalizeWinPath(filepath.Dir(cleanPath))
	if parent == "" {
		return false
	}
	_, sysDrive := normalizedWinDirAndDrive()
	allowedRoots := []string{
		sysDrive + `\program files`,
		sysDrive + `\program files (x86)`,
		sysDrive + `\programdata`,
	}
	for _, envName := range []string{"ProgramFiles", "ProgramFiles(x86)", "ProgramW6432", "ProgramData", "APPDATA", "LOCALAPPDATA"} {
		if val := normalizeWinPath(os.Getenv(envName)); val != "" {
			allowedRoots = append(allowedRoots, val)
		}
	}
	for _, root := range allowedRoots {
		if parent == root {
			return true
		}
	}
	return false
}

func cleanOrphanedFolders(paths []string, backupDir string) (CleanResult, error) {
	return cleanOrphanedFoldersWithProgress(context.Background(), paths, backupDir, nil)
}

func cleanOrphanedFoldersWithProgress(ctx context.Context, paths []string, backupDir string, onProgress func(JunkProgressEvent)) (CleanResult, error) {
	result := CleanResult{Errors: make([]string, 0)}
	total := len(paths)
	if total == 0 {
		return result, nil
	}

	emit := func(ev JunkProgressEvent) {
		if onProgress != nil {
			ev.Operation = "orphaned"
			onProgress(ev)
		}
	}

	regKeysToBackup := make([]string, 0)
	regValsToBackup := make([]regValueBackupTarget, 0)
	for _, raw := range paths {
		trimmed := strings.TrimSpace(raw)
		if keyPath, valName, ok := parseRegValTarget(trimmed); ok {
			regValsToBackup = append(regValsToBackup, regValueBackupTarget{KeyPath: keyPath, ValueName: valName})
		} else if isRegistryOrphanKey(trimmed) && isSafeOrphanRegistryDeleteTarget(trimmed) {
			regKeysToBackup = append(regKeysToBackup, trimmed)
		}
	}

	registryAllowed := true
	if ctx.Err() == nil && (len(regKeysToBackup) > 0 || len(regValsToBackup) > 0) {
		backupPath, err := exportRegistryBackupWithValues("orphaned_registry", regKeysToBackup, regValsToBackup, backupDir)
		if err != nil {
			registryAllowed = false
			result.Errors = append(result.Errors, fmt.Sprintf("Registry backup failed (registry edits skipped): %v", err))
		} else {
			result.BackupPath = backupPath
		}
	}

	for idx, raw := range paths {
		trimmed := strings.TrimSpace(raw)
		displayName := orphanTargetDisplayName(trimmed)

		if ctx.Err() != nil {
			result.Cancelled = true
			emit(JunkProgressEvent{
				Stage:          "cancelled",
				CategoryID:     raw,
				CategoryName:   displayName,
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
			CategoryID:     raw,
			CategoryName:   displayName,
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
		var catErr string

		if trimmed == "" {
			catFailed++
			catErr = "empty target path"
			result.Errors = append(result.Errors, catErr)
		} else if keyPath, valName, ok := parseRegValTarget(trimmed); ok {
			if !registryAllowed {
				catFailed++
			} else if !isSafeOrphanRegistryValueDeleteTarget(keyPath) {
				catFailed++
				catErr = fmt.Sprintf("refused protected registry value: %s", keyPath)
				result.Errors = append(result.Errors, catErr)
			} else if err := deleteRegistryValue(keyPath, valName); err != nil {
				catFailed++
				catErr = fmt.Sprintf("%s [%s]: %v", keyPath, valName, err)
				result.Errors = append(result.Errors, catErr)
			} else {
				catRemoved++
			}
		} else if isRegistryOrphanKey(trimmed) {
			if !registryAllowed {
				catFailed++
			} else if !isSafeOrphanRegistryDeleteTarget(trimmed) || isProtectedRegistryKey(trimmed) {
				catFailed++
				catErr = fmt.Sprintf("refused protected registry key: %s", trimmed)
				result.Errors = append(result.Errors, catErr)
			} else if err := deleteRegistryPathRecursive(trimmed); err != nil {
				catFailed++
				catErr = fmt.Sprintf("%s: %v", trimmed, err)
				result.Errors = append(result.Errors, catErr)
			} else {
				catRemoved++
			}
		} else {
			cleanPath := filepath.Clean(stripExtendedWinPrefix(trimmed))
			if !isAllowedOrphanFolderDeleteTarget(cleanPath) {
				catFailed++
				catErr = fmt.Sprintf("refused protected path: %s", cleanPath)
				result.Errors = append(result.Errors, catErr)
			} else if info, err := os.Lstat(cleanPath); err != nil {
				if !isFileGoneErr(err) {
					catFailed++
					catErr = fmt.Sprintf("invalid folder: %s", cleanPath)
					result.Errors = append(result.Errors, catErr)
				}
			} else if !info.IsDir() || info.Mode()&(os.ModeSymlink|fs.ModeIrregular) != 0 {
				catFailed++
				catErr = fmt.Sprintf("invalid folder: %s", cleanPath)
				result.Errors = append(result.Errors, catErr)
			} else {
				stats := inspectOrphanCandidateFolder(ctx, cleanPath)
				if delErr := deletePathToRecycleBin(cleanPath); delErr != nil {
					if isFileLockedOrAccessErr(delErr) {
						catSkipped++
					} else if !isFileGoneErr(delErr) {
						catFailed++
						catErr = fmt.Sprintf("%s: %v", cleanPath, delErr)
						result.Errors = append(result.Errors, catErr)
					}
				} else {
					catRemoved++
					catFreed += stats.sizeBytes
				}
			}
		}

		result.RemovedCount += catRemoved
		result.SkippedCount += catSkipped
		result.FailedCount += catFailed
		result.FreedBytes += catFreed

		emit(JunkProgressEvent{
			Stage:              "category_done",
			CategoryID:         raw,
			CategoryName:       displayName,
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
			Error:              catErr,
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
