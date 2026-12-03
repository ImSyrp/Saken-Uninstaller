package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"saken/internal/system"
	"github.com/wailsapp/wails/v2/pkg/options"
	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

const appVersion = "1.0.0"

type activeOp struct {
	id     uint64
	key    string
	group  string
	cancel context.CancelFunc
}

// App exposes Saken's backend operations to the Wails frontend.
type App struct {
	ctxMu                   sync.RWMutex
	ctx                     context.Context
	provider                system.Provider
	settings                system.AppSettings
	settingsMu              sync.Mutex
	settingsPathOverride    string
	historyMu               sync.Mutex
	historyPathOverride     string
	backupDirOverride       string
	wingetCacheMu           sync.Mutex
	wingetCachePathOverride string
	restoreMu               sync.Mutex
	sessionRestoreTime      string
	opMu                    sync.Mutex
	nextOpID                uint64
	activeOps               map[uint64]activeOp
	forceQuit               bool
	prewarmMu               sync.Mutex
	prewarmCancel           context.CancelFunc
	wingetPrefetchInFlight  atomic.Bool
	tracesMu                sync.Mutex
	tracesPathOverride      string
	monitorMu               sync.Mutex
	activeMonitor           *activeInstallMonitor
	movedAppsMu             sync.Mutex
	movedAppsPathOverride   string
	autoPilotMu             sync.Mutex
	autoPilotPathOverride   string
}

// NewApp creates a new App instance wired to the host OS provider and portable settings.
func NewApp() *App {
	app := &App{
		provider: system.NewProvider(),
		settings: loadSettingsOrDefault(),
	}
	app.provider.ApplySettings(app.settings)
	return app
}

// resolvePortableDataDir delegates to system.ResolveAppDataDir so every persistent file
// shares one canonical directory across privilege levels.
func resolvePortableDataDir() string {
	return system.ResolveAppDataDir()
}

func settingsFilePath() string {
	return filepath.Join(resolvePortableDataDir(), "saken.config.json")
}

func normalizeSettings(cfg system.AppSettings) system.AppSettings {
	cfg.Language = system.NormalizeLanguage(cfg.Language)
	if cfg.Theme != "system" && cfg.Theme != "dark" && cfg.Theme != "light" {
		cfg.Theme = "system"
	}
	if cfg.DefaultViewMode != "details" && cfg.DefaultViewMode != "list" && cfg.DefaultViewMode != "icons" {
		cfg.DefaultViewMode = "details"
	}
	if cfg.HeavyThresholdMB < 0 {
		cfg.HeavyThresholdMB = 1024
	}
	if cfg.WindowsAppsHeavyThresholdMB < 0 {
		cfg.WindowsAppsHeavyThresholdMB = 100
	}
	if cfg.HunterOpacity != 100 && cfg.HunterOpacity != 75 && cfg.HunterOpacity != 50 {
		cfg.HunterOpacity = 100
	}
	if cfg.HunterClickAction != "menu" && cfg.HunterClickAction != "uninstall" {
		cfg.HunterClickAction = "menu"
	}
	if cfg.JunkIgnoreRecentHours < 0 {
		cfg.JunkIgnoreRecentHours = 0
	}
	cfg.JunkIgnoreRecent24h = cfg.JunkIgnoreRecentHours > 0
	cfg.JunkIncludedFolders = system.FilterSafeIncludedFolders(cfg.JunkIncludedFolders)
	cfg.PortableFolders = system.FilterSafePortableFolders(cfg.PortableFolders)
	if cfg.BatchMaxConcurrency < 1 || cfg.BatchMaxConcurrency > 4 {
		cfg.BatchMaxConcurrency = 2
	}
	if cfg.UninstallTimeoutSec < 0 {
		cfg.UninstallTimeoutSec = 120
	} else if cfg.UninstallTimeoutSec > 0 && cfg.UninstallTimeoutSec < 30 {
		cfg.UninstallTimeoutSec = 30
	} else if cfg.UninstallTimeoutSec > 600 {
		cfg.UninstallTimeoutSec = 600
	}
	cfg.PreUninstallHook = strings.TrimSpace(cfg.PreUninstallHook)
	cfg.PostUninstallHook = strings.TrimSpace(cfg.PostUninstallHook)
	cfg.CustomTools = system.NormalizeCustomWindowsTools(cfg.CustomTools)
	return cfg
}

func (a *App) resolvedSettingsPath() string {
	if strings.TrimSpace(a.settingsPathOverride) != "" {
		return a.settingsPathOverride
	}
	return settingsFilePath()
}

func loadSettingsOrDefault() system.AppSettings {
	cfg := system.DefaultSettings()
	raw, err := os.ReadFile(settingsFilePath())
	if err != nil {
		return cfg
	}
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return system.DefaultSettings()
	}
	// Preserve legacy configs that only saved the boolean junkIgnoreRecent24h field.
	var rawMap map[string]json.RawMessage
	if err := json.Unmarshal(raw, &rawMap); err == nil {
		if _, hasHours := rawMap["junkIgnoreRecentHours"]; !hasHours {
			if cfg.JunkIgnoreRecent24h {
				cfg.JunkIgnoreRecentHours = 24
			} else {
				cfg.JunkIgnoreRecentHours = 0
			}
		}
	}
	return normalizeSettings(cfg)
}

func (a *App) startup(ctx context.Context) {
	a.ctxMu.Lock()
	a.ctx = ctx
	a.ctxMu.Unlock()

	go system.CleanupStaleSQLiteTempDirs()
	applyWindowTheme(ctx, a.GetSettings().Theme)
	a.startBackgroundPrewarm(ctx)
}

func (a *App) startBackgroundPrewarm(parent context.Context) {
	if a.provider == nil {
		return
	}
	a.prewarmMu.Lock()
	if a.prewarmCancel != nil {
		a.prewarmCancel()
	}
	prewarmCtx, cancel := context.WithCancel(parent)
	a.prewarmCancel = cancel
	a.prewarmMu.Unlock()

	go func() {
		// Wave 0: warm app inventory and startup items immediately while WebView2 boots.
		var wg0 sync.WaitGroup
		wg0.Add(2)
		go func() {
			defer wg0.Done()
			_, _ = a.provider.GetInstalledAppsFast(prewarmCtx, nil)
		}()
		go func() {
			defer wg0.Done()
			_, _ = a.provider.GetStartupItems(prewarmCtx)
		}()
		wg0.Wait()
		if prewarmCtx.Err() != nil {
			return
		}
		if system.IsOnBatteryPower() {
			// Skip heavy disk/UWP/orphan prewarm waves when on battery; tabs still load cleanly on hover/click.
			return
		}

		t1 := time.NewTimer(150 * time.Millisecond)
		defer t1.Stop()
		select {
		case <-prewarmCtx.Done():
			return
		case <-t1.C:
		}

		// Wave 1: warm UWP store apps, junk scopes, orphans, and target candidates.
		var wg1 sync.WaitGroup
		wg1.Add(5)
		go func() {
			defer wg1.Done()
			_, _ = a.provider.GetWindowsAppsFast(prewarmCtx, nil)
		}()
		go func() {
			defer wg1.Done()
			_, _ = a.provider.ScanSystemJunk(prewarmCtx)
		}()
		go func() {
			defer wg1.Done()
			_, _ = a.provider.ScanBrowserJunk(prewarmCtx)
		}()
		go func() {
			defer wg1.Done()
			_, _ = a.provider.ScanOrphanedFolders(prewarmCtx)
		}()
		go func() {
			defer wg1.Done()
			_, _ = a.provider.ListTargetCandidates(prewarmCtx)
		}()
		wg1.Wait()
		if prewarmCtx.Err() != nil {
			return
		}

		t2 := time.NewTimer(450 * time.Millisecond)
		defer t2.Stop()
		select {
		case <-prewarmCtx.Done():
			return
		case <-t2.C:
		}

		// Wave 2: warm Dev/Gaming caches, then aggregate cached Diagnostics in <5ms.
		_, _ = a.provider.ScanDevGamingCaches(prewarmCtx)
		if prewarmCtx.Err() != nil {
			return
		}
		_, _ = a.provider.RunDiagnostics(prewarmCtx)

		t3 := time.NewTimer(900 * time.Millisecond)
		defer t3.Stop()
		select {
		case <-prewarmCtx.Done():
			return
		case <-t3.C:
		}

		// Wave 3: warm winget updates in background only when no persisted cache exists yet.
		a.prefetchWingetIfUncached(prewarmCtx)
	}()
}

func (a *App) prefetchWingetIfUncached(ctx context.Context) {
	if a.provider == nil || (ctx != nil && ctx.Err() != nil) {
		return
	}
	if !a.wingetPrefetchInFlight.CompareAndSwap(false, true) {
		return
	}
	defer a.wingetPrefetchInFlight.Store(false)

	if cached, _ := a.GetCachedAppUpdates(); cached.WingetAvailable {
		return
	}
	if ctx != nil && ctx.Err() != nil {
		return
	}
	_, _ = a.checkAppUpdatesWithContext(ctx)
}

