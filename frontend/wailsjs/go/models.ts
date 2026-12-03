export namespace system {
	
	export class InstalledApp {
	    id: string;
	    name: string;
	    publisher: string;
	    version: string;
	    installDate: string;
	    installLocation: string;
	    uninstallString: string;
	    quietUninstallString: string;
	    registryKey: string;
	    displayIcon: string;
	    iconDataUri: string;
	    website: string;
	    helpLink: string;
	    openLocation: string;
	    arch: string;
	    sizeBytes: number;
	    isOrphaned: boolean;
	    hasQuietUninstall: boolean;
	    source: string;
	    isSystemComponent: boolean;
	    signatureStatus?: string;
	    signatureSigner?: string;
	    bundleFlag?: boolean;
	    bundleReason?: string;
	
	    static createFrom(source: any = {}) {
	        return new InstalledApp(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.publisher = source["publisher"];
	        this.version = source["version"];
	        this.installDate = source["installDate"];
	        this.installLocation = source["installLocation"];
	        this.uninstallString = source["uninstallString"];
	        this.quietUninstallString = source["quietUninstallString"];
	        this.registryKey = source["registryKey"];
	        this.displayIcon = source["displayIcon"];
	        this.iconDataUri = source["iconDataUri"];
	        this.website = source["website"];
	        this.helpLink = source["helpLink"];
	        this.openLocation = source["openLocation"];
	        this.arch = source["arch"];
	        this.sizeBytes = source["sizeBytes"];
	        this.isOrphaned = source["isOrphaned"];
	        this.hasQuietUninstall = source["hasQuietUninstall"];
	        this.source = source["source"];
	        this.isSystemComponent = source["isSystemComponent"];
	        this.signatureStatus = source["signatureStatus"];
	        this.signatureSigner = source["signatureSigner"];
	        this.bundleFlag = source["bundleFlag"];
	        this.bundleReason = source["bundleReason"];
	    }
	}
	export class AppExportRequest {
	    format: string;
	    columns: string[];
	    apps: InstalledApp[];
	
	    static createFrom(source: any = {}) {
	        return new AppExportRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.format = source["format"];
	        this.columns = source["columns"];
	        this.apps = this.convertValues(source["apps"], InstalledApp);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class AppExportResult {
	    filePath: string;
	    format: string;
	    appCount: number;
	    cancelled: boolean;
	
	    static createFrom(source: any = {}) {
	        return new AppExportResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.filePath = source["filePath"];
	        this.format = source["format"];
	        this.appCount = source["appCount"];
	        this.cancelled = source["cancelled"];
	    }
	}
	export class AppMovePreview {
	    appName: string;
	    sourcePath: string;
	    targetPath: string;
	    sourceDrive: string;
	    targetDrive: string;
	    sourceBytes: number;
	    fileCount: number;
	    targetFreeBytes: number;
	    enoughSpace: boolean;
	    needsAdmin: boolean;
	    canMove: boolean;
	    blockReason?: string;
	    warnings?: string[];
	
	    static createFrom(source: any = {}) {
	        return new AppMovePreview(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.appName = source["appName"];
	        this.sourcePath = source["sourcePath"];
	        this.targetPath = source["targetPath"];
	        this.sourceDrive = source["sourceDrive"];
	        this.targetDrive = source["targetDrive"];
	        this.sourceBytes = source["sourceBytes"];
	        this.fileCount = source["fileCount"];
	        this.targetFreeBytes = source["targetFreeBytes"];
	        this.enoughSpace = source["enoughSpace"];
	        this.needsAdmin = source["needsAdmin"];
	        this.canMove = source["canMove"];
	        this.blockReason = source["blockReason"];
	        this.warnings = source["warnings"];
	    }
	}
	export class AppMoveRequest {
	    appId?: string;
	    appName: string;
	    publisher?: string;
	    sourcePath: string;
	    targetRoot: string;
	    stopProcesses: boolean;
	
	    static createFrom(source: any = {}) {
	        return new AppMoveRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.appId = source["appId"];
	        this.appName = source["appName"];
	        this.publisher = source["publisher"];
	        this.sourcePath = source["sourcePath"];
	        this.targetRoot = source["targetRoot"];
	        this.stopProcesses = source["stopProcesses"];
	    }
	}
	export class MovedAppRecord {
	    id: string;
	    appId?: string;
	    appName: string;
	    publisher?: string;
	    originalPath: string;
	    targetPath: string;
	    sizeBytes: number;
	    movedAt: string;
	    junctionHealthy: boolean;
	
	    static createFrom(source: any = {}) {
	        return new MovedAppRecord(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.appId = source["appId"];
	        this.appName = source["appName"];
	        this.publisher = source["publisher"];
	        this.originalPath = source["originalPath"];
	        this.targetPath = source["targetPath"];
	        this.sizeBytes = source["sizeBytes"];
	        this.movedAt = source["movedAt"];
	        this.junctionHealthy = source["junctionHealthy"];
	    }
	}
	export class AppMoveResult {
	    record: MovedAppRecord;
	    copiedFiles: number;
	    copiedBytes: number;
	    restored?: boolean;
	    warning?: string;
	
	    static createFrom(source: any = {}) {
	        return new AppMoveResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.record = this.convertValues(source["record"], MovedAppRecord);
	        this.copiedFiles = source["copiedFiles"];
	        this.copiedBytes = source["copiedBytes"];
	        this.restored = source["restored"];
	        this.warning = source["warning"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class CustomWindowsTool {
	    id: string;
	    name: string;
	    description?: string;
	    command: string;
	    args?: string;
	
	    static createFrom(source: any = {}) {
	        return new CustomWindowsTool(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.description = source["description"];
	        this.command = source["command"];
	        this.args = source["args"];
	    }
	}
	export class AppSettings {
	    language: string;
	    theme: string;
	    alwaysRunAsAdmin: boolean;
	    showSystemComponents: boolean;
	    createRestorePoint: boolean;
	    checkAllLeftovers: boolean;
	    scanAllUserAccounts: boolean;
	    stopRunningProcesses: boolean;
	    deleteLeftoversToBin: boolean;
	    createRegistryBackup: boolean;
	    askBackupOnUninstall: boolean;
	    heavyThresholdMB: number;
	    windowsAppsHeavyThresholdMB: number;
	    excludedRegistryKeys: string[];
	    excludedFolders: string[];
	    junkIgnoreRecent24h: boolean;
	    junkIgnoreRecentHours: number;
	    junkDeleteToBin: boolean;
	    junkExcludedFolders: string[];
	    junkIncludedFolders: string[];
	    defaultViewMode: string;
	    showSmallIcons: boolean;
	    showButtonLabels: boolean;
	    hunterHasPos: boolean;
	    hunterPosX: number;
	    hunterPosY: number;
	    hunterAlwaysOnTop: boolean;
	    hunterOpacity: number;
	    hunterMinimizeWindow: boolean;
	    hunterShowTooltip: boolean;
	    hunterAllowPortableCleanup: boolean;
	    hunterClickAction: string;
	    batchMaxConcurrency: number;
	    uninstallTimeoutSec: number;
	    portableFolders: string[];
	    preUninstallHook?: string;
	    postUninstallHook?: string;
	    customTools?: CustomWindowsTool[];
	
	    static createFrom(source: any = {}) {
	        return new AppSettings(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.language = source["language"];
	        this.theme = source["theme"];
	        this.alwaysRunAsAdmin = source["alwaysRunAsAdmin"];
	        this.showSystemComponents = source["showSystemComponents"];
	        this.createRestorePoint = source["createRestorePoint"];
	        this.checkAllLeftovers = source["checkAllLeftovers"];
	        this.scanAllUserAccounts = source["scanAllUserAccounts"];
	        this.stopRunningProcesses = source["stopRunningProcesses"];
	        this.deleteLeftoversToBin = source["deleteLeftoversToBin"];
	        this.createRegistryBackup = source["createRegistryBackup"];
	        this.askBackupOnUninstall = source["askBackupOnUninstall"];
	        this.heavyThresholdMB = source["heavyThresholdMB"];
	        this.windowsAppsHeavyThresholdMB = source["windowsAppsHeavyThresholdMB"];
	        this.excludedRegistryKeys = source["excludedRegistryKeys"];
	        this.excludedFolders = source["excludedFolders"];
	        this.junkIgnoreRecent24h = source["junkIgnoreRecent24h"];
	        this.junkIgnoreRecentHours = source["junkIgnoreRecentHours"];
	        this.junkDeleteToBin = source["junkDeleteToBin"];
	        this.junkExcludedFolders = source["junkExcludedFolders"];
	        this.junkIncludedFolders = source["junkIncludedFolders"];
	        this.defaultViewMode = source["defaultViewMode"];
	        this.showSmallIcons = source["showSmallIcons"];
	        this.showButtonLabels = source["showButtonLabels"];
	        this.hunterHasPos = source["hunterHasPos"];
	        this.hunterPosX = source["hunterPosX"];
	        this.hunterPosY = source["hunterPosY"];
	        this.hunterAlwaysOnTop = source["hunterAlwaysOnTop"];
	        this.hunterOpacity = source["hunterOpacity"];
	        this.hunterMinimizeWindow = source["hunterMinimizeWindow"];
	        this.hunterShowTooltip = source["hunterShowTooltip"];
	        this.hunterAllowPortableCleanup = source["hunterAllowPortableCleanup"];
	        this.hunterClickAction = source["hunterClickAction"];
	        this.batchMaxConcurrency = source["batchMaxConcurrency"];
	        this.uninstallTimeoutSec = source["uninstallTimeoutSec"];
	        this.portableFolders = source["portableFolders"];
	        this.preUninstallHook = source["preUninstallHook"];
	        this.postUninstallHook = source["postUninstallHook"];
	        this.customTools = this.convertValues(source["customTools"], CustomWindowsTool);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class AppUpdateCheckInfo {
	    currentVersion: string;
	    latestVersion: string;
	    updateAvailable: boolean;
	    releaseUrl: string;
	    publishedAt?: string;
	
	    static createFrom(source: any = {}) {
	        return new AppUpdateCheckInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.currentVersion = source["currentVersion"];
	        this.latestVersion = source["latestVersion"];
	        this.updateAvailable = source["updateAvailable"];
	        this.releaseUrl = source["releaseUrl"];
	        this.publishedAt = source["publishedAt"];
	    }
	}
	export class AppUpdateItem {
	    name: string;
	    id: string;
	    installedVersion: string;
	    availableVersion: string;
	    source: string;
	    iconDataUri: string;
	    running: boolean;
	    runningExe?: string;
	    installLocation?: string;
	
	    static createFrom(source: any = {}) {
	        return new AppUpdateItem(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.id = source["id"];
	        this.installedVersion = source["installedVersion"];
	        this.availableVersion = source["availableVersion"];
	        this.source = source["source"];
	        this.iconDataUri = source["iconDataUri"];
	        this.running = source["running"];
	        this.runningExe = source["runningExe"];
	        this.installLocation = source["installLocation"];
	    }
	}
	export class AutoPilotConfig {
	    enabled: boolean;
	    paused: boolean;
	    mode: string;
	    frequency: string;
	    dayOfWeek: number;
	    dayOfMonth: number;
	    timeOfDay: string;
	    includeSystemTemp: boolean;
	    includeObsoleteInstallers: boolean;
	    skipOnBattery: boolean;
	    minReclaimMB: number;
	
	    static createFrom(source: any = {}) {
	        return new AutoPilotConfig(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.enabled = source["enabled"];
	        this.paused = source["paused"];
	        this.mode = source["mode"];
	        this.frequency = source["frequency"];
	        this.dayOfWeek = source["dayOfWeek"];
	        this.dayOfMonth = source["dayOfMonth"];
	        this.timeOfDay = source["timeOfDay"];
	        this.includeSystemTemp = source["includeSystemTemp"];
	        this.includeObsoleteInstallers = source["includeObsoleteInstallers"];
	        this.skipOnBattery = source["skipOnBattery"];
	        this.minReclaimMB = source["minReclaimMB"];
	    }
	}
	export class AutoPilotRunRecord {
	    id: string;
	    timestamp: string;
	    mode: string;
	    trigger: string;
	    status: string;
	    reclaimableBytes: number;
	    freedBytes: number;
	    removedFiles: number;
	    junkBytes: number;
	    installersBytes: number;
	    installersCount: number;
	    durationMs: number;
	    summary?: string;
	    error?: string;
	
	    static createFrom(source: any = {}) {
	        return new AutoPilotRunRecord(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.timestamp = source["timestamp"];
	        this.mode = source["mode"];
	        this.trigger = source["trigger"];
	        this.status = source["status"];
	        this.reclaimableBytes = source["reclaimableBytes"];
	        this.freedBytes = source["freedBytes"];
	        this.removedFiles = source["removedFiles"];
	        this.junkBytes = source["junkBytes"];
	        this.installersBytes = source["installersBytes"];
	        this.installersCount = source["installersCount"];
	        this.durationMs = source["durationMs"];
	        this.summary = source["summary"];
	        this.error = source["error"];
	    }
	}
	export class AutoPilotState {
	    config: AutoPilotConfig;
	    taskInstalled: boolean;
	    taskEnabled: boolean;
	    taskRunning: boolean;
	    taskName: string;
	    taskDrift?: string;
	    nextRunTime?: string;
	    exePath: string;
	    exePathMismatch: boolean;
	    lastRun?: AutoPilotRunRecord;
	    recentRuns: AutoPilotRunRecord[];
	    totalLifetimeFreed: number;
	
	    static createFrom(source: any = {}) {
	        return new AutoPilotState(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.config = this.convertValues(source["config"], AutoPilotConfig);
	        this.taskInstalled = source["taskInstalled"];
	        this.taskEnabled = source["taskEnabled"];
	        this.taskRunning = source["taskRunning"];
	        this.taskName = source["taskName"];
	        this.taskDrift = source["taskDrift"];
	        this.nextRunTime = source["nextRunTime"];
	        this.exePath = source["exePath"];
	        this.exePathMismatch = source["exePathMismatch"];
	        this.lastRun = this.convertValues(source["lastRun"], AutoPilotRunRecord);
	        this.recentRuns = this.convertValues(source["recentRuns"], AutoPilotRunRecord);
	        this.totalLifetimeFreed = source["totalLifetimeFreed"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class BatchUninstallRequest {
	    apps: InstalledApp[];
	    quiet: boolean;
	    createBackup: boolean;
	    maxConcurrency: number;
	    timeoutSeconds: number;
	    runHooks: boolean;
	
	    static createFrom(source: any = {}) {
	        return new BatchUninstallRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.apps = this.convertValues(source["apps"], InstalledApp);
	        this.quiet = source["quiet"];
	        this.createBackup = source["createBackup"];
	        this.maxConcurrency = source["maxConcurrency"];
	        this.timeoutSeconds = source["timeoutSeconds"];
	        this.runHooks = source["runHooks"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class BatchUninstallResult {
	    completedAppIds: string[];
	    terminatedAppIds: string[];
	    failedErrors: string[];
	    skippedCount: number;
	    cancelled: boolean;
	
	    static createFrom(source: any = {}) {
	        return new BatchUninstallResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.completedAppIds = source["completedAppIds"];
	        this.terminatedAppIds = source["terminatedAppIds"];
	        this.failedErrors = source["failedErrors"];
	        this.skippedCount = source["skippedCount"];
	        this.cancelled = source["cancelled"];
	    }
	}
	export class PlatformInfo {
	    os: string;
	    arch: string;
	    osName: string;
	    osBuild: string;
	    isElevated: boolean;
	    supported: boolean;
	
	    static createFrom(source: any = {}) {
	        return new PlatformInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.os = source["os"];
	        this.arch = source["arch"];
	        this.osName = source["osName"];
	        this.osBuild = source["osBuild"];
	        this.isElevated = source["isElevated"];
	        this.supported = source["supported"];
	    }
	}
	export class BootstrapState {
	    version: string;
	    platform: PlatformInfo;
	    settings: AppSettings;
	    initialTab: string;
	    initialApps?: InstalledApp[];
	    sessionRestoreTime?: string;
	
	    static createFrom(source: any = {}) {
	        return new BootstrapState(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.version = source["version"];
	        this.platform = this.convertValues(source["platform"], PlatformInfo);
	        this.settings = this.convertValues(source["settings"], AppSettings);
	        this.initialTab = source["initialTab"];
	        this.initialApps = this.convertValues(source["initialApps"], InstalledApp);
	        this.sessionRestoreTime = source["sessionRestoreTime"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class BrowserInspectEntry {
	    id: string;
	    label: string;
	    sublabel: string;
	    path: string;
	    sizeBytes: number;
	    itemCount: number;
	
	    static createFrom(source: any = {}) {
	        return new BrowserInspectEntry(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.label = source["label"];
	        this.sublabel = source["sublabel"];
	        this.path = source["path"];
	        this.sizeBytes = source["sizeBytes"];
	        this.itemCount = source["itemCount"];
	    }
	}
	export class BrowserCategoryInspection {
	    categoryId: string;
	    browserName: string;
	    browserExe: string;
	    browserIcon: string;
	    running: boolean;
	    kind: string;
	    locked: boolean;
	    lockMessage: string;
	    totalCount: number;
	    totalBytes: number;
	    truncated?: boolean;
	    totalUnique?: number;
	    entries: BrowserInspectEntry[];
	
	    static createFrom(source: any = {}) {
	        return new BrowserCategoryInspection(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.categoryId = source["categoryId"];
	        this.browserName = source["browserName"];
	        this.browserExe = source["browserExe"];
	        this.browserIcon = source["browserIcon"];
	        this.running = source["running"];
	        this.kind = source["kind"];
	        this.locked = source["locked"];
	        this.lockMessage = source["lockMessage"];
	        this.totalCount = source["totalCount"];
	        this.totalBytes = source["totalBytes"];
	        this.truncated = source["truncated"];
	        this.totalUnique = source["totalUnique"];
	        this.entries = this.convertValues(source["entries"], BrowserInspectEntry);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class BrowserCleanTarget {
	    categoryId: string;
	    excludedIds: string[];
	
	    static createFrom(source: any = {}) {
	        return new BrowserCleanTarget(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.categoryId = source["categoryId"];
	        this.excludedIds = source["excludedIds"];
	    }
	}
	export class BrowserExtension {
	    id: string;
	    extensionId: string;
	    name: string;
	    version: string;
	    description: string;
	    browserId: string;
	    browserName: string;
	    browserExe: string;
	    browserIcon: string;
	    browserRunning: boolean;
	    engine: string;
	    profileName: string;
	    profilePath: string;
	    installPath: string;
	    iconDataUri: string;
	    sizeBytes: number;
	    enabled: boolean;
	    source: string;
	    removable: boolean;
	    permissions: string[];
	    highPrivilege: boolean;
	
	    static createFrom(source: any = {}) {
	        return new BrowserExtension(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.extensionId = source["extensionId"];
	        this.name = source["name"];
	        this.version = source["version"];
	        this.description = source["description"];
	        this.browserId = source["browserId"];
	        this.browserName = source["browserName"];
	        this.browserExe = source["browserExe"];
	        this.browserIcon = source["browserIcon"];
	        this.browserRunning = source["browserRunning"];
	        this.engine = source["engine"];
	        this.profileName = source["profileName"];
	        this.profilePath = source["profilePath"];
	        this.installPath = source["installPath"];
	        this.iconDataUri = source["iconDataUri"];
	        this.sizeBytes = source["sizeBytes"];
	        this.enabled = source["enabled"];
	        this.source = source["source"];
	        this.removable = source["removable"];
	        this.permissions = source["permissions"];
	        this.highPrivilege = source["highPrivilege"];
	    }
	}
	export class BrowserExtensionRemoveRequest {
	    extensionIds: string[];
	    closeBrowserExes: string[];
	
	    static createFrom(source: any = {}) {
	        return new BrowserExtensionRemoveRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.extensionIds = source["extensionIds"];
	        this.closeBrowserExes = source["closeBrowserExes"];
	    }
	}
	
	export class BrowserNotificationRevokeRequest {
	    siteIds: string[];
	    mode: string;
	    closeBrowserExes: string[];
	
	    static createFrom(source: any = {}) {
	        return new BrowserNotificationRevokeRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.siteIds = source["siteIds"];
	        this.mode = source["mode"];
	        this.closeBrowserExes = source["closeBrowserExes"];
	    }
	}
	export class BrowserNotificationSite {
	    id: string;
	    origin: string;
	    rawKey: string;
	    host: string;
	    browserId: string;
	    browserName: string;
	    browserExe: string;
	    browserIcon: string;
	    browserRunning: boolean;
	    engine: string;
	    profileName: string;
	    profilePath: string;
	    permission: string;
	    riskLevel: string;
	    riskReason?: string;
	    lastModified?: number;
	
	    static createFrom(source: any = {}) {
	        return new BrowserNotificationSite(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.origin = source["origin"];
	        this.rawKey = source["rawKey"];
	        this.host = source["host"];
	        this.browserId = source["browserId"];
	        this.browserName = source["browserName"];
	        this.browserExe = source["browserExe"];
	        this.browserIcon = source["browserIcon"];
	        this.browserRunning = source["browserRunning"];
	        this.engine = source["engine"];
	        this.profileName = source["profileName"];
	        this.profilePath = source["profilePath"];
	        this.permission = source["permission"];
	        this.riskLevel = source["riskLevel"];
	        this.riskReason = source["riskReason"];
	        this.lastModified = source["lastModified"];
	    }
	}
	export class HistoryRemovedItem {
	    kind: string;
	    path: string;
	    label?: string;
	    account?: string;
	    sizeBytes?: number;
	
	    static createFrom(source: any = {}) {
	        return new HistoryRemovedItem(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.kind = source["kind"];
	        this.path = source["path"];
	        this.label = source["label"];
	        this.account = source["account"];
	        this.sizeBytes = source["sizeBytes"];
	    }
	}
	export class CleanResult {
	    removedCount: number;
	    skippedCount?: number;
	    failedCount: number;
	    freedBytes: number;
	    backupPath: string;
	    cancelled?: boolean;
	    errors: string[];
	    removedItems?: HistoryRemovedItem[];
	
	    static createFrom(source: any = {}) {
	        return new CleanResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.removedCount = source["removedCount"];
	        this.skippedCount = source["skippedCount"];
	        this.failedCount = source["failedCount"];
	        this.freedBytes = source["freedBytes"];
	        this.backupPath = source["backupPath"];
	        this.cancelled = source["cancelled"];
	        this.errors = source["errors"];
	        this.removedItems = this.convertValues(source["removedItems"], HistoryRemovedItem);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class CleanupHistoryEntry {
	    id: string;
	    timestamp: number;
	    operation: string;
	    subject?: string;
	    publisher?: string;
	    version?: string;
	    freedBytes: number;
	    removedCount: number;
	    skippedCount: number;
	    cancelled: boolean;
	    backupPath?: string;
	    items?: HistoryRemovedItem[];
	    truncatedItems?: number;
	
	    static createFrom(source: any = {}) {
	        return new CleanupHistoryEntry(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.timestamp = source["timestamp"];
	        this.operation = source["operation"];
	        this.subject = source["subject"];
	        this.publisher = source["publisher"];
	        this.version = source["version"];
	        this.freedBytes = source["freedBytes"];
	        this.removedCount = source["removedCount"];
	        this.skippedCount = source["skippedCount"];
	        this.cancelled = source["cancelled"];
	        this.backupPath = source["backupPath"];
	        this.items = this.convertValues(source["items"], HistoryRemovedItem);
	        this.truncatedItems = source["truncatedItems"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class CleanupHistorySummary {
	    totalFreedBytes: number;
	    totalRemovedCount: number;
	    totalSessions: number;
	    totalUninstalls: number;
	    entries: CleanupHistoryEntry[];
	
	    static createFrom(source: any = {}) {
	        return new CleanupHistorySummary(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.totalFreedBytes = source["totalFreedBytes"];
	        this.totalRemovedCount = source["totalRemovedCount"];
	        this.totalSessions = source["totalSessions"];
	        this.totalUninstalls = source["totalUninstalls"];
	        this.entries = this.convertValues(source["entries"], CleanupHistoryEntry);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class ContextMenuItem {
	    id: string;
	    name: string;
	    scope: string;
	    kind: string;
	    hive: string;
	    registryKey: string;
	    clsid?: string;
	    command?: string;
	    binaryPath?: string;
	    publisher?: string;
	    signatureStatus?: string;
	    signatureSigner?: string;
	    enabled: boolean;
	    isOrphaned: boolean;
	    safety: string;
	    needsAdmin: boolean;
	
	    static createFrom(source: any = {}) {
	        return new ContextMenuItem(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.scope = source["scope"];
	        this.kind = source["kind"];
	        this.hive = source["hive"];
	        this.registryKey = source["registryKey"];
	        this.clsid = source["clsid"];
	        this.command = source["command"];
	        this.binaryPath = source["binaryPath"];
	        this.publisher = source["publisher"];
	        this.signatureStatus = source["signatureStatus"];
	        this.signatureSigner = source["signatureSigner"];
	        this.enabled = source["enabled"];
	        this.isOrphaned = source["isOrphaned"];
	        this.safety = source["safety"];
	        this.needsAdmin = source["needsAdmin"];
	    }
	}
	export class CorruptedAppItem {
	    app: InstalledApp;
	    issueCode: string;
	    missingPath: string;
	    canRepair: boolean;
	    folderAlive: boolean;
	
	    static createFrom(source: any = {}) {
	        return new CorruptedAppItem(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.app = this.convertValues(source["app"], InstalledApp);
	        this.issueCode = source["issueCode"];
	        this.missingPath = source["missingPath"];
	        this.canRepair = source["canRepair"];
	        this.folderAlive = source["folderAlive"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	export class DiagnosticInsight {
	    id: string;
	    category: string;
	    severity: string;
	    bytesImpact: number;
	    count: number;
	    targetTab: string;
	
	    static createFrom(source: any = {}) {
	        return new DiagnosticInsight(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.category = source["category"];
	        this.severity = source["severity"];
	        this.bytesImpact = source["bytesImpact"];
	        this.count = source["count"];
	        this.targetTab = source["targetTab"];
	    }
	}
	export class DiagnosticReport {
	    score: number;
	    heavyAppsCount: number;
	    heavyAppsBytes: number;
	    orphanedAppsCount: number;
	    activeStartupRamBytes: number;
	    heavyServicesCount: number;
	    reclaimableJunkBytes: number;
	    browserCacheBytes: number;
	    browserCacheCount: number;
	    orphanedBrowsersCount: number;
	    orphanedBrowsersBytes: number;
	    devGamingCacheBytes: number;
	    obsoleteInstallersCount: number;
	    obsoleteInstallersBytes: number;
	    insights: DiagnosticInsight[];
	    corruptedApps: CorruptedAppItem[];
	
	    static createFrom(source: any = {}) {
	        return new DiagnosticReport(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.score = source["score"];
	        this.heavyAppsCount = source["heavyAppsCount"];
	        this.heavyAppsBytes = source["heavyAppsBytes"];
	        this.orphanedAppsCount = source["orphanedAppsCount"];
	        this.activeStartupRamBytes = source["activeStartupRamBytes"];
	        this.heavyServicesCount = source["heavyServicesCount"];
	        this.reclaimableJunkBytes = source["reclaimableJunkBytes"];
	        this.browserCacheBytes = source["browserCacheBytes"];
	        this.browserCacheCount = source["browserCacheCount"];
	        this.orphanedBrowsersCount = source["orphanedBrowsersCount"];
	        this.orphanedBrowsersBytes = source["orphanedBrowsersBytes"];
	        this.devGamingCacheBytes = source["devGamingCacheBytes"];
	        this.obsoleteInstallersCount = source["obsoleteInstallersCount"];
	        this.obsoleteInstallersBytes = source["obsoleteInstallersBytes"];
	        this.insights = this.convertValues(source["insights"], DiagnosticInsight);
	        this.corruptedApps = this.convertValues(source["corruptedApps"], CorruptedAppItem);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class DriveVolumeInfo {
	    letter: string;
	    rootPath: string;
	    label: string;
	    fileSystem: string;
	    totalBytes: number;
	    freeBytes: number;
	    isSystemDrive: boolean;
	    supportsJunction: boolean;
	    driveType: string;
	
	    static createFrom(source: any = {}) {
	        return new DriveVolumeInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.letter = source["letter"];
	        this.rootPath = source["rootPath"];
	        this.label = source["label"];
	        this.fileSystem = source["fileSystem"];
	        this.totalBytes = source["totalBytes"];
	        this.freeBytes = source["freeBytes"];
	        this.isSystemDrive = source["isSystemDrive"];
	        this.supportsJunction = source["supportsJunction"];
	        this.driveType = source["driveType"];
	    }
	}
	export class DuplicateFileItem {
	    path: string;
	    name: string;
	    folder: string;
	    extension: string;
	    sizeBytes: number;
	    modifiedUnix: number;
	
	    static createFrom(source: any = {}) {
	        return new DuplicateFileItem(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.name = source["name"];
	        this.folder = source["folder"];
	        this.extension = source["extension"];
	        this.sizeBytes = source["sizeBytes"];
	        this.modifiedUnix = source["modifiedUnix"];
	    }
	}
	export class DuplicateGroup {
	    hash: string;
	    sizeBytes: number;
	    reclaimableBytes: number;
	    files: DuplicateFileItem[];
	
	    static createFrom(source: any = {}) {
	        return new DuplicateGroup(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.hash = source["hash"];
	        this.sizeBytes = source["sizeBytes"];
	        this.reclaimableBytes = source["reclaimableBytes"];
	        this.files = this.convertValues(source["files"], DuplicateFileItem);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class DuplicateScanReport {
	    rootPath: string;
	    minFileBytes: number;
	    scannedFiles: number;
	    scanEngine?: string;
	    totalGroups: number;
	    reclaimableBytes: number;
	    groups: DuplicateGroup[];
	
	    static createFrom(source: any = {}) {
	        return new DuplicateScanReport(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.rootPath = source["rootPath"];
	        this.minFileBytes = source["minFileBytes"];
	        this.scannedFiles = source["scannedFiles"];
	        this.scanEngine = source["scanEngine"];
	        this.totalGroups = source["totalGroups"];
	        this.reclaimableBytes = source["reclaimableBytes"];
	        this.groups = this.convertValues(source["groups"], DuplicateGroup);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class FileSignatureInfo {
	    status: string;
	    signer?: string;
	    verified: boolean;
	    path?: string;
	
	    static createFrom(source: any = {}) {
	        return new FileSignatureInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.status = source["status"];
	        this.signer = source["signer"];
	        this.verified = source["verified"];
	        this.path = source["path"];
	    }
	}
	export class HeavyFolderItem {
	    path: string;
	    name: string;
	    sizeBytes: number;
	    fileCount: number;
	
	    static createFrom(source: any = {}) {
	        return new HeavyFolderItem(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.name = source["name"];
	        this.sizeBytes = source["sizeBytes"];
	        this.fileCount = source["fileCount"];
	    }
	}
	export class HistoryExportResult {
	    filePath: string;
	    format: string;
	    entryCount: number;
	    cancelled: boolean;
	
	    static createFrom(source: any = {}) {
	        return new HistoryExportResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.filePath = source["filePath"];
	        this.format = source["format"];
	        this.entryCount = source["entryCount"];
	        this.cancelled = source["cancelled"];
	    }
	}
	
	export class InstallSnapshotSummary {
	    sessionId: string;
	    appName: string;
	    installerPath?: string;
	    startedUnix: number;
	    folderCount: number;
	    registryCount: number;
	
	    static createFrom(source: any = {}) {
	        return new InstallSnapshotSummary(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.appName = source["appName"];
	        this.installerPath = source["installerPath"];
	        this.startedUnix = source["startedUnix"];
	        this.folderCount = source["folderCount"];
	        this.registryCount = source["registryCount"];
	    }
	}
	export class InstallTraceItem {
	    kind: string;
	    path: string;
	    valueName?: string;
	
	    static createFrom(source: any = {}) {
	        return new InstallTraceItem(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.kind = source["kind"];
	        this.path = source["path"];
	        this.valueName = source["valueName"];
	    }
	}
	export class InstallTraceRecord {
	    id: string;
	    name: string;
	    installerPath?: string;
	    startedUnix: number;
	    finishedUnix: number;
	    durationSec: number;
	    items: InstallTraceItem[];
	    truncated?: number;
	
	    static createFrom(source: any = {}) {
	        return new InstallTraceRecord(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.installerPath = source["installerPath"];
	        this.startedUnix = source["startedUnix"];
	        this.finishedUnix = source["finishedUnix"];
	        this.durationSec = source["durationSec"];
	        this.items = this.convertValues(source["items"], InstallTraceItem);
	        this.truncated = source["truncated"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	export class JunkCategory {
	    id: string;
	    name: string;
	    description: string;
	    group: string;
	    browserName: string;
	    browserExe: string;
	    browserIcon: string;
	    browserRunning: boolean;
	    orphaned: boolean;
	    paths: string[];
	    sizeBytes: number;
	    fileCount: number;
	    risk: string;
	
	    static createFrom(source: any = {}) {
	        return new JunkCategory(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.description = source["description"];
	        this.group = source["group"];
	        this.browserName = source["browserName"];
	        this.browserExe = source["browserExe"];
	        this.browserIcon = source["browserIcon"];
	        this.browserRunning = source["browserRunning"];
	        this.orphaned = source["orphaned"];
	        this.paths = source["paths"];
	        this.sizeBytes = source["sizeBytes"];
	        this.fileCount = source["fileCount"];
	        this.risk = source["risk"];
	    }
	}
	export class LargeFileItem {
	    path: string;
	    name: string;
	    folder: string;
	    extension: string;
	    sizeBytes: number;
	    modifiedUnix: number;
	    isOldDownload: boolean;
	
	    static createFrom(source: any = {}) {
	        return new LargeFileItem(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.name = source["name"];
	        this.folder = source["folder"];
	        this.extension = source["extension"];
	        this.sizeBytes = source["sizeBytes"];
	        this.modifiedUnix = source["modifiedUnix"];
	        this.isOldDownload = source["isOldDownload"];
	    }
	}
	export class LeftoverDetailEntry {
	    label: string;
	    detail: string;
	    sizeBytes: number;
	    kind: string;
	
	    static createFrom(source: any = {}) {
	        return new LeftoverDetailEntry(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.label = source["label"];
	        this.detail = source["detail"];
	        this.sizeBytes = source["sizeBytes"];
	        this.kind = source["kind"];
	    }
	}
	export class LeftoverItem {
	    id: string;
	    kind: string;
	    path: string;
	    valueName?: string;
	    valueData?: string;
	    sizeBytes: number;
	    fileCount?: number;
	    subkeyCount?: number;
	    valueCount?: number;
	    risk: string;
	    reason: string;
	    account?: string;
	    details?: LeftoverDetailEntry[];
	
	    static createFrom(source: any = {}) {
	        return new LeftoverItem(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.kind = source["kind"];
	        this.path = source["path"];
	        this.valueName = source["valueName"];
	        this.valueData = source["valueData"];
	        this.sizeBytes = source["sizeBytes"];
	        this.fileCount = source["fileCount"];
	        this.subkeyCount = source["subkeyCount"];
	        this.valueCount = source["valueCount"];
	        this.risk = source["risk"];
	        this.reason = source["reason"];
	        this.account = source["account"];
	        this.details = this.convertValues(source["details"], LeftoverDetailEntry);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	export class ObsoleteInstallerCleanRequest {
	    paths: string[];
	    permanent: boolean;
	
	    static createFrom(source: any = {}) {
	        return new ObsoleteInstallerCleanRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.paths = source["paths"];
	        this.permanent = source["permanent"];
	    }
	}
	export class ObsoleteInstallerItem {
	    id: string;
	    path: string;
	    fileName: string;
	    folder: string;
	    sourceLocation: string;
	    extension: string;
	    sizeBytes: number;
	    modifiedUnix: number;
	    ageDays: number;
	    category: string;
	    recommended: boolean;
	    productKey: string;
	    detectedVersion?: string;
	    matchedAppName?: string;
	    matchedAppVersion?: string;
	    supersededBy?: string;
	    reason: string;
	
	    static createFrom(source: any = {}) {
	        return new ObsoleteInstallerItem(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.path = source["path"];
	        this.fileName = source["fileName"];
	        this.folder = source["folder"];
	        this.sourceLocation = source["sourceLocation"];
	        this.extension = source["extension"];
	        this.sizeBytes = source["sizeBytes"];
	        this.modifiedUnix = source["modifiedUnix"];
	        this.ageDays = source["ageDays"];
	        this.category = source["category"];
	        this.recommended = source["recommended"];
	        this.productKey = source["productKey"];
	        this.detectedVersion = source["detectedVersion"];
	        this.matchedAppName = source["matchedAppName"];
	        this.matchedAppVersion = source["matchedAppVersion"];
	        this.supersededBy = source["supersededBy"];
	        this.reason = source["reason"];
	    }
	}
	export class OrphanedFileEntry {
	    name: string;
	    relativePath: string;
	    extension: string;
	    sizeBytes: number;
	    modifiedUnix: number;
	
	    static createFrom(source: any = {}) {
	        return new OrphanedFileEntry(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.relativePath = source["relativePath"];
	        this.extension = source["extension"];
	        this.sizeBytes = source["sizeBytes"];
	        this.modifiedUnix = source["modifiedUnix"];
	    }
	}
	export class OrphanedFolderInspection {
	    folderPath: string;
	    totalFiles: number;
	    totalBytes: number;
	    truncated: boolean;
	    files: OrphanedFileEntry[];
	
	    static createFrom(source: any = {}) {
	        return new OrphanedFolderInspection(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.folderPath = source["folderPath"];
	        this.totalFiles = source["totalFiles"];
	        this.totalBytes = source["totalBytes"];
	        this.truncated = source["truncated"];
	        this.files = this.convertValues(source["files"], OrphanedFileEntry);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class OrphanedFolderItem {
	    id: string;
	    kind: string;
	    path: string;
	    valueName?: string;
	    name: string;
	    rootLabel: string;
	    sizeBytes: number;
	    fileCount: number;
	    lastModifiedUnix: number;
	    hasExecutables: boolean;
	    risk: string;
	    reason: string;
	
	    static createFrom(source: any = {}) {
	        return new OrphanedFolderItem(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.kind = source["kind"];
	        this.path = source["path"];
	        this.valueName = source["valueName"];
	        this.name = source["name"];
	        this.rootLabel = source["rootLabel"];
	        this.sizeBytes = source["sizeBytes"];
	        this.fileCount = source["fileCount"];
	        this.lastModifiedUnix = source["lastModifiedUnix"];
	        this.hasExecutables = source["hasExecutables"];
	        this.risk = source["risk"];
	        this.reason = source["reason"];
	    }
	}
	
	export class PresetMatchResult {
	    presetName: string;
	    matchedApps: InstalledApp[];
	    matchedIds: string[];
	    totalBytes: number;
	    quietCount: number;
	    skippedCount: number;
	    matchedByRule: Record<string, number>;
	    ruleErrors?: string[];
	
	    static createFrom(source: any = {}) {
	        return new PresetMatchResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.presetName = source["presetName"];
	        this.matchedApps = this.convertValues(source["matchedApps"], InstalledApp);
	        this.matchedIds = source["matchedIds"];
	        this.totalBytes = source["totalBytes"];
	        this.quietCount = source["quietCount"];
	        this.skippedCount = source["skippedCount"];
	        this.matchedByRule = source["matchedByRule"];
	        this.ruleErrors = source["ruleErrors"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class ProfileExportResult {
	    filePath: string;
	    cancelled: boolean;
	    ignoredFolders: number;
	    startupWhitelisted: number;
	
	    static createFrom(source: any = {}) {
	        return new ProfileExportResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.filePath = source["filePath"];
	        this.cancelled = source["cancelled"];
	        this.ignoredFolders = source["ignoredFolders"];
	        this.startupWhitelisted = source["startupWhitelisted"];
	    }
	}
	export class ProfileImportResult {
	    filePath: string;
	    cancelled: boolean;
	    settings: AppSettings;
	    ignoredFolders: number;
	    startupWhitelisted: number;
	    strippedSensitiveFields?: string[];
	
	    static createFrom(source: any = {}) {
	        return new ProfileImportResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.filePath = source["filePath"];
	        this.cancelled = source["cancelled"];
	        this.settings = this.convertValues(source["settings"], AppSettings);
	        this.ignoredFolders = source["ignoredFolders"];
	        this.startupWhitelisted = source["startupWhitelisted"];
	        this.strippedSensitiveFields = source["strippedSensitiveFields"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class RegistryBackupItem {
	    fileName: string;
	    path: string;
	    label: string;
	    sizeBytes: number;
	    modifiedUnix: number;
	    ageDays: number;
	
	    static createFrom(source: any = {}) {
	        return new RegistryBackupItem(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.fileName = source["fileName"];
	        this.path = source["path"];
	        this.label = source["label"];
	        this.sizeBytes = source["sizeBytes"];
	        this.modifiedUnix = source["modifiedUnix"];
	        this.ageDays = source["ageDays"];
	    }
	}
	export class ScheduledTaskItem {
	    id: string;
	    name: string;
	    taskPath: string;
	    folder: string;
	    author?: string;
	    description?: string;
	    command?: string;
	    arguments?: string;
	    binaryPath?: string;
	    triggerSummary?: string;
	    signatureStatus?: string;
	    signatureSigner?: string;
	    enabled: boolean;
	    isOrphaned: boolean;
	    safety: string;
	    needsAdmin: boolean;
	
	    static createFrom(source: any = {}) {
	        return new ScheduledTaskItem(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.taskPath = source["taskPath"];
	        this.folder = source["folder"];
	        this.author = source["author"];
	        this.description = source["description"];
	        this.command = source["command"];
	        this.arguments = source["arguments"];
	        this.binaryPath = source["binaryPath"];
	        this.triggerSummary = source["triggerSummary"];
	        this.signatureStatus = source["signatureStatus"];
	        this.signatureSigner = source["signatureSigner"];
	        this.enabled = source["enabled"];
	        this.isOrphaned = source["isOrphaned"];
	        this.safety = source["safety"];
	        this.needsAdmin = source["needsAdmin"];
	    }
	}
	export class ScheduledTaskScanResult {
	    tasks: ScheduledTaskItem[];
	    skippedByAcl: number;
	
	    static createFrom(source: any = {}) {
	        return new ScheduledTaskScanResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.tasks = this.convertValues(source["tasks"], ScheduledTaskItem);
	        this.skippedByAcl = source["skippedByAcl"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class SmartSweepRequest {
	    junkCategoryIds: string[];
	    browserTargets: BrowserCleanTarget[];
	    devCacheIds: string[];
	    closeBrowserExes: string[];
	
	    static createFrom(source: any = {}) {
	        return new SmartSweepRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.junkCategoryIds = source["junkCategoryIds"];
	        this.browserTargets = this.convertValues(source["browserTargets"], BrowserCleanTarget);
	        this.devCacheIds = source["devCacheIds"];
	        this.closeBrowserExes = source["closeBrowserExes"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class SpaceRadarReport {
	    rootPath: string;
	    minFileBytes: number;
	    scannedFiles: number;
	    scanEngine?: string;
	    devGamingCaches: JunkCategory[];
	    heavyFolders: HeavyFolderItem[];
	    largeFiles: LargeFileItem[];
	    oldDownloads: LargeFileItem[];
	
	    static createFrom(source: any = {}) {
	        return new SpaceRadarReport(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.rootPath = source["rootPath"];
	        this.minFileBytes = source["minFileBytes"];
	        this.scannedFiles = source["scannedFiles"];
	        this.scanEngine = source["scanEngine"];
	        this.devGamingCaches = this.convertValues(source["devGamingCaches"], JunkCategory);
	        this.heavyFolders = this.convertValues(source["heavyFolders"], HeavyFolderItem);
	        this.largeFiles = this.convertValues(source["largeFiles"], LargeFileItem);
	        this.oldDownloads = this.convertValues(source["oldDownloads"], LargeFileItem);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class StartupItem {
	    id: string;
	    name: string;
	    command: string;
	    location: string;
	    source: string;
	    kind: string;
	    iconDataUri: string;
	    running: boolean;
	    enabled: boolean;
	    memoryBytes: number;
	    processCount: number;
	    safety: string;
	    safetyReason: string;
	
	    static createFrom(source: any = {}) {
	        return new StartupItem(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.command = source["command"];
	        this.location = source["location"];
	        this.source = source["source"];
	        this.kind = source["kind"];
	        this.iconDataUri = source["iconDataUri"];
	        this.running = source["running"];
	        this.enabled = source["enabled"];
	        this.memoryBytes = source["memoryBytes"];
	        this.processCount = source["processCount"];
	        this.safety = source["safety"];
	        this.safetyReason = source["safetyReason"];
	    }
	}
	export class TargetCandidate {
	    id: string;
	    name: string;
	    source: string;
	    shortcutPath: string;
	    exePath: string;
	    windowTitle: string;
	    pid: number;
	    memoryBytes: number;
	    iconDataUri: string;
	
	    static createFrom(source: any = {}) {
	        return new TargetCandidate(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.source = source["source"];
	        this.shortcutPath = source["shortcutPath"];
	        this.exePath = source["exePath"];
	        this.windowTitle = source["windowTitle"];
	        this.pid = source["pid"];
	        this.memoryBytes = source["memoryBytes"];
	        this.iconDataUri = source["iconDataUri"];
	    }
	}
	export class WindowsApp {
	    id: string;
	    name: string;
	    packageName: string;
	    packageFamilyName: string;
	    packageFullName: string;
	    publisher: string;
	    version: string;
	    installLocation: string;
	    iconDataUri: string;
	    sizeBytes: number;
	    safety: string;
	    safetyReason: string;
	
	    static createFrom(source: any = {}) {
	        return new WindowsApp(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.packageName = source["packageName"];
	        this.packageFamilyName = source["packageFamilyName"];
	        this.packageFullName = source["packageFullName"];
	        this.publisher = source["publisher"];
	        this.version = source["version"];
	        this.installLocation = source["installLocation"];
	        this.iconDataUri = source["iconDataUri"];
	        this.sizeBytes = source["sizeBytes"];
	        this.safety = source["safety"];
	        this.safetyReason = source["safetyReason"];
	    }
	}
	export class TargetInspection {
	    name: string;
	    shortcutPath: string;
	    exePath: string;
	    installFolder: string;
	    fileSizeBytes: number;
	    iconDataUri: string;
	    running: boolean;
	    processCount: number;
	    memoryBytes: number;
	    pid: number;
	    windowTitle: string;
	    safety: string;
	    safetyReason: string;
	    isUwpApp: boolean;
	    packageFullName?: string;
	    packageFamilyName?: string;
	    matchedApp?: InstalledApp;
	    matchedStartup?: StartupItem;
	    matchedWindowsApp?: WindowsApp;
	
	    static createFrom(source: any = {}) {
	        return new TargetInspection(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.shortcutPath = source["shortcutPath"];
	        this.exePath = source["exePath"];
	        this.installFolder = source["installFolder"];
	        this.fileSizeBytes = source["fileSizeBytes"];
	        this.iconDataUri = source["iconDataUri"];
	        this.running = source["running"];
	        this.processCount = source["processCount"];
	        this.memoryBytes = source["memoryBytes"];
	        this.pid = source["pid"];
	        this.windowTitle = source["windowTitle"];
	        this.safety = source["safety"];
	        this.safetyReason = source["safetyReason"];
	        this.isUwpApp = source["isUwpApp"];
	        this.packageFullName = source["packageFullName"];
	        this.packageFamilyName = source["packageFamilyName"];
	        this.matchedApp = this.convertValues(source["matchedApp"], InstalledApp);
	        this.matchedStartup = this.convertValues(source["matchedStartup"], StartupItem);
	        this.matchedWindowsApp = this.convertValues(source["matchedWindowsApp"], WindowsApp);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class UninstallPresetRule {
	    id: string;
	    label?: string;
	    namePattern?: string;
	    publisherPattern?: string;
	    source?: string;
	    signatureStatus?: string;
	    bundleOnly?: boolean;
	    quietOnly?: boolean;
	    useRegex?: boolean;
	    exclude?: boolean;
	
	    static createFrom(source: any = {}) {
	        return new UninstallPresetRule(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.label = source["label"];
	        this.namePattern = source["namePattern"];
	        this.publisherPattern = source["publisherPattern"];
	        this.source = source["source"];
	        this.signatureStatus = source["signatureStatus"];
	        this.bundleOnly = source["bundleOnly"];
	        this.quietOnly = source["quietOnly"];
	        this.useRegex = source["useRegex"];
	        this.exclude = source["exclude"];
	    }
	}
	export class UninstallPresetList {
	    id?: string;
	    schemaVersion: number;
	    name: string;
	    description?: string;
	    createdAt?: string;
	    builtIn?: boolean;
	    quiet: boolean;
	    scanLeftovers: boolean;
	    rules: UninstallPresetRule[];
	
	    static createFrom(source: any = {}) {
	        return new UninstallPresetList(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.schemaVersion = source["schemaVersion"];
	        this.name = source["name"];
	        this.description = source["description"];
	        this.createdAt = source["createdAt"];
	        this.builtIn = source["builtIn"];
	        this.quiet = source["quiet"];
	        this.scanLeftovers = source["scanLeftovers"];
	        this.rules = this.convertValues(source["rules"], UninstallPresetRule);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	export class UninstallPreview {
	    command: string;
	    executable: string;
	    existsOnDisk: boolean;
	    quiet: boolean;
	
	    static createFrom(source: any = {}) {
	        return new UninstallPreview(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.command = source["command"];
	        this.executable = source["executable"];
	        this.existsOnDisk = source["existsOnDisk"];
	        this.quiet = source["quiet"];
	    }
	}
	export class UpdateCheckResult {
	    wingetAvailable: boolean;
	    wingetVersion: string;
	    items: AppUpdateItem[];
	    checkedAtUnix?: number;
	    fromCache?: boolean;
	
	    static createFrom(source: any = {}) {
	        return new UpdateCheckResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.wingetAvailable = source["wingetAvailable"];
	        this.wingetVersion = source["wingetVersion"];
	        this.items = this.convertValues(source["items"], AppUpdateItem);
	        this.checkedAtUnix = source["checkedAtUnix"];
	        this.fromCache = source["fromCache"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	export class WindowsFeature {
	    name: string;
	    displayName: string;
	    state: string;
	    safety: string;
	    safetyReason: string;
	
	    static createFrom(source: any = {}) {
	        return new WindowsFeature(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.displayName = source["displayName"];
	        this.state = source["state"];
	        this.safety = source["safety"];
	        this.safetyReason = source["safetyReason"];
	    }
	}
	export class WindowsTool {
	    id: string;
	    name: string;
	    description: string;
	    category: string;
	    iconDataUri: string;
	    command?: string;
	    args?: string;
	    isCustom?: boolean;
	
	    static createFrom(source: any = {}) {
	        return new WindowsTool(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.description = source["description"];
	        this.category = source["category"];
	        this.iconDataUri = source["iconDataUri"];
	        this.command = source["command"];
	        this.args = source["args"];
	        this.isCustom = source["isCustom"];
	    }
	}
	export class WindowsUpdateItem {
	    hotFixId: string;
	    description: string;
	    installedOn: string;
	    caption: string;
	
	    static createFrom(source: any = {}) {
	        return new WindowsUpdateItem(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.hotFixId = source["hotFixId"];
	        this.description = source["description"];
	        this.installedOn = source["installedOn"];
	        this.caption = source["caption"];
	    }
	}
	export class WingetExportResult {
	    path: string;
	    packageCount: number;
	
	    static createFrom(source: any = {}) {
	        return new WingetExportResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.packageCount = source["packageCount"];
	    }
	}

}

