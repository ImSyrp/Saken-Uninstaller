//go:build windows

package system

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
)

var wrapperSubfolderNames = map[string]struct{}{
	"bin":       {},
	"app":       {},
	"uninstall": {},
	"client":    {},
	"program":   {},
	"x64":       {},
	"x86":       {},
}

type leftoverMatchContext struct {
	level          string
	tokens         []string
	appTokens      []string
	publisherHints []string
	exactTargets   map[string]struct{}
	appRootDirs    []string
	exePaths       []string
	exeNames       []string
}

func normalizeLeftoverScanLevel(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "safe":
		return "safe"
	case "advanced":
		return "advanced"
	default:
		return "moderate"
	}
}

func scanAppLeftoversWithLevel(ctx context.Context, app InstalledApp, level string, settings AppSettings) ([]LeftoverItem, error) {
	return scanAppLeftoversWithCache(ctx, app, level, settings, nil)
}

func makeFilteredLeftoverAdder(items *[]LeftoverItem, mu *sync.Mutex, settings AppSettings) func(LeftoverItem) {
	return func(item LeftoverItem) {
		if strings.TrimSpace(item.Path) == "" {
			return
		}
		if (item.Kind == LeftoverFile || item.Kind == LeftoverFolder || item.Kind == LeftoverShortcut) && isProtectedPath(item.Path) {
			return
		}
		if (item.Kind == LeftoverRegistry || item.Kind == LeftoverRegistryValue) && isProtectedRegistryKey(item.Path) {
			return
		}
		if item.Kind == LeftoverService && !isSafeServiceDeleteTarget(item.Path) {
			return
		}
		if item.Kind == LeftoverTask && !isSafeScheduledTaskDeleteTarget(item.Path) {
			return
		}
		if isLeftoverExcluded(item, settings) {
			return
		}
		mu.Lock()
		*items = append(*items, item)
		mu.Unlock()
	}
}

func finalizeLeftoverItems(ctx context.Context, items []LeftoverItem) []LeftoverItem {
	deduped := deduplicateLeftovers(items)
	populateLeftoverMetadata(ctx, deduped)

	sort.Slice(deduped, func(i, j int) bool {
		if deduped[i].Risk != deduped[j].Risk {
			return deduped[i].Risk == RiskSafe
		}
		if deduped[i].SizeBytes != deduped[j].SizeBytes {
			return deduped[i].SizeBytes > deduped[j].SizeBytes
		}
		if deduped[i].Kind != deduped[j].Kind {
			return deduped[i].Kind < deduped[j].Kind
		}
		return strings.ToLower(deduped[i].Path) < strings.ToLower(deduped[j].Path)
	})
	return deduped
}

func queryLeftoverModerateIndexForApp(
	ctx context.Context,
	app InstalledApp,
	matchCtx leftoverMatchContext,
	modIdx *leftoverModerateIndex,
	addItem func(LeftoverItem),
) {
	if modIdx == nil {
		return
	}
	modIdx.queryClients(matchCtx, addItem)
	modIdx.queryServices(app, matchCtx.exactTargets, addItem)
	modIdx.queryTasks(app, addItem)
	modIdx.queryShortcuts(ctx, matchCtx, addItem)
	modIdx.queryFirewallRules(matchCtx, addItem)
	modIdx.queryClassesAndProtocols(matchCtx, addItem)
}

func scanSecondaryUsersForApp(
	ctx context.Context,
	app InstalledApp,
	matchCtx leftoverMatchContext,
	profiles []windowsUserProfile,
	addItem func(LeftoverItem),
) {
	if len(profiles) == 0 {
		return
	}
	scanSecondaryUserFolders(ctx, profiles, matchCtx, addItem)
	scanSecondaryUserRegistry(ctx, app, profiles, matchCtx, addItem)
	if matchCtx.level != "safe" {
		scanSecondaryUserShortcuts(ctx, profiles, matchCtx, addItem)
	}
}

func scanSingleAppWithIndices(
	ctx context.Context,
	app InstalledApp,
	matchCtx leftoverMatchContext,
	modIdx *leftoverModerateIndex,
	advIdx *leftoverAdvancedIndex,
	secondaryProfiles []windowsUserProfile,
	addItem func(LeftoverItem),
) {
	scanLeftoverFolders(ctx, app, matchCtx, addItem)
	scanLeftoverRegistryDirect(ctx, app, matchCtx, addItem)
	if len(secondaryProfiles) > 0 {
		scanSecondaryUsersForApp(ctx, app, matchCtx, secondaryProfiles, addItem)
	}
	if matchCtx.level != "safe" {
		queryLeftoverModerateIndexForApp(ctx, app, matchCtx, modIdx, addItem)
	}
	if matchCtx.level == "advanced" {
		advIdx.queryAdvancedTraces(matchCtx, addItem)
	}
}