// Avoids unconditional WindowUnminimise because Wails v2 delegates to SW_RESTORE,
// which shrinks maximized windows even when they were never minimized.
func restoreWindowPreservingState(ctx context.Context, restoreMaximised bool, restoreFullscreen bool) {
	if ctx == nil {
		return
	}
	wasMinimised := wailsruntime.WindowIsMinimised(ctx)
	if wasMinimised {
		wailsruntime.WindowUnminimise(ctx)
	}
	wailsruntime.WindowShow(ctx)
	if !wasMinimised {
		return
	}
	if restoreFullscreen && !wailsruntime.WindowIsFullscreen(ctx) {
		wailsruntime.WindowFullscreen(ctx)
	} else if restoreMaximised && !wailsruntime.WindowIsMaximised(ctx) {
		wailsruntime.WindowMaximise(ctx)
	}
}

func (a *App) onSecondInstanceLaunch(_ options.SecondInstanceData) {
	restoreWindowPreservingState(a.currentContext(), false, false)
}

func (a *App) beginOp(key string, group string, exclusive bool) (context.Context, func(), error) {
	a.opMu.Lock()
	defer a.opMu.Unlock()
	if a.activeOps == nil {
		a.activeOps = make(map[uint64]activeOp)
	}
	if exclusive {
		for _, op := range a.activeOps {
			if op.key == key {
				return nil, nil, fmt.Errorf("a %s operation is already running", group)
			}
		}
	}
	a.forceQuit = false
	a.nextOpID++
	opID := a.nextOpID
	opCtx, cancel := context.WithCancel(a.contextOrBackground())
	a.activeOps[opID] = activeOp{id: opID, key: key, group: group, cancel: cancel}
	finish := func() {
		a.opMu.Lock()
		delete(a.activeOps, opID)
		a.opMu.Unlock()
		cancel()
	}
	return opCtx, finish, nil
}

func (a *App) activeOpGroups() []string {
	a.opMu.Lock()
	defer a.opMu.Unlock()
	if len(a.activeOps) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(a.activeOps))
	groups := make([]string, 0, len(a.activeOps))
	for _, op := range a.activeOps {
		if _, ok := seen[op.group]; ok {
			continue
		}
		seen[op.group] = struct{}{}
		groups = append(groups, op.group)
	}
	sort.Strings(groups)
	return groups
}

func (a *App) emitCleanupProgress(ev system.JunkProgressEvent) {
	if ctx := a.currentContext(); ctx != nil {
		wailsruntime.EventsEmit(ctx, "saken:cleanup-progress", ev)
	}
}

func (a *App) beforeClose(ctx context.Context) bool {
	a.opMu.Lock()
	forced := a.forceQuit
	a.opMu.Unlock()
	if forced {
		return false
	}
	if groups := a.activeOpGroups(); len(groups) > 0 {
		if ctx != nil {
			wailsruntime.EventsEmit(ctx, "saken:close-blocked", map[string]any{
				"operations": groups,
			})
		}
		return true
	}
	return false
}

func (a *App) shutdown(_ context.Context) {
	a.prewarmMu.Lock()
	if a.prewarmCancel != nil {
		a.prewarmCancel()
		a.prewarmCancel = nil
	}
	a.prewarmMu.Unlock()

	a.ctxMu.Lock()
	a.ctx = nil
	a.ctxMu.Unlock()

	a.opMu.Lock()
	cancels := make([]context.CancelFunc, 0, len(a.activeOps))
	for _, op := range a.activeOps {
		if op.cancel != nil {
			cancels = append(cancels, op.cancel)
		}
	}
	a.opMu.Unlock()
	for _, cancel := range cancels {
		cancel()
	}
	if a.provider != nil {
		_ = a.provider.CancelAppUpgrade("")
		a.provider.StopHunterMode()
	}
}

func applyWindowTheme(ctx context.Context, theme string) {
	if ctx == nil {
		return
	}
	switch theme {
	case "dark":
		wailsruntime.WindowSetDarkTheme(ctx)
	case "light":
		wailsruntime.WindowSetLightTheme(ctx)
	default:
		wailsruntime.WindowSetSystemDefaultTheme(ctx)
	}
}

func (a *App) currentContext() context.Context {
	a.ctxMu.RLock()
	ctx := a.ctx
	a.ctxMu.RUnlock()
	return ctx
}

func (a *App) contextOrBackground() context.Context {
	if ctx := a.currentContext(); ctx != nil {
		return ctx
	}
	return context.Background()
}

func (a *App) backupDir() string {
	if strings.TrimSpace(a.backupDirOverride) != "" {
		return a.backupDirOverride
	}
	return filepath.Join(resolvePortableDataDir(), "backups")
}

// GetAppVersion returns the current Saken build version.
func (a *App) GetAppVersion() string {
	return appVersion
}

// GetPlatformInfo returns host OS metadata and elevation status.
func (a *App) GetPlatformInfo() system.PlatformInfo {
	if a.provider == nil {
		return system.PlatformInfo{}
	}
	return a.provider.PlatformInfo()
}

func cloneStrings(src []string) []string {
	if src == nil {
		return nil
	}
	out := make([]string, len(src))
	copy(out, src)
	return out
}

// GetSettings returns the active user configuration.
func (a *App) GetSettings() system.AppSettings {
	a.settingsMu.Lock()
	cfg := a.settings
	a.settingsMu.Unlock()
	cfg.ExcludedRegistryKeys = cloneStrings(cfg.ExcludedRegistryKeys)
	cfg.ExcludedFolders = cloneStrings(cfg.ExcludedFolders)
	cfg.JunkExcludedFolders = cloneStrings(cfg.JunkExcludedFolders)
	cfg.JunkIncludedFolders = cloneStrings(cfg.JunkIncludedFolders)
	cfg.PortableFolders = cloneStrings(cfg.PortableFolders)
	if cfg.CustomTools != nil {
		toolsCopy := make([]system.CustomWindowsTool, len(cfg.CustomTools))
		copy(toolsCopy, cfg.CustomTools)
		cfg.CustomTools = toolsCopy
	}
	return cfg
}

// SaveSettings persists settings alongside the portable executable and updates the provider and window theme.
func (a *App) SaveSettings(settings system.AppSettings) error {
	settings = normalizeSettings(settings)

	raw, err := json.MarshalIndent(settings, "", "  ")
	if err != nil {
		return err
	}

	a.settingsMu.Lock()
	if err := system.WriteFileAtomic(a.resolvedSettingsPath(), raw, 0o600); err != nil {
		a.settingsMu.Unlock()
		return err
	}
	a.settings = settings
	a.settingsMu.Unlock()

	if a.provider != nil {
		a.provider.ApplySettings(settings)
	}
	applyWindowTheme(a.currentContext(), settings.Theme)
	return nil
}

func (a *App) saveHunterPrefs(prefs system.HunterPrefs) {
	a.settingsMu.Lock()
	next := a.settings
	next.HunterHasPos = prefs.HasPos
	next.HunterPosX = prefs.PosX
	next.HunterPosY = prefs.PosY
	next.HunterAlwaysOnTop = prefs.AlwaysOnTop
	next.HunterOpacity = prefs.Opacity
	next = normalizeSettings(next)

	applied := false
	if raw, err := json.MarshalIndent(next, "", "  "); err == nil {
		if writeErr := system.WriteFileAtomic(a.resolvedSettingsPath(), raw, 0o600); writeErr == nil {
			a.settings = next
			applied = true
		}
	}
	a.settingsMu.Unlock()

	if applied && a.provider != nil {
		a.provider.ApplySettings(next)
	}
}

// ResetSettings restores default configuration and persists it.
func (a *App) ResetSettings() (system.AppSettings, error) {
	defaults := system.DefaultSettings()
	if err := a.SaveSettings(defaults); err != nil {
		return defaults, err
	}
	return defaults, nil
}

func validateExternalURL(rawURL string) (string, error) {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return "", fmt.Errorf("only http/https URLs are supported")
	}
	for _, r := range trimmed {
		if r < 0x20 || r == 0x7f {
			return "", fmt.Errorf("URL contains disallowed control characters")
		}
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return "", fmt.Errorf("invalid URL: %w", err)
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "https" && scheme != "http" {
		return "", fmt.Errorf("only http/https URLs are supported")
	}
	if u.Host == "" || u.Hostname() == "" {
		return "", fmt.Errorf("URL must include a valid host")
	}
	return u.String(), nil
}

// OpenExternalURL opens a safe http(s):// URL in the host default browser.
func (a *App) OpenExternalURL(rawURL string) error {
	validated, err := validateExternalURL(rawURL)
	if err != nil {
		return err
	}
	wailsruntime.BrowserOpenURL(a.contextOrBackground(), validated)
	return nil
}

// GetInstalledApps lists installed applications from the host system.
func (a *App) GetInstalledApps() ([]system.InstalledApp, error) {
	return a.provider.GetInstalledApps(a.contextOrBackground())
}

