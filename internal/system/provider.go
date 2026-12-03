package system

import (
	"context"
	"errors"
)

var (
	// ErrNotImplemented marks operations queued for upcoming implementation phases.
	ErrNotImplemented = errors.New("operation not yet implemented")
	// ErrUnsupportedPlatform marks operations not yet supported on the host OS.
	ErrUnsupportedPlatform = errors.New("unsupported operating system")
)

// PlatformService handles host metadata, runtime settings, elevation, and OS shell helpers.
type PlatformService interface {
	PlatformInfo() PlatformInfo
	ApplySettings(settings AppSettings)
	InvalidateCache(scope string)
	RelaunchElevated(args string) error
	RevealInExplorer(path string) error
	OpenInstallLocation(app InstalledApp) error
	OpenRegistryKey(regPath string) error
}

// UninstallerService manages classic Win32 app inventory, uninstallation, and leftover recovery.
type UninstallerService interface {
	GetInstalledApps(ctx context.Context) ([]InstalledApp, error)
	GetInstalledAppsFast(ctx context.Context, onPatch func([]AppEnrichPatch)) ([]InstalledApp, error)
	PreviewUninstallCommand(app InstalledApp, quiet bool) UninstallPreview
	CreateRestorePoint(ctx context.Context, description string) error
	BackupAppRegistry(app InstalledApp, backupDir string) (string, error)
	UninstallApp(ctx context.Context, app InstalledApp, opts UninstallOptions, backupDir string) error
	BatchUninstallApps(ctx context.Context, req BatchUninstallRequest, backupDir string, onProgress func(BatchUninstallProgressEvent)) (BatchUninstallResult, error)
	TerminateActiveUninstall(appID string) error
	RepairApp(ctx context.Context, app InstalledApp) error
	ScanLeftovers(ctx context.Context, app InstalledApp) ([]LeftoverItem, error)
	ScanLeftoversWithLevel(ctx context.Context, app InstalledApp, level string) ([]LeftoverItem, error)
	ScanBatchLeftovers(ctx context.Context, apps []InstalledApp, level string) ([]LeftoverItem, error)
	WarmLeftoverIndex(ctx context.Context)
	InspectLeftoverItem(ctx context.Context, item LeftoverItem) ([]LeftoverDetailEntry, error)
	RemoveLeftovers(ctx context.Context, items []LeftoverItem, backupDir string, createBackup bool, subject string) (CleanResult, error)
	RemoveLeftoversWithProgress(ctx context.Context, items []LeftoverItem, backupDir string, createBackup bool, subject string, onProgress func(JunkProgressEvent)) (CleanResult, error)
}

// UpdaterService integrates with Windows winget for checking, updating, cancelling, and exporting packages.
type UpdaterService interface {
	CheckAppUpdates(ctx context.Context) (UpdateCheckResult, error)
	UpgradeApp(ctx context.Context, packageID string, onProgress func(WingetProgressEvent)) error
	CancelAppUpgrade(packageID string) error
	CheckRunningUpdates(items []AppUpdateItem) []AppUpdateItem
	CloseAppForUpdate(item AppUpdateItem) error
	ExportWingetApps(ctx context.Context, outputPath string) (WingetExportResult, error)
}

// WindowsComponentsService manages Store apps, optional Windows features, KB updates, and native tools.
type WindowsComponentsService interface {
	GetWindowsApps(ctx context.Context) ([]WindowsApp, error)
	GetWindowsAppsFast(ctx context.Context, onPatch func([]WindowsAppSizePatch)) ([]WindowsApp, error)
	RemoveWindowsApp(ctx context.Context, packageFullName string) error
	RemoveWindowsAppsWithProgress(ctx context.Context, apps []WindowsApp, onProgress func(JunkProgressEvent)) (CleanResult, error)
	ScanWindowsAppLeftovers(ctx context.Context, app WindowsApp) ([]LeftoverItem, error)
	ScanBatchWindowsAppLeftovers(ctx context.Context, apps []WindowsApp) ([]LeftoverItem, error)
	GetWindowsFeatures(ctx context.Context) ([]WindowsFeature, error)
	DisableWindowsFeature(ctx context.Context, featureName string) error
	GetWindowsUpdates(ctx context.Context) ([]WindowsUpdateItem, error)
	UninstallWindowsUpdate(ctx context.Context, hotFixID string) error
	GetWindowsTools() []WindowsTool
	LaunchWindowsTool(toolID string) error
}

