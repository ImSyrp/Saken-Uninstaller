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
	"runtime"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

var (
	procQueryInfoJobObject = kernel32MemDLL.NewProc("QueryInformationJobObject")
	launcherURIRegexp      = regexp.MustCompile(`(?i)^(?:steam://uninstall/[0-9]{1,20}|uplay://uninstall/[0-9]{1,20}|com\.epicgames\.launcher://apps/[A-Za-z0-9._:%+-]{1,128}\?action=uninstall)$`)
)

type uninstallHiveSpec struct {
	root       registry.Key
	rootLabel  string
	subKey     string
	displayKey string
	accessFlag uint32
	arch       string
}

var uninstallLocations = []uninstallHiveSpec{
	{
		root:       registry.LOCAL_MACHINE,
		rootLabel:  "HKLM",
		subKey:     `SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall`,
		displayKey: `HKLM\SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall`,
		accessFlag: registry.WOW64_64KEY,
		arch:       "64-bit",
	},
	{
		root:       registry.LOCAL_MACHINE,
		rootLabel:  "HKLM",
		subKey:     `SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall`,
		displayKey: `HKLM\SOFTWARE\WOW6432Node\Microsoft\Windows\CurrentVersion\Uninstall`,
		accessFlag: registry.WOW64_32KEY,
		arch:       "32-bit",
	},
	{
		root:       registry.CURRENT_USER,
		rootLabel:  "HKCU",
		subKey:     `SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall`,
		displayKey: `HKCU\SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall`,
		accessFlag: 0,
		arch:       "64-bit",
	},
}

var ignoredReleaseTypes = map[string]struct{}{
	"update":          {},
	"hotfix":          {},
	"security update": {},
	"update rollup":   {},
}

func listInstalledApps(ctx context.Context, settings AppSettings) ([]InstalledApp, error) {
	return listInstalledAppsWithOptions(ctx, settings, true)
}

func listInstalledAppsLight(ctx context.Context, settings AppSettings) ([]InstalledApp, error) {
	return listInstalledAppsWithOptions(ctx, settings, false)
}

