package system

import "strings"

// RiskLevel indicates whether an item is safe to remove or requires user review.
type RiskLevel string

const (
	RiskSafe   RiskLevel = "safe"
	RiskReview RiskLevel = "review"
)

// PlatformInfo describes the host operating system and privilege state.
type PlatformInfo struct {
	OS         string `json:"os"`
	Arch       string `json:"arch"`
	OSName     string `json:"osName"`
	OSBuild    string `json:"osBuild"`
	IsElevated bool   `json:"isElevated"`
	Supported  bool   `json:"supported"`
}

// InstalledApp represents an installed application discovered on the system.
type InstalledApp struct {
	ID                   string `json:"id"`
	Name                 string `json:"name"`
	Publisher            string `json:"publisher"`
	Version              string `json:"version"`
	InstallDate          string `json:"installDate"`
	InstallLocation      string `json:"installLocation"`
	UninstallString      string `json:"uninstallString"`
	QuietUninstallString string `json:"quietUninstallString"`
	RegistryKey          string `json:"registryKey"`
	DisplayIcon          string `json:"displayIcon"`
	IconDataURI          string `json:"iconDataUri"`
	Website              string `json:"website"`
	HelpLink             string `json:"helpLink"`
	OpenLocation         string `json:"openLocation"`
	Arch                 string `json:"arch"`
	SizeBytes            int64  `json:"sizeBytes"`
	IsOrphaned           bool   `json:"isOrphaned"`
	HasQuietUninstall    bool   `json:"hasQuietUninstall"`
	Source               string `json:"source"`
	IsSystemComponent    bool   `json:"isSystemComponent"`
	SignatureStatus      string `json:"signatureStatus,omitempty"`
	SignatureSigner      string `json:"signatureSigner,omitempty"`
	BundleFlag           bool   `json:"bundleFlag,omitempty"`
	BundleReason         string `json:"bundleReason,omitempty"`
}

// AppEnrichPatch streams asynchronous size, location, date, icon, orphan, or trust updates for an InstalledApp.
type AppEnrichPatch struct {
	ID              string `json:"id"`
	SizeBytes       int64  `json:"sizeBytes"`
	OpenLocation    string `json:"openLocation,omitempty"`
	InstallDate     string `json:"installDate,omitempty"`
	IconDataURI     string `json:"iconDataUri,omitempty"`
	IsOrphaned      bool   `json:"isOrphaned"`
	SignatureStatus string `json:"signatureStatus,omitempty"`
	SignatureSigner string `json:"signatureSigner,omitempty"`
	BundleFlag      bool   `json:"bundleFlag,omitempty"`
	BundleReason    string `json:"bundleReason,omitempty"`
}

// FileSignatureInfo describes the Authenticode digital signature status of a local executable.
type FileSignatureInfo struct {
	Status   string `json:"status"`
	Signer   string `json:"signer,omitempty"`
	Verified bool   `json:"verified"`
	Path     string `json:"path,omitempty"`
}

// WindowsAppSizePatch streams asynchronous package size updates for a WindowsApp.
type WindowsAppSizePatch struct {
	ID        string `json:"id"`
	SizeBytes int64  `json:"sizeBytes"`
}

// BootstrapState bundles initial frontend startup metadata into a single IPC payload.
type BootstrapState struct {
	Version            string         `json:"version"`
	Platform           PlatformInfo   `json:"platform"`
	Settings           AppSettings    `json:"settings"`
	InitialTab         string         `json:"initialTab"`
	InitialApps        []InstalledApp `json:"initialApps,omitempty"`
	SessionRestoreTime string         `json:"sessionRestoreTime,omitempty"`
}

// CustomWindowsTool stores a user-defined tool shortcut persisted inside AppSettings.
type CustomWindowsTool struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Command     string `json:"command"`
	Args        string `json:"args,omitempty"`
}

// AppSettings stores user-configurable behavior and UI preferences.
type AppSettings struct {
	Language                    string   `json:"language"`
	Theme                       string   `json:"theme"`
	AlwaysRunAsAdmin            bool     `json:"alwaysRunAsAdmin"`
	ShowSystemComponents        bool     `json:"showSystemComponents"`
	CreateRestorePoint          bool     `json:"createRestorePoint"`
	CheckAllLeftovers           bool     `json:"checkAllLeftovers"`
	ScanAllUserAccounts         bool     `json:"scanAllUserAccounts"`
	StopRunningProcesses        bool     `json:"stopRunningProcesses"`
	DeleteLeftoversToBin        bool     `json:"deleteLeftoversToBin"`
	CreateRegistryBackup        bool     `json:"createRegistryBackup"`
	AskBackupOnUninstall        bool     `json:"askBackupOnUninstall"`
	HeavyThresholdMB            int      `json:"heavyThresholdMB"`
	WindowsAppsHeavyThresholdMB int      `json:"windowsAppsHeavyThresholdMB"`
	ExcludedRegistryKeys        []string `json:"excludedRegistryKeys"`
	ExcludedFolders             []string `json:"excludedFolders"`
	JunkIgnoreRecent24h         bool     `json:"junkIgnoreRecent24h"`
	JunkIgnoreRecentHours       int      `json:"junkIgnoreRecentHours"`
	JunkDeleteToBin             bool     `json:"junkDeleteToBin"`
	JunkExcludedFolders         []string `json:"junkExcludedFolders"`
	JunkIncludedFolders         []string `json:"junkIncludedFolders"`
	DefaultViewMode             string   `json:"defaultViewMode"`
	ShowSmallIcons              bool     `json:"showSmallIcons"`
	ShowButtonLabels            bool     `json:"showButtonLabels"`
	HunterHasPos                bool     `json:"hunterHasPos"`
	HunterPosX                  int      `json:"hunterPosX"`
	HunterPosY                  int      `json:"hunterPosY"`
	HunterAlwaysOnTop           bool     `json:"hunterAlwaysOnTop"`
	HunterOpacity               int      `json:"hunterOpacity"`
	HunterMinimizeWindow        bool     `json:"hunterMinimizeWindow"`
	HunterShowTooltip           bool                `json:"hunterShowTooltip"`
	HunterAllowPortableCleanup  bool                `json:"hunterAllowPortableCleanup"`
	HunterClickAction           string              `json:"hunterClickAction"`
	BatchMaxConcurrency         int                 `json:"batchMaxConcurrency"`
	UninstallTimeoutSec         int                 `json:"uninstallTimeoutSec"`
	PortableFolders             []string            `json:"portableFolders"`
	PreUninstallHook            string              `json:"preUninstallHook,omitempty"`
	PostUninstallHook           string              `json:"postUninstallHook,omitempty"`
	CustomTools                 []CustomWindowsTool `json:"customTools,omitempty"`
}