// GetInstalledAppsInstant returns installed apps immediately and streams size/orphan patches via saken:apps-patch.
func (a *App) GetInstalledAppsInstant() ([]system.InstalledApp, error) {
	return a.provider.GetInstalledAppsFast(a.contextOrBackground(), func(batch []system.AppEnrichPatch) {
		if len(batch) == 0 {
			return
		}
		if ctx := a.currentContext(); ctx != nil {
			wailsruntime.EventsEmit(ctx, "saken:apps-patch", batch)
		}
	})
}

// InvalidateCache clears cached backend inventory for the specified scope ("apps", "startup", "windowsApps", "devCaches", or "all").
func (a *App) InvalidateCache(scope string) {
	if a.provider != nil {
		a.provider.InvalidateCache(scope)
	}
}

// PreviewUninstallCommand returns the exact uninstaller command and binary check before uninstalling.
func (a *App) PreviewUninstallCommand(app system.InstalledApp, quiet bool) system.UninstallPreview {
	return a.provider.PreviewUninstallCommand(app, quiet)
}

// VerifyFileSignature inspects a local executable's Win32 Authenticode digital signature offline.
func (a *App) VerifyFileSignature(path string) system.FileSignatureInfo {
	return system.VerifyFileSignature(path)
}

// CreateRestorePoint creates a Windows System Restore Point via WMI SystemRestore.
func (a *App) CreateRestorePoint(description string) error {
	opCtx, finish, err := a.beginOp("restorePoint", "uninstaller", true)
	if err != nil {
		return err
	}
	defer finish()
	if err := a.provider.CreateRestorePoint(opCtx, description); err != nil {
		return err
	}
	a.restoreMu.Lock()
	a.sessionRestoreTime = time.Now().Format("15:04")
	a.restoreMu.Unlock()
	return nil
}

// GetSessionRestorePointTime returns the HH:MM timestamp of the last restore point created in this session.
func (a *App) GetSessionRestorePointTime() string {
	a.restoreMu.Lock()
	defer a.restoreMu.Unlock()
	return a.sessionRestoreTime
}

// BackupAppRegistry exports an application's Uninstall registry key to a local .reg snapshot.
func (a *App) BackupAppRegistry(app system.InstalledApp) (string, error) {
	return a.provider.BackupAppRegistry(app, a.backupDir())
}

// UninstallApp runs the application's uninstaller (standard or silent mode), optionally creating a .reg backup first.
func (a *App) UninstallApp(app system.InstalledApp, quiet bool, createBackup bool) error {
	opCtx, finish, err := a.beginOp("uninstaller:"+app.ID, "uninstaller", false)
	if err != nil {
		return err
	}
	defer finish()
	startedAt := time.Now()
	if err := a.provider.UninstallApp(opCtx, app, system.UninstallOptions{Quiet: quiet, Backup: createBackup}, a.backupDir()); err != nil {
		return err
	}

	itemPath := strings.TrimSpace(app.InstallLocation)
	if itemPath == "" {
		itemPath = strings.TrimSpace(app.RegistryKey)
	}
	if itemPath == "" {
		itemPath = strings.TrimSpace(app.ID)
	}
	var freedBytes int64
	if app.SizeBytes > 0 {
		freedBytes = app.SizeBytes
	}
	var backupPath string
	if createBackup {
		backupPath = a.newestRegBackupSince(startedAt)
	}
	a.recordDetailedHistory(system.CleanupHistoryEntry{
		Operation:    "uninstall",
		Subject:      strings.TrimSpace(app.Name),
		Publisher:    strings.TrimSpace(app.Publisher),
		Version:      strings.TrimSpace(app.Version),
		FreedBytes:   freedBytes,
		RemovedCount: 1,
		BackupPath:   backupPath,
		Items: []system.HistoryRemovedItem{{
			Kind:      "app",
			Path:      itemPath,
			Label:     strings.TrimSpace(app.Name),
			SizeBytes: freedBytes,
		}},
	})
	return nil
}

// BatchUninstallApps uninstalls multiple apps concurrently (with exclusive MSI serialization and Hang Guard).
func (a *App) BatchUninstallApps(req system.BatchUninstallRequest) (system.BatchUninstallResult, error) {
	opCtx, finish, err := a.beginOp("batchUninstall", "uninstaller", true)
	if err != nil {
		return system.BatchUninstallResult{}, err
	}
	defer finish()

	startedAt := time.Now()
	res, runErr := a.provider.BatchUninstallApps(opCtx, req, a.backupDir(), func(ev system.BatchUninstallProgressEvent) {
		if ctx := a.currentContext(); ctx != nil {
			wailsruntime.EventsEmit(ctx, "saken:batch-uninstall-progress", ev)
		}
	})

	doneIDs := make(map[string]struct{}, len(res.CompletedAppIDs)+len(res.TerminatedAppIDs))
	for _, id := range res.CompletedAppIDs {
		doneIDs[id] = struct{}{}
	}
	for _, id := range res.TerminatedAppIDs {
		doneIDs[id] = struct{}{}
	}
	if len(doneIDs) > 0 {
		var items []system.HistoryRemovedItem
		var totalBytes int64
		for _, app := range req.Apps {
			if _, ok := doneIDs[app.ID]; !ok {
				continue
			}
			itemPath := strings.TrimSpace(app.InstallLocation)
			if itemPath == "" {
				itemPath = strings.TrimSpace(app.RegistryKey)
			}
			if itemPath == "" {
				itemPath = strings.TrimSpace(app.ID)
			}
			sz := max(0, app.SizeBytes)
			totalBytes += sz
			items = append(items, system.HistoryRemovedItem{
				Kind:      "app",
				Path:      itemPath,
				Label:     strings.TrimSpace(app.Name),
				SizeBytes: sz,
			})
		}
		var backupPath string
		if req.CreateBackup {
			backupPath = a.newestRegBackupSince(startedAt)
		}
		a.recordDetailedHistory(system.CleanupHistoryEntry{
			Operation:    "uninstall",
			Subject:      summarizeRemovedItemsSubject(items),
			FreedBytes:   totalBytes,
			RemovedCount: len(items),
			SkippedCount: res.SkippedCount,
			Cancelled:    res.Cancelled,
			BackupPath:   backupPath,
			Items:        items,
		})
	}

	return res, runErr
}

// TerminateActiveUninstall forcefully terminates a hung uninstaller process tree by application ID.
func (a *App) TerminateActiveUninstall(appID string) error {
	return a.provider.TerminateActiveUninstall(appID)
}

// AbortActiveBatchUninstall cancels queued batch items while allowing already-running processes to clean up.
func (a *App) AbortActiveBatchUninstall() error {
	return a.CancelOperation("batchUninstall")
}

// RepairApp launches native MSI repair for an installed application when available.
func (a *App) RepairApp(app system.InstalledApp) error {
	return a.provider.RepairApp(a.contextOrBackground(), app)
}

// ScanLeftovers scans residual files, folders, registry keys, services, and tasks using advanced depth.
func (a *App) ScanLeftovers(app system.InstalledApp) ([]system.LeftoverItem, error) {
	return a.provider.ScanLeftoversWithLevel(a.contextOrBackground(), app, "advanced")
}

// ScanLeftoversWithLevel scans leftovers at "safe", "moderate", or "advanced" depth.
func (a *App) ScanLeftoversWithLevel(app system.InstalledApp, level string) ([]system.LeftoverItem, error) {
	return a.provider.ScanLeftoversWithLevel(a.contextOrBackground(), app, level)
}

// ScanBatchLeftovers scans leftovers across multiple applications in a single indexed pass.
func (a *App) ScanBatchLeftovers(apps []system.InstalledApp, level string) ([]system.LeftoverItem, error) {
	return a.provider.ScanBatchLeftovers(a.contextOrBackground(), apps, level)
}

// WarmLeftoverIndex pre-warms the in-memory leftover index asynchronously before uninstall confirmation.
func (a *App) WarmLeftoverIndex() {
	a.provider.WarmLeftoverIndex(a.contextOrBackground())
}

// InspectLeftoverItem returns detailed sub-entries (files, subkeys/values, or firewall rule attributes) for accordion expansion.
func (a *App) InspectLeftoverItem(item system.LeftoverItem) ([]system.LeftoverDetailEntry, error) {
	return a.provider.InspectLeftoverItem(a.contextOrBackground(), item)
}

// ScanForcedTarget traces leftovers associated with a manually selected folder or executable.
func (a *App) ScanForcedTarget(targetPath string) ([]system.LeftoverItem, error) {
	return a.provider.ScanForcedTarget(a.contextOrBackground(), targetPath)
}