func listInstalledAppsWithOptions(ctx context.Context, settings AppSettings, enrich bool) ([]InstalledApp, error) {
	hiveApps := make([][]InstalledApp, len(uninstallLocations))
	var hiveWg sync.WaitGroup
	hiveWg.Add(len(uninstallLocations))

	for locIdx, loc := range uninstallLocations {
		go func(idx int, spec uninstallHiveSpec) {
			defer hiveWg.Done()
			if ctx.Err() != nil {
				return
			}
			parent, err := registry.OpenKey(spec.root, spec.subKey, registry.QUERY_VALUE|registry.ENUMERATE_SUB_KEYS|spec.accessFlag)
			if err != nil {
				return
			}
			defer parent.Close()

			names, err := parent.ReadSubKeyNames(0)
			if err != nil {
				return
			}

			local := make([]InstalledApp, 0, len(names))
			for _, subName := range names {
				if ctx.Err() != nil {
					return
				}
				fullKey := spec.displayKey + `\` + subName
				sub, openErr := registry.OpenKey(parent, subName, registry.QUERY_VALUE|spec.accessFlag)
				if openErr != nil {
					continue
				}
				app, ok := readInstalledAppEntryWithOptions(sub, fullKey, spec.arch, enrich)
				_ = sub.Close()
				if ok {
					local = append(local, app)
				}
			}
			hiveApps[idx] = local
		}(locIdx, loc)
	}
	hiveWg.Wait()

	if ctx.Err() != nil {
		return nil, ctx.Err()
	}

	apps := make([]InstalledApp, 0, 128)
	seenKeys := make(map[string]struct{}, 256)
	for _, list := range hiveApps {
		for _, app := range list {
			normKey := strings.ToLower(app.RegistryKey)
			if _, dup := seenKeys[normKey]; dup {
				continue
			}
			seenKeys[normKey] = struct{}{}
			apps = append(apps, app)
		}
	}

	extra := discoverExternalApps(apps, settings.PortableFolders)
	apps = append(apps, extra...)

	if enrich {
		enrichInstalledApps(ctx, apps)
	}

	sort.Slice(apps, func(i, j int) bool {
		li := strings.ToLower(apps[i].Name)
		lj := strings.ToLower(apps[j].Name)
		if li == lj {
			return apps[i].RegistryKey < apps[j].RegistryKey
		}
		return li < lj
	})

	return apps, nil
}

func readInstalledAppEntry(k registry.Key, fullKey, arch string) (InstalledApp, bool) {
	return readInstalledAppEntryWithOptions(k, fullKey, arch, true)
}

func readInstalledAppEntryWithOptions(k registry.Key, fullKey, arch string, enrich bool) (InstalledApp, bool) {
	displayName, _, err := k.GetStringValue("DisplayName")
	displayName = strings.TrimSpace(displayName)
	if err != nil || displayName == "" {
		return InstalledApp{}, false
	}

	isSystemComponent := false
	if sysComp, _, err := k.GetIntegerValue("SystemComponent"); err == nil && sysComp == 1 {
		isSystemComponent = true
	}
	if parentKey, _, err := k.GetStringValue("ParentKeyName"); err == nil && strings.TrimSpace(parentKey) != "" {
		isSystemComponent = true
	}
	if relType, _, err := k.GetStringValue("ReleaseType"); err == nil {
		if _, skip := ignoredReleaseTypes[strings.ToLower(strings.TrimSpace(relType))]; skip {
			isSystemComponent = true
		}
	}

	publisher, _, _ := k.GetStringValue("Publisher")
	version, _, _ := k.GetStringValue("DisplayVersion")
	installDate, _, _ := k.GetStringValue("InstallDate")
	installLoc, _, _ := k.GetStringValue("InstallLocation")
	uninstallStr, _, _ := k.GetStringValue("UninstallString")
	quietStr, _, _ := k.GetStringValue("QuietUninstallString")
	displayIcon, _, _ := k.GetStringValue("DisplayIcon")
	website, _, _ := k.GetStringValue("URLInfoAbout")
	helpLink, _, _ := k.GetStringValue("HelpLink")

	installLoc = strings.TrimSpace(strings.Trim(installLoc, `"`))
	uninstallStr = strings.TrimSpace(uninstallStr)
	quietStr = strings.TrimSpace(quietStr)
	if uninstallStr == "" && quietStr == "" {
		return InstalledApp{}, false
	}

	var sizeBytes int64
	if estKB, _, err := k.GetIntegerValue("EstimatedSize"); err == nil && estKB > 0 {
		sizeBytes = int64(estKB) * 1024
	}

	app := InstalledApp{
		ID:                   fullKey,
		Name:                 displayName,
		Publisher:            strings.TrimSpace(publisher),
		Version:              strings.TrimSpace(version),
		InstallDate:          normalizeInstallDate(installDate),
		InstallLocation:      installLoc,
		UninstallString:      uninstallStr,
		QuietUninstallString: quietStr,
		RegistryKey:          fullKey,
		DisplayIcon:          strings.TrimSpace(displayIcon),
		Website:              strings.TrimSpace(website),
		HelpLink:             strings.TrimSpace(helpLink),
		SizeBytes:            sizeBytes,
		Source:               "registry",
		IsSystemComponent:    isSystemComponent,
	}

	app.Arch = detectAppArch(app, arch)
	if enrich && app.InstallDate == "" {
		app.InstallDate = resolveDiskInstallDate(app)
	}
	if app.InstallDate == "" {
		if ki, statErr := k.Stat(); statErr == nil {
			if mt := ki.ModTime(); mt.Year() >= 1995 && mt.Year() <= 2100 {
				app.InstallDate = mt.Format("2006-01-02")
			}
		}
	}

	_, app.HasQuietUninstall = buildQuietUninstallCommand(app)
	if enrich {
		app.IsOrphaned = detectOrphanedApp(app)
	}
	return app, true
}

func normalizeInstallDate(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	for _, layout := range []string{"20060102", "2006-01-02", "2006/01/02", "01/02/2006", "1/2/2006"} {
		if parsed, err := time.Parse(layout, trimmed); err == nil {
			y := parsed.Year()
			if y >= 1990 && y <= 2100 {
				return parsed.Format("2006-01-02")
			}
		}
	}
	return ""
}

func fileOrDirInstallDate(path string) string {
	clean := strings.TrimSpace(strings.Trim(path, `"`))
	if clean == "" {
		return ""
	}
	info, err := os.Stat(clean)
	if err != nil {
		return ""
	}
	if sys, ok := info.Sys().(*syscall.Win32FileAttributeData); ok && sys != nil {
		ct := time.Unix(0, sys.CreationTime.Nanoseconds())
		if ct.Year() >= 1995 && ct.Year() <= 2100 {
			return ct.Format("2006-01-02")
		}
	}
	if mt := info.ModTime(); mt.Year() >= 1995 && mt.Year() <= 2100 {
		return mt.Format("2006-01-02")
	}
	return ""
}

func resolveDiskInstallDate(app InstalledApp) string {
	if loc := strings.TrimSpace(strings.Trim(app.InstallLocation, `"`)); loc != "" && !isProtectedPath(loc) {
		if d := fileOrDirInstallDate(loc); d != "" {
			return d
		}
	}

	iconPath, _ := resolveAppIconSpec(app)
	if iconPath != "" && filepath.IsAbs(iconPath) {
		parent := filepath.Clean(filepath.Dir(iconPath))
		if !isProtectedPath(parent) {
			if d := fileOrDirInstallDate(parent); d != "" {
				return d
			}
		}
		if d := fileOrDirInstallDate(iconPath); d != "" {
			return d
		}
	}

	for _, cmd := range []string{app.UninstallString, app.QuietUninstallString} {
		trimmed := strings.TrimSpace(cmd)
		lower := strings.ToLower(trimmed)
		if trimmed == "" ||
			strings.HasPrefix(lower, "steam://") ||
			strings.HasPrefix(lower, "com.epicgames.launcher://") ||
			strings.HasPrefix(lower, "uplay://") ||
			strings.HasPrefix(lower, "choco ") ||
			strings.HasPrefix(lower, "scoop ") {
			continue
		}
		exe, _ := parseWindowsCommand(expandWindowsEnv(trimmed))
		base := strings.ToLower(filepath.Base(exe))
		if exe == "" || base == "msiexec.exe" || base == "msiexec" || base == "rundll32.exe" || base == "cmd.exe" {
			continue
		}
		if filepath.IsAbs(exe) && !isUNCPath(exe) {
			parent := filepath.Clean(filepath.Dir(exe))
			if !isProtectedPath(parent) {
				if d := fileOrDirInstallDate(parent); d != "" {
					return d
				}
			}
			if d := fileOrDirInstallDate(exe); d != "" {
				return d
			}
		}
	}

	if app.OpenLocation != "" && !isUNCPath(app.OpenLocation) && !isProtectedPath(app.OpenLocation) {
		if d := fileOrDirInstallDate(app.OpenLocation); d != "" {
			return d
		}
	}
	return ""
}

func detectAppArch(app InstalledApp, hiveArch string) string {
	if strings.EqualFold(strings.TrimSpace(hiveArch), "32-bit") ||
		strings.EqualFold(strings.TrimSpace(hiveArch), "x86") ||
		strings.Contains(strings.ToLower(app.RegistryKey), `\wow6432node\`) {
		return "32-bit"
	}

	for _, candidate := range []string{
		app.InstallLocation,
		app.UninstallString,
		app.QuietUninstallString,
		app.DisplayIcon,
		app.OpenLocation,
	} {
		norm := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(candidate), "/", `\`))
		if norm == "" {
			continue
		}
		if strings.Contains(norm, `\program files (x86)\`) ||
			strings.HasSuffix(norm, `\program files (x86)`) ||
			strings.Contains(norm, `\syswow64\`) {
			return "32-bit"
		}
	}
	return "64-bit"
}

func detectOrphanedApp(app InstalledApp) bool {
	if isWindowsAppsOrMSIXApp(app) {
		return false
	}
	if app.InstallLocation != "" {
		if _, err := os.Stat(app.InstallLocation); os.IsNotExist(err) {
			return true
		}
	}

	lowerUninst := strings.ToLower(strings.TrimSpace(app.UninstallString))
	if lowerUninst == "" ||
		strings.HasPrefix(lowerUninst, "steam://") ||
		strings.HasPrefix(lowerUninst, "com.epicgames.launcher://") ||
		strings.HasPrefix(lowerUninst, "uplay://") ||
		strings.HasPrefix(lowerUninst, "choco ") ||
		strings.HasPrefix(lowerUninst, "scoop ") {
		return false
	}

	exe, _ := parseWindowsCommand(expandWindowsEnv(app.UninstallString))
	if exe == "" || isWindowsAppsOrMSIXPath(exe) {
		return false
	}
	base := strings.ToLower(filepath.Base(exe))
	if base == "msiexec.exe" || base == "msiexec" || base == "rundll32.exe" || base == "cmd.exe" {
		return false
	}
	if filepath.IsAbs(exe) {
		_, err := os.Stat(exe)
		return os.IsNotExist(err)
	}
	return false
}

func listInstalledAppsFast(ctx context.Context, settings AppSettings) ([]InstalledApp, []int, error) {
	apps, err := listInstalledAppsWithOptions(ctx, settings, false)
	if err != nil {
		return nil, nil, err
	}

	pending := make([]int, 0, len(apps))
	for i := range apps {
		app := &apps[i]
		if app.DisplayIcon != "" {
			if iconPath, iconIdx := parseDisplayIconSpec(app.DisplayIcon); iconPath != "" && !isUNCPath(iconPath) && !hasUnsafePathChars(iconPath) {
				app.IconDataURI = registerIconRef(iconPath, iconIdx)
			}
		}
		if loc := strings.TrimSpace(strings.Trim(app.InstallLocation, `"`)); loc != "" && !isProtectedPath(loc) {
			app.OpenLocation = filepath.Clean(loc)
		}
		app.InstallDate = normalizeInstallDate(app.InstallDate)
		pending = append(pending, i)
	}
	return apps, pending, nil
}

func streamEnrichInstalledApps(
	ctx context.Context,
	apps []InstalledApp,
	pendingIdxs []int,
	onBatch func([]AppEnrichPatch),
) {
	if len(pendingIdxs) == 0 || ctx.Err() != nil {
		return
	}

	workers := runtime.NumCPU()
	if workers < 4 {
		workers = 4
	}
	if workers > 8 {
		workers = 8
	}
	if workers > len(pendingIdxs) {
		workers = len(pendingIdxs)
	}

	jobs := make(chan int)
	patches := make(chan AppEnrichPatch, workers*2)

	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for idx := range jobs {
				if ctx.Err() != nil {
					return
				}
				orig := apps[idx]
				updated := orig
				updated.IsOrphaned = detectOrphanedApp(updated)
				enrichSingleInstalledApp(ctx, &updated)

				if updated.SizeBytes != orig.SizeBytes ||
					updated.OpenLocation != orig.OpenLocation ||
					updated.InstallDate != orig.InstallDate ||
					updated.IconDataURI != orig.IconDataURI ||
					updated.IsOrphaned != orig.IsOrphaned ||
					updated.SignatureStatus != orig.SignatureStatus ||
					updated.SignatureSigner != orig.SignatureSigner ||
					updated.BundleFlag != orig.BundleFlag ||
					updated.BundleReason != orig.BundleReason {
					patch := AppEnrichPatch{
						ID:              updated.ID,
						SizeBytes:       updated.SizeBytes,
						OpenLocation:    updated.OpenLocation,
						InstallDate:     updated.InstallDate,
						IconDataURI:     updated.IconDataURI,
						IsOrphaned:      updated.IsOrphaned,
						SignatureStatus: updated.SignatureStatus,
						SignatureSigner: updated.SignatureSigner,
						BundleFlag:      updated.BundleFlag,
						BundleReason:    updated.BundleReason,
					}
					select {
					case patches <- patch:
					case <-ctx.Done():
						return
					}
				}
			}
		}()
	}

	go func() {
		defer close(jobs)
		for _, idx := range pendingIdxs {
			select {
			case jobs <- idx:
			case <-ctx.Done():
				return
			}
		}
	}()

	go func() {
		wg.Wait()
		close(patches)
	}()

	const maxBatchSize = 8
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()

	batch := make([]AppEnrichPatch, 0, maxBatchSize)
	flush := func() {
		if len(batch) == 0 {
			return
		}
		if onBatch != nil {
			out := make([]AppEnrichPatch, len(batch))
			copy(out, batch)
			onBatch(out)
		}
		batch = batch[:0]
	}

	for {
		select {
		case p, ok := <-patches:
			if !ok {
				flush()
				return
			}
			batch = append(batch, p)
			if len(batch) >= maxBatchSize {
				flush()
			}
		case <-ticker.C:
			flush()
		case <-ctx.Done():
			return
		}
	}
}

