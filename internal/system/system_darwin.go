//go:build darwin

package system

import (
	"context"
	"runtime"
)

type darwinProvider struct{}

// NewProvider returns the macOS stub implementation of Provider.
func NewProvider() Provider {
	return &darwinProvider{}
}

func (p *darwinProvider) ApplySettings(settings AppSettings) {}

func (p *darwinProvider) InvalidateCache(scope string) {}

func (p *darwinProvider) PlatformInfo() PlatformInfo {
	return PlatformInfo{
		OS:        runtime.GOOS,
		Arch:      runtime.GOARCH,
		OSName:    "macOS",
		Supported: false,
	}
}

func (p *darwinProvider) GetInstalledApps(ctx context.Context) ([]InstalledApp, error) {
	return nil, ErrUnsupportedPlatform
}

func (p *darwinProvider) GetInstalledAppsFast(ctx context.Context, onPatch func([]AppEnrichPatch)) ([]InstalledApp, error) {
	return nil, ErrUnsupportedPlatform
}

func (p *darwinProvider) ScanLeftovers(ctx context.Context, app InstalledApp) ([]LeftoverItem, error) {
	return nil, ErrUnsupportedPlatform
}

func (p *darwinProvider) ScanLeftoversWithLevel(ctx context.Context, app InstalledApp, level string) ([]LeftoverItem, error) {
	return nil, ErrUnsupportedPlatform
}

func (p *darwinProvider) ScanBatchLeftovers(ctx context.Context, apps []InstalledApp, level string) ([]LeftoverItem, error) {
	return nil, ErrUnsupportedPlatform
}

func (p *darwinProvider) WarmLeftoverIndex(_ context.Context) {}

func (p *darwinProvider) InspectLeftoverItem(ctx context.Context, item LeftoverItem) ([]LeftoverDetailEntry, error) {
	return nil, ErrUnsupportedPlatform
}

func (p *darwinProvider) ScanForcedTarget(ctx context.Context, targetPath string) ([]LeftoverItem, error) {
	return nil, ErrUnsupportedPlatform
}

func (p *darwinProvider) PreviewUninstallCommand(app InstalledApp, quiet bool) UninstallPreview {
	return UninstallPreview{Quiet: quiet}
}

func (p *darwinProvider) CreateRestorePoint(ctx context.Context, description string) error {
	return ErrUnsupportedPlatform
}

func (p *darwinProvider) BackupAppRegistry(app InstalledApp, backupDir string) (string, error) {
	return "", ErrUnsupportedPlatform
}

func (p *darwinProvider) UninstallApp(ctx context.Context, app InstalledApp, opts UninstallOptions, backupDir string) error {
	return ErrUnsupportedPlatform
}

func (p *darwinProvider) RemoveLeftovers(ctx context.Context, items []LeftoverItem, backupDir string, createBackup bool, subject string) (CleanResult, error) {
	return CleanResult{}, ErrUnsupportedPlatform
}

func (p *darwinProvider) RemoveLeftoversWithProgress(ctx context.Context, items []LeftoverItem, backupDir string, createBackup bool, subject string, onProgress func(JunkProgressEvent)) (CleanResult, error) {
	return CleanResult{}, ErrUnsupportedPlatform
}

func (p *darwinProvider) ScanJunk(ctx context.Context) ([]JunkCategory, error) {
	return nil, ErrUnsupportedPlatform
}

func (p *darwinProvider) ScanSystemJunk(ctx context.Context) ([]JunkCategory, error) {
	return nil, ErrUnsupportedPlatform
}

func (p *darwinProvider) ScanBrowserJunk(ctx context.Context) ([]JunkCategory, error) {
	return nil, ErrUnsupportedPlatform
}

func (p *darwinProvider) CleanJunk(ctx context.Context, categoryIDs []string) (CleanResult, error) {
	return CleanResult{}, ErrUnsupportedPlatform
}