// DefaultSettings returns safe, conservative defaults for Saken.
func DefaultSettings() AppSettings {
	return AppSettings{
		Language:                    "en",
		Theme:                       "system",
		AlwaysRunAsAdmin:            false,
		ShowSystemComponents:        false,
		CreateRestorePoint:          false,
		CheckAllLeftovers:           false,
		ScanAllUserAccounts:         false,
		StopRunningProcesses:        true,
		DeleteLeftoversToBin:        true,
		CreateRegistryBackup:        true,
		AskBackupOnUninstall:        true,
		HeavyThresholdMB:            1024,
		WindowsAppsHeavyThresholdMB: 100,
		ExcludedRegistryKeys: []string{
			`HKLM\SOFTWARE\Classes\CLSID`,
			`HKCU\SOFTWARE\Classes\CLSID`,
			`HKLM\SOFTWARE\Classes\TypeLib`,
			`HKLM\SOFTWARE\Classes\Interface`,
		},
		ExcludedFolders:            []string{},
		JunkIgnoreRecent24h:        true,
		JunkIgnoreRecentHours:      24,
		JunkDeleteToBin:            false,
		JunkExcludedFolders:        []string{},
		JunkIncludedFolders:        []string{},
		DefaultViewMode:            "details",
		ShowSmallIcons:             false,
		ShowButtonLabels:           true,
		HunterHasPos:               false,
		HunterAlwaysOnTop:          true,
		HunterOpacity:              100,
		HunterMinimizeWindow:       true,
		HunterShowTooltip:          true,
		HunterAllowPortableCleanup: true,
		HunterClickAction:          "menu",
		BatchMaxConcurrency:        2,
		UninstallTimeoutSec:        120,
		PortableFolders:            []string{},
		CustomTools:                []CustomWindowsTool{},
	}
}

// NormalizeLanguage maps supported UI language codes and BCP-47 tags to canonical Saken locales.
func NormalizeLanguage(raw string) string {
	code := strings.ToLower(strings.TrimSpace(raw))
	switch {
	case code == "es" || strings.HasPrefix(code, "es-") || strings.HasPrefix(code, "es_"):
		return "es"
	case code == "pt" || strings.HasPrefix(code, "pt-") || strings.HasPrefix(code, "pt_"):
		return "pt"
	case code == "zh" || strings.HasPrefix(code, "zh-") || strings.HasPrefix(code, "zh_"):
		return "zh"
	case code == "ja" || strings.HasPrefix(code, "ja-") || strings.HasPrefix(code, "ja_"):
		return "ja"
	case code == "ru" || strings.HasPrefix(code, "ru-") || strings.HasPrefix(code, "ru_"):
		return "ru"
	default:
		return "en"
	}
}

// LeftoverKind identifies the type of residual artifact left by an application.
type LeftoverKind string

const (
	LeftoverFile          LeftoverKind = "file"
	LeftoverFolder        LeftoverKind = "folder"
	LeftoverShortcut      LeftoverKind = "shortcut"
	LeftoverRegistry      LeftoverKind = "registry"
	LeftoverRegistryValue LeftoverKind = "registry_value"
	LeftoverFirewall      LeftoverKind = "firewall"
	LeftoverService       LeftoverKind = "service"
	LeftoverTask          LeftoverKind = "task"
)

// LeftoverDetailEntry describes a child file, registry entry, or firewall attribute inside a LeftoverItem.
type LeftoverDetailEntry struct {
	Label     string `json:"label"`
	Detail    string `json:"detail"`
	SizeBytes int64  `json:"sizeBytes"`
	Kind      string `json:"kind"`
}

// LeftoverItem represents a residual file, folder, registry key, value, firewall rule, service, or task.
type LeftoverItem struct {
	ID          string                `json:"id"`
	Kind        LeftoverKind          `json:"kind"`
	Path        string                `json:"path"`
	ValueName   string                `json:"valueName,omitempty"`
	ValueData   string                `json:"valueData,omitempty"`
	SizeBytes   int64                 `json:"sizeBytes"`
	FileCount   int                   `json:"fileCount,omitempty"`
	SubkeyCount int                   `json:"subkeyCount,omitempty"`
	ValueCount  int                   `json:"valueCount,omitempty"`
	Risk        RiskLevel             `json:"risk"`
	Reason      string                `json:"reason"`
	Account     string                `json:"account,omitempty"`
	Details     []LeftoverDetailEntry `json:"details,omitempty"`
}

// UninstallOptions configures how an application uninstaller should be invoked.
type UninstallOptions struct {
	Quiet        bool `json:"quiet"`
	Backup       bool `json:"backup"`
	RestorePoint bool `json:"restorePoint"`
}

// UninstallPreview describes the exact uninstaller command and binary availability before execution.
type UninstallPreview struct {
	Command      string `json:"command"`
	Executable   string `json:"executable"`
	ExistsOnDisk bool   `json:"existsOnDisk"`
	Quiet        bool   `json:"quiet"`
}

