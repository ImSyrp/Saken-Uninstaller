//go:build linux

package system

import (
	"context"
	"runtime"
)

type linuxProvider struct{}

// NewProvider returns the Linux stub implementation of Provider.
func NewProvider() Provider {
	return &linuxProvider{}
}

func (p *linuxProvider) ApplySettings(settings AppSettings) {}

func (p *linuxProvider) InvalidateCache(scope string) {}

func (p *linuxProvider) PlatformInfo() PlatformInfo {
	return PlatformInfo{
		OS:        runtime.GOOS,
		Arch:      runtime.GOARCH,
		OSName:    "Linux",
		Supported: false,
	}
}

func (p *linuxProvider) GetInstalledApps(ctx context.Context) ([]InstalledApp, error) {
	return nil, ErrUnsupportedPlatform
}

func (p *linuxProvider) GetInstalledAppsFast(ctx context.Context, onPatch func([]AppEnrichPatch)) ([]InstalledApp, error) {
	return nil, ErrUnsupportedPlatform
}

func (p *linuxProvider) ScanLeftovers(ctx context.Context, app InstalledApp) ([]LeftoverItem, error) {
	return nil, ErrUnsupportedPlatform
}

func (p *linuxProvider) ScanLeftoversWithLevel(ctx context.Context, app InstalledApp, level string) ([]LeftoverItem, error) {
	return nil, ErrUnsupportedPlatform
}

func (p *linuxProvider) ScanBatchLeftovers(ctx context.Context, apps []InstalledApp, level string) ([]LeftoverItem, error) {
	return nil, ErrUnsupportedPlatform
}

func (p *linuxProvider) WarmLeftoverIndex(_ context.Context) {}

func (p *linuxProvider) InspectLeftoverItem(ctx context.Context, item LeftoverItem) ([]LeftoverDetailEntry, error) {
	return nil, ErrUnsupportedPlatform
}

func (p *linuxProvider) ScanForcedTarget(ctx context.Context, targetPath string) ([]LeftoverItem, error) {
	return nil, ErrUnsupportedPlatform
}

func (p *linuxProvider) PreviewUninstallCommand(app InstalledApp, quiet bool) UninstallPreview {
	return UninstallPreview{Quiet: quiet}
}

func (p *linuxProvider) CreateRestorePoint(ctx context.Context, description string) error {
	return ErrUnsupportedPlatform
}

func (p *linuxProvider) BackupAppRegistry(app InstalledApp, backupDir string) (string, error) {
	return "", ErrUnsupportedPlatform
}

func (p *linuxProvider) UninstallApp(ctx context.Context, app InstalledApp, opts UninstallOptions, backupDir string) error {
	return ErrUnsupportedPlatform
}

func (p *linuxProvider) RemoveLeftovers(ctx context.Context, items []LeftoverItem, backupDir string, createBackup bool, subject string) (CleanResult, error) {
	return CleanResult{}, ErrUnsupportedPlatform
}

func (p *linuxProvider) RemoveLeftoversWithProgress(ctx context.Context, items []LeftoverItem, backupDir string, createBackup bool, subject string, onProgress func(JunkProgressEvent)) (CleanResult, error) {
	return CleanResult{}, ErrUnsupportedPlatform
}

func (p *linuxProvider) ScanJunk(ctx context.Context) ([]JunkCategory, error) {
	return nil, ErrUnsupportedPlatform
}

func (p *linuxProvider) ScanSystemJunk(ctx context.Context) ([]JunkCategory, error) {
	return nil, ErrUnsupportedPlatform
}

func (p *linuxProvider) ScanBrowserJunk(ctx context.Context) ([]JunkCategory, error) {
	return nil, ErrUnsupportedPlatform
}

func (p *linuxProvider) CleanJunk(ctx context.Context, categoryIDs []string) (CleanResult, error) {
	return CleanResult{}, ErrUnsupportedPlatform
}