func (p *darwinProvider) CleanJunkWithProgress(ctx context.Context, categoryIDs []string, onProgress func(JunkProgressEvent)) (CleanResult, error) {
	return CleanResult{}, ErrUnsupportedPlatform
}

func (p *darwinProvider) GetStartupItems(ctx context.Context) ([]StartupItem, error) {
	return nil, ErrUnsupportedPlatform
}

func (p *darwinProvider) SetStartupEnabled(ctx context.Context, item StartupItem, enabled bool) error {
	return ErrUnsupportedPlatform
}

func (p *darwinProvider) StopStartupItem(ctx context.Context, item StartupItem) error {
	return ErrUnsupportedPlatform
}

func (p *darwinProvider) GetWhitelistedStartupIDs() ([]string, error) {
	return nil, ErrUnsupportedPlatform
}

func (p *darwinProvider) WhitelistStartupItem(id string) error {
	return ErrUnsupportedPlatform
}

func (p *darwinProvider) RestoreStartupItem(id string) error {
	return ErrUnsupportedPlatform
}

func (p *darwinProvider) GetWindowsTools() []WindowsTool {
	return []WindowsTool{}
}

func (p *darwinProvider) LaunchWindowsTool(toolID string) error {
	return ErrUnsupportedPlatform
}

func (p *darwinProvider) GetWindowsApps(ctx context.Context) ([]WindowsApp, error) {
	return nil, ErrUnsupportedPlatform
}

func (p *darwinProvider) GetWindowsAppsFast(ctx context.Context, _ func([]WindowsAppSizePatch)) ([]WindowsApp, error) {
	return nil, ErrUnsupportedPlatform
}

func (p *darwinProvider) RemoveWindowsApp(ctx context.Context, packageFullName string) error {
	return ErrUnsupportedPlatform
}

func (p *darwinProvider) RemoveWindowsAppsWithProgress(ctx context.Context, apps []WindowsApp, onProgress func(JunkProgressEvent)) (CleanResult, error) {
	return CleanResult{}, ErrUnsupportedPlatform
}

func (p *darwinProvider) ScanWindowsAppLeftovers(ctx context.Context, app WindowsApp) ([]LeftoverItem, error) {
	return nil, ErrUnsupportedPlatform
}

func (p *darwinProvider) ScanBatchWindowsAppLeftovers(ctx context.Context, apps []WindowsApp) ([]LeftoverItem, error) {
	return nil, ErrUnsupportedPlatform
}

func (p *darwinProvider) RelaunchElevated(args string) error {
	return ErrUnsupportedPlatform
}

func (p *darwinProvider) RunDiagnostics(ctx context.Context) (DiagnosticReport, error) {
	return DiagnosticReport{}, ErrUnsupportedPlatform
}

func (p *darwinProvider) ScanSpaceRadar(ctx context.Context, rootPath string, minFileMB int) (SpaceRadarReport, error) {
	return SpaceRadarReport{}, ErrUnsupportedPlatform
}

func (p *darwinProvider) ScanDuplicateFiles(ctx context.Context, rootPath string, minFileMB int) (DuplicateScanReport, error) {
	return DuplicateScanReport{}, ErrUnsupportedPlatform
}

func (p *darwinProvider) ScanDevGamingCaches(ctx context.Context) ([]JunkCategory, error) {
	return nil, ErrUnsupportedPlatform
}

func (p *darwinProvider) CleanDevGamingCaches(ctx context.Context, categoryIDs []string) (CleanResult, error) {
	return CleanResult{}, ErrUnsupportedPlatform
}

func (p *darwinProvider) CleanDevGamingCachesWithProgress(ctx context.Context, categoryIDs []string, onProgress func(JunkProgressEvent)) (CleanResult, error) {
	return CleanResult{}, ErrUnsupportedPlatform
}