// CleanupService handles junk cleaning, space radar, orphaned directories/registry, and browser cleanup.
type CleanupService interface {
	ScanJunk(ctx context.Context) ([]JunkCategory, error)
	ScanSystemJunk(ctx context.Context) ([]JunkCategory, error)
	ScanBrowserJunk(ctx context.Context) ([]JunkCategory, error)
	CleanJunk(ctx context.Context, categoryIDs []string) (CleanResult, error)
	CleanJunkWithProgress(ctx context.Context, categoryIDs []string, onProgress func(JunkProgressEvent)) (CleanResult, error)
	ScanSpaceRadar(ctx context.Context, rootPath string, minFileMB int) (SpaceRadarReport, error)
	ScanDuplicateFiles(ctx context.Context, rootPath string, minFileMB int) (DuplicateScanReport, error)
	ScanDevGamingCaches(ctx context.Context) ([]JunkCategory, error)
	CleanDevGamingCaches(ctx context.Context, categoryIDs []string) (CleanResult, error)
	CleanDevGamingCachesWithProgress(ctx context.Context, categoryIDs []string, onProgress func(JunkProgressEvent)) (CleanResult, error)
	TrashFiles(paths []string) (CleanResult, error)
	TrashFilesWithProgress(ctx context.Context, paths []string, onProgress func(JunkProgressEvent)) (CleanResult, error)
	ScanOrphanedFolders(ctx context.Context) ([]OrphanedFolderItem, error)
	CleanOrphanedFolders(paths []string, backupDir string) (CleanResult, error)
	CleanOrphanedFoldersWithProgress(ctx context.Context, paths []string, backupDir string, onProgress func(JunkProgressEvent)) (CleanResult, error)
	IgnoreOrphanedFolder(path string) error
	GetIgnoredOrphanedFolders(ctx context.Context) ([]OrphanedFolderItem, error)
	RestoreOrphanedFolder(path string) error
	InspectOrphanedFolder(ctx context.Context, folderPath string) (OrphanedFolderInspection, error)
	CloseBrowserProcess(ctx context.Context, exeName string) error
	InspectBrowserCategory(ctx context.Context, categoryID string) (BrowserCategoryInspection, error)
	CleanBrowserCategories(ctx context.Context, targets []BrowserCleanTarget) (CleanResult, error)
	CleanBrowserCategoriesWithProgress(ctx context.Context, targets []BrowserCleanTarget, onProgress func(JunkProgressEvent)) (CleanResult, error)
	GetBrowserExtensions(ctx context.Context) ([]BrowserExtension, error)
	RemoveBrowserExtensions(ctx context.Context, req BrowserExtensionRemoveRequest) (CleanResult, error)
	RemoveBrowserExtensionsWithProgress(ctx context.Context, req BrowserExtensionRemoveRequest, onProgress func(JunkProgressEvent)) (CleanResult, error)
	GetBrowserNotifications(ctx context.Context) ([]BrowserNotificationSite, error)
	RevokeBrowserNotifications(ctx context.Context, req BrowserNotificationRevokeRequest, backupDir string) (CleanResult, error)
	RevokeBrowserNotificationsWithProgress(ctx context.Context, req BrowserNotificationRevokeRequest, backupDir string, onProgress func(JunkProgressEvent)) (CleanResult, error)
	ScanObsoleteInstallers(ctx context.Context) ([]ObsoleteInstallerItem, error)
	CleanObsoleteInstallers(ctx context.Context, req ObsoleteInstallerCleanRequest) (CleanResult, error)
	CleanObsoleteInstallersWithProgress(ctx context.Context, req ObsoleteInstallerCleanRequest, onProgress func(JunkProgressEvent)) (CleanResult, error)
}

// StartupService inspects and controls Windows startup entries and whitelist state.
type StartupService interface {
	GetStartupItems(ctx context.Context) ([]StartupItem, error)
	SetStartupEnabled(ctx context.Context, item StartupItem, enabled bool) error
	StopStartupItem(ctx context.Context, item StartupItem) error
	GetWhitelistedStartupIDs() ([]string, error)
	WhitelistStartupItem(id string) error
	RestoreStartupItem(id string) error
}

// TargetLockService drives Target Lock / Hunter Mode binary inspection and forced termination.
type TargetLockService interface {
	ScanForcedTarget(ctx context.Context, targetPath string) ([]LeftoverItem, error)
	ListTargetCandidates(ctx context.Context) ([]TargetCandidate, error)
	InspectTarget(ctx context.Context, targetPath string) (TargetInspection, error)
	StartHunterMode(ctx context.Context, onEvent func(HunterActionEvent)) error
	StopHunterMode()
	KillTargetProcess(exePath string) error
	KillAndDeleteTarget(exePath string, shortcutPath string) (CleanResult, error)
}

// DiagnosticsService audits system health and safety readiness metrics.
type DiagnosticsService interface {
	RunDiagnostics(ctx context.Context) (DiagnosticReport, error)
}

// Provider abstracts OS-specific uninstallation, leftover scanning, junk cleaning,
// startup management, and built-in system tools behind a cross-platform contract.
type Provider interface {
	PlatformService
	UninstallerService
	UpdaterService
	WindowsComponentsService
	CleanupService
	StartupService
	TargetLockService
	DiagnosticsService
}