func enrichSingleInstalledApp(ctx context.Context, app *InstalledApp) {
	if app == nil {
		return
	}
	if app.SizeBytes == 0 && app.InstallLocation != "" && !app.IsOrphaned && !isProtectedPath(app.InstallLocation) {
		if info, err := os.Stat(app.InstallLocation); err == nil && info.IsDir() {
			app.SizeBytes = computeDirSize(ctx, app.InstallLocation, 25000)
		}
	}

	if iconPath, iconIdx := resolveAppIconSpec(*app); iconPath != "" {
		app.IconDataURI = registerIconRef(iconPath, iconIdx)
	}
	app.OpenLocation = resolveAppOpenLocation(*app)
	app.Arch = detectAppArch(*app, app.Arch)
	app.InstallDate = normalizeInstallDate(app.InstallDate)
	if app.InstallDate == "" {
		app.InstallDate = resolveDiskInstallDate(*app)
	}
	if sigTarget := resolveAppSignatureTarget(*app); sigTarget != "" {
		sig := VerifyFileSignature(sigTarget)
		app.SignatureStatus = sig.Status
		app.SignatureSigner = sig.Signer
	}
	if flagged, reason := classifyKnownBundlePattern(*app); flagged {
		app.BundleFlag = true
		app.BundleReason = reason
	}
}