func (p *darwinProvider) TrashFiles(paths []string) (CleanResult, error) {
	return CleanResult{}, ErrUnsupportedPlatform
}

func (p *darwinProvider) TrashFilesWithProgress(ctx context.Context, paths []string, onProgress func(JunkProgressEvent)) (CleanResult, error) {
	return CleanResult{}, ErrUnsupportedPlatform
}

func (p *darwinProvider) RevealInExplorer(path string) error {
	return ErrUnsupportedPlatform
}

func (p *darwinProvider) ListTargetCandidates(ctx context.Context) ([]TargetCandidate, error) {
	return nil, ErrUnsupportedPlatform
}

func (p *darwinProvider) InspectTarget(ctx context.Context, targetPath string) (TargetInspection, error) {
	return TargetInspection{}, ErrUnsupportedPlatform
}

func (p *darwinProvider) StartHunterMode(ctx context.Context, onEvent func(HunterActionEvent)) error {
	return ErrUnsupportedPlatform
}

func (p *darwinProvider) StopHunterMode() {}

func (p *darwinProvider) KillTargetProcess(exePath string) error {
	return ErrUnsupportedPlatform
}

func (p *darwinProvider) KillAndDeleteTarget(exePath string, shortcutPath string) (CleanResult, error) {
	return CleanResult{}, ErrUnsupportedPlatform
}

func (p *darwinProvider) ScanOrphanedFolders(ctx context.Context) ([]OrphanedFolderItem, error) {
	return nil, ErrUnsupportedPlatform
}

func (p *darwinProvider) CleanOrphanedFolders(paths []string, backupDir string) (CleanResult, error) {
	return CleanResult{}, ErrUnsupportedPlatform
}

func (p *darwinProvider) CleanOrphanedFoldersWithProgress(ctx context.Context, paths []string, backupDir string, onProgress func(JunkProgressEvent)) (CleanResult, error) {
	return CleanResult{}, ErrUnsupportedPlatform
}

func (p *darwinProvider) IgnoreOrphanedFolder(path string) error {
	return ErrUnsupportedPlatform
}

func (p *darwinProvider) GetIgnoredOrphanedFolders(ctx context.Context) ([]OrphanedFolderItem, error) {
	return nil, ErrUnsupportedPlatform
}

func (p *darwinProvider) RestoreOrphanedFolder(path string) error {
	return ErrUnsupportedPlatform
}

func (p *darwinProvider) InspectOrphanedFolder(ctx context.Context, folderPath string) (OrphanedFolderInspection, error) {
	return OrphanedFolderInspection{}, ErrUnsupportedPlatform
}

func (p *darwinProvider) GetWindowsFeatures(ctx context.Context) ([]WindowsFeature, error) {
	return nil, ErrUnsupportedPlatform
}

func (p *darwinProvider) DisableWindowsFeature(ctx context.Context, featureName string) error {
	return ErrUnsupportedPlatform
}

func (p *darwinProvider) GetWindowsUpdates(ctx context.Context) ([]WindowsUpdateItem, error) {
	return nil, ErrUnsupportedPlatform
}

func (p *darwinProvider) UninstallWindowsUpdate(ctx context.Context, hotFixID string) error {
	return ErrUnsupportedPlatform
}

func (p *darwinProvider) CheckAppUpdates(ctx context.Context) (UpdateCheckResult, error) {
	return UpdateCheckResult{}, ErrUnsupportedPlatform
}

func (p *darwinProvider) UpgradeApp(ctx context.Context, packageID string, onProgress func(WingetProgressEvent)) error {
	return ErrUnsupportedPlatform
}

func (p *darwinProvider) CancelAppUpgrade(packageID string) error {
	return ErrUnsupportedPlatform
}

func (p *darwinProvider) CheckRunningUpdates(items []AppUpdateItem) []AppUpdateItem {
	return []AppUpdateItem{}
}

func (p *darwinProvider) CloseAppForUpdate(item AppUpdateItem) error {
	return ErrUnsupportedPlatform
}