// BatchUninstallRequest configures parallel MSI-safe batch uninstallation and Hang Guard timeout.
type BatchUninstallRequest struct {
	Apps           []InstalledApp `json:"apps"`
	Quiet          bool           `json:"quiet"`
	CreateBackup   bool           `json:"createBackup"`
	MaxConcurrency int            `json:"maxConcurrency"`
	TimeoutSeconds int            `json:"timeoutSeconds"`
	RunHooks       bool           `json:"runHooks"`
}

// BatchUninstallProgressEvent streams live state transitions for each queued app during batch uninstallation.
type BatchUninstallProgressEvent struct {
	AppID          string `json:"appId"`
	AppName        string `json:"appName"`
	Stage          string `json:"stage"`
	IsMSI          bool   `json:"isMsi"`
	ElapsedSec     int    `json:"elapsedSec"`
	TimeoutSec     int    `json:"timeoutSec"`
	Error          string `json:"error,omitempty"`
	CompletedCount int    `json:"completedCount"`
	TotalCount     int    `json:"totalCount"`
}

// BatchUninstallResult summarizes completed, force-terminated, skipped, and failed apps after a batch run.
type BatchUninstallResult struct {
	CompletedAppIDs  []string `json:"completedAppIds"`
	TerminatedAppIDs []string `json:"terminatedAppIds"`
	FailedErrors     []string `json:"failedErrors"`
	SkippedCount     int      `json:"skippedCount"`
	Cancelled        bool     `json:"cancelled"`
}

// HistoryRemovedItem records a single removed file, folder, registry key, app, package, or extension for auditability.
type HistoryRemovedItem struct {
	Kind      string `json:"kind"`
	Path      string `json:"path"`
	Label     string `json:"label,omitempty"`
	Account   string `json:"account,omitempty"`
	SizeBytes int64  `json:"sizeBytes,omitempty"`
}

// CleanResult summarizes the outcome of a cleanup or leftover removal run.
type CleanResult struct {
	RemovedCount int                  `json:"removedCount"`
	SkippedCount int                  `json:"skippedCount,omitempty"`
	FailedCount  int                  `json:"failedCount"`
	FreedBytes   int64                `json:"freedBytes"`
	BackupPath   string               `json:"backupPath"`
	Cancelled    bool                 `json:"cancelled,omitempty"`
	Errors       []string             `json:"errors"`
	RemovedItems []HistoryRemovedItem `json:"removedItems,omitempty"`
}

// JunkProgressEvent streams live per-category progress during cleanup execution.
type JunkProgressEvent struct {
	Operation          string `json:"operation,omitempty"`
	Stage              string `json:"stage"`
	CategoryID         string `json:"categoryId"`
	CategoryName       string `json:"categoryName"`
	Index              int    `json:"index"`
	Total              int    `json:"total"`
	CompletedCount     int    `json:"completedCount"`
	RemovedCount       int    `json:"removedCount"`
	SkippedCount       int    `json:"skippedCount"`
	FailedCount        int    `json:"failedCount"`
	FreedBytes         int64  `json:"freedBytes"`
	CategoryRemoved    int    `json:"categoryRemoved"`
	CategorySkipped    int    `json:"categorySkipped"`
	CategoryFailed     int    `json:"categoryFailed"`
	CategoryFreedBytes int64  `json:"categoryFreedBytes"`
	Error              string `json:"error,omitempty"`
}

// JunkCategory describes a group of temporary, browser, or Windows trace items eligible for cleanup.
type JunkCategory struct {
	ID             string    `json:"id"`
	Name           string    `json:"name"`
	Description    string    `json:"description"`
	Group          string    `json:"group"`
	BrowserName    string    `json:"browserName"`
	BrowserExe     string    `json:"browserExe"`
	BrowserIcon    string    `json:"browserIcon"`
	BrowserRunning bool      `json:"browserRunning"`
	Orphaned       bool      `json:"orphaned"`
	Paths          []string  `json:"paths"`
	SizeBytes      int64     `json:"sizeBytes"`
	FileCount      int       `json:"fileCount"`
	Risk           RiskLevel `json:"risk"`
}

// BrowserInspectEntry represents a single cache subfolder or SQLite domain/field entry inside a browser category.
type BrowserInspectEntry struct {
	ID        string `json:"id"`
	Label     string `json:"label"`
	Sublabel  string `json:"sublabel"`
	Path      string `json:"path"`
	SizeBytes int64  `json:"sizeBytes"`
	ItemCount int    `json:"itemCount"`
}

// BrowserCategoryInspection holds the live breakdown rendered inside the Browsers Cleaner Slide-Over Drawer.
type BrowserCategoryInspection struct {
	CategoryID  string                `json:"categoryId"`
	BrowserName string                `json:"browserName"`
	BrowserExe  string                `json:"browserExe"`
	BrowserIcon string                `json:"browserIcon"`
	Running     bool                  `json:"running"`
	Kind        string                `json:"kind"`
	Locked      bool                  `json:"locked"`
	LockMessage string                `json:"lockMessage"`
	TotalCount  int                   `json:"totalCount"`
	TotalBytes  int64                 `json:"totalBytes"`
	Truncated   bool                  `json:"truncated,omitempty"`
	TotalUnique int                   `json:"totalUnique,omitempty"`
	Entries     []BrowserInspectEntry `json:"entries"`
}

// BrowserCleanTarget selects one browser category and any subfolders or domains excluded/protected by the user.
type BrowserCleanTarget struct {
	CategoryID  string   `json:"categoryId"`
	ExcludedIDs []string `json:"excludedIds"`
}