func scanAppLeftoversWithCache(ctx context.Context, app InstalledApp, level string, settings AppSettings, cache *systemCache) ([]LeftoverItem, error) {
	normLevel := normalizeLeftoverScanLevel(level)
	matchCtx := buildLeftoverMatchContext(app, normLevel)

	var secondaryProfiles []windowsUserProfile
	if settings.ScanAllUserAccounts {
		secondaryProfiles = discoverSecondaryUserProfiles()
	}

	items := make([]LeftoverItem, 0, 24)
	var mu sync.Mutex
	addItem := makeFilteredLeftoverAdder(&items, &mu, settings)

	var wg sync.WaitGroup
	wg.Add(2)

	go func() {
		defer wg.Done()
		scanLeftoverFolders(ctx, app, matchCtx, addItem)
	}()

	go func() {
		defer wg.Done()
		scanLeftoverRegistryDirect(ctx, app, matchCtx, addItem)
	}()

	if len(secondaryProfiles) > 0 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			scanSecondaryUsersForApp(ctx, app, matchCtx, secondaryProfiles, addItem)
		}()
	}

	if normLevel != "safe" {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if modIdx, err := cache.getLeftoverModerateIndex(ctx); err == nil && modIdx != nil {
				queryLeftoverModerateIndexForApp(ctx, app, matchCtx, modIdx, addItem)
			}
		}()
	}

	if normLevel == "advanced" {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if advIdx, err := cache.getLeftoverAdvancedIndex(ctx); err == nil && advIdx != nil {
				advIdx.queryAdvancedTraces(matchCtx, addItem)
			}
		}()
	}

	wg.Wait()
	return finalizeLeftoverItems(ctx, items), nil
}

func scanBatchAppLeftoversWithCache(ctx context.Context, apps []InstalledApp, level string, settings AppSettings, cache *systemCache) ([]LeftoverItem, error) {
	if len(apps) == 0 {
		return make([]LeftoverItem, 0), nil
	}
	if len(apps) == 1 {
		return scanAppLeftoversWithCache(ctx, apps[0], level, settings, cache)
	}

	normLevel := normalizeLeftoverScanLevel(level)

	var secondaryProfiles []windowsUserProfile
	if settings.ScanAllUserAccounts {
		secondaryProfiles = discoverSecondaryUserProfiles()
	}

	var (
		modIdx *leftoverModerateIndex
		advIdx *leftoverAdvancedIndex
		idxWg  sync.WaitGroup
	)
	if normLevel != "safe" {
		idxWg.Add(1)
		go func() {
			defer idxWg.Done()
			if m, err := cache.getLeftoverModerateIndex(ctx); err == nil {
				modIdx = m
			}
		}()
	}
	if normLevel == "advanced" {
		idxWg.Add(1)
		go func() {
			defer idxWg.Done()
			if a, err := cache.getLeftoverAdvancedIndex(ctx); err == nil {
				advIdx = a
			}
		}()
	}
	idxWg.Wait()

	if ctx != nil && ctx.Err() != nil {
		return nil, ctx.Err()
	}

	items := make([]LeftoverItem, 0, len(apps)*12)
	var mu sync.Mutex
	addItem := makeFilteredLeftoverAdder(&items, &mu, settings)

	workers := minInt(len(apps), 8)
	runIndexedWorkers(ctx, workers, len(apps), func(i int) struct{} {
		app := apps[i]
		matchCtx := buildLeftoverMatchContext(app, normLevel)
		scanSingleAppWithIndices(ctx, app, matchCtx, modIdx, advIdx, secondaryProfiles, addItem)
		return struct{}{}
	})

	return finalizeLeftoverItems(ctx, items), nil
}