func (p *darwinProvider) ExportWingetApps(ctx context.Context, outputPath string) (WingetExportResult, error) {
	return WingetExportResult{}, ErrUnsupportedPlatform
}

func (p *darwinProvider) RepairApp(ctx context.Context, app InstalledApp) error {
	return ErrUnsupportedPlatform
}

func (p *darwinProvider) BatchUninstallApps(ctx context.Context, req BatchUninstallRequest, backupDir string, onProgress func(BatchUninstallProgressEvent)) (BatchUninstallResult, error) {
	return BatchUninstallResult{}, ErrUnsupportedPlatform
}

func (p *darwinProvider) TerminateActiveUninstall(appID string) error {
	return ErrUnsupportedPlatform
}

func (p *darwinProvider) OpenInstallLocation(app InstalledApp) error {
	return ErrUnsupportedPlatform
}

func (p *darwinProvider) OpenRegistryKey(regPath string) error {
	return ErrUnsupportedPlatform
}

func (p *darwinProvider) CloseBrowserProcess(ctx context.Context, exeName string) error {
	return ErrUnsupportedPlatform
}

func (p *darwinProvider) InspectBrowserCategory(ctx context.Context, categoryID string) (BrowserCategoryInspection, error) {
	return BrowserCategoryInspection{}, ErrUnsupportedPlatform
}

func (p *darwinProvider) CleanBrowserCategories(ctx context.Context, targets []BrowserCleanTarget) (CleanResult, error) {
	return CleanResult{}, ErrUnsupportedPlatform
}

func (p *darwinProvider) CleanBrowserCategoriesWithProgress(ctx context.Context, targets []BrowserCleanTarget, onProgress func(JunkProgressEvent)) (CleanResult, error) {
	return CleanResult{}, ErrUnsupportedPlatform
}

func (p *darwinProvider) GetBrowserExtensions(ctx context.Context) ([]BrowserExtension, error) {
	return nil, ErrUnsupportedPlatform
}

func (p *darwinProvider) RemoveBrowserExtensions(ctx context.Context, req BrowserExtensionRemoveRequest) (CleanResult, error) {
	return CleanResult{}, ErrUnsupportedPlatform
}

func (p *darwinProvider) RemoveBrowserExtensionsWithProgress(ctx context.Context, req BrowserExtensionRemoveRequest, onProgress func(JunkProgressEvent)) (CleanResult, error) {
	return CleanResult{}, ErrUnsupportedPlatform
}

func (p *darwinProvider) GetBrowserNotifications(ctx context.Context) ([]BrowserNotificationSite, error) {
	return nil, ErrUnsupportedPlatform
}

func (p *darwinProvider) RevokeBrowserNotifications(ctx context.Context, req BrowserNotificationRevokeRequest, backupDir string) (CleanResult, error) {
	return CleanResult{}, ErrUnsupportedPlatform
}

func (p *darwinProvider) RevokeBrowserNotificationsWithProgress(ctx context.Context, req BrowserNotificationRevokeRequest, backupDir string, onProgress func(JunkProgressEvent)) (CleanResult, error) {
	return CleanResult{}, ErrUnsupportedPlatform
}

func (p *darwinProvider) ScanObsoleteInstallers(ctx context.Context) ([]ObsoleteInstallerItem, error) {
	return nil, ErrUnsupportedPlatform
}

func (p *darwinProvider) CleanObsoleteInstallers(ctx context.Context, req ObsoleteInstallerCleanRequest) (CleanResult, error) {
	return CleanResult{}, ErrUnsupportedPlatform
}

func (p *darwinProvider) CleanObsoleteInstallersWithProgress(ctx context.Context, req ObsoleteInstallerCleanRequest, onProgress func(JunkProgressEvent)) (CleanResult, error) {
	return CleanResult{}, ErrUnsupportedPlatform
}