// RemoveLeftovers deletes the user-selected leftover items while streaming live progress events and optional .reg backup.
func (a *App) RemoveLeftovers(items []system.LeftoverItem, createBackup bool, subject string) (system.CleanResult, error) {
	opCtx, finish, err := a.beginOp("leftovers", "leftovers", true)
	if err != nil {
		return system.CleanResult{}, err
	}
	defer finish()
	res, cleanErr := a.provider.RemoveLeftoversWithProgress(opCtx, items, a.backupDir(), createBackup, subject, a.emitCleanupProgress)
	a.recordCleanupHistory("leftovers", subject, res)
	return res, cleanErr
}

// ScanJunk scans temporary files, browser caches, Windows Update cache, and Recycle Bin.
func (a *App) ScanJunk() ([]system.JunkCategory, error) {
	return a.provider.ScanJunk(a.contextOrBackground())
}

// ScanSystemJunk scans temporary files, Windows caches, custom folders, and Recycle Bin without scanning browsers.
func (a *App) ScanSystemJunk() ([]system.JunkCategory, error) {
	return a.provider.ScanSystemJunk(a.contextOrBackground())
}

// ScanBrowserJunk scans detected browser caches, history, cookies, forms, and orphaned profiles.
func (a *App) ScanBrowserJunk() ([]system.JunkCategory, error) {
	return a.provider.ScanBrowserJunk(a.contextOrBackground())
}

// CleanJunk removes the selected junk categories while streaming live progress events.
func (a *App) CleanJunk(categoryIDs []string) (system.CleanResult, error) {
	cleanCtx, finish, err := a.beginOp("quickClean", "quickClean", true)
	if err != nil {
		return system.CleanResult{}, err
	}
	defer finish()
	res, cleanErr := a.provider.CleanJunkWithProgress(cleanCtx, categoryIDs, a.emitCleanupProgress)
	a.recordCleanupHistory("quickClean", "", res)
	return res, cleanErr
}

// CancelOperation requests graceful cancellation of an active cleanup or update operation by key or group.
func (a *App) CancelOperation(opKey string) error {
	a.opMu.Lock()
	var cancels []context.CancelFunc
	for _, op := range a.activeOps {
		if op.key == opKey || op.group == opKey {
			if op.cancel != nil {
				cancels = append(cancels, op.cancel)
			}
		}
	}
	a.opMu.Unlock()
	for _, cancel := range cancels {
		cancel()
	}
	if opKey == "updates" && a.provider != nil {
		_ = a.provider.CancelAppUpgrade("")
	}
	return nil
}

// CancelQuickClean requests graceful cancellation of an active Quick Clean run.
func (a *App) CancelQuickClean() error {
	return a.CancelOperation("quickClean")
}

// ConfirmForceQuit cancels all active operations cleanly and closes the application window.
func (a *App) ConfirmForceQuit() error {
	a.opMu.Lock()
	a.forceQuit = true
	cancels := make([]context.CancelFunc, 0, len(a.activeOps))
	for _, op := range a.activeOps {
		if op.cancel != nil {
			cancels = append(cancels, op.cancel)
		}
	}
	a.opMu.Unlock()
	for _, cancel := range cancels {
		cancel()
	}
	if a.provider != nil {
		_ = a.provider.CancelAppUpgrade("")
	}
	if ctx := a.currentContext(); ctx != nil {
		wailsruntime.Quit(ctx)
	}
	return nil
}

// ConfirmQuitDuringClean cancels any active cleanup cleanly and closes the application window.
func (a *App) ConfirmQuitDuringClean() error {
	return a.ConfirmForceQuit()
}

// CloseBrowserProcess safely terminates a whitelisted running browser executable so locked cache files can be cleaned.
func (a *App) CloseBrowserProcess(exeName string) error {
	return a.provider.CloseBrowserProcess(a.contextOrBackground(), exeName)
}

// InspectBrowserCategory returns a granular folder or read-only SQLite breakdown for one browser cleanup category.
func (a *App) InspectBrowserCategory(categoryID string) (system.BrowserCategoryInspection, error) {
	return a.provider.InspectBrowserCategory(a.contextOrBackground(), categoryID)
}

// CleanBrowserCategories removes selected browser caches, history, cookies, or form entries while streaming live progress events.
func (a *App) CleanBrowserCategories(targets []system.BrowserCleanTarget) (system.CleanResult, error) {
	opCtx, finish, err := a.beginOp("browsers", "browsers", true)
	if err != nil {
		return system.CleanResult{}, err
	}
	defer finish()
	res, cleanErr := a.provider.CleanBrowserCategoriesWithProgress(opCtx, targets, a.emitCleanupProgress)
	a.recordCleanupHistory("browsers", "", res)
	return res, cleanErr
}

// GetBrowserExtensions lists installed Chromium and Gecko browser extensions across local profiles.
func (a *App) GetBrowserExtensions() ([]system.BrowserExtension, error) {
	return a.provider.GetBrowserExtensions(a.contextOrBackground())
}

// RemoveBrowserExtensions uninstalls selected browser extensions and prunes their profile metadata.
func (a *App) RemoveBrowserExtensions(req system.BrowserExtensionRemoveRequest) (system.CleanResult, error) {
	opCtx, finish, err := a.beginOp("browserExtensions", "browsers", true)
	if err != nil {
		return system.CleanResult{}, err
	}
	defer finish()
	res, removeErr := a.provider.RemoveBrowserExtensionsWithProgress(opCtx, req, a.emitCleanupProgress)
	subject := summarizeRemovedItemsSubject(res.RemovedItems)
	a.recordCleanupHistory("browserExtensions", subject, res)
	return res, removeErr
}

// GetBrowserNotifications lists browser push notification permissions across Chromium and Gecko profiles.
func (a *App) GetBrowserNotifications() ([]system.BrowserNotificationSite, error) {
	return a.provider.GetBrowserNotifications(a.contextOrBackground())
}

// RevokeBrowserNotifications removes or blocks selected browser notification permissions after backing up profile data.
func (a *App) RevokeBrowserNotifications(req system.BrowserNotificationRevokeRequest) (system.CleanResult, error) {
	opCtx, finish, err := a.beginOp("browserNotifications", "browsers", true)
	if err != nil {
		return system.CleanResult{}, err
	}
	defer finish()
	res, revokeErr := a.provider.RevokeBrowserNotificationsWithProgress(opCtx, req, a.backupDir(), a.emitCleanupProgress)
	subject := summarizeRemovedItemsSubject(res.RemovedItems)
	a.recordCleanupHistory("browserNotifications", subject, res)
	return res, revokeErr
}

// ScanObsoleteInstallers detects duplicated, superseded, and already-installed setup packages in user directories.
func (a *App) ScanObsoleteInstallers() ([]system.ObsoleteInstallerItem, error) {
	return a.provider.ScanObsoleteInstallers(a.contextOrBackground())
}

// CleanObsoleteInstallers removes selected installer archives (to Recycle Bin by default) while streaming progress.
func (a *App) CleanObsoleteInstallers(req system.ObsoleteInstallerCleanRequest) (system.CleanResult, error) {
	opCtx, finish, err := a.beginOp("obsoleteInstallers", "quickClean", true)
	if err != nil {
		return system.CleanResult{}, err
	}
	defer finish()
	res, cleanErr := a.provider.CleanObsoleteInstallersWithProgress(opCtx, req, a.emitCleanupProgress)
	subject := summarizeRemovedItemsSubject(res.RemovedItems)
	a.recordCleanupHistory("obsoleteInstallers", subject, res)
	return res, cleanErr
}

// GetStartupItems lists Windows startup entries across Registry Run keys, Startup folders, and 3rd-party services.
func (a *App) GetStartupItems() ([]system.StartupItem, error) {
	return a.provider.GetStartupItems(a.contextOrBackground())
}

// SetStartupEnabled toggles a startup item using Task Manager's StartupApproved or sc config.
func (a *App) SetStartupEnabled(item system.StartupItem, enabled bool) error {
	opCtx, finish, err := a.beginOp("startup:"+item.ID, "startup", false)
	if err != nil {
		return err
	}
	defer finish()
	return a.provider.SetStartupEnabled(opCtx, item, enabled)
}

// StopStartupItem stops a running startup process or Windows service.
func (a *App) StopStartupItem(item system.StartupItem) error {
	opCtx, finish, err := a.beginOp("startup:"+item.ID, "startup", false)
	if err != nil {
		return err
	}
	defer finish()
	return a.provider.StopStartupItem(opCtx, item)
}

// GetWhitelistedStartupIDs returns startup/service IDs saved in whitelist.json.
func (a *App) GetWhitelistedStartupIDs() ([]string, error) {
	return a.provider.GetWhitelistedStartupIDs()
}

// WhitelistStartupItem hides a startup entry or service into whitelist.json.
func (a *App) WhitelistStartupItem(id string) error {
	return a.provider.WhitelistStartupItem(id)
}

// RestoreStartupItem removes a startup entry or service from whitelist.json.
func (a *App) RestoreStartupItem(id string) error {
	return a.provider.RestoreStartupItem(id)
}