func enrichInstalledApps(ctx context.Context, apps []InstalledApp) {
	workers := runtime.NumCPU()
	if workers < 4 {
		workers = 4
	}
	if workers > 8 {
		workers = 8
	}

	jobs := make(chan int)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for idx := range jobs {
				if ctx.Err() != nil {
					return
				}
				enrichSingleInstalledApp(ctx, &apps[idx])
			}
		}()
	}

	for i := range apps {
		select {
		case jobs <- i:
		case <-ctx.Done():
			close(jobs)
			wg.Wait()
			return
		}
	}
	close(jobs)
	wg.Wait()
	if ctx.Err() == nil {
		ApplyCoInstallBundleHeuristics(apps, collectAppInstallTimestamps(apps))
	}
}

func resolveUninstallCommand(app InstalledApp, quiet bool) (cmdLine string, expandedExe string, existsOnDisk bool, err error) {
	cmdLine = strings.TrimSpace(app.UninstallString)
	if quiet {
		quietCmd, ok := buildBestEffortQuietCommand(app)
		if !ok {
			return "", "", false, fmt.Errorf("silent uninstall is not supported for %s", app.Name)
		}
		cmdLine = quietCmd
	}
	if cmdLine == "" {
		return "", "", false, fmt.Errorf("missing uninstall command for %s", app.Name)
	}

	lowerCmd := strings.ToLower(cmdLine)
	if strings.HasPrefix(lowerCmd, "steam://") ||
		strings.HasPrefix(lowerCmd, "com.epicgames.launcher://") ||
		strings.HasPrefix(lowerCmd, "uplay://") ||
		strings.HasPrefix(lowerCmd, "choco ") ||
		strings.HasPrefix(lowerCmd, "scoop ") {
		return cmdLine, "", true, nil
	}

	exe, _ := parseWindowsCommand(cmdLine)
	if exe == "" {
		return cmdLine, "", false, fmt.Errorf("invalid uninstall command for %s", app.Name)
	}

	expandedExe = strings.TrimSpace(expandWindowsEnv(exe))
	if isUNCPath(exe) || isUNCPath(expandedExe) {
		return cmdLine, expandedExe, false, fmt.Errorf("refusing network/UNC uninstaller path for %s", app.Name)
	}
	if filepath.IsAbs(expandedExe) {
		info, statErr := os.Stat(expandedExe)
		existsOnDisk = statErr == nil && !info.IsDir()
		return cmdLine, expandedExe, existsOnDisk, nil
	}

	if found, lookErr := exec.LookPath(expandedExe); lookErr == nil {
		return cmdLine, found, true, nil
	}
	return cmdLine, expandedExe, false, nil
}

