//go:build windows

package system

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
)

var msixPackageFamilyRegexp = regexp.MustCompile(`(?i)(^|[\\/])[a-z0-9][a-z0-9-]*\.[a-z0-9.-]+(?:_[a-z0-9._-]+)?_+[a-z0-9]{13}([\\/]|$)`)

func runSystemDiagnostics(ctx context.Context, settings AppSettings) (DiagnosticReport, error) {
	return runSystemDiagnosticsWithCache(ctx, settings, nil)
}

func runSystemDiagnosticsWithCache(ctx context.Context, settings AppSettings, cache *systemCache) (DiagnosticReport, error) {
	return cache.getDiagnostics(ctx, func(runCtx context.Context) (DiagnosticReport, error) {
		return computeSystemDiagnosticsWithCache(runCtx, settings, cache)
	})
}

func computeSystemDiagnosticsWithCache(ctx context.Context, settings AppSettings, cache *systemCache) (DiagnosticReport, error) {
	report := DiagnosticReport{
		Score:         100,
		Insights:      make([]DiagnosticInsight, 0, 8),
		CorruptedApps: make([]CorruptedAppItem, 0),
	}

	var (
		wg           sync.WaitGroup
		apps         []InstalledApp
		appsErr      error
		startup      []StartupItem
		startupErr   error
		sysJunk      []JunkCategory
		sysJunkErr   error
		brJunk       []JunkCategory
		brJunkErr    error
		devGaming    []JunkCategory
		devGamingErr error
	)

	wg.Add(5)
	go func() {
		defer wg.Done()
		apps, appsErr = cache.getAppsFull(ctx, func(c context.Context) ([]InstalledApp, error) {
			return listInstalledApps(c, settings)
		})
	}()
	go func() {
		defer wg.Done()
		startup, startupErr = cache.getStartupItems(ctx, listStartupItems)
	}()
	go func() {
		defer wg.Done()
		sysJunk, sysJunkErr = cache.getSystemJunk(ctx, func(c context.Context) ([]JunkCategory, error) {
			return scanJunkCategoriesForScope(c, settings, junkScopeSystem)
		})
	}()
	go func() {
		defer wg.Done()
		brJunk, brJunkErr = cache.getBrowserJunk(ctx, func(c context.Context) ([]JunkCategory, error) {
			return scanJunkCategoriesForScope(c, settings, junkScopeBrowser)
		})
	}()
	go func() {
		defer wg.Done()
		devGaming, devGamingErr = cache.getDevGamingCaches(ctx, func(c context.Context) ([]JunkCategory, error) {
			return scanDevGamingCaches(c, settings)
		})
	}()
	wg.Wait()

	var junk []JunkCategory
	var junkErr error
	if sysJunkErr != nil && brJunkErr != nil {
		junkErr = sysJunkErr
	} else {
		junk = make([]JunkCategory, 0, len(sysJunk)+len(brJunk))
		junk = append(junk, sysJunk...)
		junk = append(junk, brJunk...)
	}

	if ctx.Err() != nil {
		return report, ctx.Err()
	}
	if appsErr != nil && startupErr != nil && junkErr != nil {
		return report, fmt.Errorf("system diagnostics failed: apps=%v; startup=%v; junk=%v", appsErr, startupErr, junkErr)
	}

	if appsErr == nil {
		heavyBytes := int64(settings.HeavyThresholdMB) * 1024 * 1024
		for _, app := range apps {
			if app.IsSystemComponent {
				continue
			}
			if corrupted, ok := classifyCorruptedApp(app); ok {
				report.CorruptedApps = append(report.CorruptedApps, corrupted)
				report.OrphanedAppsCount++
			}
			if heavyBytes > 0 && app.SizeBytes >= heavyBytes {
				report.HeavyAppsCount++
				report.HeavyAppsBytes += app.SizeBytes
			}
		}
	}

	var optionalStartupRamBytes uint64
	if startupErr == nil {
		for _, item := range startup {
			if !item.Running {
				continue
			}
			report.ActiveStartupRamBytes += item.MemoryBytes
			if item.Safety != "protected" {
				optionalStartupRamBytes += item.MemoryBytes
				if item.MemoryBytes >= 80*1024*1024 {
					report.HeavyServicesCount++
				}
			}
		}
	}

	safeJunkCategories := 0
	if junkErr == nil {
		browserNames := make(map[string]struct{})
		for _, cat := range junk {
			if cat.Group == "browser" {
				if cat.SizeBytes > 0 {
					report.BrowserCacheBytes += cat.SizeBytes
					bName := strings.TrimSpace(cat.BrowserName)
					if bName == "" {
						bName = strings.TrimSpace(cat.Name)
					}
					if bName != "" {
						browserNames[strings.ToLower(bName)] = struct{}{}
					}
				}
				if cat.Orphaned && cat.SizeBytes > 0 {
					report.OrphanedBrowsersCount++
					report.OrphanedBrowsersBytes += cat.SizeBytes
				}
				continue
			}
			if cat.Risk == RiskSafe {
				report.ReclaimableJunkBytes += cat.SizeBytes
				safeJunkCategories++
			}
		}
		report.BrowserCacheCount = len(browserNames)
	}

	if devGamingErr == nil {
		for _, cat := range devGaming {
			if cat.Risk == RiskSafe {
				report.DevGamingCacheBytes += cat.SizeBytes
			}
		}
	}

	obsoleteInstallers, obsoleteErr := cache.getObsoleteInstallers(ctx, func(c context.Context) ([]ObsoleteInstallerItem, error) {
		var appSnapshot []InstalledApp
		if appsErr == nil {
			appSnapshot = apps
		}
		return scanObsoleteInstallers(c, appSnapshot)
	})
	if obsoleteErr == nil && len(obsoleteInstallers) > 0 {
		report.ObsoleteInstallersCount = len(obsoleteInstallers)
		for _, inst := range obsoleteInstallers {
			report.ObsoleteInstallersBytes += inst.SizeBytes
		}
	}

	if report.HeavyAppsCount > 0 {
		report.Insights = append(report.Insights, DiagnosticInsight{
			ID:          "heavy_apps",
			Category:    "apps",
			Severity:    "opportunity",
			BytesImpact: report.HeavyAppsBytes,
			Count:       report.HeavyAppsCount,
			TargetTab:   "uninstaller",
		})
	}

	if report.HeavyServicesCount > 0 {
		report.Insights = append(report.Insights, DiagnosticInsight{
			ID:          "heavy_ram_services",
			Category:    "ram",
			Severity:    "warning",
			BytesImpact: int64(report.ActiveStartupRamBytes),
			Count:       report.HeavyServicesCount,
			TargetTab:   "startup",
		})
	}

	if report.BrowserCacheBytes >= 50*1024*1024 && report.BrowserCacheCount > 0 {
		report.Insights = append(report.Insights, DiagnosticInsight{
			ID:          "browser_caches",
			Category:    "browser",
			Severity:    "opportunity",
			BytesImpact: report.BrowserCacheBytes,
			Count:       report.BrowserCacheCount,
			TargetTab:   "browsers",
		})
	}

	if report.OrphanedBrowsersCount > 0 {
		report.Insights = append(report.Insights, DiagnosticInsight{
			ID:          "orphaned_browsers",
			Category:    "privacy",
			Severity:    "warning",
			BytesImpact: report.OrphanedBrowsersBytes,
			Count:       report.OrphanedBrowsersCount,
			TargetTab:   "browsers",
		})
	}

	if report.ReclaimableJunkBytes >= 100*1024*1024 {
		report.Insights = append(report.Insights, DiagnosticInsight{
			ID:          "safe_junk",
			Category:    "disk",
			Severity:    "opportunity",
			BytesImpact: report.ReclaimableJunkBytes,
			Count:       safeJunkCategories,
			TargetTab:   "quickClean",
		})
	}

	if report.DevGamingCacheBytes >= 100*1024*1024 {
		report.Insights = append(report.Insights, DiagnosticInsight{
			ID:          "dev_gaming_caches",
			Category:    "disk",
			Severity:    "opportunity",
			BytesImpact: report.DevGamingCacheBytes,
			Count:       len(devGaming),
			TargetTab:   "spaceRadar",
		})
	}

	if report.ObsoleteInstallersBytes >= 50*1024*1024 || report.ObsoleteInstallersCount >= 3 {
		report.Insights = append(report.Insights, DiagnosticInsight{
			ID:          "obsolete_installers",
			Category:    "disk",
			Severity:    "opportunity",
			BytesImpact: report.ObsoleteInstallersBytes,
			Count:       report.ObsoleteInstallersCount,
			TargetTab:   "quickClean",
		})
	}

	if len(report.Insights) == 0 && report.OrphanedAppsCount == 0 {
		if appsErr != nil || startupErr != nil || junkErr != nil {
			return report, fmt.Errorf("incomplete diagnostics scan: apps=%v; startup=%v; junk=%v", appsErr, startupErr, junkErr)
		}
		report.Insights = append(report.Insights, DiagnosticInsight{
			ID:          "all_clean",
			Category:    "health",
			Severity:    "good",
			BytesImpact: 0,
			Count:       0,
			TargetTab:   "spaceRadar",
		})
	} else if len(report.Insights) > 0 {
		sort.SliceStable(report.Insights, func(i, j int) bool {
			if report.Insights[i].Severity != report.Insights[j].Severity {
				return report.Insights[i].Severity == "warning"
			}
			return report.Insights[i].BytesImpact > report.Insights[j].BytesImpact
		})
	}

	report.Score = computeDiagnosticScore(report, optionalStartupRamBytes)
	return report, nil
}