func (p *linuxProvider) CleanJunkWithProgress(ctx context.Context, categoryIDs []string, onProgress func(JunkProgressEvent)) (CleanResult, error) {
	return CleanResult{}, ErrUnsupportedPlatform
}

func (p *linuxProvider) GetStartupItems(ctx context.Context) ([]StartupItem, error) {
	return nil, ErrUnsupportedPlatform
}

func (p *linuxProvider) SetStartupEnabled(ctx context.Context, item StartupItem, enabled bool) error {
	return ErrUnsupportedPlatform
}

func (p *linuxProvider) StopStartupItem(ctx context.Context, item StartupItem) error {
	return ErrUnsupportedPlatform
}

func (p *linuxProvider) GetWhitelistedStartupIDs() ([]string, error) {
	return nil, ErrUnsupportedPlatform
}

func (p *linuxProvider) WhitelistStartupItem(id string) error {
	return ErrUnsupportedPlatform
}

func (p *linuxProvider) RestoreStartupItem(id string) error {
	return ErrUnsupportedPlatform
}

func (p *linuxProvider) GetWindowsTools() []WindowsTool {
	return []WindowsTool{}
}

func (p *linuxProvider) LaunchWindowsTool(toolID string) error {
	return ErrUnsupportedPlatform
}

func (p *linuxProvider) GetWindowsApps(ctx context.Context) ([]WindowsApp, error) {
	return nil, ErrUnsupportedPlatform
}

func (p *linuxProvider) GetWindowsAppsFast(ctx context.Context, _ func([]WindowsAppSizePatch)) ([]WindowsApp, error) {
	return nil, ErrUnsupportedPlatform
}

func (p *linuxProvider) RemoveWindowsApp(ctx context.Context, packageFullName string) error {
	return ErrUnsupportedPlatform
}

func (p *linuxProvider) RemoveWindowsAppsWithProgress(ctx context.Context, apps []WindowsApp, onProgress func(JunkProgressEvent)) (CleanResult, error) {
	return CleanResult{}, ErrUnsupportedPlatform
}

func (p *linuxProvider) ScanWindowsAppLeftovers(ctx context.Context, app WindowsApp) ([]LeftoverItem, error) {
	return nil, ErrUnsupportedPlatform
}

func (p *linuxProvider) ScanBatchWindowsAppLeftovers(ctx context.Context, apps []WindowsApp) ([]LeftoverItem, error) {
	return nil, ErrUnsupportedPlatform
}

func (p *linuxProvider) RelaunchElevated(args string) error {
	return ErrUnsupportedPlatform
}

func (p *linuxProvider) RunDiagnostics(ctx context.Context) (DiagnosticReport, error) {
	return DiagnosticReport{}, ErrUnsupportedPlatform
}

func (p *linuxProvider) ScanSpaceRadar(ctx context.Context, rootPath string, minFileMB int) (SpaceRadarReport, error) {
	return SpaceRadarReport{}, ErrUnsupportedPlatform
}

func (p *linuxProvider) ScanDuplicateFiles(ctx context.Context, rootPath string, minFileMB int) (DuplicateScanReport, error) {
	return DuplicateScanReport{}, ErrUnsupportedPlatform
}

func (p *linuxProvider) ScanDevGamingCaches(ctx context.Context) ([]JunkCategory, error) {
	return nil, ErrUnsupportedPlatform
}

func (p *linuxProvider) CleanDevGamingCaches(ctx context.Context, categoryIDs []string) (CleanResult, error) {
	return CleanResult{}, ErrUnsupportedPlatform
}

func (p *linuxProvider) CleanDevGamingCachesWithProgress(ctx context.Context, categoryIDs []string, onProgress func(JunkProgressEvent)) (CleanResult, error) {
	return CleanResult{}, ErrUnsupportedPlatform
}