func resolveAppOpenLocation(app InstalledApp) string {
	if loc := strings.TrimSpace(strings.Trim(app.InstallLocation, `"`)); loc != "" && !isUNCPath(loc) && dirExists(loc) {
		return filepath.Clean(loc)
	}

	for _, cmd := range []string{app.UninstallString, app.QuietUninstallString} {
		trimmed := strings.TrimSpace(cmd)
		lower := strings.ToLower(trimmed)
		if trimmed == "" ||
			strings.HasPrefix(lower, "steam://") ||
			strings.HasPrefix(lower, "com.epicgames.launcher://") ||
			strings.HasPrefix(lower, "uplay://") ||
			strings.HasPrefix(lower, "choco ") ||
			strings.HasPrefix(lower, "scoop ") {
			continue
		}
		exe, _ := parseWindowsCommand(expandWindowsEnv(trimmed))
		base := strings.ToLower(filepath.Base(exe))
		if exe == "" || base == "msiexec.exe" || base == "msiexec" || base == "rundll32.exe" || base == "cmd.exe" {
			continue
		}
		if filepath.IsAbs(exe) && !isUNCPath(exe) && fileExists(exe) {
			parent := filepath.Clean(filepath.Dir(exe))
			if dirExists(parent) && !isProtectedPath(parent) {
				return parent
			}
		}
	}

	if iconPath, _ := resolveAppIconSpec(app); iconPath != "" && filepath.IsAbs(iconPath) && fileExists(iconPath) {
		parent := filepath.Clean(filepath.Dir(iconPath))
		if dirExists(parent) && !isProtectedPath(parent) {
			return parent
		}
	}

	return ""
}

func previewUninstallCommand(app InstalledApp, quiet bool) UninstallPreview {
	cmdLine, exe, exists, _ := resolveUninstallCommand(app, quiet)
	return UninstallPreview{
		Command:      cmdLine,
		Executable:   exe,
		ExistsOnDisk: exists,
		Quiet:        quiet,
	}
}

func backupAppRegistry(app InstalledApp, backupDir string) (string, error) {
	if strings.TrimSpace(app.RegistryKey) == "" || strings.TrimSpace(backupDir) == "" {
		return "", nil
	}
	if _, _, _, err := parseRegistryPath(app.RegistryKey); err != nil {
		return "", nil
	}
	return exportRegistryBackup(app.Name, []string{app.RegistryKey}, backupDir)
}