func computeDiagnosticScore(report DiagnosticReport, optionalStartupRamBytes uint64) int {
	penalty := 0

	// Real broken registry entries & orphaned browser profiles (max 25 pts).
	if report.OrphanedAppsCount > 0 {
		penalty += minInt(18, report.OrphanedAppsCount*6)
	}
	if report.OrphanedBrowsersCount > 0 {
		penalty += minInt(7, report.OrphanedBrowsersCount*4)
	}

	// Excessive background startup RAM from non-protected items (max 18 pts).
	ramPenalty := 0
	switch {
	case optionalStartupRamBytes >= 3*1024*1024*1024:
		ramPenalty = 14
	case optionalStartupRamBytes >= 1536*1024*1024:
		ramPenalty = 10
	case optionalStartupRamBytes >= 750*1024*1024:
		ramPenalty = 6
	case report.HeavyServicesCount >= 2:
		ramPenalty = 4
	}
	if report.HeavyServicesCount >= 5 {
		ramPenalty += 4
	}
	penalty += minInt(18, ramPenalty)

	// Accumulated system temp files & regenerable caches (max 16 pts).
	switch {
	case report.ReclaimableJunkBytes >= 2*1024*1024*1024:
		penalty += 10
	case report.ReclaimableJunkBytes >= 500*1024*1024:
		penalty += 6
	case report.ReclaimableJunkBytes >= 150*1024*1024:
		penalty += 3
	}

	cacheBytes := report.BrowserCacheBytes + report.DevGamingCacheBytes
	switch {
	case cacheBytes >= 5*1024*1024*1024:
		penalty += 6
	case cacheBytes >= 2*1024*1024*1024:
		penalty += 4
	case cacheBytes >= 1024*1024*1024:
		penalty += 2
	}

	return max(45, 100-penalty)
}