// GetWindowsTools returns built-in Windows utilities along with user-defined custom tool shortcuts.
func (a *App) GetWindowsTools() []system.WindowsTool {
	var builtin []system.WindowsTool
	if a.provider != nil {
		builtin = a.provider.GetWindowsTools()
	}
	customs := a.GetSettings().CustomTools
	if len(customs) == 0 {
		return builtin
	}
	out := make([]system.WindowsTool, 0, len(builtin)+len(customs))
	out = append(out, builtin...)
	for _, ct := range customs {
		out = append(out, system.ResolveCustomWindowsTool(ct))
	}
	return out
}

// LaunchWindowsTool launches a whitelisted built-in Windows utility or validated custom user tool.
func (a *App) LaunchWindowsTool(toolID string) error {
	trimmed := strings.TrimSpace(toolID)
	if strings.HasPrefix(trimmed, "custom-") {
		for _, ct := range a.GetSettings().CustomTools {
			if ct.ID == trimmed {
				return system.LaunchCustomWindowsTool(ct)
			}
		}
		return fmt.Errorf("custom Windows tool not found: %s", trimmed)
	}
	return a.provider.LaunchWindowsTool(trimmed)
}

// SaveCustomWindowsTool validates, persists, and resolves a user-defined Windows tool shortcut.
func (a *App) SaveCustomWindowsTool(tool system.CustomWindowsTool) (system.WindowsTool, error) {
	validated, err := system.ValidateCustomWindowsTool(tool)
	if err != nil {
		return system.WindowsTool{}, err
	}

	cfg := a.GetSettings()
	updated := false
	for i := range cfg.CustomTools {
		if cfg.CustomTools[i].ID == validated.ID {
			cfg.CustomTools[i] = validated
			updated = true
			break
		}
	}
	if !updated {
		if len(cfg.CustomTools) >= 50 {
			return system.WindowsTool{}, fmt.Errorf("maximum limit of 50 custom tools reached")
		}
		cfg.CustomTools = append(cfg.CustomTools, validated)
	}
	if err := a.SaveSettings(cfg); err != nil {
		return system.WindowsTool{}, err
	}
	return system.ResolveCustomWindowsTool(validated), nil
}

// DeleteCustomWindowsTool deletes a user-defined Windows tool shortcut by ID.
func (a *App) DeleteCustomWindowsTool(toolID string) error {
	targetID := strings.TrimSpace(toolID)
	if targetID == "" {
		return nil
	}
	cfg := a.GetSettings()
	filtered := make([]system.CustomWindowsTool, 0, len(cfg.CustomTools))
	for _, ct := range cfg.CustomTools {
		if ct.ID != targetID {
			filtered = append(filtered, ct)
		}
	}
	cfg.CustomTools = filtered
	return a.SaveSettings(cfg)
}

// GetWindowsApps lists removable Microsoft Store / UWP applications.
func (a *App) GetWindowsApps() ([]system.WindowsApp, error) {
	return a.provider.GetWindowsApps(a.contextOrBackground())
}

// GetWindowsAppsInstant returns UWP Store apps immediately and streams package sizes via saken:uwp-patch.
func (a *App) GetWindowsAppsInstant() ([]system.WindowsApp, error) {
	return a.provider.GetWindowsAppsFast(a.contextOrBackground(), func(batch []system.WindowsAppSizePatch) {
		if len(batch) == 0 {
			return
		}
		if ctx := a.currentContext(); ctx != nil {
			wailsruntime.EventsEmit(ctx, "saken:uwp-patch", batch)
		}
	})
}

// RemoveWindowsApp uninstalls a Microsoft Store / UWP package by full package name.
func (a *App) RemoveWindowsApp(packageFullName string) error {
	opCtx, finish, err := a.beginOp("windowsApps:"+packageFullName, "windowsApps", false)
	if err != nil {
		return err
	}
	defer finish()
	if err := a.provider.RemoveWindowsApp(opCtx, packageFullName); err != nil {
		return err
	}
	trimmed := strings.TrimSpace(packageFullName)
	label := trimmed
	if idx := strings.Index(trimmed, "_"); idx > 0 {
		label = trimmed[:idx]
	}
	a.recordDetailedHistory(system.CleanupHistoryEntry{
		Operation:    "windowsApps",
		Subject:      label,
		RemovedCount: 1,
		Items: []system.HistoryRemovedItem{{
			Kind:  "package",
			Path:  trimmed,
			Label: label,
		}},
	})
	return nil
}

// RemoveWindowsApps uninstalls multiple Microsoft Store / UWP packages sequentially and streams live progress events.
func (a *App) RemoveWindowsApps(apps []system.WindowsApp) (system.CleanResult, error) {
	opCtx, finish, err := a.beginOp("windowsAppsBatch", "windowsApps", true)
	if err != nil {
		return system.CleanResult{}, err
	}
	defer finish()
	res, removeErr := a.provider.RemoveWindowsAppsWithProgress(opCtx, apps, a.emitCleanupProgress)
	subject := summarizeRemovedItemsSubject(res.RemovedItems)
	if subject == "" && len(apps) > 0 {
		subject = strings.TrimSpace(apps[0].Name)
		if len(apps) > 1 && subject != "" {
			subject = fmt.Sprintf("%s (+%d)", subject, len(apps)-1)
		}
	}
	a.recordCleanupHistory("windowsApps", subject, res)
	return res, removeErr
}

// ScanWindowsAppLeftovers scans %LOCALAPPDATA%\Packages and HKCU AppModel traces left after UWP package removal.
func (a *App) ScanWindowsAppLeftovers(app system.WindowsApp) ([]system.LeftoverItem, error) {
	return a.provider.ScanWindowsAppLeftovers(a.contextOrBackground(), app)
}

// ScanBatchWindowsAppLeftovers scans %LOCALAPPDATA%\Packages and HKCU AppModel traces for a batch of UWP apps in a single pass.
func (a *App) ScanBatchWindowsAppLeftovers(apps []system.WindowsApp) ([]system.LeftoverItem, error) {
	return a.provider.ScanBatchWindowsAppLeftovers(a.contextOrBackground(), apps)
}

// GetBootstrapState returns version, platform, settings, initial tab, restore timestamp, and initial apps in a single IPC payload.
func (a *App) GetBootstrapState() system.BootstrapState {
	initialTab := a.GetInitialTab()
	state := system.BootstrapState{
		Version:            appVersion,
		Platform:           a.GetPlatformInfo(),
		Settings:           a.GetSettings(),
		InitialTab:         initialTab,
		SessionRestoreTime: a.GetSessionRestorePointTime(),
	}
	if a.provider != nil && (initialTab == "" || initialTab == "uninstaller") {
		if apps, err := a.GetInstalledAppsInstant(); err == nil {
			state.InitialApps = apps
		}
	}
	return state
}

// PrefetchTab warms backend data for tabID in a deduplicated background goroutine before user click.
func (a *App) PrefetchTab(tabID string) {
	if a.provider == nil {
		return
	}
	ctx := a.contextOrBackground()
	go func() {
		switch tabID {
		case "uninstaller":
			_, _ = a.provider.GetInstalledAppsFast(ctx, nil)
		case "windowsApps":
			_, _ = a.provider.GetWindowsAppsFast(ctx, nil)
			_, _ = a.provider.GetWindowsFeatures(ctx)
			_, _ = a.provider.GetWindowsUpdates(ctx)
		case "windowsFeatures":
			_, _ = a.provider.GetWindowsFeatures(ctx)
		case "windowsUpdates":
			_, _ = a.provider.GetWindowsUpdates(ctx)
		case "startup":
			_, _ = a.provider.GetStartupItems(ctx)
		case "quickClean":
			_, _ = a.provider.ScanSystemJunk(ctx)
		case "obsoleteInstallers":
			_, _ = a.provider.ScanObsoleteInstallers(ctx)
		case "browsers":
			_, _ = a.provider.ScanBrowserJunk(ctx)
			_, _ = a.provider.GetBrowserExtensions(ctx)
		case "browserExtensions":
			_, _ = a.provider.GetBrowserExtensions(ctx)
		case "browserNotifications":
			_, _ = a.provider.GetBrowserNotifications(ctx)
		case "orphaned":
			_, _ = a.provider.ScanOrphanedFolders(ctx)
		case "spaceRadar":
			_, _ = a.provider.ScanDevGamingCaches(ctx)
			_, _ = a.provider.ScanSpaceRadar(ctx, "", 100)
		case "diagnostics":
			_, _ = a.provider.RunDiagnostics(ctx)
		case "forcedUninstall":
			_, _ = a.provider.ListTargetCandidates(ctx)
		case "updates":
			a.prefetchWingetIfUncached(ctx)
		}
	}()
}

// GetInitialTab returns a validated tab name when launched with --tab=<id>.
func (a *App) GetInitialTab() string {
	allowed := map[string]bool{
		"diagnostics":     true,
		"uninstaller":     true,
		"updates":         true,
		"windowsApps":     true,
		"spaceRadar":      true,
		"quickClean":      true,
		"browsers":        true,
		"orphaned":        true,
		"startup":         true,
		"forcedUninstall": true,
	}
	for _, arg := range os.Args[1:] {
		if strings.HasPrefix(arg, "--tab=") {
			tab := strings.TrimSpace(strings.TrimPrefix(arg, "--tab="))
			if allowed[tab] {
				return tab
			}
		}
	}
	return ""
}