func appProcessStopDirs(app InstalledApp) []string {
	candidates := []string{
		app.InstallLocation,
		app.OpenLocation,
		resolveAppOpenLocation(app),
	}
	seen := make(map[string]struct{}, len(candidates))
	out := make([]string, 0, len(candidates))
	for _, raw := range candidates {
		clean := strings.TrimSpace(strings.Trim(raw, `"`))
		if clean == "" {
			continue
		}
		clean = filepath.Clean(clean)
		if isProtectedPath(clean) {
			continue
		}
		norm := normalizeWinPath(clean)
		if _, dup := seen[norm]; dup {
			continue
		}
		seen[norm] = struct{}{}
		out = append(out, clean)
	}
	return out
}

func isValidLauncherUninstallURI(raw string) bool {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || strings.ContainsAny(trimmed, " \t\r\n\x00\"'&|;<>`") {
		return false
	}
	return launcherURIRegexp.MatchString(trimmed)
}

func launchUninstallURI(uri string) error {
	trimmed := strings.TrimSpace(uri)
	if !isValidLauncherUninstallURI(trimmed) {
		return fmt.Errorf("unsafe launcher uninstall URI: %s", uri)
	}
	verbPtr, err := syscall.UTF16PtrFromString("open")
	if err != nil {
		return err
	}
	uriPtr, err := syscall.UTF16PtrFromString(trimmed)
	if err != nil {
		return err
	}
	ret, _, callErr := procShellExecuteW.Call(
		0,
		uintptr(unsafe.Pointer(verbPtr)),
		uintptr(unsafe.Pointer(uriPtr)),
		0,
		0,
		1,
	)
	runtime.KeepAlive(verbPtr)
	runtime.KeepAlive(uriPtr)
	if ret <= 32 {
		if callErr != nil && callErr != syscall.Errno(0) {
			return fmt.Errorf("launch uninstall URI failed: %w", callErr)
		}
		return fmt.Errorf("launch uninstall URI failed (code %d)", ret)
	}
	return nil
}

func parsePackageManagerUninstall(cmdLine string) (mgr string, pkgID string, ok bool) {
	fields := strings.Fields(strings.TrimSpace(cmdLine))
	if len(fields) < 3 || len(fields) > 4 {
		return "", "", false
	}
	mgr = strings.ToLower(fields[0])
	if !strings.EqualFold(fields[1], "uninstall") {
		return "", "", false
	}
	pkgID = fields[2]
	if !safePackageIDRegexp.MatchString(pkgID) {
		return "", "", false
	}
	switch mgr {
	case "choco":
		if len(fields) == 4 && !strings.EqualFold(fields[3], "-y") {
			return "", "", false
		}
		return "choco", pkgID, true
	case "scoop":
		if len(fields) != 3 {
			return "", "", false
		}
		return "scoop", pkgID, true
	default:
		return "", "", false
	}
}

func runPackageManagerUninstall(ctx context.Context, mgr, pkgID string) error {
	var cmd *exec.Cmd
	switch mgr {
	case "choco":
		chocoBin, err := exec.LookPath("choco.exe")
		if err != nil {
			chocoRoot := strings.TrimSpace(os.Getenv("ChocolateyInstall"))
			if chocoRoot == "" {
				progData := strings.TrimSpace(os.Getenv("ProgramData"))
				if progData == "" {
					progData = `C:\ProgramData`
				}
				chocoRoot = filepath.Join(progData, "chocolatey")
			}
			candidate := filepath.Join(chocoRoot, "bin", "choco.exe")
			if !fileExists(candidate) {
				return errors.New("choco.exe not found")
			}
			chocoBin = candidate
		}
		cmd = hiddenCmd(ctx, chocoBin, "uninstall", pkgID, "-y")
	case "scoop":
		home, _ := os.UserHomeDir()
		if home != "" {
			scoopPS1 := filepath.Join(home, "scoop", "shims", "scoop.ps1")
			if fileExists(scoopPS1) {
				psExe := systemExePath(`System32\WindowsPowerShell\v1.0\powershell.exe`, "powershell.exe")
				cmd = hiddenCmd(ctx, psExe, "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-File", scoopPS1, "uninstall", pkgID)
			}
		}
		if cmd == nil {
			scoopBin, err := exec.LookPath("scoop.cmd")
			if err != nil {
				scoopBin, err = exec.LookPath("scoop")
				if err != nil {
					return errors.New("scoop executable not found")
				}
			}
			cmd = hiddenCmd(ctx, scoopBin, "uninstall", pkgID)
		}
	default:
		return fmt.Errorf("unsupported package manager: %s", mgr)
	}
	out, err := cmd.CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if msg != "" {
			return fmt.Errorf("%s", msg)
		}
		return err
	}
	return nil
}