// BrowserExtension describes a Chromium or Gecko browser extension discovered in a local profile.
type BrowserExtension struct {
	ID             string   `json:"id"`
	ExtensionID    string   `json:"extensionId"`
	Name           string   `json:"name"`
	Version        string   `json:"version"`
	Description    string   `json:"description"`
	BrowserID      string   `json:"browserId"`
	BrowserName    string   `json:"browserName"`
	BrowserExe     string   `json:"browserExe"`
	BrowserIcon    string   `json:"browserIcon"`
	BrowserRunning bool     `json:"browserRunning"`
	Engine         string   `json:"engine"`
	ProfileName    string   `json:"profileName"`
	ProfilePath    string   `json:"profilePath"`
	InstallPath    string   `json:"installPath"`
	IconDataURI    string   `json:"iconDataUri"`
	SizeBytes      int64    `json:"sizeBytes"`
	Enabled        bool     `json:"enabled"`
	Source         string   `json:"source"`
	Removable      bool     `json:"removable"`
	Permissions    []string `json:"permissions"`
	HighPrivilege  bool     `json:"highPrivilege"`
}

// BrowserExtensionRemoveRequest identifies validated extension IDs to uninstall and optional running browser processes to close.
type BrowserExtensionRemoveRequest struct {
	ExtensionIDs     []string `json:"extensionIds"`
	CloseBrowserExes []string `json:"closeBrowserExes"`
}

// BrowserNotificationSite describes a web push notification permission entry inside a browser profile.
type BrowserNotificationSite struct {
	ID             string `json:"id"`
	Origin         string `json:"origin"`
	RawKey         string `json:"rawKey"`
	Host           string `json:"host"`
	BrowserID      string `json:"browserId"`
	BrowserName    string `json:"browserName"`
	BrowserExe     string `json:"browserExe"`
	BrowserIcon    string `json:"browserIcon"`
	BrowserRunning bool   `json:"browserRunning"`
	Engine         string `json:"engine"`
	ProfileName    string `json:"profileName"`
	ProfilePath    string `json:"profilePath"`
	Permission     string `json:"permission"`
	RiskLevel      string `json:"riskLevel"`
	RiskReason     string `json:"riskReason,omitempty"`
	LastModified   int64  `json:"lastModified,omitempty"`
}

// BrowserNotificationRevokeRequest specifies notification entries to remove or block and optional running browsers to close.
type BrowserNotificationRevokeRequest struct {
	SiteIDs          []string `json:"siteIds"`
	Mode             string   `json:"mode"`
	CloseBrowserExes []string `json:"closeBrowserExes"`
}

// ObsoleteInstallerItem represents a redundant, superseded, or stale installer archive found in user download/cache locations.
type ObsoleteInstallerItem struct {
	ID                string `json:"id"`
	Path              string `json:"path"`
	FileName          string `json:"fileName"`
	Folder            string `json:"folder"`
	SourceLocation    string `json:"sourceLocation"`
	Extension         string `json:"extension"`
	SizeBytes         int64  `json:"sizeBytes"`
	ModifiedUnix      int64  `json:"modifiedUnix"`
	AgeDays           int    `json:"ageDays"`
	Category          string `json:"category"`
	Recommended       bool   `json:"recommended"`
	ProductKey        string `json:"productKey"`
	DetectedVersion   string `json:"detectedVersion,omitempty"`
	MatchedAppName    string `json:"matchedAppName,omitempty"`
	MatchedAppVersion string `json:"matchedAppVersion,omitempty"`
	SupersededBy      string `json:"supersededBy,omitempty"`
	Reason            string `json:"reason"`
}

// ObsoleteInstallerCleanRequest deletes or recycles selected installer files.
type ObsoleteInstallerCleanRequest struct {
	Paths     []string `json:"paths"`
	Permanent bool     `json:"permanent"`
}

// StartupItem represents a program or service configured to run automatically at system startup.
type StartupItem struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Command      string `json:"command"`
	Location     string `json:"location"`
	Source       string `json:"source"`
	Kind         string `json:"kind"`
	IconDataURI  string `json:"iconDataUri"`
	Running      bool   `json:"running"`
	Enabled      bool   `json:"enabled"`
	MemoryBytes  uint64 `json:"memoryBytes"`
	ProcessCount int    `json:"processCount"`
	Safety       string `json:"safety"`
	SafetyReason string `json:"safetyReason"`
}

// TargetCandidate represents an open window or desktop shortcut eligible for Target Lock inspection.
type TargetCandidate struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Source       string `json:"source"`
	ShortcutPath string `json:"shortcutPath"`
	ExePath      string `json:"exePath"`
	WindowTitle  string `json:"windowTitle"`
	PID          uint32 `json:"pid"`
	MemoryBytes  uint64 `json:"memoryBytes"`
	IconDataURI  string `json:"iconDataUri"`
}

// TargetInspection holds full live state, matched app/startup records, and actions for a locked target.
type TargetInspection struct {
	Name              string        `json:"name"`
	ShortcutPath      string        `json:"shortcutPath"`
	ExePath           string        `json:"exePath"`
	InstallFolder     string        `json:"installFolder"`
	FileSizeBytes     int64         `json:"fileSizeBytes"`
	IconDataURI       string        `json:"iconDataUri"`
	Running           bool          `json:"running"`
	ProcessCount      int           `json:"processCount"`
	MemoryBytes       uint64        `json:"memoryBytes"`
	PID               uint32        `json:"pid"`
	WindowTitle       string        `json:"windowTitle"`
	Safety            string        `json:"safety"`
	SafetyReason      string        `json:"safetyReason"`
	IsUWPApp          bool          `json:"isUwpApp"`
	PackageFullName   string        `json:"packageFullName,omitempty"`
	PackageFamilyName string        `json:"packageFamilyName,omitempty"`
	MatchedApp        *InstalledApp `json:"matchedApp"`
	MatchedStartup    *StartupItem  `json:"matchedStartup"`
	MatchedWindowsApp *WindowsApp   `json:"matchedWindowsApp,omitempty"`
}