// ShouldAutoElevate returns true when user enabled AlwaysRunAsAdmin and current GUI launch isn't elevated yet.
func (a *App) ShouldAutoElevate(args []string) bool {
	if !a.GetSettings().AlwaysRunAsAdmin {
		return false
	}
	if shouldRunCLI(args) || a.provider == nil || a.provider.PlatformInfo().IsElevated {
		return false
	}
	for _, arg := range args[1:] {
		trimmed := strings.TrimSpace(arg)
		if strings.EqualFold(trimmed, "--elevate-attempted") || strings.EqualFold(trimmed, "--no-auto-elevate") {
			return false
		}
	}
	return true
}

// RelaunchAsAdmin prompts for UAC elevation, restores the active tab, and closes the non-elevated instance.
func (a *App) RelaunchAsAdmin(tab string) error {
	if len(a.activeOpGroups()) > 0 {
		return fmt.Errorf("cannot relaunch as administrator while operations are running")
	}
	var argParts []string
	switch tab {
	case "diagnostics", "uninstaller", "updates", "windowsApps", "spaceRadar", "quickClean", "browsers", "orphaned", "startup", "forcedUninstall":
		argParts = append(argParts, "--tab="+tab)
	}
	argParts = append(argParts, "--elevate-attempted", fmt.Sprintf("--relaunch-pid=%d", os.Getpid()))
	if err := a.provider.RelaunchElevated(strings.Join(argParts, " ")); err != nil {
		return err
	}
	if ctx := a.currentContext(); ctx != nil {
		wailsruntime.Quit(ctx)
	}
	return nil
}

// RunDiagnostics inspects apps, live startup RAM, junk, orphans, and Dev/Gaming caches.
func (a *App) RunDiagnostics() (system.DiagnosticReport, error) {
	return a.provider.RunDiagnostics(a.contextOrBackground())
}

// ScanDevGamingCaches scans developer and gaming cache directories independently of the full folder walk.
func (a *App) ScanDevGamingCaches() ([]system.JunkCategory, error) {
	return a.provider.ScanDevGamingCaches(a.contextOrBackground())
}

// ScanSpaceRadar analyzes heavy folders, large files, forgotten downloads, and Dev/Gaming caches.
func (a *App) ScanSpaceRadar(rootPath string, minFileMB int) (system.SpaceRadarReport, error) {
	return a.provider.ScanSpaceRadar(a.contextOrBackground(), rootPath, minFileMB)
}

// ScanDuplicateFiles finds exact SHA-256 duplicate files inside the selected folder.
func (a *App) ScanDuplicateFiles(rootPath string, minFileMB int) (system.DuplicateScanReport, error) {
	return a.provider.ScanDuplicateFiles(a.contextOrBackground(), rootPath, minFileMB)
}

// CleanDevGamingCaches removes the selected Dev/Gaming cache categories while streaming live progress events.
func (a *App) CleanDevGamingCaches(categoryIDs []string) (system.CleanResult, error) {
	opCtx, finish, err := a.beginOp("devCaches", "spaceRadar", true)
	if err != nil {
		return system.CleanResult{}, err
	}
	defer finish()
	res, cleanErr := a.provider.CleanDevGamingCachesWithProgress(opCtx, categoryIDs, a.emitCleanupProgress)
	a.recordCleanupHistory("devCaches", "", res)
	return res, cleanErr
}

// TrashFiles moves regular files to the Windows Recycle Bin while streaming live progress events.
func (a *App) TrashFiles(paths []string) (system.CleanResult, error) {
	opCtx, finish, err := a.beginOp("trashFiles", "spaceRadar", true)
	if err != nil {
		return system.CleanResult{}, err
	}
	defer finish()
	res, cleanErr := a.provider.TrashFilesWithProgress(opCtx, paths, a.emitCleanupProgress)
	a.recordCleanupHistory("trashFiles", "", res)
	return res, cleanErr
}

// RevealInExplorer opens File Explorer with the specified path selected.
func (a *App) RevealInExplorer(path string) error {
	return a.provider.RevealInExplorer(path)
}

// OpenInstallLocation opens the application's install folder or executable parent directory in File Explorer.
func (a *App) OpenInstallLocation(app system.InstalledApp) error {
	return a.provider.OpenInstallLocation(app)
}

// OpenRegistryKey opens Registry Editor focused on the application's Uninstall registry key.
func (a *App) OpenRegistryKey(regPath string) error {
	return a.provider.OpenRegistryKey(regPath)
}

// ListTargetCandidates returns desktop shortcuts and open top-level windows for Target Lock.
func (a *App) ListTargetCandidates() ([]system.TargetCandidate, error) {
	return a.provider.ListTargetCandidates(a.contextOrBackground())
}

// InspectTarget inspects an executable, shortcut, or folder and matches installed/startup records.
func (a *App) InspectTarget(targetPath string) (system.TargetInspection, error) {
	return a.provider.InspectTarget(a.contextOrBackground(), targetPath)
}

// StartHunterMode optionally minimizes Saken and launches the native Win32 floating crosshair reticle.
func (a *App) StartHunterMode() error {
	a.settingsMu.Lock()
	shouldMinimize := a.settings.HunterMinimizeWindow
	a.settingsMu.Unlock()

	var wasMaximised, wasFullscreen bool
	if ctx := a.currentContext(); ctx != nil && shouldMinimize {
		wasMaximised = wailsruntime.WindowIsMaximised(ctx)
		wasFullscreen = wailsruntime.WindowIsFullscreen(ctx)
		wailsruntime.WindowMinimise(ctx)
	}
	err := a.provider.StartHunterMode(a.contextOrBackground(), func(ev system.HunterActionEvent) {
		ctx := a.currentContext()
		if ev.Action == "prefs" && ev.Prefs != nil {
			a.saveHunterPrefs(*ev.Prefs)
			if ctx != nil {
				wailsruntime.EventsEmit(ctx, "saken:hunter-action", ev)
			}
			return
		}
		if ctx != nil {
			restoreWindowPreservingState(ctx, wasMaximised, wasFullscreen)
			wailsruntime.EventsEmit(ctx, "saken:hunter-action", ev)
		}
	})
	if err != nil {
		restoreWindowPreservingState(a.currentContext(), wasMaximised, wasFullscreen)
	}
	return err
}

// StopHunterMode exits the native Win32 Hunter Mode reticle if active.
func (a *App) StopHunterMode() {
	a.provider.StopHunterMode()
}

// KillTargetProcess terminates running processes belonging to the target executable.
func (a *App) KillTargetProcess(exePath string) error {
	return a.provider.KillTargetProcess(exePath)
}

// KillAndDeleteTarget stops the target process and moves its executable and shortcut to Recycle Bin.
func (a *App) KillAndDeleteTarget(exePath string, shortcutPath string) (system.CleanResult, error) {
	_, finish, err := a.beginOp("forcedUninstall", "forcedUninstall", true)
	if err != nil {
		return system.CleanResult{}, err
	}
	defer finish()
	res, killErr := a.provider.KillAndDeleteTarget(exePath, shortcutPath)
	a.recordCleanupHistory("forcedUninstall", filepath.Base(exePath), res)
	return res, killErr
}

// ScanOrphanedFolders scans Program Files, AppData, and ProgramData for orphaned application folders.
func (a *App) ScanOrphanedFolders() ([]system.OrphanedFolderItem, error) {
	return a.provider.ScanOrphanedFolders(a.contextOrBackground())
}

// CleanOrphanedFolders moves orphaned folders to the Recycle Bin and deletes orphaned Registry entries with live progress and .reg backup.
func (a *App) CleanOrphanedFolders(paths []string) (system.CleanResult, error) {
	opCtx, finish, err := a.beginOp("orphaned", "orphaned", true)
	if err != nil {
		return system.CleanResult{}, err
	}
	defer finish()
	res, cleanErr := a.provider.CleanOrphanedFoldersWithProgress(opCtx, paths, a.backupDir(), a.emitCleanupProgress)
	a.recordCleanupHistory("orphaned", "", res)
	return res, cleanErr
}

// IgnoreOrphanedFolder adds a folder path to whitelist.json so future orphan scans ignore it.
func (a *App) IgnoreOrphanedFolder(path string) error {
	return a.provider.IgnoreOrphanedFolder(path)
}

// GetIgnoredOrphanedFolders returns the folders currently saved in whitelist.json with live disk stats.
func (a *App) GetIgnoredOrphanedFolders() ([]system.OrphanedFolderItem, error) {
	return a.provider.GetIgnoredOrphanedFolders(a.contextOrBackground())
}

// RestoreOrphanedFolder removes a folder path from whitelist.json so future scans inspect it again.
func (a *App) RestoreOrphanedFolder(path string) error {
	return a.provider.RestoreOrphanedFolder(path)
}