func extractMSIGUID(app InstalledApp) string {
	for _, raw := range []string{app.UninstallString, app.QuietUninstallString} {
		if !strings.Contains(strings.ToLower(raw), "msiexec") {
			continue
		}
		if guid := msiGUIDRegexp.FindString(raw); guid != "" {
			return guid
		}
	}
	return ""
}

func isWindowsAppsOrMSIXPath(raw string) bool {
	lower := strings.ToLower(strings.TrimSpace(strings.ReplaceAll(raw, "/", `\`)))
	if lower == "" {
		return false
	}
	if strings.Contains(lower, `\microsoft\windowsapps\`) ||
		strings.HasSuffix(lower, `\microsoft\windowsapps`) ||
		strings.Contains(lower, `\windowsapps\`) ||
		strings.HasSuffix(lower, `\windowsapps`) ||
		strings.Contains(lower, `\appdata\local\packages\`) ||
		strings.Contains(lower, "shell:appsfolder") ||
		strings.Contains(lower, "ms-appx:") ||
		strings.Contains(lower, "ms-windows-store:") ||
		strings.Contains(lower, "remove-appxpackage") ||
		strings.Contains(lower, ".msix") ||
		strings.Contains(lower, ".appx") {
		return true
	}
	return msixPackageFamilyRegexp.MatchString(lower)
}

func isWindowsAppsOrMSIXApp(app InstalledApp) bool {
	src := strings.ToLower(strings.TrimSpace(app.Source))
	if src == "msix" || src == "uwp" || src == "store" || src == "msstore" {
		return true
	}
	for _, field := range []string{
		app.InstallLocation,
		app.UninstallString,
		app.QuietUninstallString,
		app.RegistryKey,
	} {
		if isWindowsAppsOrMSIXPath(field) {
			return true
		}
	}
	for _, cmd := range []string{app.UninstallString, app.QuietUninstallString} {
		if exe, _ := parseWindowsCommand(expandWindowsEnv(cmd)); exe != "" && isWindowsAppsOrMSIXPath(exe) {
			return true
		}
	}
	return false
}

func classifyCorruptedApp(app InstalledApp) (CorruptedAppItem, bool) {
	if app.IsSystemComponent || isWindowsAppsOrMSIXApp(app) {
		return CorruptedAppItem{}, false
	}

	canRepair := extractMSIGUID(app) != ""
	if app.InstallLocation != "" {
		if _, err := os.Stat(app.InstallLocation); os.IsNotExist(err) {
			return CorruptedAppItem{
				App:         app,
				IssueCode:   "missing_folder",
				MissingPath: app.InstallLocation,
				CanRepair:   canRepair,
				FolderAlive: false,
			}, true
		}
	}

	lowerUninst := strings.ToLower(strings.TrimSpace(app.UninstallString))
	if lowerUninst != "" &&
		!strings.HasPrefix(lowerUninst, "steam://") &&
		!strings.HasPrefix(lowerUninst, "com.epicgames.launcher://") &&
		!strings.HasPrefix(lowerUninst, "uplay://") &&
		!strings.HasPrefix(lowerUninst, "choco ") &&
		!strings.HasPrefix(lowerUninst, "scoop ") {
		exe, _ := parseWindowsCommand(expandWindowsEnv(app.UninstallString))
		base := strings.ToLower(filepath.Base(exe))
		if exe != "" && !isWindowsAppsOrMSIXPath(exe) && base != "msiexec.exe" && base != "msiexec" && base != "rundll32.exe" && base != "cmd.exe" && filepath.IsAbs(exe) {
			if _, err := os.Stat(exe); os.IsNotExist(err) {
				folderAlive := app.InstallLocation != "" && dirExists(app.InstallLocation)
				return CorruptedAppItem{
					App:         app,
					IssueCode:   "missing_uninstaller",
					MissingPath: exe,
					CanRepair:   canRepair,
					FolderAlive: folderAlive,
				}, true
			}
		}
	}

	return CorruptedAppItem{}, false
}

func repairInstalledApp(_ context.Context, app InstalledApp) error {
	guid := extractMSIGUID(app)
	if guid == "" {
		return errors.New("application is not MSI-based; reinstall from official vendor or clean its leftovers")
	}
	msiExe := systemExePath(`System32\msiexec.exe`, "msiexec.exe")
	cmd := exec.Command(msiExe, "/f", guid)
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("failed to launch MSI repair: %w", err)
	}
	go func() {
		_ = cmd.Wait()
	}()
	return nil
}