func buildLeftoverMatchContext(app InstalledApp, level string) leftoverMatchContext {
	tokens := extractMatchTokens(app.Name, app.Publisher, app.InstallLocation)
	appTokens := extractMatchTokens(app.Name, "", app.InstallLocation)
	publisherHints := extractPublisherHints(app.Publisher)
	exactTargets := buildExactNameSet(app.Name, app.InstallLocation)

	ctx := leftoverMatchContext{
		level:          level,
		tokens:         tokens,
		appTokens:      appTokens,
		publisherHints: publisherHints,
		exactTargets:   exactTargets,
	}

	seenDirs := make(map[string]struct{})
	seenExes := make(map[string]struct{})

	addDir := func(raw string) {
		norm := normalizeWinPath(raw)
		if norm == "" || isProtectedPath(norm) {
			return
		}
		if _, dup := seenDirs[norm]; !dup {
			seenDirs[norm] = struct{}{}
			ctx.appRootDirs = append(ctx.appRootDirs, norm)
		}

		// Step up past wrapper subfolders (e.g. AppData\Roaming\Zoom\bin -> AppData\Roaming\Zoom).
		base := strings.ToLower(filepath.Base(norm))
		if _, isWrapper := wrapperSubfolderNames[base]; isWrapper {
			parent := normalizeWinPath(filepath.Dir(norm))
			if parent != "" && !isProtectedPath(parent) {
				if _, parentMatched := matchFolderTokens(filepath.Base(parent), appTokens, exactTargets); parentMatched {
					if _, dup := seenDirs[parent]; !dup {
						seenDirs[parent] = struct{}{}
						ctx.appRootDirs = append(ctx.appRootDirs, parent)
					}
				}
			}
		}
	}

	addExe := func(raw string) {
		cleaned := strings.TrimSpace(strings.Trim(raw, `"`))
		if idx := strings.LastIndex(cleaned, ","); idx > 0 {
			cleaned = strings.TrimSpace(cleaned[:idx])
		}
		expanded := expandWindowsEnv(cleaned)
		norm := normalizeWinPath(expanded)
		if norm == "" || isProtectedPath(norm) || !strings.HasSuffix(norm, ".exe") {
			return
		}
		base := strings.ToLower(filepath.Base(norm))
		if base == "msiexec.exe" || base == "rundll32.exe" || base == "cmd.exe" || base == "powershell.exe" {
			return
		}
		if _, dup := seenExes[norm]; !dup {
			seenExes[norm] = struct{}{}
			ctx.exePaths = append(ctx.exePaths, norm)
		}
		addDir(filepath.Dir(norm))
	}

	if app.InstallLocation != "" {
		addDir(app.InstallLocation)
		if dirExists(app.InstallLocation) && !isProtectedPath(app.InstallLocation) {
			if entries, err := os.ReadDir(app.InstallLocation); err == nil {
				count := 0
				for _, entry := range entries {
					if entry.IsDir() {
						continue
					}
					if strings.EqualFold(filepath.Ext(entry.Name()), ".exe") {
						addExe(filepath.Join(app.InstallLocation, entry.Name()))
						count++
						if count >= 16 {
							break
						}
					}
				}
			}
		}
	}

	for _, cmd := range []string{app.UninstallString, app.QuietUninstallString} {
		if exe, _ := parseWindowsCommand(expandWindowsEnv(cmd)); exe != "" {
			addExe(exe)
		}
	}
	if app.DisplayIcon != "" {
		addExe(app.DisplayIcon)
	}

	ctx.exeNames = extractAppExeNames(app, ctx.exePaths)

	sort.Slice(ctx.appRootDirs, func(i, j int) bool {
		return len(ctx.appRootDirs[i]) < len(ctx.appRootDirs[j])
	})
	return ctx
}

var genericAppExeNames = map[string]struct{}{
	"uninstall.exe":  {},
	"uninst.exe":     {},
	"setup.exe":      {},
	"install.exe":    {},
	"installer.exe":  {},
	"update.exe":     {},
	"updater.exe":    {},
	"launcher.exe":   {},
	"helper.exe":     {},
	"service.exe":    {},
	"client.exe":     {},
	"app.exe":        {},
	"main.exe":       {},
	"start.exe":      {},
	"run.exe":        {},
	"msiexec.exe":    {},
	"rundll32.exe":   {},
	"cmd.exe":        {},
	"powershell.exe": {},
	"pwsh.exe":       {},
	"explorer.exe":   {},
	"svchost.exe":    {},
}