// HunterPrefs stores persisted Hunter Mode reticle position, z-order, and opacity.
type HunterPrefs struct {
	HasPos      bool `json:"hasPos"`
	PosX        int  `json:"posX"`
	PosY        int  `json:"posY"`
	AlwaysOnTop bool `json:"alwaysOnTop"`
	Opacity     int  `json:"opacity"`
}

// HunterActionEvent notifies the frontend when Hunter Mode restores Saken, opens help, persists prefs, or triggers uninstall/trace.
type HunterActionEvent struct {
	Action     string            `json:"action"`
	Inspection *TargetInspection `json:"inspection,omitempty"`
	Prefs      *HunterPrefs      `json:"prefs,omitempty"`
}

// OrphanedFolderItem describes an orphaned folder or orphaned Registry entry left behind by removed software.
type OrphanedFolderItem struct {
	ID               string    `json:"id"`
	Kind             string    `json:"kind"` // "folder" | "registry" | "registry_value"
	Path             string    `json:"path"`
	ValueName        string    `json:"valueName,omitempty"`
	Name             string    `json:"name"`
	RootLabel        string    `json:"rootLabel"`
	SizeBytes        int64     `json:"sizeBytes"`
	FileCount        int       `json:"fileCount"`
	LastModifiedUnix int64     `json:"lastModifiedUnix"`
	HasExecutables   bool      `json:"hasExecutables"`
	Risk             RiskLevel `json:"risk"`
	Reason           string    `json:"reason"`
}

// OrphanedFileEntry describes a file inside an orphaned folder for inline inspection.
type OrphanedFileEntry struct {
	Name         string `json:"name"`
	RelativePath string `json:"relativePath"`
	Extension    string `json:"extension"`
	SizeBytes    int64  `json:"sizeBytes"`
	ModifiedUnix int64  `json:"modifiedUnix"`
}

// OrphanedFolderInspection holds the top files inside an orphaned folder.
type OrphanedFolderInspection struct {
	FolderPath string              `json:"folderPath"`
	TotalFiles int                 `json:"totalFiles"`
	TotalBytes int64               `json:"totalBytes"`
	Truncated  bool                `json:"truncated"`
	Files      []OrphanedFileEntry `json:"files"`
}

// WindowsFeature represents an optional Windows feature managed via DISM.
type WindowsFeature struct {
	Name         string `json:"name"`
	DisplayName  string `json:"displayName"`
	State        string `json:"state"`
	Safety       string `json:"safety"`
	SafetyReason string `json:"safetyReason"`
}

// WindowsUpdateItem represents an installed Windows hotfix / KB update.
type WindowsUpdateItem struct {
	HotFixID    string `json:"hotFixId"`
	Description string `json:"description"`
	InstalledOn string `json:"installedOn"`
	Caption     string `json:"caption"`
}

// DiagnosticInsight represents a single actionable PC health finding.
type DiagnosticInsight struct {
	ID          string `json:"id"`
	Category    string `json:"category"`
	Severity    string `json:"severity"`
	BytesImpact int64  `json:"bytesImpact"`
	Count       int    `json:"count"`
	TargetTab   string `json:"targetTab"`
}

// CorruptedAppItem represents a registered app whose install directory or uninstaller is broken/missing.
type CorruptedAppItem struct {
	App         InstalledApp `json:"app"`
	IssueCode   string       `json:"issueCode"`
	MissingPath string       `json:"missingPath"`
	CanRepair   bool         `json:"canRepair"`
	FolderAlive bool         `json:"folderAlive"`
}

// DiagnosticReport summarizes real-time system health metrics and findings.
type DiagnosticReport struct {
	Score                 int                 `json:"score"`
	HeavyAppsCount        int                 `json:"heavyAppsCount"`
	HeavyAppsBytes        int64               `json:"heavyAppsBytes"`
	OrphanedAppsCount     int                 `json:"orphanedAppsCount"`
	ActiveStartupRamBytes uint64              `json:"activeStartupRamBytes"`
	HeavyServicesCount    int                 `json:"heavyServicesCount"`
	ReclaimableJunkBytes  int64               `json:"reclaimableJunkBytes"`
	BrowserCacheBytes     int64               `json:"browserCacheBytes"`
	BrowserCacheCount     int                 `json:"browserCacheCount"`
	OrphanedBrowsersCount int                 `json:"orphanedBrowsersCount"`
	OrphanedBrowsersBytes int64               `json:"orphanedBrowsersBytes"`
	DevGamingCacheBytes     int64               `json:"devGamingCacheBytes"`
	ObsoleteInstallersCount int                 `json:"obsoleteInstallersCount"`
	ObsoleteInstallersBytes int64               `json:"obsoleteInstallersBytes"`
	Insights                []DiagnosticInsight `json:"insights"`
	CorruptedApps           []CorruptedAppItem  `json:"corruptedApps"`
}

// LargeFileItem describes a large or forgotten file discovered by Space Radar.
type LargeFileItem struct {
	Path          string `json:"path"`
	Name          string `json:"name"`
	Folder        string `json:"folder"`
	Extension     string `json:"extension"`
	SizeBytes     int64  `json:"sizeBytes"`
	ModifiedUnix  int64  `json:"modifiedUnix"`
	IsOldDownload bool   `json:"isOldDownload"`
}

// HeavyFolderItem summarizes a subfolder contributing significant disk usage.
type HeavyFolderItem struct {
	Path      string `json:"path"`
	Name      string `json:"name"`
	SizeBytes int64  `json:"sizeBytes"`
	FileCount int    `json:"fileCount"`
}

// SpaceRadarReport aggregates disk breakdown, large files, forgotten downloads, and Dev/Gaming caches.
type SpaceRadarReport struct {
	RootPath        string            `json:"rootPath"`
	MinFileBytes    int64             `json:"minFileBytes"`
	ScannedFiles    int               `json:"scannedFiles"`
	ScanEngine      string            `json:"scanEngine,omitempty"`
	DevGamingCaches []JunkCategory    `json:"devGamingCaches"`
	HeavyFolders    []HeavyFolderItem `json:"heavyFolders"`
	LargeFiles      []LargeFileItem   `json:"largeFiles"`
	OldDownloads    []LargeFileItem   `json:"oldDownloads"`
}