func runUninstall(ctx context.Context, app InstalledApp, opts UninstallOptions, backupDir string, settings AppSettings) error {
	cmdLine, resolvedExe, existsOnDisk, err := resolveUninstallCommand(app, opts.Quiet)
	if err != nil {
		return err
	}

	if opts.RestorePoint {
		if rpErr := createSystemRestorePoint(ctx, "Saken Uninstaller: Before uninstalling "+app.Name); rpErr != nil {
			return rpErr
		}
	}

	if opts.Backup {
		if _, backupErr := backupAppRegistry(app, backupDir); backupErr != nil {
			return fmt.Errorf("registry backup failed before uninstall: %w", backupErr)
		}
	}

	if settings.StopRunningProcesses {
		for _, dir := range appProcessStopDirs(app) {
			stopProcessesInDir(dir)
		}
	}

	lowerCmd := strings.ToLower(strings.TrimSpace(cmdLine))
	if strings.HasPrefix(lowerCmd, "steam://") ||
		strings.HasPrefix(lowerCmd, "com.epicgames.launcher://") ||
		strings.HasPrefix(lowerCmd, "uplay://") {
		return launchUninstallURI(cmdLine)
	}
	if strings.HasPrefix(lowerCmd, "choco ") || strings.HasPrefix(lowerCmd, "scoop ") {
		mgr, pkgID, ok := parsePackageManagerUninstall(cmdLine)
		if !ok {
			return fmt.Errorf("unsafe package manager uninstall command for %s", app.Name)
		}
		if chErr := runPackageManagerUninstall(ctx, mgr, pkgID); chErr != nil {
			return fmt.Errorf("uninstall %s failed: %w", app.Name, chErr)
		}
		return nil
	}

	if !existsOnDisk {
		return fmt.Errorf("uninstaller executable not found on disk: %s", resolvedExe)
	}

	exitCode, waitErr := runAndWaitForProcessTree(ctx, resolvedExe, cmdLine, opts.Quiet)
	if waitErr != nil {
		return fmt.Errorf("uninstall %s failed: %w", app.Name, waitErr)
	}

	switch exitCode {
	case 0, 3010, 1641:
		// 3010 / 1641 = MSI reboot required / initiated after completed uninstall.
		return nil
	case 1602:
		return fmt.Errorf("uninstall %s cancelled by user (exit code 1602)", app.Name)
	default:
		return fmt.Errorf("uninstall %s exited with code %d", app.Name, exitCode)
	}
}

func isIgnorableSurveyProcess(exePath string) bool {
	base := strings.ToLower(filepath.Base(strings.TrimSpace(exePath)))
	switch base {
	case "chrome.exe", "msedge.exe", "brave.exe", "firefox.exe", "opera.exe",
		"vivaldi.exe", "librewolf.exe", "iexplore.exe", "explorer.exe", "notepad.exe":
		return true
	default:
		return false
	}
}

func runAndWaitForProcessTree(ctx context.Context, exePath, cmdLine string, hideWindow bool) (uint32, error) {
	exePtr, err := windows.UTF16PtrFromString(exePath)
	if err != nil {
		return 1, err
	}
	expandedCmdLine := expandWindowsEnv(cmdLine)
	cmdPtr, err := windows.UTF16PtrFromString(expandedCmdLine)
	if err != nil {
		return 1, err
	}

	var si windows.StartupInfo
	si.Cb = uint32(unsafe.Sizeof(si))
	if hideWindow {
		si.Flags = windows.STARTF_USESHOWWINDOW
		si.ShowWindow = windows.SW_HIDE
	}

	flags := uint32(windows.CREATE_SUSPENDED)
	if hideWindow {
		flags |= createNoWindow
	}

	var pi windows.ProcessInformation
	if err := windows.CreateProcess(exePtr, cmdPtr, nil, nil, false, flags, nil, nil, &si, &pi); err != nil {
		return 1, err
	}
	runtime.KeepAlive(exePtr)
	runtime.KeepAlive(cmdPtr)
	defer windows.CloseHandle(pi.Thread)
	defer windows.CloseHandle(pi.Process)

	var job windows.Handle
	if j, jErr := windows.CreateJobObject(nil, nil); jErr == nil {
		if assignErr := windows.AssignProcessToJobObject(j, pi.Process); assignErr == nil {
			job = j
			defer windows.CloseHandle(job)
		} else {
			_ = windows.CloseHandle(j)
		}
	}

	if _, err := windows.ResumeThread(pi.Thread); err != nil {
		_ = windows.TerminateProcess(pi.Process, 1)
		return 1, err
	}

	// Wait for the primary uninstaller process and track any direct children if Job assignment was skipped.
	fallbackChildren := make(map[uint32]struct{})
	for {
		if job == 0 {
			for _, cpid := range directChildPIDs(pi.ProcessId) {
				fallbackChildren[cpid] = struct{}{}
			}
		}
		status, waitErr := windows.WaitForSingleObject(pi.Process, 200)
		if waitErr != nil {
			return 1, waitErr
		}
		if status == windows.WAIT_OBJECT_0 {
			break
		}
		if ctx.Err() != nil {
			if job != 0 {
				_ = windows.TerminateJobObject(job, 1)
			}
			_ = windows.TerminateProcess(pi.Process, 1)
			return 1, ctx.Err()
		}
	}

	var exitCode uint32
	_ = windows.GetExitCodeProcess(pi.Process, &exitCode)

	// Wait for any child processes spawned by installers (e.g. Inno Setup / NSIS temp helpers).
	if job != 0 {
		waitForJobChildren(ctx, job, pi.ProcessId)
		if ctx.Err() != nil {
			_ = windows.TerminateJobObject(job, 1)
			return 1, ctx.Err()
		}
	} else if len(fallbackChildren) > 0 {
		waitForFallbackChildren(ctx, fallbackChildren)
		if ctx.Err() != nil {
			for cpid := range fallbackChildren {
				terminatePID(cpid)
			}
			return 1, ctx.Err()
		}
	}

	return exitCode, nil
}