func extractPublisherHints(publisher string) []string {
	seen := make(map[string]struct{})
	add := func(raw string) {
		tok := strings.ToLower(strings.TrimSpace(raw))
		if len(tok) < 4 {
			return
		}
		if _, stop := tokenStopWords[tok]; stop {
			return
		}
		if _, suffix := vendorSuffixSet[tok]; suffix {
			return
		}
		seen[tok] = struct{}{}
	}

	rawPub := strings.TrimSpace(publisher)
	if rawPub != "" {
		add(rawPub)
		if cleaned := cleanVendorName(rawPub); cleaned != "" {
			add(cleaned)
		}
		words := strings.FieldsFunc(rawPub, func(r rune) bool {
			return !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_')
		})
		for _, w := range words {
			add(w)
		}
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

func extractAppExeNames(app InstalledApp, exePaths []string) []string {
	seen := make(map[string]struct{})
	addExe := func(base string) {
		norm := strings.ToLower(strings.TrimSpace(base))
		if norm == "" || !strings.HasSuffix(norm, ".exe") {
			return
		}
		if innoExeRegexp.MatchString(norm) {
			return
		}
		if _, generic := genericAppExeNames[norm]; generic {
			return
		}
		if len(strings.TrimSuffix(norm, ".exe")) < 3 {
			return
		}
		seen[norm] = struct{}{}
	}

	for _, p := range exePaths {
		addExe(filepath.Base(p))
	}

	parts := strings.Fields(strings.TrimSpace(app.Name))
	for len(parts) > 1 && versionRegexp.MatchString(strings.ToLower(parts[len(parts)-1])) {
		parts = parts[:len(parts)-1]
	}
	if len(parts) == 1 {
		stem := strings.ToLower(parts[0])
		if _, stop := tokenStopWords[stem]; !stop && len(stem) >= 4 {
			addExe(stem + ".exe")
		}
	}

	if loc := strings.TrimSpace(strings.Trim(app.InstallLocation, `"`)); loc != "" && !isProtectedPath(loc) {
		base := strings.ToLower(filepath.Base(filepath.Clean(loc)))
		if _, wrapper := wrapperSubfolderNames[base]; !wrapper && !strings.ContainsAny(base, " \t") && len(base) >= 4 {
			if _, stop := tokenStopWords[base]; !stop {
				addExe(base + ".exe")
			}
		}
	}

	out := make([]string, 0, len(seen))
	for name := range seen {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

func isExeBoundaryBefore(b byte) bool {
	switch b {
	case '\\', '/', ' ', '\t', '"', '\'', ':', '=':
		return true
	default:
		return false
	}
}

func isExeBoundaryAfter(b byte) bool {
	switch b {
	case ' ', '\t', '\r', '\n', '"', '\'', ',', ';', '\\', '/', 0:
		return true
	default:
		return false
	}
}

type indexedCommand struct {
	normExe  string
	lowerCmd string
}

func buildIndexedCommand(rawCmd string) indexedCommand {
	trimmed := strings.TrimSpace(rawCmd)
	if trimmed == "" {
		return indexedCommand{}
	}
	expanded := expandWindowsEnv(trimmed)
	lowerCmd := strings.ToLower(strings.ReplaceAll(expanded, "/", `\`))
	normExe := ""
	if exe, _ := parseWindowsCommand(expanded); exe != "" {
		if n := normalizeWinPath(exe); n != "" && !isProtectedPath(n) {
			normExe = n
		}
	}
	return indexedCommand{
		normExe:  normExe,
		lowerCmd: lowerCmd,
	}
}

func (m *leftoverMatchContext) matchesExeNamesLower(lower string) bool {
	if lower == "" || len(m.exeNames) == 0 {
		return false
	}
	for _, exeName := range m.exeNames {
		pos := 0
		for pos < len(lower) {
			idx := strings.Index(lower[pos:], exeName)
			if idx < 0 {
				break
			}
			absIdx := pos + idx
			endIdx := absIdx + len(exeName)
			beforeOK := absIdx == 0 || isExeBoundaryBefore(lower[absIdx-1])
			afterOK := endIdx == len(lower) || isExeBoundaryAfter(lower[endIdx])
			if beforeOK && afterOK {
				return true
			}
			pos = absIdx + 1
		}
	}
	return false
}

func (m *leftoverMatchContext) matchesExeReference(text string) bool {
	if m.matchesCommand(text) || m.matchesPath(text) {
		return true
	}
	trimmed := strings.TrimSpace(text)
	if trimmed == "" || len(m.exeNames) == 0 {
		return false
	}
	lower := strings.ToLower(strings.ReplaceAll(trimmed, "/", `\`))
	return m.matchesExeNamesLower(lower)
}

func (m *leftoverMatchContext) matchesIndexedExeReference(cmd indexedCommand, normPath string, lowerText string) bool {
	if m.matchesIndexedCommand(cmd) || m.matchesNormPath(normPath) {
		return true
	}
	return m.matchesExeNamesLower(lowerText)
}

func (m *leftoverMatchContext) matchesNormPath(norm string) bool {
	if norm == "" || isProtectedPath(norm) {
		return false
	}
	for _, exe := range m.exePaths {
		if norm == exe {
			return true
		}
	}
	for _, root := range m.appRootDirs {
		if norm == root || strings.HasPrefix(norm, root+`\`) {
			return true
		}
	}
	return false
}

func (m *leftoverMatchContext) matchesPath(raw string) bool {
	return m.matchesNormPath(normalizeWinPath(expandWindowsEnv(raw)))
}

func (m *leftoverMatchContext) matchesIndexedCommand(cmd indexedCommand) bool {
	if cmd.lowerCmd == "" {
		return false
	}
	if cmd.normExe != "" && m.matchesNormPath(cmd.normExe) {
		return true
	}
	for _, exe := range m.exePaths {
		if strings.Contains(cmd.lowerCmd, exe) {
			return true
		}
	}
	for _, root := range m.appRootDirs {
		if strings.Contains(cmd.lowerCmd, root+`\`) || strings.HasSuffix(cmd.lowerCmd, root) {
			return true
		}
	}
	return false
}

func (m *leftoverMatchContext) matchesCommand(rawCmd string) bool {
	return m.matchesIndexedCommand(buildIndexedCommand(rawCmd))
}

func isLeftoverExcluded(item LeftoverItem, settings AppSettings) bool {
	switch item.Kind {
	case LeftoverRegistry, LeftoverRegistryValue, LeftoverFirewall:
		norm := normalizeRegKeyPath(item.Path)
		hkcuAlias := ""
		if strings.HasPrefix(norm, `hku\`) {
			if mapped, blocked := mapHKUToHKCUForProtection(norm); !blocked {
				hkcuAlias = mapped
			}
		}
		for _, ex := range settings.ExcludedRegistryKeys {
			normEx := normalizeRegKeyPath(ex)
			if normEx == "" {
				continue
			}
			// Block deleting either descendants of an excluded key or ancestors that contain it.
			if norm == normEx || strings.HasPrefix(norm, normEx+`\`) || strings.HasPrefix(normEx, norm+`\`) {
				return true
			}
			if hkcuAlias != "" && (hkcuAlias == normEx || strings.HasPrefix(hkcuAlias, normEx+`\`) || strings.HasPrefix(normEx, hkcuAlias+`\`)) {
				return true
			}
		}
	case LeftoverFile, LeftoverFolder, LeftoverShortcut:
		norm := normalizeWinPath(item.Path)
		if norm == "" {
			return false
		}
		for _, ex := range settings.ExcludedFolders {
			normEx := normalizeWinPath(ex)
			if normEx == "" {
				continue
			}
			// Block deleting either descendants of an excluded folder or ancestors that contain it.
			if norm == normEx || strings.HasPrefix(norm, normEx+`\`) || strings.HasPrefix(normEx, norm+`\`) {
				return true
			}
		}
	}
	return false
}

func buildExactNameSet(appName, installLoc string) map[string]struct{} {
	set := make(map[string]struct{})
	if norm := strings.ToLower(strings.TrimSpace(appName)); len(norm) >= 4 {
		set[norm] = struct{}{}
	}
	if installLoc != "" && !isProtectedPath(installLoc) {
		base := strings.ToLower(filepath.Base(filepath.Clean(installLoc)))
		if len(base) >= 4 {
			if _, isWrapper := wrapperSubfolderNames[base]; !isWrapper {
				set[base] = struct{}{}
			}
		}
	}
	return set
}

var winEnvVarRegexp = regexp.MustCompile(`%([^%]+)%`)

func expandWindowsEnv(raw string) string {
	expanded := winEnvVarRegexp.ReplaceAllStringFunc(raw, func(match string) string {
		name := match[1 : len(match)-1]
		if val := os.Getenv(name); val != "" {
			return val
		}
		return match
	})
	if strings.HasPrefix(strings.ToLower(expanded), `\systemroot\`) {
		expanded = windowsRootDir() + expanded[len(`\systemroot`):]
	}
	return expanded
}

func isDedicatedAppInstallDir(dir string) bool {
	norm := normalizeWinPath(dir)
	if norm == "" || isProtectedPath(norm) {
		return false
	}
	_, sysDrive := normalizedWinDirAndDrive()
	appRoots := []string{
		sysDrive + `\program files`,
		sysDrive + `\program files (x86)`,
		sysDrive + `\programdata`,
	}
	for _, envName := range []string{"ProgramFiles", "ProgramFiles(x86)", "ProgramW6432", "ProgramData", "APPDATA", "LOCALAPPDATA"} {
		if val := normalizeWinPath(os.Getenv(envName)); val != "" {
			appRoots = append(appRoots, val)
		}
	}
	if localApp := normalizeWinPath(os.Getenv("LOCALAPPDATA")); localApp != "" {
		appRoots = append(appRoots, localApp+`\programs`)
	}
	for _, root := range appRoots {
		if root != "" && strings.HasPrefix(norm, root+`\`) {
			return true
		}
	}
	return false
}

func scanForcedTarget(ctx context.Context, targetPath string, settings AppSettings) ([]LeftoverItem, error) {
	return scanForcedTargetWithCache(ctx, targetPath, settings, nil)
}

func scanForcedTargetWithCache(ctx context.Context, targetPath string, settings AppSettings, cache *systemCache) ([]LeftoverItem, error) {
	if hasUnsafePathChars(targetPath) {
		return nil, fmt.Errorf("cannot target unsafe path")
	}
	cleaned := filepath.Clean(strings.TrimSpace(strings.Trim(targetPath, `"`)))
	if cleaned == "" || isProtectedPath(cleaned) {
		return nil, fmt.Errorf("cannot target empty or protected system path")
	}

	info, err := os.Stat(cleaned)
	if err != nil {
		return nil, fmt.Errorf("target path not found: %w", err)
	}

	apps, _ := cache.getAppsLight(ctx, func(c context.Context) ([]InstalledApp, error) {
		return listInstalledAppsLight(c, settings)
	})
	normTarget := normalizeWinPath(cleaned)

	var installLoc string
	var appName string
	var seedItems []LeftoverItem

	if info.IsDir() {
		installLoc = cleaned
		appName = filepath.Base(cleaned)
		seedItems = append(seedItems, LeftoverItem{
			Kind:   LeftoverFolder,
			Path:   cleaned,
			Risk:   RiskSafe,
			Reason: "Selected forced uninstall folder",
		})
	} else {
		appName = strings.TrimSuffix(filepath.Base(cleaned), filepath.Ext(cleaned))
		parent := filepath.Dir(cleaned)
		normParent := normalizeWinPath(parent)
		if !isProtectedPath(parent) && isDedicatedAppInstallDir(parent) {
			installLoc = parent
		} else if !isProtectedPath(parent) && normParent != "" {
			for _, existing := range apps {
				if normalizeWinPath(existing.InstallLocation) == normParent {
					installLoc = parent
					break
				}
			}
		}
		seedItems = append(seedItems, LeftoverItem{
			Kind:      LeftoverFile,
			Path:      cleaned,
			SizeBytes: info.Size(),
			Risk:      RiskSafe,
			Reason:    "Selected forced uninstall executable",
		})
	}

	synthetic := InstalledApp{
		Name:            appName,
		InstallLocation: installLoc,
	}

	normLoc := normalizeWinPath(installLoc)
	for _, existing := range apps {
		unExe, _ := parseWindowsCommand(expandWindowsEnv(existing.UninstallString))
		normUnExe := normalizeWinPath(unExe)
		if normalizeWinPath(existing.InstallLocation) == normTarget ||
			(normLoc != "" && normalizeWinPath(existing.InstallLocation) == normLoc) ||
			(normUnExe != "" && (normUnExe == normTarget || strings.HasPrefix(normUnExe, normTarget+`\`))) {
			synthetic.Publisher = existing.Publisher
			if existing.RegistryKey != "" && !isProtectedRegistryKey(existing.RegistryKey) {
				seedItems = append(seedItems, LeftoverItem{
					Kind:   LeftoverRegistry,
					Path:   existing.RegistryKey,
					Risk:   RiskSafe,
					Reason: "Matching uninstall registry key",
				})
			}
		}
	}

	scanned, err := scanAppLeftoversWithCache(ctx, synthetic, "moderate", settings, cache)
	if err != nil {
		return nil, err
	}

	combined := append(seedItems, scanned...)
	filtered := make([]LeftoverItem, 0, len(combined))
	for _, item := range combined {
		if isLeftoverExcluded(item, settings) {
			continue
		}
		filtered = append(filtered, item)
	}
	deduped := deduplicateLeftovers(filtered)
	populateLeftoverMetadata(ctx, deduped)
	return deduped, nil
}