func (p *linuxProvider) TrashFiles(paths []string) (CleanResult, error) {
	return CleanResult{}, ErrUnsupportedPlatform
}

func (p *linuxProvider) TrashFilesWithProgress(ctx context.Context, paths []string, onProgress func(JunkProgressEvent)) (CleanResult, error) {
	return CleanResult{}, ErrUnsupportedPlatform
}

func (p *linuxProvider) RevealInExplorer(path string) error {
	return ErrUnsupportedPlatform
}

func (p *linuxProvider) ListTargetCandidates(ctx context.Context) ([]TargetCandidate, error) {
	return nil, ErrUnsupportedPlatform
}

func (p *linuxProvider) InspectTarget(ctx context.Context, targetPath string) (TargetInspection, error) {
	return TargetInspection{}, ErrUnsupportedPlatform
}

func (p *linuxProvider) StartHunterMode(ctx context.Context, onEvent func(HunterActionEvent)) error {
	return ErrUnsupportedPlatform
}

func (p *linuxProvider) StopHunterMode() {}

func (p *linuxProvider) KillTargetProcess(exePath string) error {
	return ErrUnsupportedPlatform
}

func (p *linuxProvider) KillAndDeleteTarget(exePath string, shortcutPath string) (CleanResult, error) {
	return CleanResult{}, ErrUnsupportedPlatform
}

func (p *linuxProvider) ScanOrphanedFolders(ctx context.Context) ([]OrphanedFolderItem, error) {
	return nil, ErrUnsupportedPlatform
}

func (p *linuxProvider) CleanOrphanedFolders(paths []string, backupDir string) (CleanResult, error) {
	return CleanResult{}, ErrUnsupportedPlatform
}

func (p *linuxProvider) CleanOrphanedFoldersWithProgress(ctx context.Context, paths []string, backupDir string, onProgress func(JunkProgressEvent)) (CleanResult, error) {
	return CleanResult{}, ErrUnsupportedPlatform
}

func (p *linuxProvider) IgnoreOrphanedFolder(path string) error {
	return ErrUnsupportedPlatform
}

func (p *linuxProvider) GetIgnoredOrphanedFolders(ctx context.Context) ([]OrphanedFolderItem, error) {
	return nil, ErrUnsupportedPlatform
}

func (p *linuxProvider) RestoreOrphanedFolder(path string) error {
	return ErrUnsupportedPlatform
}

func (p *linuxProvider) InspectOrphanedFolder(ctx context.Context, folderPath string) (OrphanedFolderInspection, error) {
	return OrphanedFolderInspection{}, ErrUnsupportedPlatform
}

func (p *linuxProvider) GetWindowsFeatures(ctx context.Context) ([]WindowsFeature, error) {
	return nil, ErrUnsupportedPlatform
}

func (p *linuxProvider) DisableWindowsFeature(ctx context.Context, featureName string) error {
	return ErrUnsupportedPlatform
}

func (p *linuxProvider) GetWindowsUpdates(ctx context.Context) ([]WindowsUpdateItem, error) {
	return nil, ErrUnsupportedPlatform
}

func (p *linuxProvider) UninstallWindowsUpdate(ctx context.Context, hotFixID string) error {
	return ErrUnsupportedPlatform
}

func (p *linuxProvider) CheckAppUpdates(ctx context.Context) (UpdateCheckResult, error) {
	return UpdateCheckResult{}, ErrUnsupportedPlatform
}

func (p *linuxProvider) UpgradeApp(ctx context.Context, packageID string, onProgress func(WingetProgressEvent)) error {
	return ErrUnsupportedPlatform
}

func (p *linuxProvider) CancelAppUpgrade(packageID string) error {
	return ErrUnsupportedPlatform
}

func (p *linuxProvider) CheckRunningUpdates(items []AppUpdateItem) []AppUpdateItem {
	return []AppUpdateItem{}
}

func (p *linuxProvider) CloseAppForUpdate(item AppUpdateItem) error {
	return ErrUnsupportedPlatform
}