func waitForJobChildren(ctx context.Context, job windows.Handle, rootPID uint32) {
	deadline := time.Now().Add(30 * time.Minute)
	for time.Now().Before(deadline) {
		if ctx.Err() != nil {
			return
		}
		pids := jobActivePIDs(job)
		activeChild := false
		for _, pid := range pids {
			if pid == 0 || pid == rootPID {
				continue
			}
			exePath, ok := queryProcessPath(pid)
			if !ok {
				continue
			}
			if isIgnorableSurveyProcess(exePath) {
				continue
			}
			activeChild = true
			break
		}
		if !activeChild {
			return
		}
		time.Sleep(250 * time.Millisecond)
	}
}

func jobActivePIDs(job windows.Handle) []uint32 {
	const headerBytes = 8 // two uint32 fields before ULONG_PTR ProcessIdList[]
	ptrSize := int(unsafe.Sizeof(uintptr(0)))
	capacity := 64
	for capacity <= 4096 {
		buf := make([]byte, headerBytes+capacity*ptrSize)
		r1, _, callErr := procQueryInfoJobObject.Call(
			uintptr(job),
			3, // JobObjectBasicProcessIdList
			uintptr(unsafe.Pointer(&buf[0])),
			uintptr(len(buf)),
			0,
		)
		if r1 == 0 {
			if errors.Is(callErr, windows.ERROR_MORE_DATA) {
				capacity *= 2
				continue
			}
			return nil
		}
		count := int(*(*uint32)(unsafe.Pointer(&buf[4])))
		if count > capacity {
			count = capacity
		}
		out := make([]uint32, 0, count)
		for i := 0; i < count; i++ {
			off := headerBytes + i*ptrSize
			rawPID := *(*uintptr)(unsafe.Pointer(&buf[off]))
			if pid := uint32(rawPID); pid > 0 {
				out = append(out, pid)
			}
		}
		return out
	}
	return nil
}

func directChildPIDs(parentPID uint32) []uint32 {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil
	}
	defer windows.CloseHandle(snap)

	var entry windows.ProcessEntry32
	entry.Size = uint32(unsafe.Sizeof(entry))
	if err := windows.Process32First(snap, &entry); err != nil {
		return nil
	}
	var out []uint32
	for {
		if entry.ParentProcessID == parentPID && entry.ProcessID > 4 {
			out = append(out, entry.ProcessID)
		}
		if err := windows.Process32Next(snap, &entry); err != nil {
			break
		}
	}
	return out
}

func waitForFallbackChildren(ctx context.Context, pids map[uint32]struct{}) {
	deadline := time.Now().Add(15 * time.Minute)
	for time.Now().Before(deadline) {
		if ctx.Err() != nil {
			return
		}
		anyAlive := false
		for pid := range pids {
			exePath, ok := queryProcessPath(pid)
			if !ok || isIgnorableSurveyProcess(exePath) {
				delete(pids, pid)
				continue
			}
			for _, grand := range directChildPIDs(pid) {
				pids[grand] = struct{}{}
			}
			anyAlive = true
		}
		if !anyAlive {
			return
		}
		time.Sleep(250 * time.Millisecond)
	}
}