// InspectOrphanedFolder returns the top files inside an orphaned folder for quick inline inspection.
func (a *App) InspectOrphanedFolder(folderPath string) (system.OrphanedFolderInspection, error) {
	return a.provider.InspectOrphanedFolder(a.contextOrBackground(), folderPath)
}

// GetWindowsFeatures lists enabled optional Windows features via CIM.
func (a *App) GetWindowsFeatures() ([]system.WindowsFeature, error) {
	return a.provider.GetWindowsFeatures(a.contextOrBackground())
}

// DisableWindowsFeature disables a non-protected optional Windows feature via DISM.
func (a *App) DisableWindowsFeature(featureName string) error {
	opCtx, finish, err := a.beginOp("windowsFeature:"+featureName, "windowsApps", false)
	if err != nil {
		return err
	}
	defer finish()
	return a.provider.DisableWindowsFeature(opCtx, featureName)
}

// GetWindowsUpdates lists installed Windows KB updates via Get-HotFix.
func (a *App) GetWindowsUpdates() ([]system.WindowsUpdateItem, error) {
	return a.provider.GetWindowsUpdates(a.contextOrBackground())
}

// UninstallWindowsUpdate opens wusa.exe to uninstall the specified KB update.
func (a *App) UninstallWindowsUpdate(hotFixID string) error {
	return a.provider.UninstallWindowsUpdate(a.contextOrBackground(), hotFixID)
}

const wingetCacheMaxAge = 24 * time.Hour

func (a *App) wingetCacheFilePath() string {
	if strings.TrimSpace(a.wingetCachePathOverride) != "" {
		return a.wingetCachePathOverride
	}
	return filepath.Join(resolvePortableDataDir(), "saken.winget.cache.json")
}

func (a *App) saveWingetCache(res system.UpdateCheckResult) {
	if !res.WingetAvailable || res.CheckedAtUnix <= 0 {
		return
	}
	res.FromCache = false
	raw, err := json.Marshal(res)
	if err != nil {
		return
	}
	a.wingetCacheMu.Lock()
	_ = system.WriteFileAtomic(a.wingetCacheFilePath(), raw, 0o600)
	a.wingetCacheMu.Unlock()
}

// GetCachedAppUpdates returns the last persisted winget update scan if younger than 24h with live running-process status.
func (a *App) GetCachedAppUpdates() (system.UpdateCheckResult, error) {
	a.wingetCacheMu.Lock()
	raw, err := os.ReadFile(a.wingetCacheFilePath())
	a.wingetCacheMu.Unlock()
	if err != nil {
		return system.UpdateCheckResult{}, nil
	}

	var cached system.UpdateCheckResult
	if err := json.Unmarshal(raw, &cached); err != nil {
		return system.UpdateCheckResult{}, nil
	}
	if !cached.WingetAvailable || cached.CheckedAtUnix <= 0 {
		return system.UpdateCheckResult{}, nil
	}
	if time.Since(time.Unix(cached.CheckedAtUnix, 0)) > wingetCacheMaxAge {
		return system.UpdateCheckResult{}, nil
	}
	if cached.Items == nil {
		cached.Items = []system.AppUpdateItem{}
	}
	if a.provider != nil && len(cached.Items) > 0 {
		running := a.provider.CheckRunningUpdates(cached.Items)
		runningByID := make(map[string]system.AppUpdateItem, len(running))
		for _, r := range running {
			runningByID[strings.ToLower(r.ID)] = r
		}
		for i := range cached.Items {
			if match, ok := runningByID[strings.ToLower(cached.Items[i].ID)]; ok {
				cached.Items[i].Running = true
				if match.RunningExe != "" {
					cached.Items[i].RunningExe = match.RunningExe
				}
			} else {
				cached.Items[i].Running = false
			}
		}
	}
	cached.FromCache = true
	return cached, nil
}

// CheckAppUpdates checks outdated installed software on demand via Windows winget.
func (a *App) CheckAppUpdates() (system.UpdateCheckResult, error) {
	return a.checkAppUpdatesWithContext(a.contextOrBackground())
}

func (a *App) checkAppUpdatesWithContext(ctx context.Context) (system.UpdateCheckResult, error) {
	if a.provider == nil {
		return system.UpdateCheckResult{}, errors.New("system provider unavailable")
	}
	if ctx == nil {
		ctx = a.contextOrBackground()
	}
	res, err := a.provider.CheckAppUpdates(ctx)
	if err == nil {
		if res.CheckedAtUnix == 0 {
			res.CheckedAtUnix = time.Now().Unix()
		}
		res.FromCache = false
		a.saveWingetCache(res)
	}
	return res, err
}

// UpgradeApp silently upgrades the specified winget package ID and streams live progress events.
func (a *App) UpgradeApp(packageID string) error {
	opCtx, finish, err := a.beginOp("updates:"+packageID, "updates", false)
	if err != nil {
		return err
	}
	defer finish()
	return a.provider.UpgradeApp(opCtx, packageID, func(ev system.WingetProgressEvent) {
		if ctx := a.currentContext(); ctx != nil {
			wailsruntime.EventsEmit(ctx, "saken:winget-progress", ev)
		}
	})
}

// CancelAppUpgrade cancels an active winget upgrade by package ID (or all active upgrades if empty).
func (a *App) CancelAppUpgrade(packageID string) error {
	return a.provider.CancelAppUpgrade(packageID)
}

// CheckRunningUpdates returns which pending update packages currently have running processes on disk.
func (a *App) CheckRunningUpdates(items []system.AppUpdateItem) []system.AppUpdateItem {
	return a.provider.CheckRunningUpdates(items)
}

// CloseAppForUpdate cleanly terminates running processes belonging to an app before winget upgrades it.
func (a *App) CloseAppForUpdate(item system.AppUpdateItem) error {
	return a.provider.CloseAppForUpdate(item)
}

var dialogTranslations = map[string]map[string]string{
	"pt": {
		"Export Installed Apps Backup (winget)": "Exportar Backup de Apps Instalados (winget)",
		"Winget JSON Backup (*.json)":           "Backup JSON do Winget (*.json)",
		"HTML Report (*.html)":                  "Relatório HTML (*.html)",
		"Export Applications List (HTML)":       "Exportar Lista de Aplicativos (HTML)",
		"JSON File (*.json)":                    "Arquivo JSON (*.json)",
		"Export Applications List (JSON)":       "Exportar Lista de Aplicativos (JSON)",
		"Select Folder":                         "Selecionar Pasta",
		"Select Application or Shortcut":        "Selecionar Aplicativo ou Atalho",
		"Apps & Shortcuts (*.exe;*.msi;*.lnk)":  "Apps e Atalhos (*.exe;*.msi;*.lnk)",
		"All Files (*.*)":                       "Todos os Arquivos (*.*)",
		"Export Saken Uninstaller Profile":       "Exportar Perfil do Saken Uninstaller",
		"Import Saken Uninstaller Profile":       "Importar Perfil do Saken Uninstaller",
		"Saken Uninstaller Profile (*.json)":     "Perfil do Saken Uninstaller (*.json)",
	},
	"zh": {
		"Export Installed Apps Backup (winget)": "导出已安装应用备份 (winget)",
		"Winget JSON Backup (*.json)":           "Winget JSON 备份 (*.json)",
		"HTML Report (*.html)":                  "HTML 报告 (*.html)",
		"Export Applications List (HTML)":       "导出应用列表 (HTML)",
		"JSON File (*.json)":                    "JSON 文件 (*.json)",
		"Export Applications List (JSON)":       "导出应用列表 (JSON)",
		"Select Folder":                         "选择文件夹",
		"Select Application or Shortcut":        "选择应用程序或快捷方式",
		"Apps & Shortcuts (*.exe;*.msi;*.lnk)":  "应用和快捷方式 (*.exe;*.msi;*.lnk)",
		"All Files (*.*)":                       "所有文件 (*.*)",
		"Export Saken Uninstaller Profile":       "导出 Saken Uninstaller 配置文件",
		"Import Saken Uninstaller Profile":       "导入 Saken Uninstaller 配置文件",
		"Saken Uninstaller Profile (*.json)":     "Saken Uninstaller 配置文件 (*.json)",
	},
	"ja": {
		"Export Installed Apps Backup (winget)": "インストール済みアプリのバックアップをエクスポート (winget)",
		"Winget JSON Backup (*.json)":           "Winget JSON バックアップ (*.json)",
		"HTML Report (*.html)":                  "HTML レポート (*.html)",
		"Export Applications List (HTML)":       "アプリ一覧をエクスポート (HTML)",
		"JSON File (*.json)":                    "JSON ファイル (*.json)",
		"Export Applications List (JSON)":       "アプリ一覧をエクスポート (JSON)",
		"Select Folder":                         "フォルダーを選択",
		"Select Application or Shortcut":        "アプリまたはショートカットを選択",
		"Apps & Shortcuts (*.exe;*.msi;*.lnk)":  "アプリとショートカット (*.exe;*.msi;*.lnk)",
		"All Files (*.*)":                       "すべてのファイル (*.*)",
		"Export Saken Uninstaller Profile":       "Saken Uninstaller プロファイルをエクスポート",
		"Import Saken Uninstaller Profile":       "Saken Uninstaller プロファイルをインポート",
		"Saken Uninstaller Profile (*.json)":     "Saken Uninstaller プロファイル (*.json)",
	},
	"ru": {
		"Export Installed Apps Backup (winget)": "Экспорт резервной копии приложений (winget)",
		"Winget JSON Backup (*.json)":           "JSON-копия Winget (*.json)",
		"HTML Report (*.html)":                  "Отчёт HTML (*.html)",
		"Export Applications List (HTML)":       "Экспорт списка приложений (HTML)",
		"JSON File (*.json)":                    "Файл JSON (*.json)",
		"Export Applications List (JSON)":       "Экспорт списка приложений (JSON)",
		"Select Folder":                         "Выбрать папку",
		"Select Application or Shortcut":        "Выбрать приложение или ярлык",
		"Apps & Shortcuts (*.exe;*.msi;*.lnk)":  "Приложения и ярлыки (*.exe;*.msi;*.lnk)",
		"All Files (*.*)":                       "Все файлы (*.*)",
		"Export Saken Uninstaller Profile":       "Экспорт профиля Saken Uninstaller",
		"Import Saken Uninstaller Profile":       "Импорт профиля Saken Uninstaller",
		"Saken Uninstaller Profile (*.json)":     "Профиль Saken Uninstaller (*.json)",
	},
}