func (p *linuxProvider) ExportWingetApps(ctx context.Context, outputPath string) (WingetExportResult, error) {
	return WingetExportResult{}, ErrUnsupportedPlatform
}

func (p *linuxProvider) RepairApp(ctx context.Context, app InstalledApp) error {
	return ErrUnsupportedPlatform
}

func (p *linuxProvider) BatchUninstallApps(ctx context.Context, req BatchUninstallRequest, backupDir string, onProgress func(BatchUninstallProgressEvent)) (BatchUninstallResult, error) {
	return BatchUninstallResult{}, ErrUnsupportedPlatform
}

func (p *linuxProvider) TerminateActiveUninstall(appID string) error {
	return ErrUnsupportedPlatform
}

func (p *linuxProvider) OpenInstallLocation(app InstalledApp) error {
	return ErrUnsupportedPlatform
}

func (p *linuxProvider) OpenRegistryKey(regPath string) error {
	return ErrUnsupportedPlatform
}

func (p *linuxProvider) CloseBrowserProcess(ctx context.Context, exeName string) error {
	return ErrUnsupportedPlatform
}

func (p *linuxProvider) InspectBrowserCategory(ctx context.Context, categoryID string) (BrowserCategoryInspection, error) {
	return BrowserCategoryInspection{}, ErrUnsupportedPlatform
}

func (p *linuxProvider) CleanBrowserCategories(ctx context.Context, targets []BrowserCleanTarget) (CleanResult, error) {
	return CleanResult{}, ErrUnsupportedPlatform
}

func (p *linuxProvider) CleanBrowserCategoriesWithProgress(ctx context.Context, targets []BrowserCleanTarget, onProgress func(JunkProgressEvent)) (CleanResult, error) {
	return CleanResult{}, ErrUnsupportedPlatform
}

func (p *linuxProvider) GetBrowserExtensions(ctx context.Context) ([]BrowserExtension, error) {
	return nil, ErrUnsupportedPlatform
}

func (p *linuxProvider) RemoveBrowserExtensions(ctx context.Context, req BrowserExtensionRemoveRequest) (CleanResult, error) {
	return CleanResult{}, ErrUnsupportedPlatform
}

func (p *linuxProvider) RemoveBrowserExtensionsWithProgress(ctx context.Context, req BrowserExtensionRemoveRequest, onProgress func(JunkProgressEvent)) (CleanResult, error) {
	return CleanResult{}, ErrUnsupportedPlatform
}

func (p *linuxProvider) GetBrowserNotifications(ctx context.Context) ([]BrowserNotificationSite, error) {
	return nil, ErrUnsupportedPlatform
}

func (p *linuxProvider) RevokeBrowserNotifications(ctx context.Context, req BrowserNotificationRevokeRequest, backupDir string) (CleanResult, error) {
	return CleanResult{}, ErrUnsupportedPlatform
}

func (p *linuxProvider) RevokeBrowserNotificationsWithProgress(ctx context.Context, req BrowserNotificationRevokeRequest, backupDir string, onProgress func(JunkProgressEvent)) (CleanResult, error) {
	return CleanResult{}, ErrUnsupportedPlatform
}

func (p *linuxProvider) ScanObsoleteInstallers(ctx context.Context) ([]ObsoleteInstallerItem, error) {
	return nil, ErrUnsupportedPlatform
}

func (p *linuxProvider) CleanObsoleteInstallers(ctx context.Context, req ObsoleteInstallerCleanRequest) (CleanResult, error) {
	return CleanResult{}, ErrUnsupportedPlatform
}

func (p *linuxProvider) CleanObsoleteInstallersWithProgress(ctx context.Context, req ObsoleteInstallerCleanRequest, onProgress func(JunkProgressEvent)) (CleanResult, error) {
	return CleanResult{}, ErrUnsupportedPlatform
}
