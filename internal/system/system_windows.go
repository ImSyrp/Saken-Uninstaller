//go:build windows

package system

import (
	"context"
	"fmt"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

type windowsProvider struct {
	mu                 sync.RWMutex
	settings           AppSettings
	cachedApps         []InstalledApp
	upgrades           *wingetUpgradeRegistry
	cache              *systemCache
	enrichMu           sync.Mutex
	enrichCancel       context.CancelFunc
	enrichGen          uint64
	enrichRunning      bool
	enrichWorking      []InstalledApp
	enrichListeners    []func([]AppEnrichPatch)
	uwpEnrichMu        sync.Mutex
	uwpEnrichCancel    context.CancelFunc
	uwpEnrichGen       uint64
	uwpEnrichRunning   bool
	uwpEnrichWorking   []WindowsApp
	uwpEnrichListeners []func([]WindowsAppSizePatch)
}

// NewProvider returns the Windows implementation of Provider.
func NewProvider() Provider {
	return &windowsProvider{
		settings: DefaultSettings(),
		upgrades: newWingetUpgradeRegistry(),
		cache:    newSystemCache(),
	}
}

func (p *windowsProvider) ApplySettings(settings AppSettings) {
	p.mu.Lock()
	p.settings = settings
	p.mu.Unlock()
	p.InvalidateCache("apps")
	p.cache.invalidate("junk")
	p.cache.invalidate("devCaches")
	p.cache.invalidate("radar")
	p.cache.invalidate("diagnostics")
	updateActiveHunterSettings(settings)
}

func (p *windowsProvider) InvalidateCache(scope string) {
	if scope == "apps" || scope == "all" || scope == "" {
		p.cancelAppEnrichment()
	}
	if scope == "windowsApps" || scope == "all" || scope == "" {
		p.cancelUWPEnrichment()
	}
	p.cache.invalidate(scope)
}

func (p *windowsProvider) cancelAppEnrichment() {
	p.enrichMu.Lock()
	p.enrichGen++
	if p.enrichCancel != nil {
		p.enrichCancel()
		p.enrichCancel = nil
	}
	p.enrichRunning = false
	p.enrichWorking = nil
	p.enrichListeners = nil
	p.enrichMu.Unlock()
}

func (p *windowsProvider) cancelUWPEnrichment() {
	p.uwpEnrichMu.Lock()
	p.uwpEnrichGen++
	if p.uwpEnrichCancel != nil {
		p.uwpEnrichCancel()
		p.uwpEnrichCancel = nil
	}
	p.uwpEnrichRunning = false
	p.uwpEnrichWorking = nil
	p.uwpEnrichListeners = nil
	p.uwpEnrichMu.Unlock()
}

func (p *windowsProvider) getSettings() AppSettings {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.settings
}

func (p *windowsProvider) PlatformInfo() PlatformInfo {
	osName, osBuild := readWindowsVersion()
	return PlatformInfo{
		OS:         runtime.GOOS,
		Arch:       runtime.GOARCH,
		OSName:     osName,
		OSBuild:    osBuild,
		IsElevated: windows.GetCurrentProcessToken().IsElevated(),
		Supported:  true,
	}
}

func readWindowsVersion() (string, string) {
	const currentVersionKey = `SOFTWARE\Microsoft\Windows NT\CurrentVersion`
	key, err := registry.OpenKey(registry.LOCAL_MACHINE, currentVersionKey, registry.QUERY_VALUE)
	if err != nil {
		return "Windows", ""
	}
	defer key.Close()

	productName, _, _ := key.GetStringValue("ProductName")
	displayVersion, _, _ := key.GetStringValue("DisplayVersion")
	buildNumber, _, _ := key.GetStringValue("CurrentBuildNumber")
	if buildNumber == "" {
		buildNumber, _, _ = key.GetStringValue("CurrentBuild")
	}

	if productName == "" {
		productName = "Windows"
	}
	// Windows 11 still reports "Windows 10" in ProductName; builds >= 22000 are Windows 11.
	if build, convErr := strconv.Atoi(buildNumber); convErr == nil && build >= 22000 {
		if strings.HasPrefix(productName, "Windows 10") {
			productName = strings.Replace(productName, "Windows 10", "Windows 11", 1)
		}
	}
	if displayVersion != "" {
		productName = productName + " " + displayVersion
	}
	return productName, buildNumber
}

func (p *windowsProvider) GetInstalledApps(ctx context.Context) ([]InstalledApp, error) {
	apps, err := p.cache.getAppsFull(ctx, func(c context.Context) ([]InstalledApp, error) {
		return listInstalledApps(c, p.getSettings())
	})
	if err == nil {
		p.mu.Lock()
		p.cachedApps = cloneInstalledApps(apps)
		p.mu.Unlock()
	}
	return apps, err
}

func (p *windowsProvider) GetInstalledAppsFast(ctx context.Context, onPatch func([]AppEnrichPatch)) ([]InstalledApp, error) {
	if cached, ok := p.cache.appsFull.get(); ok {
		return cloneInstalledApps(cached), nil
	}

	p.enrichMu.Lock()
	if p.enrichRunning && len(p.enrichWorking) > 0 {
		snap := cloneInstalledApps(p.enrichWorking)
		if onPatch != nil {
			p.enrichListeners = append(p.enrichListeners, onPatch)
		}
		p.enrichMu.Unlock()
		return snap, nil
	}
	p.enrichMu.Unlock()

	apps, err := p.cache.getAppsLight(ctx, func(runCtx context.Context) ([]InstalledApp, error) {
		lightApps, _, lightErr := listInstalledAppsFast(runCtx, p.getSettings())
		return lightApps, lightErr
	})
	if err != nil {
		return nil, err
	}

	if cached, ok := p.cache.appsFull.get(); ok {
		return cloneInstalledApps(cached), nil
	}

	p.mu.Lock()
	if len(p.cachedApps) == 0 {
		p.cachedApps = cloneInstalledApps(apps)
	}
	p.mu.Unlock()

	if len(apps) == 0 {
		p.cache.setAppsFull(apps)
		return apps, nil
	}

	p.enrichMu.Lock()
	if cached, ok := p.cache.appsFull.get(); ok {
		p.enrichMu.Unlock()
		return cloneInstalledApps(cached), nil
	}
	if p.enrichRunning && len(p.enrichWorking) > 0 {
		snap := cloneInstalledApps(p.enrichWorking)
		if onPatch != nil {
			p.enrichListeners = append(p.enrichListeners, onPatch)
		}
		p.enrichMu.Unlock()
		return snap, nil
	}
	p.enrichGen++
	gen := p.enrichGen
	streamCtx, cancel := context.WithCancel(context.Background())
	p.enrichCancel = cancel
	p.enrichRunning = true
	working := cloneInstalledApps(apps)
	p.enrichWorking = working
	if onPatch != nil {
		p.enrichListeners = []func([]AppEnrichPatch){onPatch}
	} else {
		p.enrichListeners = nil
	}
	p.enrichMu.Unlock()

	pending := make([]int, len(working))
	idxByID := make(map[string]int, len(working))
	for i := range working {
		pending[i] = i
		idxByID[working[i].ID] = i
	}

	go func() {
		defer cancel()
		streamEnrichInstalledApps(streamCtx, cloneInstalledApps(working), pending, func(batch []AppEnrichPatch) {
			p.enrichMu.Lock()
			if p.enrichGen != gen || streamCtx.Err() != nil {
				p.enrichMu.Unlock()
				return
			}
			for _, pt := range batch {
				if idx, ok := idxByID[pt.ID]; ok {
					p.enrichWorking[idx].SizeBytes = pt.SizeBytes
					p.enrichWorking[idx].OpenLocation = pt.OpenLocation
					p.enrichWorking[idx].InstallDate = pt.InstallDate
					p.enrichWorking[idx].IconDataURI = pt.IconDataURI
					p.enrichWorking[idx].IsOrphaned = pt.IsOrphaned
					p.enrichWorking[idx].SignatureStatus = pt.SignatureStatus
					p.enrichWorking[idx].SignatureSigner = pt.SignatureSigner
					p.enrichWorking[idx].BundleFlag = pt.BundleFlag
					p.enrichWorking[idx].BundleReason = pt.BundleReason
				}
			}
			var listeners []func([]AppEnrichPatch)
			if len(p.enrichListeners) > 0 {
				listeners = make([]func([]AppEnrichPatch), len(p.enrichListeners))
				copy(listeners, p.enrichListeners)
			}
			p.enrichMu.Unlock()

			for _, fn := range listeners {
				fn(batch)
			}
		})

		p.enrichMu.Lock()
		isCurrent := p.enrichGen == gen && streamCtx.Err() == nil
		var finalWorking []InstalledApp
		var lateListeners []func([]AppEnrichPatch)
		if isCurrent {
			finalWorking = cloneInstalledApps(p.enrichWorking)
			if len(p.enrichListeners) > 0 {
				lateListeners = make([]func([]AppEnrichPatch), len(p.enrichListeners))
				copy(lateListeners, p.enrichListeners)
			}
		}
		if p.enrichGen == gen {
			p.enrichRunning = false
			p.enrichWorking = nil
			p.enrichListeners = nil
			p.enrichCancel = nil
		}
		p.enrichMu.Unlock()

		if !isCurrent {
			return
		}
		if flaggedIDs := ApplyCoInstallBundleHeuristics(finalWorking, collectAppInstallTimestamps(finalWorking)); len(flaggedIDs) > 0 && len(lateListeners) > 0 {
			flaggedSet := make(map[string]struct{}, len(flaggedIDs))
			for _, id := range flaggedIDs {
				flaggedSet[id] = struct{}{}
			}
			var latePatches []AppEnrichPatch
			for _, app := range finalWorking {
				if _, ok := flaggedSet[app.ID]; ok {
					latePatches = append(latePatches, AppEnrichPatch{
						ID:              app.ID,
						SizeBytes:       app.SizeBytes,
						OpenLocation:    app.OpenLocation,
						InstallDate:     app.InstallDate,
						IconDataURI:     app.IconDataURI,
						IsOrphaned:      app.IsOrphaned,
						SignatureStatus: app.SignatureStatus,
						SignatureSigner: app.SignatureSigner,
						BundleFlag:      app.BundleFlag,
						BundleReason:    app.BundleReason,
					})
				}
			}
			for _, fn := range lateListeners {
				fn(latePatches)
			}
		}
		p.cache.setAppsFull(finalWorking)
		p.mu.Lock()
		p.cachedApps = cloneInstalledApps(finalWorking)
		p.mu.Unlock()
	}()

	return cloneInstalledApps(apps), nil
}

func (p *windowsProvider) ScanLeftovers(ctx context.Context, app InstalledApp) ([]LeftoverItem, error) {
	return scanAppLeftoversWithCache(ctx, app, "advanced", p.getSettings(), p.cache)
}

func (p *windowsProvider) ScanLeftoversWithLevel(ctx context.Context, app InstalledApp, level string) ([]LeftoverItem, error) {
	return scanAppLeftoversWithCache(ctx, app, level, p.getSettings(), p.cache)
}

func (p *windowsProvider) ScanBatchLeftovers(ctx context.Context, apps []InstalledApp, level string) ([]LeftoverItem, error) {
	return scanBatchAppLeftoversWithCache(ctx, apps, level, p.getSettings(), p.cache)
}

func (p *windowsProvider) WarmLeftoverIndex(ctx context.Context) {
	go func() {
		bgCtx := context.Background()
		if ctx != nil && ctx.Err() != nil {
			return
		}
		_, _ = p.cache.getLeftoverModerateIndex(bgCtx)
	}()
}

func (p *windowsProvider) InspectLeftoverItem(ctx context.Context, item LeftoverItem) ([]LeftoverDetailEntry, error) {
	return inspectLeftoverItem(ctx, item)
}

func (p *windowsProvider) ScanForcedTarget(ctx context.Context, targetPath string) ([]LeftoverItem, error) {
	return scanForcedTargetWithCache(ctx, targetPath, p.getSettings(), p.cache)
}

func (p *windowsProvider) PreviewUninstallCommand(app InstalledApp, quiet bool) UninstallPreview {
	return previewUninstallCommand(app, quiet)
}

func (p *windowsProvider) CreateRestorePoint(ctx context.Context, description string) error {
	return createSystemRestorePoint(ctx, description)
}

func (p *windowsProvider) BackupAppRegistry(app InstalledApp, backupDir string) (string, error) {
	return backupAppRegistry(app, backupDir)
}

func (p *windowsProvider) UninstallApp(ctx context.Context, app InstalledApp, opts UninstallOptions, backupDir string) error {
	settings := p.getSettings()
	if strings.TrimSpace(settings.PreUninstallHook) != "" {
		if hookErr := runUninstallHook(ctx, "pre", settings.PreUninstallHook, app); hookErr != nil {
			return hookErr
		}
	}
	appCtx, cancel := context.WithCancel(ctx)
	entry, unregister := registerActiveUninstall(app.ID, cancel)
	defer func() {
		unregister()
		cancel()
	}()

	err := runUninstall(appCtx, app, opts, backupDir, settings)
	if entry.terminated.Load() {
		err = fmt.Errorf("uninstaller terminated by user (%s)", app.Name)
	} else if err == nil && strings.TrimSpace(settings.PostUninstallHook) != "" {
		_ = runUninstallHook(ctx, "post", settings.PostUninstallHook, app)
	}

	p.cache.invalidate("leftovers")
	p.cache.invalidate("mft")
	if err == nil {
		p.InvalidateCache("apps")
		p.cache.invalidate("startup")
		p.cache.invalidate("orphans")
		p.cache.invalidate("diagnostics")
	}
	return err
}

func (p *windowsProvider) BatchUninstallApps(ctx context.Context, req BatchUninstallRequest, backupDir string, onProgress func(BatchUninstallProgressEvent)) (BatchUninstallResult, error) {
	res, err := runBatchUninstallWithProgress(ctx, req, backupDir, p.getSettings(), onProgress)
	if len(res.CompletedAppIDs) > 0 || len(res.TerminatedAppIDs) > 0 {
		p.InvalidateCache("apps")
		p.cache.invalidate("leftovers")
		p.cache.invalidate("startup")
		p.cache.invalidate("orphans")
		p.cache.invalidate("diagnostics")
		p.cache.invalidate("mft")
	}
	return res, err
}

func (p *windowsProvider) TerminateActiveUninstall(appID string) error {
	return terminateActiveUninstall(appID)
}

func (p *windowsProvider) RemoveLeftovers(ctx context.Context, items []LeftoverItem, backupDir string, createBackup bool, subject string) (CleanResult, error) {
	res, err := removeSelectedLeftoversWithProgress(ctx, items, backupDir, createBackup, subject, p.getSettings(), nil)
	if res.RemovedCount > 0 {
		p.InvalidateCache("apps")
		p.cache.invalidate("startup")
		p.cache.invalidate("leftovers")
		p.cache.invalidate("orphans")
		p.cache.invalidate("diagnostics")
		p.cache.invalidate("mft")
	}
	return res, err
}

func (p *windowsProvider) RemoveLeftoversWithProgress(ctx context.Context, items []LeftoverItem, backupDir string, createBackup bool, subject string, onProgress func(JunkProgressEvent)) (CleanResult, error) {
	res, err := removeSelectedLeftoversWithProgress(ctx, items, backupDir, createBackup, subject, p.getSettings(), onProgress)
	if res.RemovedCount > 0 {
		p.InvalidateCache("apps")
		p.cache.invalidate("startup")
		p.cache.invalidate("leftovers")
		p.cache.invalidate("orphans")
		p.cache.invalidate("diagnostics")
		p.cache.invalidate("mft")
	}
	return res, err
}

func (p *windowsProvider) ScanJunk(ctx context.Context) ([]JunkCategory, error) {
	settings := p.getSettings()
	var (
		wg      sync.WaitGroup
		sysCats []JunkCategory
		sysErr  error
		brCats  []JunkCategory
		brErr   error
	)
	wg.Add(2)
	go func() {
		defer wg.Done()
		sysCats, sysErr = p.cache.getSystemJunk(ctx, func(c context.Context) ([]JunkCategory, error) {
			return scanJunkCategoriesForScope(c, settings, junkScopeSystem)
		})
	}()
	go func() {
		defer wg.Done()
		brCats, brErr = p.cache.getBrowserJunk(ctx, func(c context.Context) ([]JunkCategory, error) {
			return scanJunkCategoriesForScope(c, settings, junkScopeBrowser)
		})
	}()
	wg.Wait()

	if sysErr != nil && brErr != nil {
		return nil, sysErr
	}
	out := make([]JunkCategory, 0, len(sysCats)+len(brCats))
	out = append(out, sysCats...)
	out = append(out, brCats...)
	sort.Slice(out, func(i, j int) bool {
		if out[i].SizeBytes != out[j].SizeBytes {
			return out[i].SizeBytes > out[j].SizeBytes
		}
		return out[i].Name < out[j].Name
	})
	return out, nil
}

func (p *windowsProvider) ScanSystemJunk(ctx context.Context) ([]JunkCategory, error) {
	settings := p.getSettings()
	return p.cache.getSystemJunk(ctx, func(c context.Context) ([]JunkCategory, error) {
		return scanJunkCategoriesForScope(c, settings, junkScopeSystem)
	})
}

func (p *windowsProvider) ScanBrowserJunk(ctx context.Context) ([]JunkCategory, error) {
	settings := p.getSettings()
	return p.cache.getBrowserJunk(ctx, func(c context.Context) ([]JunkCategory, error) {
		return scanJunkCategoriesForScope(c, settings, junkScopeBrowser)
	})
}

func (p *windowsProvider) CleanJunk(ctx context.Context, categoryIDs []string) (CleanResult, error) {
	res, err := cleanJunkCategoriesWithProgress(ctx, categoryIDs, p.getSettings(), nil)
	if res.RemovedCount > 0 {
		p.cache.invalidate("junk")
		p.cache.invalidate("diagnostics")
		p.cache.invalidate("mft")
	}
	return res, err
}

func (p *windowsProvider) CleanJunkWithProgress(ctx context.Context, categoryIDs []string, onProgress func(JunkProgressEvent)) (CleanResult, error) {
	res, err := cleanJunkCategoriesWithProgress(ctx, categoryIDs, p.getSettings(), onProgress)
	if res.RemovedCount > 0 {
		p.cache.invalidate("junk")
		p.cache.invalidate("diagnostics")
		p.cache.invalidate("mft")
	}
	return res, err
}

func (p *windowsProvider) GetStartupItems(ctx context.Context) ([]StartupItem, error) {
	return p.cache.getStartupItems(ctx, listStartupItems)
}

func (p *windowsProvider) SetStartupEnabled(ctx context.Context, item StartupItem, enabled bool) error {
	err := setStartupItemEnabled(ctx, item, enabled)
	if err == nil {
		p.cache.invalidate("startup")
		p.cache.invalidate("diagnostics")
	}
	return err
}

func (p *windowsProvider) StopStartupItem(ctx context.Context, item StartupItem) error {
	err := stopStartupItem(ctx, item)
	if err == nil {
		p.cache.invalidate("startup")
		p.cache.invalidate("diagnostics")
	}
	return err
}

func (p *windowsProvider) GetWhitelistedStartupIDs() ([]string, error) {
	return getWhitelistedStartupIDs()
}

func (p *windowsProvider) WhitelistStartupItem(id string) error {
	return whitelistStartupItem(id)
}

func (p *windowsProvider) RestoreStartupItem(id string) error {
	return restoreStartupItem(id)
}

func (p *windowsProvider) GetWindowsTools() []WindowsTool {
	return getWindowsTools()
}

func (p *windowsProvider) LaunchWindowsTool(toolID string) error {
	return launchWindowsTool(toolID)
}

func (p *windowsProvider) GetWindowsApps(ctx context.Context) ([]WindowsApp, error) {
	return p.cache.getWindowsApps(ctx, listWindowsApps)
}

func (p *windowsProvider) GetWindowsAppsFast(ctx context.Context, onPatch func([]WindowsAppSizePatch)) ([]WindowsApp, error) {
	if cached, ok := p.cache.winApps.get(); ok {
		return cloneWindowsApps(cached), nil
	}

	p.uwpEnrichMu.Lock()
	if p.uwpEnrichRunning && len(p.uwpEnrichWorking) > 0 {
		snap := cloneWindowsApps(p.uwpEnrichWorking)
		if onPatch != nil {
			p.uwpEnrichListeners = append(p.uwpEnrichListeners, onPatch)
		}
		p.uwpEnrichMu.Unlock()
		return snap, nil
	}
	p.uwpEnrichMu.Unlock()

	apps, err := listWindowsAppsNativeLight(ctx)
	if err != nil {
		return nil, err
	}

	needSizing := false
	for _, app := range apps {
		if app.SizeBytes == 0 && app.InstallLocation != "" && !isProtectedPath(app.InstallLocation) {
			needSizing = true
			break
		}
	}
	if !needSizing {
		p.cache.setWindowsApps(apps)
		return apps, nil
	}

	p.uwpEnrichMu.Lock()
	if cached, ok := p.cache.winApps.get(); ok {
		p.uwpEnrichMu.Unlock()
		return cloneWindowsApps(cached), nil
	}
	if p.uwpEnrichRunning && len(p.uwpEnrichWorking) > 0 {
		snap := cloneWindowsApps(p.uwpEnrichWorking)
		if onPatch != nil {
			p.uwpEnrichListeners = append(p.uwpEnrichListeners, onPatch)
		}
		p.uwpEnrichMu.Unlock()
		return snap, nil
	}
	p.uwpEnrichGen++
	gen := p.uwpEnrichGen
	streamCtx, cancel := context.WithCancel(context.Background())
	p.uwpEnrichCancel = cancel
	p.uwpEnrichRunning = true
	working := cloneWindowsApps(apps)
	p.uwpEnrichWorking = working
	if onPatch != nil {
		p.uwpEnrichListeners = []func([]WindowsAppSizePatch){onPatch}
	} else {
		p.uwpEnrichListeners = nil
	}
	p.uwpEnrichMu.Unlock()

	go func() {
		defer cancel()
		workers := minInt(optimalDriveWorkers(windowsRootDir()), 8)
		sizes := runIndexedWorkers(streamCtx, workers, len(working), func(idx int) int64 {
			loc := working[idx].InstallLocation
			if working[idx].SizeBytes > 0 || loc == "" || isProtectedPath(loc) {
				return working[idx].SizeBytes
			}
			return computeDirSize(streamCtx, loc, 15000)
		})

		p.uwpEnrichMu.Lock()
		isCurrent := p.uwpEnrichGen == gen && streamCtx.Err() == nil
		var patches []WindowsAppSizePatch
		var listeners []func([]WindowsAppSizePatch)
		var finalWorking []WindowsApp
		if isCurrent {
			patches = make([]WindowsAppSizePatch, 0, len(p.uwpEnrichWorking))
			for idx, sz := range sizes {
				if sz != p.uwpEnrichWorking[idx].SizeBytes {
					p.uwpEnrichWorking[idx].SizeBytes = sz
					patches = append(patches, WindowsAppSizePatch{
						ID:        p.uwpEnrichWorking[idx].ID,
						SizeBytes: sz,
					})
				}
			}
			finalWorking = cloneWindowsApps(p.uwpEnrichWorking)
			if len(p.uwpEnrichListeners) > 0 {
				listeners = make([]func([]WindowsAppSizePatch), len(p.uwpEnrichListeners))
				copy(listeners, p.uwpEnrichListeners)
			}
		}
		if p.uwpEnrichGen == gen {
			p.uwpEnrichRunning = false
			p.uwpEnrichWorking = nil
			p.uwpEnrichListeners = nil
			p.uwpEnrichCancel = nil
		}
		p.uwpEnrichMu.Unlock()

		if !isCurrent {
			return
		}
		p.cache.setWindowsApps(finalWorking)
		if len(patches) > 0 {
			for _, fn := range listeners {
				fn(patches)
			}
		}
	}()

	return cloneWindowsApps(apps), nil
}

func (p *windowsProvider) RemoveWindowsApp(ctx context.Context, packageFullName string) error {
	err := removeWindowsApp(ctx, packageFullName)
	if err == nil {
		p.cancelUWPEnrichment()
		p.cache.invalidate("windowsApps")
		p.cache.invalidate("diagnostics")
	}
	return err
}

func (p *windowsProvider) RemoveWindowsAppsWithProgress(ctx context.Context, apps []WindowsApp, onProgress func(JunkProgressEvent)) (CleanResult, error) {
	res, err := removeWindowsAppsWithProgress(ctx, apps, onProgress)
	if res.RemovedCount > 0 {
		p.cancelUWPEnrichment()
		p.cache.invalidate("windowsApps")
		p.cache.invalidate("diagnostics")
	}
	return res, err
}

func (p *windowsProvider) ScanWindowsAppLeftovers(ctx context.Context, app WindowsApp) ([]LeftoverItem, error) {
	return scanWindowsAppLeftovers(ctx, app, p.getSettings())
}

func (p *windowsProvider) ScanBatchWindowsAppLeftovers(ctx context.Context, apps []WindowsApp) ([]LeftoverItem, error) {
	return scanBatchWindowsAppLeftovers(ctx, apps, p.getSettings())
}

func (p *windowsProvider) RelaunchElevated(args string) error {
	return relaunchElevated(args)
}

func (p *windowsProvider) RunDiagnostics(ctx context.Context) (DiagnosticReport, error) {
	return runSystemDiagnosticsWithCache(ctx, p.getSettings(), p.cache)
}

func (p *windowsProvider) ScanSpaceRadar(ctx context.Context, rootPath string, minFileMB int) (SpaceRadarReport, error) {
	return scanSpaceRadarWithCache(ctx, rootPath, minFileMB, p.getSettings(), p.cache)
}

func (p *windowsProvider) ScanDuplicateFiles(ctx context.Context, rootPath string, minFileMB int) (DuplicateScanReport, error) {
	return scanDuplicateFilesWithCache(ctx, rootPath, minFileMB, p.cache)
}

func (p *windowsProvider) ScanDevGamingCaches(ctx context.Context) ([]JunkCategory, error) {
	settings := p.getSettings()
	return p.cache.getDevGamingCaches(ctx, func(c context.Context) ([]JunkCategory, error) {
		return scanDevGamingCaches(c, settings)
	})
}

func (p *windowsProvider) CleanDevGamingCaches(ctx context.Context, categoryIDs []string) (CleanResult, error) {
	res, err := cleanDevGamingCachesWithProgress(ctx, categoryIDs, p.getSettings(), nil)
	if res.RemovedCount > 0 {
		p.cache.invalidate("devCaches")
		p.cache.invalidate("diagnostics")
		p.cache.invalidate("radar")
	}
	return res, err
}

func (p *windowsProvider) CleanDevGamingCachesWithProgress(ctx context.Context, categoryIDs []string, onProgress func(JunkProgressEvent)) (CleanResult, error) {
	res, err := cleanDevGamingCachesWithProgress(ctx, categoryIDs, p.getSettings(), onProgress)
	if res.RemovedCount > 0 {
		p.cache.invalidate("devCaches")
		p.cache.invalidate("diagnostics")
		p.cache.invalidate("radar")
	}
	return res, err
}

func (p *windowsProvider) TrashFiles(paths []string) (CleanResult, error) {
	res, err := trashFilesToRecycleBinWithProgress(context.Background(), paths, nil)
	if res.RemovedCount > 0 {
		p.cache.invalidate("radar")
	}
	return res, err
}

func (p *windowsProvider) TrashFilesWithProgress(ctx context.Context, paths []string, onProgress func(JunkProgressEvent)) (CleanResult, error) {
	res, err := trashFilesToRecycleBinWithProgress(ctx, paths, onProgress)
	if res.RemovedCount > 0 {
		p.cache.invalidate("radar")
	}
	return res, err
}

func (p *windowsProvider) RevealInExplorer(path string) error {
	return revealFileInExplorer(path)
}

func (p *windowsProvider) ListTargetCandidates(ctx context.Context) ([]TargetCandidate, error) {
	return p.cache.getTargetCandidates(ctx, listTargetCandidates)
}

func (p *windowsProvider) InspectTarget(ctx context.Context, targetPath string) (TargetInspection, error) {
	return inspectTargetPathWithCache(ctx, targetPath, p.getSettings(), p.cache)
}

func (p *windowsProvider) StartHunterMode(ctx context.Context, onEvent func(HunterActionEvent)) error {
	return startHunterMode(ctx, p.getSettings(), onEvent)
}

func (p *windowsProvider) StopHunterMode() {
	stopHunterMode()
}

func (p *windowsProvider) KillTargetProcess(exePath string) error {
	return killTargetProcess(exePath)
}

func (p *windowsProvider) KillAndDeleteTarget(exePath string, shortcutPath string) (CleanResult, error) {
	res, err := killAndDeleteTarget(exePath, shortcutPath)
	if res.RemovedCount > 0 {
		p.InvalidateCache("apps")
		p.cache.invalidate("startup")
	}
	return res, err
}

func (p *windowsProvider) ScanOrphanedFolders(ctx context.Context) ([]OrphanedFolderItem, error) {
	settings := p.getSettings()
	return p.cache.getOrphanedFolders(ctx, func(c context.Context) ([]OrphanedFolderItem, error) {
		return scanOrphanedProgramFoldersWithCache(c, settings, p.cache)
	})
}

func (p *windowsProvider) CleanOrphanedFolders(paths []string, backupDir string) (CleanResult, error) {
	res, err := cleanOrphanedFoldersWithProgress(context.Background(), paths, backupDir, nil)
	if res.RemovedCount > 0 {
		p.cache.invalidate("orphans")
		p.cache.invalidate("mft")
	}
	return res, err
}

func (p *windowsProvider) CleanOrphanedFoldersWithProgress(ctx context.Context, paths []string, backupDir string, onProgress func(JunkProgressEvent)) (CleanResult, error) {
	res, err := cleanOrphanedFoldersWithProgress(ctx, paths, backupDir, onProgress)
	if res.RemovedCount > 0 {
		p.cache.invalidate("orphans")
		p.cache.invalidate("mft")
	}
	return res, err
}

func (p *windowsProvider) IgnoreOrphanedFolder(path string) error {
	err := ignoreOrphanedFolder(path)
	if err == nil {
		p.cache.invalidate("orphans")
	}
	return err
}

func (p *windowsProvider) GetIgnoredOrphanedFolders(ctx context.Context) ([]OrphanedFolderItem, error) {
	return listIgnoredOrphanedFolders(ctx)
}

func (p *windowsProvider) RestoreOrphanedFolder(path string) error {
	err := restoreOrphanedFolder(path)
	if err == nil {
		p.cache.invalidate("orphans")
	}
	return err
}

func (p *windowsProvider) InspectOrphanedFolder(ctx context.Context, folderPath string) (OrphanedFolderInspection, error) {
	return inspectOrphanedFolder(ctx, folderPath)
}

func (p *windowsProvider) GetWindowsFeatures(ctx context.Context) ([]WindowsFeature, error) {
	return p.cache.getWindowsFeatures(ctx, listWindowsFeatures)
}

func (p *windowsProvider) DisableWindowsFeature(ctx context.Context, featureName string) error {
	err := disableWindowsFeature(ctx, featureName)
	if err == nil {
		p.cache.invalidate("windowsFeatures")
	}
	return err
}

func (p *windowsProvider) GetWindowsUpdates(ctx context.Context) ([]WindowsUpdateItem, error) {
	return p.cache.getWindowsUpdates(ctx, listWindowsUpdates)
}

func (p *windowsProvider) UninstallWindowsUpdate(ctx context.Context, hotFixID string) error {
	err := uninstallWindowsUpdate(ctx, hotFixID)
	if err == nil {
		p.cache.invalidate("windowsUpdates")
	}
	return err
}

func (p *windowsProvider) CheckAppUpdates(ctx context.Context) (UpdateCheckResult, error) {
	return p.cache.wingetFlight.Do(ctx, "winget", func(runCtx context.Context) (UpdateCheckResult, error) {
		p.mu.RLock()
		apps := p.cachedApps
		p.mu.RUnlock()

		if len(apps) == 0 {
			if loaded, err := p.cache.getAppsFull(runCtx, func(c context.Context) ([]InstalledApp, error) {
				return listInstalledApps(c, p.getSettings())
			}); err == nil {
				apps = loaded
				p.mu.Lock()
				p.cachedApps = cloneInstalledApps(loaded)
				p.mu.Unlock()
			}
		}
		res, err := checkAppUpdates(runCtx, apps)
		if err == nil {
			res.CheckedAtUnix = time.Now().Unix()
		}
		return res, err
	})
}

func (p *windowsProvider) UpgradeApp(ctx context.Context, packageID string, onProgress func(WingetProgressEvent)) error {
	return upgradeAppPackageWithRegistry(ctx, p.upgrades, packageID, onProgress)
}

func (p *windowsProvider) CancelAppUpgrade(packageID string) error {
	return p.upgrades.cancel(packageID)
}

func (p *windowsProvider) CheckRunningUpdates(items []AppUpdateItem) []AppUpdateItem {
	return findRunningUpdateItems(items)
}

func (p *windowsProvider) CloseAppForUpdate(item AppUpdateItem) error {
	return closeAppForUpdate(item)
}

func (p *windowsProvider) ExportWingetApps(ctx context.Context, outputPath string) (WingetExportResult, error) {
	return exportWingetApps(ctx, outputPath)
}

func (p *windowsProvider) RepairApp(ctx context.Context, app InstalledApp) error {
	err := repairInstalledApp(ctx, app)
	if err == nil {
		p.InvalidateCache("apps")
	}
	return err
}

func (p *windowsProvider) OpenInstallLocation(app InstalledApp) error {
	return openAppInstallLocation(app)
}

func (p *windowsProvider) OpenRegistryKey(regPath string) error {
	return openRegistryKeyInRegedit(regPath)
}

func (p *windowsProvider) CloseBrowserProcess(ctx context.Context, exeName string) error {
	return closeBrowserProcess(ctx, exeName)
}

func (p *windowsProvider) InspectBrowserCategory(ctx context.Context, categoryID string) (BrowserCategoryInspection, error) {
	return inspectBrowserCategory(ctx, categoryID, p.getSettings())
}

func (p *windowsProvider) CleanBrowserCategories(ctx context.Context, targets []BrowserCleanTarget) (CleanResult, error) {
	res, err := cleanBrowserCategoriesWithProgress(ctx, targets, p.getSettings(), nil)
	if res.RemovedCount > 0 {
		p.cache.invalidate("junk")
		p.cache.invalidate("diagnostics")
		p.cache.invalidate("mft")
	}
	return res, err
}

func (p *windowsProvider) CleanBrowserCategoriesWithProgress(ctx context.Context, targets []BrowserCleanTarget, onProgress func(JunkProgressEvent)) (CleanResult, error) {
	res, err := cleanBrowserCategoriesWithProgress(ctx, targets, p.getSettings(), onProgress)
	if res.RemovedCount > 0 {
		p.cache.invalidate("junk")
		p.cache.invalidate("diagnostics")
		p.cache.invalidate("mft")
	}
	return res, err
}

func (p *windowsProvider) GetBrowserExtensions(ctx context.Context) ([]BrowserExtension, error) {
	return p.cache.getBrowserExtensions(ctx, listBrowserExtensions)
}

func (p *windowsProvider) RemoveBrowserExtensions(ctx context.Context, req BrowserExtensionRemoveRequest) (CleanResult, error) {
	return p.RemoveBrowserExtensionsWithProgress(ctx, req, nil)
}

func (p *windowsProvider) RemoveBrowserExtensionsWithProgress(ctx context.Context, req BrowserExtensionRemoveRequest, onProgress func(JunkProgressEvent)) (CleanResult, error) {
	res, err := removeBrowserExtensionsWithProgress(ctx, req, p.getSettings(), onProgress)
	if res.RemovedCount > 0 {
		p.cache.invalidate("browserExtensions")
		p.cache.invalidate("junk")
		p.cache.invalidate("diagnostics")
	}
	return res, err
}

func (p *windowsProvider) GetBrowserNotifications(ctx context.Context) ([]BrowserNotificationSite, error) {
	return p.cache.getBrowserNotifications(ctx, listBrowserNotifications)
}

func (p *windowsProvider) RevokeBrowserNotifications(ctx context.Context, req BrowserNotificationRevokeRequest, backupDir string) (CleanResult, error) {
	return p.RevokeBrowserNotificationsWithProgress(ctx, req, backupDir, nil)
}

func (p *windowsProvider) RevokeBrowserNotificationsWithProgress(ctx context.Context, req BrowserNotificationRevokeRequest, backupDir string, onProgress func(JunkProgressEvent)) (CleanResult, error) {
	res, err := revokeBrowserNotificationsWithProgress(ctx, req, backupDir, onProgress)
	if res.RemovedCount > 0 {
		p.cache.invalidate("browserNotifications")
		p.cache.invalidate("diagnostics")
	}
	return res, err
}

func (p *windowsProvider) ScanObsoleteInstallers(ctx context.Context) ([]ObsoleteInstallerItem, error) {
	settings := p.getSettings()
	return p.cache.getObsoleteInstallers(ctx, func(c context.Context) ([]ObsoleteInstallerItem, error) {
		apps, _ := p.cache.getAppsFull(c, func(ac context.Context) ([]InstalledApp, error) {
			return listInstalledApps(ac, settings)
		})
		return scanObsoleteInstallers(c, apps)
	})
}

func (p *windowsProvider) CleanObsoleteInstallers(ctx context.Context, req ObsoleteInstallerCleanRequest) (CleanResult, error) {
	return p.CleanObsoleteInstallersWithProgress(ctx, req, nil)
}

func (p *windowsProvider) CleanObsoleteInstallersWithProgress(ctx context.Context, req ObsoleteInstallerCleanRequest, onProgress func(JunkProgressEvent)) (CleanResult, error) {
	res, err := cleanObsoleteInstallersWithProgress(ctx, req, defaultObsoleteInstallerRootPaths(), onProgress)
	if res.RemovedCount > 0 {
		p.cache.invalidate("obsoleteInstallers")
		p.cache.invalidate("diagnostics")
		p.cache.invalidate("radar")
		p.cache.invalidate("junk")
	}
	return res, err
}