// localizedText returns the UI-localized label for native dialogs across supported languages.
func (a *App) localizedText(en, es string) string {
	a.settingsMu.Lock()
	lang := system.NormalizeLanguage(a.settings.Language)
	a.settingsMu.Unlock()
	if lang == "es" {
		return es
	}
	if byKey, ok := dialogTranslations[lang]; ok {
		if translated, ok := byKey[en]; ok {
			return translated
		}
	}
	return en
}

// ExportAppsList prompts for a destination file and exports installed winget packages to a portable JSON backup.
func (a *App) ExportAppsList() (system.WingetExportResult, error) {
	savePath, err := wailsruntime.SaveFileDialog(a.contextOrBackground(), wailsruntime.SaveDialogOptions{
		Title:           a.localizedText("Export Installed Apps Backup (winget)", "Exportar Respaldo de Apps Instaladas (winget)"),
		DefaultFilename: "saken-apps-backup.json",
		Filters: []wailsruntime.FileFilter{
			{DisplayName: a.localizedText("Winget JSON Backup (*.json)", "Respaldo JSON de Winget (*.json)"), Pattern: "*.json"},
		},
	})
	if err != nil || strings.TrimSpace(savePath) == "" {
		return system.WingetExportResult{}, err
	}
	return a.provider.ExportWingetApps(a.contextOrBackground(), savePath)
}

// ExportApplications prompts for a destination file and exports the installed applications list as HTML or JSON.
func (a *App) ExportApplications(req system.AppExportRequest) (system.AppExportResult, error) {
	format := strings.ToLower(strings.TrimSpace(req.Format))
	if format != "json" {
		format = "html"
	}

	dateStamp := time.Now().Format("20060102")
	defaultName := fmt.Sprintf("saken-applications-%s.%s", dateStamp, format)
	filter := wailsruntime.FileFilter{DisplayName: a.localizedText("HTML Report (*.html)", "Reporte HTML (*.html)"), Pattern: "*.html"}
	title := a.localizedText("Export Applications List (HTML)", "Exportar Lista de Aplicaciones (HTML)")
	if format == "json" {
		filter = wailsruntime.FileFilter{DisplayName: a.localizedText("JSON File (*.json)", "Archivo JSON (*.json)"), Pattern: "*.json"}
		title = a.localizedText("Export Applications List (JSON)", "Exportar Lista de Aplicaciones (JSON)")
	}

	savePath, err := wailsruntime.SaveFileDialog(a.contextOrBackground(), wailsruntime.SaveDialogOptions{
		Title:           title,
		DefaultFilename: defaultName,
		Filters:         []wailsruntime.FileFilter{filter},
	})
	if err != nil {
		return system.AppExportResult{}, err
	}
	if strings.TrimSpace(savePath) == "" {
		return system.AppExportResult{Format: format, Cancelled: true}, nil
	}

	req.Format = format
	return system.ExportAppsToFile(savePath, req)
}

// OpenBackupFolder ensures the backups directory exists and opens it in File Explorer.
func (a *App) OpenBackupFolder() error {
	dir := a.backupDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	return exec.Command(system.SystemExplorerPath(), dir).Start()
}

// BrowseTargetFolder opens a native folder picker for Forced Uninstall and Options.
func (a *App) BrowseTargetFolder() (string, error) {
	return wailsruntime.OpenDirectoryDialog(a.contextOrBackground(), wailsruntime.OpenDialogOptions{
		Title: a.localizedText("Select Folder", "Seleccionar Carpeta"),
	})
}

// BrowseTargetFile opens a native file picker for Forced Uninstall.
func (a *App) BrowseTargetFile() (string, error) {
	return wailsruntime.OpenFileDialog(a.contextOrBackground(), wailsruntime.OpenDialogOptions{
		Title: a.localizedText("Select Application or Shortcut", "Seleccionar Aplicación o Acceso Directo"),
		Filters: []wailsruntime.FileFilter{
			{DisplayName: a.localizedText("Apps & Shortcuts (*.exe;*.msi;*.lnk;*.url)", "Apps y Accesos Directos (*.exe;*.msi;*.lnk;*.url)"), Pattern: "*.exe;*.msi;*.lnk;*.url"},
			{DisplayName: a.localizedText("All Files (*.*)", "Todos los Archivos (*.*)"), Pattern: "*.*"},
		},
	})
}

// GetBuiltInPresets returns Saken Uninstaller's curated built-in .sakenlist uninstall preset definitions.
func (a *App) GetBuiltInPresets() []system.UninstallPresetList {
	return system.BuiltInUninstallPresets()
}

// PreviewUninstallPreset evaluates a .sakenlist rule set against currently installed applications.
func (a *App) PreviewUninstallPreset(preset system.UninstallPresetList) (system.PresetMatchResult, error) {
	apps, err := a.provider.GetInstalledApps(a.contextOrBackground())
	if err != nil {
		return system.PresetMatchResult{}, err
	}
	return system.EvaluateUninstallPreset(apps, preset), nil
}

// SaveUninstallPresetFile exports a validated .sakenlist preset via the native Windows save dialog.
func (a *App) SaveUninstallPresetFile(preset system.UninstallPresetList) (string, error) {
	raw, err := system.FormatPresetListJSON(preset)
	if err != nil {
		return "", err
	}
	defaultName := strings.TrimSpace(preset.Name)
	if defaultName == "" {
		defaultName = "saken-preset"
	}
	safeName := strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			return r
		}
		if r == ' ' {
			return '-'
		}
		return -1
	}, defaultName)
	if safeName == "" {
		safeName = "saken-preset"
	}

	destPath, err := wailsruntime.SaveFileDialog(a.contextOrBackground(), wailsruntime.SaveDialogOptions{
		Title:           a.localizedText("Save Uninstall Preset (.sakenlist)", "Guardar Preset de Desinstalación (.sakenlist)"),
		DefaultFilename: safeName + ".sakenlist",
		Filters: []wailsruntime.FileFilter{
			{DisplayName: "Saken Uninstaller List (*.sakenlist)", Pattern: "*.sakenlist"},
			{DisplayName: "JSON (*.json)", Pattern: "*.json"},
		},
	})
	if err != nil || strings.TrimSpace(destPath) == "" {
		return "", err
	}
	if err := system.WriteFileAtomic(destPath, raw, 0o600); err != nil {
		return "", err
	}
	return destPath, nil
}

// LoadUninstallPresetFile opens a .sakenlist or .json preset file and validates its rules.
func (a *App) LoadUninstallPresetFile() (system.UninstallPresetList, error) {
	srcPath, err := wailsruntime.OpenFileDialog(a.contextOrBackground(), wailsruntime.OpenDialogOptions{
		Title: a.localizedText("Open Uninstall Preset (.sakenlist)", "Abrir Preset de Desinstalación (.sakenlist)"),
		Filters: []wailsruntime.FileFilter{
			{DisplayName: "Saken Uninstaller List (*.sakenlist;*.json)", Pattern: "*.sakenlist;*.json"},
		},
	})
	if err != nil || strings.TrimSpace(srcPath) == "" {
		return system.UninstallPresetList{}, err
	}
	raw, err := readBoundedFile(srcPath, maxPortableProfileBytes)
	if err != nil {
		return system.UninstallPresetList{}, err
	}
	return system.ParsePresetListJSON(raw)
}