// WindowsTool represents a built-in or user-defined Windows diagnostic or administration utility.
type WindowsTool struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Category    string `json:"category"`
	IconDataURI string `json:"iconDataUri"`
	Command     string `json:"command,omitempty"`
	Args        string `json:"args,omitempty"`
	IsCustom    bool   `json:"isCustom,omitempty"`
}

// WindowsApp represents a Microsoft Store / UWP application package.
type WindowsApp struct {
	ID                string `json:"id"`
	Name              string `json:"name"`
	PackageName       string `json:"packageName"`
	PackageFamilyName string `json:"packageFamilyName"`
	PackageFullName   string `json:"packageFullName"`
	Publisher         string `json:"publisher"`
	Version           string `json:"version"`
	InstallLocation   string `json:"installLocation"`
	IconDataURI       string `json:"iconDataUri"`
	SizeBytes         int64  `json:"sizeBytes"`
	Safety            string `json:"safety"`
	SafetyReason      string `json:"safetyReason"`
}

// AppUpdateItem represents an outdated application upgrade available through winget.
type AppUpdateItem struct {
	Name             string `json:"name"`
	ID               string `json:"id"`
	InstalledVersion string `json:"installedVersion"`
	AvailableVersion string `json:"availableVersion"`
	Source           string `json:"source"`
	IconDataURI      string `json:"iconDataUri"`
	Running          bool   `json:"running"`
	RunningExe       string `json:"runningExe,omitempty"`
	InstallLocation  string `json:"installLocation,omitempty"`
}

// UpdateCheckResult summarizes winget availability and outdated packages found on disk.
type UpdateCheckResult struct {
	WingetAvailable bool            `json:"wingetAvailable"`
	WingetVersion   string          `json:"wingetVersion"`
	Items           []AppUpdateItem `json:"items"`
	CheckedAtUnix   int64           `json:"checkedAtUnix,omitempty"`
	FromCache       bool            `json:"fromCache,omitempty"`
}

// WingetProgressEvent reports live stage and transfer progress during a winget upgrade.
type WingetProgressEvent struct {
	ID      string `json:"id"`
	Stage   string `json:"stage"`
	Percent int    `json:"percent"`
	Detail  string `json:"detail"`
}

// WingetExportResult describes a saved portable winget JSON backup file.
type WingetExportResult struct {
	Path         string `json:"path"`
	PackageCount int    `json:"packageCount"`
}

// AppExportRequest configures exporting the installed applications list to HTML or JSON.
type AppExportRequest struct {
	Format  string         `json:"format"`
	Columns []string       `json:"columns"`
	Apps    []InstalledApp `json:"apps"`
}

// AppExportResult reports the outcome of an applications list export operation.
type AppExportResult struct {
	FilePath  string `json:"filePath"`
	Format    string `json:"format"`
	AppCount  int    `json:"appCount"`
	Cancelled bool   `json:"cancelled"`
}

// CleanupHistoryEntry records a completed or cancelled cleanup operation for auditability.
type CleanupHistoryEntry struct {
	ID             string               `json:"id"`
	Timestamp      int64                `json:"timestamp"`
	Operation      string               `json:"operation"`
	Subject        string               `json:"subject,omitempty"`
	Publisher      string               `json:"publisher,omitempty"`
	Version        string               `json:"version,omitempty"`
	FreedBytes     int64                `json:"freedBytes"`
	RemovedCount   int                  `json:"removedCount"`
	SkippedCount   int                  `json:"skippedCount"`
	Cancelled      bool                 `json:"cancelled"`
	BackupPath     string               `json:"backupPath,omitempty"`
	Items          []HistoryRemovedItem `json:"items,omitempty"`
	TruncatedItems int                  `json:"truncatedItems,omitempty"`
}

// CleanupHistorySummary aggregates lifetime cleanup savings alongside chronological entries.
type CleanupHistorySummary struct {
	TotalFreedBytes   int64                 `json:"totalFreedBytes"`
	TotalRemovedCount int                   `json:"totalRemovedCount"`
	TotalSessions     int                   `json:"totalSessions"`
	TotalUninstalls   int                   `json:"totalUninstalls"`
	Entries           []CleanupHistoryEntry `json:"entries"`
}

// HistoryExportResult reports the outcome of exporting Saken's uninstall & cleanup history log.
type HistoryExportResult struct {
	FilePath   string `json:"filePath"`
	Format     string `json:"format"`
	EntryCount int    `json:"entryCount"`
	Cancelled  bool   `json:"cancelled"`
}

// RegistryBackupItem describes a saved .reg rollback snapshot in Saken's backups directory.
type RegistryBackupItem struct {
	FileName     string `json:"fileName"`
	Path         string `json:"path"`
	Label        string `json:"label"`
	SizeBytes    int64  `json:"sizeBytes"`
	ModifiedUnix int64  `json:"modifiedUnix"`
	AgeDays      int    `json:"ageDays"`
}

// SmartSweepRequest groups all user-approved safe categories to sweep in a single pass.
type SmartSweepRequest struct {
	JunkCategoryIDs  []string             `json:"junkCategoryIds"`
	BrowserTargets   []BrowserCleanTarget `json:"browserTargets"`
	DevCacheIDs      []string             `json:"devCacheIds"`
	CloseBrowserExes []string             `json:"closeBrowserExes"`
}

// DuplicateFileItem describes one file inside an exact-hash duplicate group.
type DuplicateFileItem struct {
	Path         string `json:"path"`
	Name         string `json:"name"`
	Folder       string `json:"folder"`
	Extension    string `json:"extension"`
	SizeBytes    int64  `json:"sizeBytes"`
	ModifiedUnix int64  `json:"modifiedUnix"`
}

// DuplicateGroup aggregates identical files sharing the same size and SHA-256 content hash.
type DuplicateGroup struct {
	Hash             string              `json:"hash"`
	SizeBytes        int64               `json:"sizeBytes"`
	ReclaimableBytes int64               `json:"reclaimableBytes"`
	Files            []DuplicateFileItem `json:"files"`
}

// DuplicateScanReport summarizes duplicate files found under a user-selected folder.
type DuplicateScanReport struct {
	RootPath         string           `json:"rootPath"`
	MinFileBytes     int64            `json:"minFileBytes"`
	ScannedFiles     int              `json:"scannedFiles"`
	ScanEngine       string           `json:"scanEngine,omitempty"`
	TotalGroups      int              `json:"totalGroups"`
	ReclaimableBytes int64            `json:"reclaimableBytes"`
	Groups           []DuplicateGroup `json:"groups"`
}

// ProfileExportResult reports the outcome of exporting Saken's portable profile.
type ProfileExportResult struct {
	FilePath           string `json:"filePath"`
	Cancelled          bool   `json:"cancelled"`
	IgnoredFolders     int    `json:"ignoredFolders"`
	StartupWhitelisted int    `json:"startupWhitelisted"`
}

// ProfileImportResult reports the restored settings and whitelist counts from a portable profile.
type ProfileImportResult struct {
	FilePath                string      `json:"filePath"`
	Cancelled               bool        `json:"cancelled"`
	Settings                AppSettings `json:"settings"`
	IgnoredFolders          int         `json:"ignoredFolders"`
	StartupWhitelisted      int         `json:"startupWhitelisted"`
	StrippedSensitiveFields []string    `json:"strippedSensitiveFields,omitempty"`
}

// AppUpdateCheckInfo reports the result of a manual on-demand GitHub Release check.
type AppUpdateCheckInfo struct {
	CurrentVersion  string `json:"currentVersion"`
	LatestVersion   string `json:"latestVersion"`
	UpdateAvailable bool   `json:"updateAvailable"`
	ReleaseURL      string `json:"releaseUrl"`
	PublishedAt     string `json:"publishedAt,omitempty"`
}

// InstallSnapshotSummary describes an active before/after install monitoring session.
type InstallSnapshotSummary struct {
	SessionID     string `json:"sessionId"`
	AppName       string `json:"appName"`
	InstallerPath string `json:"installerPath,omitempty"`
	StartedUnix   int64  `json:"startedUnix"`
	FolderCount   int    `json:"folderCount"`
	RegistryCount int    `json:"registryCount"`
}

// InstallTraceItem records one filesystem or registry artifact created during a monitored install.
type InstallTraceItem struct {
	Kind      string `json:"kind"`
	Path      string `json:"path"`
	ValueName string `json:"valueName,omitempty"`
}

// InstallTraceRecord persists the before/after diff captured for a monitored application install.
type InstallTraceRecord struct {
	ID            string             `json:"id"`
	Name          string             `json:"name"`
	InstallerPath string             `json:"installerPath,omitempty"`
	StartedUnix   int64              `json:"startedUnix"`
	FinishedUnix  int64              `json:"finishedUnix"`
	DurationSec   int                `json:"durationSec"`
	Items         []InstallTraceItem `json:"items"`
	Truncated     int                `json:"truncated,omitempty"`
}

// DriveVolumeInfo describes a fixed or removable volume evaluated for NTFS junction compatibility.
type DriveVolumeInfo struct {
	Letter           string `json:"letter"`
	RootPath         string `json:"rootPath"`
	Label            string `json:"label"`
	FileSystem       string `json:"fileSystem"`
	TotalBytes       int64  `json:"totalBytes"`
	FreeBytes        int64  `json:"freeBytes"`
	IsSystemDrive    bool   `json:"isSystemDrive"`
	SupportsJunction bool   `json:"supportsJunction"`
	DriveType        string `json:"driveType"`
}

// MovedAppRecord persists a folder relocation backed by a transparent NTFS Directory Junction.
type MovedAppRecord struct {
	ID              string `json:"id"`
	AppID           string `json:"appId,omitempty"`
	AppName         string `json:"appName"`
	Publisher       string `json:"publisher,omitempty"`
	OriginalPath    string `json:"originalPath"`
	TargetPath      string `json:"targetPath"`
	SizeBytes       int64  `json:"sizeBytes"`
	MovedAt         string `json:"movedAt"`
	JunctionHealthy bool   `json:"junctionHealthy"`
}

// AppMovePreview validates source/target safety, free disk space, and elevation needs before moving.
type AppMovePreview struct {
	AppName         string `json:"appName"`
	SourcePath      string `json:"sourcePath"`
	TargetPath      string `json:"targetPath"`
	SourceDrive     string `json:"sourceDrive"`
	TargetDrive     string `json:"targetDrive"`
	SourceBytes     int64  `json:"sourceBytes"`
	FileCount       int    `json:"fileCount"`
	TargetFreeBytes int64  `json:"targetFreeBytes"`
	EnoughSpace     bool     `json:"enoughSpace"`
	NeedsAdmin      bool     `json:"needsAdmin"`
	CanMove         bool     `json:"canMove"`
	BlockReason     string   `json:"blockReason,omitempty"`
	Warnings        []string `json:"warnings,omitempty"`
}

// AppMoveRequest configures moving an application directory onto another volume via NTFS junction.
type AppMoveRequest struct {
	AppID         string `json:"appId,omitempty"`
	AppName       string `json:"appName"`
	Publisher     string `json:"publisher,omitempty"`
	SourcePath    string `json:"sourcePath"`
	TargetRoot    string `json:"targetRoot"`
	StopProcesses bool   `json:"stopProcesses"`
}

// AppMoveProgressEvent streams live copy/verification/link stages during app moves or restores.
type AppMoveProgressEvent struct {
	Stage       string `json:"stage"`
	Message     string `json:"message,omitempty"`
	CopiedFiles int    `json:"copiedFiles"`
	TotalFiles  int    `json:"totalFiles"`
	CopiedBytes int64  `json:"copiedBytes"`
	TotalBytes  int64  `json:"totalBytes"`
	Percent     int    `json:"percent"`
}

// AppMoveResult summarizes the outcome of moving or restoring an application directory.
type AppMoveResult struct {
	Record      MovedAppRecord `json:"record"`
	CopiedFiles int            `json:"copiedFiles"`
	CopiedBytes int64          `json:"copiedBytes"`
	Restored    bool           `json:"restored,omitempty"`
	Warning     string         `json:"warning,omitempty"`
}

// ContextMenuItem describes an Explorer shell verb or COM ContextMenuHandler extension.
type ContextMenuItem struct {
	ID              string `json:"id"`
	Name            string `json:"name"`
	Scope           string `json:"scope"`
	Kind            string `json:"kind"`
	Hive            string `json:"hive"`
	RegistryKey     string `json:"registryKey"`
	CLSID           string `json:"clsid,omitempty"`
	Command         string `json:"command,omitempty"`
	BinaryPath      string `json:"binaryPath,omitempty"`
	Publisher       string `json:"publisher,omitempty"`
	SignatureStatus string `json:"signatureStatus,omitempty"`
	SignatureSigner string `json:"signatureSigner,omitempty"`
	Enabled         bool   `json:"enabled"`
	IsOrphaned      bool   `json:"isOrphaned"`
	Safety          string `json:"safety"`
	NeedsAdmin      bool   `json:"needsAdmin"`
}

// ScheduledTaskItem describes a non-core Windows Task Scheduler task parsed from XML metadata.
type ScheduledTaskItem struct {
	ID              string `json:"id"`
	Name            string `json:"name"`
	TaskPath        string `json:"taskPath"`
	Folder          string `json:"folder"`
	Author          string `json:"author,omitempty"`
	Description     string `json:"description,omitempty"`
	Command         string `json:"command,omitempty"`
	Arguments       string `json:"arguments,omitempty"`
	BinaryPath      string `json:"binaryPath,omitempty"`
	TriggerSummary  string `json:"triggerSummary,omitempty"`
	SignatureStatus string `json:"signatureStatus,omitempty"`
	SignatureSigner string `json:"signatureSigner,omitempty"`
	Enabled         bool   `json:"enabled"`
	IsOrphaned      bool   `json:"isOrphaned"`
	Safety          string `json:"safety"`
	NeedsAdmin      bool   `json:"needsAdmin"`
}

// ScheduledTaskScanResult returns discovered tasks plus how many System32\Tasks XML files failed ACL checks.
type ScheduledTaskScanResult struct {
	Tasks        []ScheduledTaskItem `json:"tasks"`
	SkippedByACL int                 `json:"skippedByAcl"`
}

// AutoPilotConfig stores user preferences for zero-RAM Windows Task Scheduler maintenance.
type AutoPilotConfig struct {
	Enabled                   bool   `json:"enabled"`
	Paused                    bool   `json:"paused"`
	Mode                      string `json:"mode"`                    // "audit" | "clean"
	Frequency                 string `json:"frequency"`               // "daily" | "weekly" | "monthly"
	DayOfWeek                 int    `json:"dayOfWeek"`               // 0 (Sunday) .. 6 (Saturday)
	DayOfMonth                int    `json:"dayOfMonth"`              // 1 .. 28
	TimeOfDay                 string `json:"timeOfDay"`               // "HH:MM"
	IncludeSystemTemp         bool   `json:"includeSystemTemp"`
	IncludeObsoleteInstallers bool   `json:"includeObsoleteInstallers"`
	SkipOnBattery             bool   `json:"skipOnBattery"`
	MinReclaimMB              int    `json:"minReclaimMB"`
}

// AutoPilotRunRecord captures one scheduled, manual, or CLI Auto-Pilot audit/clean pass.
type AutoPilotRunRecord struct {
	ID               string `json:"id"`
	Timestamp        string `json:"timestamp"`
	Mode             string `json:"mode"`
	Trigger          string `json:"trigger"`          // "scheduled" | "manual" | "cli"
	Status           string `json:"status"`           // "cleaned" | "audited" | "dry_run" | "skipped_battery" | "skipped_threshold" | "nothing_to_clean" | "error"
	ReclaimableBytes int64  `json:"reclaimableBytes"`
	FreedBytes       int64  `json:"freedBytes"`
	RemovedFiles     int    `json:"removedFiles"`
	JunkBytes        int64  `json:"junkBytes"`
	InstallersBytes  int64  `json:"installersBytes"`
	InstallersCount  int    `json:"installersCount"`
	DurationMs       int64  `json:"durationMs"`
	Summary          string `json:"summary,omitempty"`
	Error            string `json:"error,omitempty"`
}

// AutoPilotState combines saved Auto-Pilot configuration, live Windows Task status, and execution history.
type AutoPilotState struct {
	Config             AutoPilotConfig      `json:"config"`
	TaskInstalled      bool                 `json:"taskInstalled"`
	TaskEnabled        bool                 `json:"taskEnabled"`
	TaskRunning        bool                 `json:"taskRunning"`
	TaskName           string               `json:"taskName"`
	TaskDrift          string               `json:"taskDrift,omitempty"`
	NextRunTime        string               `json:"nextRunTime,omitempty"`
	ExePath            string               `json:"exePath"`
	ExePathMismatch    bool                 `json:"exePathMismatch"`
	LastRun            *AutoPilotRunRecord  `json:"lastRun,omitempty"`
	RecentRuns         []AutoPilotRunRecord `json:"recentRuns"`
	TotalLifetimeFreed int64                `json:"totalLifetimeFreed"`
}
