//go:build windows

package system

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"
	"syscall"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

var (
	validAppxFullNameRegexp = regexp.MustCompile(`^[A-Za-z0-9._+-]+$`)
	uwpAUMIDRegexp          = regexp.MustCompile(`[A-Za-z0-9][A-Za-z0-9.-]{2,}_[A-Za-z0-9]{11,15}![A-Za-z0-9._-]+`)
	shlwapiUWPDLL           = windows.NewLazySystemDLL("shlwapi.dll")
	procSHLoadIndirectStr   = shlwapiUWPDLL.NewProc("SHLoadIndirectString")
	procGetPackageFullName  = kernel32MemDLL.NewProc("GetPackageFullName")
	procGetPackageFamName   = kernel32MemDLL.NewProc("GetPackageFamilyName")
	procGetPackagesByFam    = kernel32MemDLL.NewProc("GetPackagesByPackageFamily")
	procGetPkgPathByFull    = kernel32MemDLL.NewProc("GetPackagePathByFullName")
)

type rawAppxPackage struct {
	Name              string `json:"Name"`
	PackageFamilyName string `json:"PackageFamilyName"`
	PackageFullName   string `json:"PackageFullName"`
	Publisher         string `json:"Publisher"`
	Version           string `json:"Version"`
	InstallLocation   string `json:"InstallLocation"`
}

type appxManifestXML struct {
	Identity struct {
		Name      string `xml:"Name,attr"`
		Publisher string `xml:"Publisher,attr"`
		Version   string `xml:"Version,attr"`
	} `xml:"Identity"`
	Properties struct {
		DisplayName          string `xml:"DisplayName"`
		PublisherDisplayName string `xml:"PublisherDisplayName"`
		Logo                 string `xml:"Logo"`
		Framework            string `xml:"Framework"`
		ResourcePackage      string `xml:"ResourcePackage"`
	} `xml:"Properties"`
	Applications struct {
		Application []struct {
			VisualElements struct {
				DisplayName string `xml:"DisplayName,attr"`
			} `xml:"VisualElements"`
		} `xml:"Application"`
	} `xml:"Applications"`
}

func loadNonRemovablePackages() (nonRemovableNames map[string]struct{}, inboxFullNames map[string]struct{}) {
	nonRemovableNames = make(map[string]struct{})
	inboxFullNames = make(map[string]struct{})

	const cfgPath = `SOFTWARE\Microsoft\Windows\CurrentVersion\Appx\AppxAllUserStore\Config`
	if cfgRoot, err := registry.OpenKey(registry.LOCAL_MACHINE, cfgPath, registry.ENUMERATE_SUB_KEYS|registry.QUERY_VALUE); err == nil {
		if subs, err := cfgRoot.ReadSubKeyNames(0); err == nil && len(subs) > 0 {
			workers := runtime.NumCPU()
			if workers < 4 {
				workers = 4
			}
			if workers > 8 {
				workers = 8
			}
			matches := runIndexedWorkers(context.Background(), workers, len(subs), func(i int) string {
				sub := subs[i]
				sk, openErr := registry.OpenKey(cfgRoot, sub, registry.QUERY_VALUE)
				if openErr != nil {
					return ""
				}
				nr, _, nrErr := sk.GetIntegerValue("NonRemovable")
				_ = sk.Close()
				if nrErr == nil && nr == 1 {
					return strings.ToLower(strings.TrimSpace(sub))
				}
				return ""
			})
			for _, m := range matches {
				if m != "" {
					nonRemovableNames[m] = struct{}{}
				}
			}
		}
		_ = cfgRoot.Close()
	}

	const inboxPath = `SOFTWARE\Microsoft\Windows\CurrentVersion\Appx\AppxAllUserStore\InboxApplications`
	if inboxRoot, err := registry.OpenKey(registry.LOCAL_MACHINE, inboxPath, registry.ENUMERATE_SUB_KEYS); err == nil {
		if subs, err := inboxRoot.ReadSubKeyNames(0); err == nil {
			for _, sub := range subs {
				inboxFullNames[strings.ToLower(strings.TrimSpace(sub))] = struct{}{}
			}
		}
		_ = inboxRoot.Close()
	}

	return nonRemovableNames, inboxFullNames
}

func listWindowsAppsNative(ctx context.Context) ([]WindowsApp, error) {
	return listWindowsAppsNativeWithOptions(ctx, true)
}

func listWindowsAppsNativeLight(ctx context.Context) ([]WindowsApp, error) {
	apps, err := listWindowsAppsNativeWithOptions(ctx, false)
	if err == nil && len(apps) > 0 {
		return apps, nil
	}
	return listWindowsAppsPowerShell(ctx)
}

func listWindowsAppsNativeWithOptions(ctx context.Context, includeSizes bool) ([]WindowsApp, error) {
	const uwpRepoPath = `Software\Classes\Local Settings\Software\Microsoft\Windows\CurrentVersion\AppModel\Repository\Packages`
	rootKey, err := registry.OpenKey(registry.CURRENT_USER, uwpRepoPath, registry.ENUMERATE_SUB_KEYS|registry.QUERY_VALUE)
	if err != nil {
		return nil, err
	}
	defer rootKey.Close()

	fullNames, err := rootKey.ReadSubKeyNames(0)
	if err != nil {
		return nil, err
	}
	if len(fullNames) == 0 {
		return []WindowsApp{}, nil
	}

	nonRemovable, inboxFull := loadNonRemovablePackages()
	lowerWinDir := strings.ToLower(filepath.Clean(windowsRootDir()))

	type pkgCandidate struct {
		fullName    string
		pkgName     string
		familyName  string
		displayHint string
		rootFolder  string
	}

	candidates := make([]pkgCandidate, 0, len(fullNames))
	seenFull := make(map[string]struct{}, len(fullNames))

	for _, fullName := range fullNames {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		trimmedFull := strings.TrimSpace(fullName)
		if trimmedFull == "" {
			continue
		}
		lowerFull := strings.ToLower(trimmedFull)
		if _, dup := seenFull[lowerFull]; dup {
			continue
		}
		seenFull[lowerFull] = struct{}{}

		if _, isInbox := inboxFull[lowerFull]; isInbox {
			continue
		}
		if _, isNR := nonRemovable[lowerFull]; isNR {
			continue
		}

		subKey, openErr := registry.OpenKey(rootKey, trimmedFull, registry.QUERY_VALUE)
		if openErr != nil {
			continue
		}
		rootFolder, _, _ := subKey.GetStringValue("PackageRootFolder")
		displayHint, _, _ := subKey.GetStringValue("DisplayName")
		_ = subKey.Close()

		rootFolder = strings.TrimSpace(rootFolder)
		if rootFolder == "" || !dirExists(rootFolder) {
			continue
		}
		normLoc := strings.ToLower(filepath.Clean(rootFolder))
		if normLoc == lowerWinDir || strings.HasPrefix(normLoc, lowerWinDir+`\`) {
			continue
		}

		pkgName := trimmedFull
		if idx := strings.Index(trimmedFull, "_"); idx > 0 {
			pkgName = trimmedFull[:idx]
		}
		familyName := derivePackageFamilyName(trimmedFull, pkgName, "")
		if _, isNR := nonRemovable[strings.ToLower(familyName)]; isNR {
			continue
		}
		if _, isNR := nonRemovable[strings.ToLower(pkgName)]; isNR {
			continue
		}

		candidates = append(candidates, pkgCandidate{
			fullName:    trimmedFull,
			pkgName:     pkgName,
			familyName:  familyName,
			displayHint: strings.TrimSpace(displayHint),
			rootFolder:  rootFolder,
		})
	}

	if len(candidates) == 0 {
		return []WindowsApp{}, nil
	}

	results := make([]*WindowsApp, len(candidates))
	workers := runtime.NumCPU()
	if workers < 4 {
		workers = 4
	}
	if workers > 8 {
		workers = 8
	}
	if workers > len(candidates) {
		workers = len(candidates)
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
				cand := candidates[idx]
				manifest, hasManifest := readAppxManifest(cand.rootFolder)
				if !hasManifest {
					continue
				}
				if strings.EqualFold(strings.TrimSpace(manifest.Properties.Framework), "true") ||
					strings.EqualFold(strings.TrimSpace(manifest.Properties.ResourcePackage), "true") ||
					len(manifest.Applications.Application) == 0 {
					continue
				}

				safety, reason := classifyWindowsAppSafety(cand.pkgName)
				app := WindowsApp{
					ID:                cand.fullName,
					Name:              cleanUWPDisplayName(cand.pkgName),
					PackageName:       cand.pkgName,
					PackageFamilyName: cand.familyName,
					PackageFullName:   cand.fullName,
					Publisher:         cleanUWPPublisher(manifest.Identity.Publisher),
					Version:           strings.TrimSpace(manifest.Identity.Version),
					InstallLocation:   cand.rootFolder,
					Safety:            safety,
					SafetyReason:      reason,
				}
				if app.Version == "" {
					app.Version = parsePackageVersionFromFullName(cand.fullName)
				}

				dn, pub := resolveManifestDisplayAndPublisher(manifest, cand.fullName, cand.pkgName)
				if dn == "" && cand.displayHint != "" {
					dn = resolveAppxIndirectString(cand.fullName, cand.pkgName, cand.displayHint)
				}
				if dn != "" {
					app.Name = dn
				}
				if pub != "" {
					app.Publisher = pub
				}
				if logo := strings.TrimSpace(manifest.Properties.Logo); logo != "" {
					app.IconDataURI = resolveAppxLogoDataURI(cand.rootFolder, logo)
				}
				if includeSizes && !isProtectedPath(cand.rootFolder) {
					app.SizeBytes = computeDirSize(ctx, cand.rootFolder, 15000)
				}

				results[idx] = &app
			}
		}()
	}

	for i := range candidates {
		select {
		case jobs <- i:
		case <-ctx.Done():
			close(jobs)
			wg.Wait()
			return nil, ctx.Err()
		}
	}
	close(jobs)
	wg.Wait()

	apps := make([]WindowsApp, 0, len(candidates))
	for _, r := range results {
		if r != nil {
			apps = append(apps, *r)
		}
	}

	sort.Slice(apps, func(i, j int) bool {
		li := strings.ToLower(apps[i].Name)
		lj := strings.ToLower(apps[j].Name)
		if li == lj {
			return apps[i].PackageFullName < apps[j].PackageFullName
		}
		return li < lj
	})
	return apps, nil
}

func listWindowsApps(ctx context.Context) ([]WindowsApp, error) {
	if apps, err := listWindowsAppsNative(ctx); err == nil && len(apps) > 0 {
		return apps, nil
	}
	return listWindowsAppsPowerShell(ctx)
}

func listWindowsAppsPowerShell(ctx context.Context) ([]WindowsApp, error) {
	psExe := systemExePath(`System32\WindowsPowerShell\v1.0\powershell.exe`, "powershell.exe")
	psScript := `Get-AppxPackage | Where-Object { -not $_.IsFramework -and -not $_.NonRemovable } | Select-Object Name, PackageFamilyName, PackageFullName, Publisher, Version, InstallLocation | ConvertTo-Json -Compress`
	cmd := hiddenCmd(ctx, psExe, "-NoProfile", "-NonInteractive", "-WindowStyle", "Hidden", "-Command", psScript)
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("query Microsoft Store apps: %w", err)
	}

	trimmed := bytes.TrimSpace(out)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return []WindowsApp{}, nil
	}

	var rawList []rawAppxPackage
	if trimmed[0] == '[' {
		if err := json.Unmarshal(trimmed, &rawList); err != nil {
			return nil, fmt.Errorf("parse appx packages: %w", err)
		}
	} else if trimmed[0] == '{' {
		var single rawAppxPackage
		if err := json.Unmarshal(trimmed, &single); err != nil {
			return nil, fmt.Errorf("parse appx package: %w", err)
		}
		rawList = append(rawList, single)
	}

	apps := make([]WindowsApp, 0, len(rawList))
	for _, raw := range rawList {
		pkgName := strings.TrimSpace(raw.Name)
		fullName := strings.TrimSpace(raw.PackageFullName)
		if pkgName == "" || fullName == "" {
			continue
		}
		safety, reason := classifyWindowsAppSafety(pkgName)
		apps = append(apps, WindowsApp{
			ID:                fullName,
			Name:              cleanUWPDisplayName(pkgName),
			PackageName:       pkgName,
			PackageFamilyName: derivePackageFamilyName(fullName, pkgName, raw.PackageFamilyName),
			PackageFullName:   fullName,
			Publisher:         cleanUWPPublisher(raw.Publisher),
			Version:           strings.TrimSpace(raw.Version),
			InstallLocation:   strings.TrimSpace(raw.InstallLocation),
			Safety:            safety,
			SafetyReason:      reason,
		})
	}

	enrichWindowsApps(ctx, apps)

	sort.Slice(apps, func(i, j int) bool {
		li := strings.ToLower(apps[i].Name)
		lj := strings.ToLower(apps[j].Name)
		if li == lj {
			return apps[i].PackageFullName < apps[j].PackageFullName
		}
		return li < lj
	})

	return apps, nil
}

func enrichWindowsApps(ctx context.Context, apps []WindowsApp) {
	workers := runtime.NumCPU()
	if workers < 4 {
		workers = 4
	}
	if workers > 8 {
		workers = 8
	}
	if len(apps) > 0 && workers > len(apps) {
		workers = len(apps)
	}
	if workers < 1 {
		workers = 1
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
				app := &apps[idx]
				loc := app.InstallLocation
				if loc == "" || !dirExists(loc) {
					continue
				}

				if manifest, ok := readAppxManifest(loc); ok {
					dn, pub := resolveManifestDisplayAndPublisher(manifest, app.PackageFullName, app.PackageName)
					if dn != "" {
						app.Name = dn
					}
					if pub != "" {
						app.Publisher = pub
					}
					if logo := strings.TrimSpace(manifest.Properties.Logo); logo != "" {
						app.IconDataURI = resolveAppxLogoDataURI(loc, logo)
					}
				}

				if !isProtectedPath(loc) {
					app.SizeBytes = computeDirSize(ctx, loc, 15000)
				}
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
}

func readAppxManifest(installLoc string) (appxManifestXML, bool) {
	var parsed appxManifestXML
	raw, err := os.ReadFile(filepath.Join(installLoc, "AppxManifest.xml"))
	if err != nil {
		return parsed, false
	}
	if err := xml.Unmarshal(raw, &parsed); err != nil {
		return parsed, false
	}
	return parsed, true
}

func isContainedRegularPNGFile(baseDir, targetPath string) bool {
	if strings.TrimSpace(baseDir) == "" || strings.TrimSpace(targetPath) == "" {
		return false
	}
	if hasUnsafePathChars(targetPath) || isUNCPath(targetPath) || !isStrictSubpath(baseDir, targetPath) {
		return false
	}
	clean := filepath.Clean(stripExtendedWinPrefix(targetPath))
	if !strings.EqualFold(filepath.Ext(clean), ".png") || isPathReparsePoint(clean) {
		return false
	}
	info, err := os.Lstat(toExtendedWinPath(clean))
	return err == nil && info.Mode().IsRegular() && !isReparseOrSymlinkMode(info.Mode()) && info.Size() > 0 && info.Size() <= 512*1024
}

func resolveAppxLogoDataURI(installLoc, relLogo string) string {
	cleanRoot := strings.TrimSpace(installLoc)
	cleanRel := filepath.FromSlash(strings.TrimSpace(relLogo))
	if cleanRoot == "" || isUNCPath(cleanRoot) || hasUnsafePathChars(cleanRoot) {
		return ""
	}
	if cleanRel == "" || hasUnsafePathChars(cleanRel) || isUNCPath(cleanRel) || filepath.IsAbs(cleanRel) || strings.Contains(cleanRel, "..") {
		return ""
	}

	candidates := []string{filepath.Join(cleanRoot, cleanRel)}
	ext := filepath.Ext(cleanRel)
	stem := strings.TrimSuffix(cleanRel, ext)
	if ext != "" {
		for _, suffix := range []string{".scale-100", ".scale-125", ".scale-150", ".scale-200", ".scale-400", ".targetsize-48", ".targetsize-32"} {
			candidates = append(candidates, filepath.Join(cleanRoot, stem+suffix+ext))
		}
	}

	var chosen string
	for _, c := range candidates {
		if isContainedRegularPNGFile(cleanRoot, c) {
			chosen = filepath.Clean(c)
			break
		}
	}
	if chosen == "" && ext != "" {
		if matches, err := filepath.Glob(filepath.Join(cleanRoot, stem+"*"+ext)); err == nil && len(matches) > 0 {
			for _, m := range matches {
				if isContainedRegularPNGFile(cleanRoot, m) && !strings.Contains(strings.ToLower(m), "contrast") {
					chosen = filepath.Clean(m)
					break
				}
			}
			if chosen == "" && isContainedRegularPNGFile(cleanRoot, matches[0]) {
				chosen = filepath.Clean(matches[0])
			}
		}
	}
	if chosen == "" {
		return ""
	}
	return registerIconFileRef(chosen)
}

func cleanUWPDisplayName(pkgName string) string {
	name := strings.TrimSpace(pkgName)
	for _, prefix := range []string{
		"Microsoft.Windows.",
		"Microsoft.",
		"MicrosoftCorporationII.",
	} {
		if strings.HasPrefix(name, prefix) && len(name) > len(prefix) {
			name = name[len(prefix):]
			break
		}
	}
	if dot := strings.LastIndex(name, "."); dot > 0 && dot < len(name)-1 {
		left := name[:dot]
		right := name[dot+1:]
		if strings.EqualFold(left, right) {
			name = right
		}
	}
	name = strings.ReplaceAll(name, ".", " ")
	if strings.HasPrefix(name, "Windows") && len(name) > 7 && name[7] != ' ' {
		name = "Windows " + name[7:]
	}
	return strings.TrimSpace(name)
}

func cleanUWPPublisher(distinguishedName string) string {
	trimmed := strings.TrimSpace(distinguishedName)
	if trimmed == "" {
		return ""
	}
	for _, part := range strings.Split(trimmed, ",") {
		p := strings.TrimSpace(part)
		if strings.HasPrefix(strings.ToUpper(p), "CN=") {
			val := strings.TrimSpace(p[3:])
			if val != "" {
				return val
			}
		}
	}
	return trimmed
}

func classifyWindowsAppSafety(pkgName string) (string, string) {
	lower := strings.ToLower(strings.TrimSpace(pkgName))

	for _, prot := range []string{
		"microsoft.windowsstore",
		"microsoft.sechealthui",
		"microsoft.desktopappinstaller",
		"microsoft.aad.brokerplugin",
		"microsoft.windows.shellexperiencehost",
		"microsoft.windows.startmenuexperiencehost",
		"microsoft.accountsControl",
		"microsoft.lockapp",
	} {
		if strings.EqualFold(lower, prot) {
			return "protected", "Core Windows Store or shell system component — locked to keep Windows intact"
		}
	}

	for _, caut := range []string{
		"microsoft.windowsterminal",
		"microsoft.windows.photos",
		"microsoft.windowscalculator",
		"microsoft.windowsnotepad",
		"microsoft.paint",
		"microsoft.screensketch",
		"microsoft.windowscamera",
		"microsoft.windowssoundrecorder",
		"microsoft.mspaint",
	} {
		if strings.EqualFold(lower, caut) {
			return "caution", "Built-in Windows productivity app — can be reinstalled from Microsoft Store later"
		}
	}

	return "safe", "Optional Microsoft Store or bundled application"
}

func removeWindowsApp(ctx context.Context, packageFullName string) error {
	pkg := strings.TrimSpace(packageFullName)
	if pkg == "" || !validAppxFullNameRegexp.MatchString(pkg) {
		return fmt.Errorf("invalid appx package identifier")
	}

	pkgName := pkg
	if idx := strings.Index(pkg, "_"); idx > 0 {
		pkgName = pkg[:idx]
	}
	if safety, _ := classifyWindowsAppSafety(pkgName); safety == "protected" {
		return fmt.Errorf("%s is a protected Windows system package and cannot be removed", pkgName)
	}

	psExe := systemExePath(`System32\WindowsPowerShell\v1.0\powershell.exe`, "powershell.exe")
	psCmd := fmt.Sprintf(`Remove-AppxPackage -Package '%s'`, pkg)
	cmd := hiddenCmd(ctx, psExe, "-NoProfile", "-NonInteractive", "-WindowStyle", "Hidden", "-Command", psCmd)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("Remove-AppxPackage failed: %s", strings.TrimSpace(string(out)))
	}
	return nil
}

func removeWindowsAppsWithProgress(
	ctx context.Context,
	apps []WindowsApp,
	onProgress func(JunkProgressEvent),
) (CleanResult, error) {
	return removeWindowsAppsWithRunner(ctx, apps, onProgress, removeWindowsApp)
}

func removeWindowsAppsWithRunner(
	ctx context.Context,
	apps []WindowsApp,
	onProgress func(JunkProgressEvent),
	runner func(context.Context, string) error,
) (CleanResult, error) {
	result := CleanResult{Errors: make([]string, 0)}
	if len(apps) == 0 {
		return result, nil
	}

	seen := make(map[string]struct{}, len(apps))
	targets := make([]WindowsApp, 0, len(apps))
	for _, app := range apps {
		full := strings.TrimSpace(app.PackageFullName)
		key := strings.ToLower(full)
		if key == "" {
			key = strings.ToLower(strings.TrimSpace(app.ID))
		}
		if key == "" {
			continue
		}
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		targets = append(targets, app)
	}
	total := len(targets)
	if total == 0 {
		return result, nil
	}

	emit := func(ev JunkProgressEvent) {
		if onProgress != nil {
			ev.Operation = "windowsAppsBatch"
			onProgress(ev)
		}
	}

	for idx, app := range targets {
		if ctx.Err() != nil {
			result.Cancelled = true
			emit(JunkProgressEvent{
				Stage:          "cancelled",
				CategoryID:     app.ID,
				CategoryName:   app.Name,
				Index:          idx,
				Total:          total,
				CompletedCount: idx,
				RemovedCount:   result.RemovedCount,
				SkippedCount:   result.SkippedCount,
				FailedCount:    result.FailedCount,
				FreedBytes:     result.FreedBytes,
			})
			break
		}

		displayName := strings.TrimSpace(app.Name)
		if displayName == "" {
			displayName = app.PackageFullName
		}
		emit(JunkProgressEvent{
			Stage:          "cleaning",
			CategoryID:     app.ID,
			CategoryName:   displayName,
			Index:          idx,
			Total:          total,
			CompletedCount: idx,
			RemovedCount:   result.RemovedCount,
			SkippedCount:   result.SkippedCount,
			FailedCount:    result.FailedCount,
			FreedBytes:     result.FreedBytes,
		})

		pkg := strings.TrimSpace(app.PackageFullName)
		pkgName := strings.TrimSpace(app.PackageName)
		if pkgName == "" && pkg != "" {
			if under := strings.Index(pkg, "_"); under > 0 {
				pkgName = pkg[:under]
			}
		}

		var catRemoved, catSkipped, catFailed int
		var catFreed int64
		if pkg == "" || !validAppxFullNameRegexp.MatchString(pkg) {
			catSkipped = 1
			result.SkippedCount++
			result.Errors = append(result.Errors, fmt.Sprintf("%s: invalid appx package identifier", displayName))
		} else if safety, _ := classifyWindowsAppSafety(pkgName); safety == "protected" {
			catSkipped = 1
			result.SkippedCount++
			result.Errors = append(result.Errors, fmt.Sprintf("%s: protected Windows package skipped", displayName))
		} else if err := runner(ctx, pkg); err != nil {
			catFailed = 1
			result.FailedCount++
			result.Errors = append(result.Errors, fmt.Sprintf("%s: %v", displayName, err))
		} else {
			catRemoved = 1
			result.RemovedCount++
			if app.SizeBytes > 0 {
				catFreed = app.SizeBytes
				result.FreedBytes += catFreed
			}
			result.RemovedItems = append(result.RemovedItems, HistoryRemovedItem{
				Kind:      "package",
				Path:      pkg,
				Label:     displayName,
				SizeBytes: catFreed,
			})
		}

		emit(JunkProgressEvent{
			Stage:              "category_done",
			CategoryID:         app.ID,
			CategoryName:       displayName,
			Index:              idx,
			Total:              total,
			CompletedCount:     idx + 1,
			RemovedCount:       result.RemovedCount,
			SkippedCount:       result.SkippedCount,
			FailedCount:        result.FailedCount,
			FreedBytes:         result.FreedBytes,
			CategoryRemoved:    catRemoved,
			CategorySkipped:    catSkipped,
			CategoryFailed:     catFailed,
			CategoryFreedBytes: catFreed,
		})
	}

	if !result.Cancelled {
		emit(JunkProgressEvent{
			Stage:          "done",
			Total:          total,
			CompletedCount: total,
			RemovedCount:   result.RemovedCount,
			SkippedCount:   result.SkippedCount,
			FailedCount:    result.FailedCount,
			FreedBytes:     result.FreedBytes,
		})
	}
	return result, nil
}

func isValidPackageFamilySegment(fam string) bool {
	trimmed := strings.TrimSpace(fam)
	if !isSafeSinglePathSegment(trimmed) || strings.Contains(trimmed, "..") || hasUnsafePathChars(trimmed) {
		return false
	}
	return strings.Contains(trimmed, "_")
}

func derivePackageFamilyName(packageFullName, packageName, explicitFamilyName string) string {
	if trimmed := strings.TrimSpace(explicitFamilyName); trimmed != "" {
		if isValidPackageFamilySegment(trimmed) {
			return trimmed
		}
		return ""
	}
	full := strings.TrimSpace(packageFullName)
	if full == "" || !validAppxFullNameRegexp.MatchString(full) {
		return ""
	}
	firstUnderscore := strings.Index(full, "_")
	lastUnderscore := strings.LastIndex(full, "_")
	if firstUnderscore > 0 && lastUnderscore > firstUnderscore && lastUnderscore+1 < len(full) {
		pkgPrefix := strings.TrimSpace(packageName)
		if pkgPrefix == "" {
			pkgPrefix = full[:firstUnderscore]
		}
		pubID := full[lastUnderscore+1:]
		if pubID != "" {
			candidate := pkgPrefix + "_" + pubID
			if isValidPackageFamilySegment(candidate) {
				return candidate
			}
		}
	}
	return ""
}

func scanWindowsAppLeftovers(ctx context.Context, app WindowsApp, settings AppSettings) ([]LeftoverItem, error) {
	return scanBatchWindowsAppLeftovers(ctx, []WindowsApp{app}, settings)
}

func scanBatchWindowsAppLeftovers(ctx context.Context, apps []WindowsApp, settings AppSettings) ([]LeftoverItem, error) {
	return scanBatchWindowsAppLeftoversWithLocalAppData(ctx, apps, os.Getenv("LOCALAPPDATA"), settings, true)
}

func scanBatchWindowsAppLeftoversWithLocalAppData(
	ctx context.Context,
	apps []WindowsApp,
	localAppData string,
	settings AppSettings,
	includeRegistry bool,
) ([]LeftoverItem, error) {
	var secondaryProfiles []windowsUserProfile
	if settings.ScanAllUserAccounts && includeRegistry {
		secondaryProfiles = discoverSecondaryUserProfiles()
	}
	return scanBatchWindowsAppLeftoversWithProfiles(ctx, apps, localAppData, secondaryProfiles, settings, includeRegistry)
}

func scanBatchWindowsAppLeftoversWithProfiles(
	ctx context.Context,
	apps []WindowsApp,
	localAppData string,
	secondaryProfiles []windowsUserProfile,
	settings AppSettings,
	includeRegistry bool,
) ([]LeftoverItem, error) {
	if len(apps) == 0 {
		return []LeftoverItem{}, nil
	}

	families := make([]string, 0, len(apps))
	seenFamilies := make(map[string]struct{}, len(apps))
	appModelTargets := make(map[string]struct{}, len(apps)*2)

	for _, app := range apps {
		pkgName := strings.TrimSpace(app.PackageName)
		fullName := strings.TrimSpace(app.PackageFullName)
		if pkgName == "" && fullName != "" {
			if idx := strings.Index(fullName, "_"); idx > 0 {
				pkgName = fullName[:idx]
			}
		}
		if safety, _ := classifyWindowsAppSafety(pkgName); safety == "protected" {
			continue
		}
		familyName := derivePackageFamilyName(fullName, pkgName, app.PackageFamilyName)
		if familyName != "" {
			if famPrefix, _, ok := strings.Cut(familyName, "_"); ok {
				if safety, _ := classifyWindowsAppSafety(famPrefix); safety == "protected" {
					continue
				}
			}
		}
		if familyName == "" && !validAppxFullNameRegexp.MatchString(fullName) {
			continue
		}
		if familyName != "" {
			lowerFam := strings.ToLower(familyName)
			appModelTargets[lowerFam] = struct{}{}
			if _, ok := seenFamilies[lowerFam]; !ok {
				seenFamilies[lowerFam] = struct{}{}
				families = append(families, familyName)
			}
		}
		if fullName != "" {
			appModelTargets[strings.ToLower(fullName)] = struct{}{}
		}
	}

	if len(appModelTargets) == 0 {
		return []LeftoverItem{}, nil
	}

	items := make([]LeftoverItem, 0, len(families)*2)
	addItem := func(item LeftoverItem) {
		if strings.TrimSpace(item.Path) == "" {
			return
		}
		if (item.Kind == LeftoverFile || item.Kind == LeftoverFolder || item.Kind == LeftoverShortcut) && isProtectedPath(item.Path) {
			return
		}
		if (item.Kind == LeftoverRegistry || item.Kind == LeftoverRegistryValue) && isProtectedRegistryKey(item.Path) {
			return
		}
		if isLeftoverExcluded(item, settings) {
			return
		}
		items = append(items, item)
	}

	for _, familyName := range families {
		if ctx != nil && ctx.Err() != nil {
			break
		}
		scanUWPLeftoverFolders(localAppData, familyName, addItem)
	}
	if includeRegistry && (ctx == nil || ctx.Err() == nil) {
		scanUWPAppModelRegistryBatch(ctx, appModelTargets, addItem)
	}

	if settings.ScanAllUserAccounts && len(secondaryProfiles) > 0 {
		const appModelSub = `Software\Classes\Local Settings\Software\Microsoft\Windows\CurrentVersion\AppModel`
		for _, prof := range secondaryProfiles {
			if ctx != nil && ctx.Err() != nil {
				break
			}
			userAdd := withAccountTag(prof.Username, addItem)
			userLocal := filepath.Join(prof.ProfileDir, "AppData", "Local")
			for _, familyName := range families {
				if ctx != nil && ctx.Err() != nil {
					break
				}
				scanUWPLeftoverFolders(userLocal, familyName, userAdd)
			}
			if includeRegistry && prof.HiveLoaded && (ctx == nil || ctx.Err() == nil) {
				if rootKey, err := registry.OpenKey(registry.USERS, prof.SID+`\`+appModelSub, registry.ENUMERATE_SUB_KEYS); err == nil {
					scanUWPAppModelTreeBatch(ctx, rootKey, `HKU\`+prof.SID+`\`+appModelSub, 0, appModelTargets, userAdd)
					_ = rootKey.Close()
				}
			}
		}
	}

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
	return deduped, nil
}

func scanUWPLeftoverFolders(localAppData, familyName string, addItem func(LeftoverItem)) {
	trimmedLocal := strings.TrimSpace(localAppData)
	trimmedFamily := strings.TrimSpace(familyName)
	if trimmedLocal == "" || !isValidPackageFamilySegment(trimmedFamily) {
		return
	}
	packagesRoot := filepath.Join(filepath.Clean(trimmedLocal), "Packages")
	pkgDir := filepath.Join(packagesRoot, trimmedFamily)
	if !isStrictSubpath(packagesRoot, pkgDir) || isProtectedPath(pkgDir) || isPathReparsePoint(pkgDir) || hasReparseAncestor(pkgDir) || !dirExists(pkgDir) {
		return
	}
	addItem(LeftoverItem{
		Kind:   LeftoverFolder,
		Path:   pkgDir,
		Risk:   RiskSafe,
		Reason: `Remaining UWP package AppData folder (%LOCALAPPDATA%\Packages)`,
	})
}

func scanUWPAppModelRegistryBatch(ctx context.Context, targets map[string]struct{}, addItem func(LeftoverItem)) {
	const appModelRoot = `Software\Classes\Local Settings\Software\Microsoft\Windows\CurrentVersion\AppModel`
	rootKey, err := registry.OpenKey(registry.CURRENT_USER, appModelRoot, registry.ENUMERATE_SUB_KEYS)
	if err != nil {
		return
	}
	defer rootKey.Close()

	scanUWPAppModelTreeBatch(ctx, rootKey, `HKCU\`+appModelRoot, 0, targets, addItem)
}

func scanUWPAppModelTreeBatch(
	ctx context.Context,
	key registry.Key,
	fullRegPath string,
	depth int,
	targets map[string]struct{},
	addItem func(LeftoverItem),
) {
	if depth > 3 || ctx.Err() != nil {
		return
	}
	subs, err := key.ReadSubKeyNames(0)
	if err != nil {
		return
	}
	for _, sub := range subs {
		if ctx.Err() != nil {
			return
		}
		if depth == 0 && strings.EqualFold(sub, "Mappings") {
			continue
		}
		lowerSub := strings.ToLower(strings.TrimSpace(sub))
		isAppModelContainer := depth <= 1 && (lowerSub == "mappings" || lowerSub == "systemappdata" || lowerSub == "repository" || lowerSub == "packages" || lowerSub == "families")
		childPath := fullRegPath + `\` + sub
		if !isAppModelContainer {
			if _, hit := targets[lowerSub]; hit {
				addItem(LeftoverItem{
					Kind:   LeftoverRegistry,
					Path:   childPath,
					Risk:   classifyUWPAppModelRisk(childPath),
					Reason: "Remaining Windows Store AppModel registry state",
				})
				continue
			}
		}
		if depth < 3 {
			if childKey, openErr := registry.OpenKey(key, sub, registry.ENUMERATE_SUB_KEYS); openErr == nil {
				scanUWPAppModelTreeBatch(ctx, childKey, childPath, depth+1, targets, addItem)
				_ = childKey.Close()
			}
		}
	}
}

func matchesUWPAppModelSubkey(subName, familyName, fullName string) bool {
	trimmed := strings.TrimSpace(subName)
	if trimmed == "" {
		return false
	}
	if fam := strings.TrimSpace(familyName); fam != "" && strings.EqualFold(trimmed, fam) {
		return true
	}
	if full := strings.TrimSpace(fullName); full != "" && strings.EqualFold(trimmed, full) {
		return true
	}
	return false
}

func classifyUWPAppModelRisk(regPath string) RiskLevel {
	lower := strings.ToLower(regPath)
	if strings.Contains(lower, `\appmodel\systemappdata\`) ||
		strings.Contains(lower, `\appmodel\repository\packages\`) ||
		strings.Contains(lower, `\appmodel\repository\families\`) {
		return RiskSafe
	}
	return RiskReview
}

func resolveManifestDisplayAndPublisher(manifest appxManifestXML, fullName, pkgName string) (string, string) {
	displayName := resolveAppxIndirectString(fullName, pkgName, manifest.Properties.DisplayName)
	if displayName == "" {
		for _, appEl := range manifest.Applications.Application {
			if candidate := resolveAppxIndirectString(fullName, pkgName, appEl.VisualElements.DisplayName); candidate != "" {
				displayName = candidate
				break
			}
		}
	}
	publisher := resolveAppxIndirectString(fullName, pkgName, manifest.Properties.PublisherDisplayName)
	return displayName, publisher
}

func resolveAppxIndirectString(packageFullName, packageName, raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	if !strings.HasPrefix(strings.ToLower(trimmed), "ms-resource:") {
		return trimmed
	}

	full := strings.TrimSpace(packageFullName)
	if full == "" {
		return ""
	}
	pkg := strings.TrimSpace(packageName)
	if pkg == "" {
		if idx := strings.Index(full, "_"); idx > 0 {
			pkg = full[:idx]
		}
	}

	rest := strings.TrimSpace(trimmed[len("ms-resource:"):])
	var candidates []string
	if strings.HasPrefix(rest, "//") {
		candidates = []string{
			fmt.Sprintf("@{%s?ms-resource:%s}", full, rest),
		}
	} else {
		cleanRest := strings.TrimLeft(rest, "/")
		if cleanRest != "" && pkg != "" {
			if !strings.Contains(cleanRest, "/") {
				candidates = append(candidates,
					fmt.Sprintf("@{%s?ms-resource://%s/Resources/%s}", full, pkg, cleanRest),
					fmt.Sprintf("@{%s?ms-resource://%s/resources/%s}", full, pkg, cleanRest),
					fmt.Sprintf("@{%s?ms-resource://%s/%s}", full, pkg, cleanRest),
				)
			} else {
				candidates = append(candidates,
					fmt.Sprintf("@{%s?ms-resource://%s/%s}", full, pkg, cleanRest),
					fmt.Sprintf("@{%s?ms-resource://%s/Resources/%s}", full, pkg, cleanRest),
				)
			}
		}
		candidates = append(candidates, fmt.Sprintf("@{%s?%s}", full, trimmed))
	}

	for _, ref := range candidates {
		if resolved := loadSHIndirectString(ref); resolved != "" {
			lowerResolved := strings.ToLower(resolved)
			if !strings.HasPrefix(lowerResolved, "ms-resource:") && !strings.HasPrefix(resolved, "@{") {
				return resolved
			}
		}
	}
	return ""
}

func loadSHIndirectString(source string) string {
	if procSHLoadIndirectStr.Find() != nil {
		return ""
	}
	srcPtr, err := syscall.UTF16PtrFromString(source)
	if err != nil {
		return ""
	}
	buf := make([]uint16, 512)
	hr, _, _ := procSHLoadIndirectStr.Call(
		uintptr(unsafe.Pointer(srcPtr)),
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(len(buf)),
		0,
	)
	if int32(hr) != 0 {
		return ""
	}
	return strings.TrimSpace(syscall.UTF16ToString(buf))
}

func queryProcessPackageIdentity(pid uint32) (fullName, familyName string) {
	if pid == 0 {
		return "", ""
	}
	hProc, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return "", ""
	}
	defer windows.CloseHandle(hProc)

	fullName = queryProcessPackageString(hProc, procGetPackageFullName)
	familyName = queryProcessPackageString(hProc, procGetPackageFamName)
	if familyName == "" && fullName != "" {
		familyName = derivePackageFamilyName(fullName, "", "")
	}
	return fullName, familyName
}

func queryProcessPackageString(hProc windows.Handle, proc *windows.LazyProc) string {
	if proc.Find() != nil {
		return ""
	}
	bufLen := uint32(256)
	buf := make([]uint16, bufLen)
	ret, _, _ := proc.Call(uintptr(hProc), uintptr(unsafe.Pointer(&bufLen)), uintptr(unsafe.Pointer(&buf[0])))
	if ret == 122 && bufLen > 0 && bufLen <= 1024 { // ERROR_INSUFFICIENT_BUFFER
		buf = make([]uint16, bufLen)
		ret, _, _ = proc.Call(uintptr(hProc), uintptr(unsafe.Pointer(&bufLen)), uintptr(unsafe.Pointer(&buf[0])))
	}
	if ret != 0 || bufLen == 0 {
		return ""
	}
	if int(bufLen) > len(buf) {
		bufLen = uint32(len(buf))
	}
	return strings.TrimSpace(syscall.UTF16ToString(buf[:bufLen]))
}

func extractWindowsAppsPackageFullName(rawPath string) (fullName, pkgRoot string) {
	trimmed := strings.TrimSpace(strings.Trim(rawPath, `"`))
	if trimmed == "" {
		return "", ""
	}
	cleaned := filepath.Clean(trimmed)
	lower := strings.ToLower(cleaned)
	const marker = `\windowsapps\`
	idx := strings.Index(lower, marker)
	if idx < 0 {
		return "", ""
	}
	afterIdx := idx + len(marker)
	if afterIdx >= len(cleaned) {
		return "", ""
	}
	rest := cleaned[afterIdx:]
	seg := rest
	if sep := strings.IndexRune(rest, filepath.Separator); sep >= 0 {
		seg = rest[:sep]
	}
	seg = strings.TrimSpace(seg)
	if seg == "" || !strings.Contains(seg, "_") || !validAppxFullNameRegexp.MatchString(seg) {
		return "", ""
	}
	return seg, cleaned[:afterIdx+len(seg)]
}

func findAppxManifestRoot(rawPath string) string {
	cleaned := filepath.Clean(strings.TrimSpace(rawPath))
	if cleaned == "" || cleaned == "." {
		return ""
	}
	cur := cleaned
	if !dirExists(cur) {
		cur = filepath.Dir(cur)
	}
	for i := 0; i < 4 && cur != "" && cur != "."; i++ {
		if fileExists(filepath.Join(cur, "AppxManifest.xml")) {
			return cur
		}
		if strings.EqualFold(filepath.Base(cur), "WindowsApps") {
			break
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		cur = parent
	}
	return ""
}

func parsePackageVersionFromFullName(fullName string) string {
	parts := strings.Split(strings.TrimSpace(fullName), "_")
	if len(parts) >= 3 && versionRegexp.MatchString(parts[1]) {
		return parts[1]
	}
	return ""
}

func buildWindowsAppFromPackageDir(ctx context.Context, fullName, familyName, pkgRoot string, computeSize bool) (WindowsApp, bool) {
	full := strings.TrimSpace(fullName)
	root := strings.TrimSpace(pkgRoot)
	if full == "" && root != "" {
		full, _ = extractWindowsAppsPackageFullName(root)
	}
	if full == "" {
		return WindowsApp{}, false
	}

	pkgName := full
	if idx := strings.Index(full, "_"); idx > 0 {
		pkgName = full[:idx]
	}
	fam := derivePackageFamilyName(full, pkgName, familyName)
	safety, reason := classifyWindowsAppSafety(pkgName)
	app := WindowsApp{
		ID:                full,
		Name:              cleanUWPDisplayName(pkgName),
		PackageName:       pkgName,
		PackageFamilyName: fam,
		PackageFullName:   full,
		Version:           parsePackageVersionFromFullName(full),
		InstallLocation:   root,
		Safety:            safety,
		SafetyReason:      reason,
	}

	if root != "" && dirExists(root) {
		if manifest, ok := readAppxManifest(root); ok {
			dn, pub := resolveManifestDisplayAndPublisher(manifest, full, pkgName)
			if dn != "" {
				app.Name = dn
			}
			if pub != "" {
				app.Publisher = pub
			}
			if logo := strings.TrimSpace(manifest.Properties.Logo); logo != "" {
				app.IconDataURI = resolveAppxLogoDataURI(root, logo)
			}
		}
		if computeSize && !isProtectedPath(root) {
			app.SizeBytes = computeDirSize(ctx, root, 15000)
		}
	}

	return app, true
}

func findPackageFullNameByFamily(familyName string) string {
	trimmed := strings.TrimSpace(familyName)
	if trimmed == "" || procGetPackagesByFam.Find() != nil {
		return ""
	}
	famPtr, err := syscall.UTF16PtrFromString(trimmed)
	if err != nil {
		return ""
	}

	var count, bufLen uint32
	ret, _, _ := procGetPackagesByFam.Call(
		uintptr(unsafe.Pointer(famPtr)),
		uintptr(unsafe.Pointer(&count)),
		0,
		uintptr(unsafe.Pointer(&bufLen)),
		0,
	)
	if ret != 122 || count == 0 || bufLen == 0 || count > 64 || bufLen > 16384 {
		return ""
	}

	namePtrs := make([]uintptr, count)
	buf := make([]uint16, bufLen)
	ret, _, _ = procGetPackagesByFam.Call(
		uintptr(unsafe.Pointer(famPtr)),
		uintptr(unsafe.Pointer(&count)),
		uintptr(unsafe.Pointer(&namePtrs[0])),
		uintptr(unsafe.Pointer(&bufLen)),
		uintptr(unsafe.Pointer(&buf[0])),
	)
	if ret != 0 || count == 0 || namePtrs[0] == 0 {
		return ""
	}
	return strings.TrimSpace(syscall.UTF16ToString(buf))
}

func findPackagePathByFullName(fullName string) string {
	trimmed := strings.TrimSpace(fullName)
	if trimmed == "" || procGetPkgPathByFull.Find() != nil {
		return ""
	}
	fullPtr, err := syscall.UTF16PtrFromString(trimmed)
	if err != nil {
		return ""
	}

	bufLen := uint32(512)
	buf := make([]uint16, bufLen)
	ret, _, _ := procGetPkgPathByFull.Call(
		uintptr(unsafe.Pointer(fullPtr)),
		uintptr(unsafe.Pointer(&bufLen)),
		uintptr(unsafe.Pointer(&buf[0])),
	)
	if ret == 122 && bufLen > 0 && bufLen <= 4096 {
		buf = make([]uint16, bufLen)
		ret, _, _ = procGetPkgPathByFull.Call(
			uintptr(unsafe.Pointer(fullPtr)),
			uintptr(unsafe.Pointer(&bufLen)),
			uintptr(unsafe.Pointer(&buf[0])),
		)
	}
	if ret != 0 || bufLen == 0 {
		return ""
	}
	if int(bufLen) > len(buf) {
		bufLen = uint32(len(buf))
	}
	return strings.TrimSpace(syscall.UTF16ToString(buf[:bufLen]))
}

func isAUMIDByte(b byte) bool {
	return (b >= 'a' && b <= 'z') ||
		(b >= 'A' && b <= 'Z') ||
		(b >= '0' && b <= '9') ||
		b == '.' || b == '_' || b == '!' || b == '-'
}

func scanAUMIDUTF16Runs(data []byte) string {
	var run []uint16
	flush := func() string {
		if len(run) >= 16 {
			s := string(utf16.Decode(run))
			if match := uwpAUMIDRegexp.FindString(s); match != "" {
				return match
			}
		}
		run = run[:0]
		return ""
	}

	for i := 0; i+1 < len(data); i += 2 {
		v := binary.LittleEndian.Uint16(data[i : i+2])
		if v <= 0x7F && isAUMIDByte(byte(v)) {
			run = append(run, v)
		} else if match := flush(); match != "" {
			return match
		}
	}
	return flush()
}

func scanAUMIDASCIIRuns(data []byte) string {
	var run []byte
	flush := func() string {
		if len(run) >= 16 {
			if match := uwpAUMIDRegexp.FindString(string(run)); match != "" {
				return match
			}
		}
		run = run[:0]
		return ""
	}

	for _, b := range data {
		if isAUMIDByte(b) {
			run = append(run, b)
		} else if match := flush(); match != "" {
			return match
		}
	}
	return flush()
}

func parseLnkUWPAppUserModelID(data []byte) (aumid, familyName string) {
	if len(data) < lnkHeaderSize || binary.LittleEndian.Uint32(data[0:4]) != lnkHeaderSize {
		return "", ""
	}
	for _, offset := range []int{0, 1} {
		if offset < len(data) {
			if match := scanAUMIDUTF16Runs(data[offset:]); match != "" {
				if bang := strings.IndexByte(match, '!'); bang > 0 {
					return match, match[:bang]
				}
			}
		}
	}
	if match := scanAUMIDASCIIRuns(data); match != "" {
		if bang := strings.IndexByte(match, '!'); bang > 0 {
			return match, match[:bang]
		}
	}
	return "", ""
}

func extractUWPFamilyFromLnk(lnkPath string) string {
	cleaned := filepath.Clean(strings.TrimSpace(strings.Trim(lnkPath, `"`)))
	if cleaned == "" || !strings.EqualFold(filepath.Ext(cleaned), ".lnk") {
		return ""
	}
	info, err := os.Stat(cleaned)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 256*1024 {
		return ""
	}
	data, err := os.ReadFile(cleaned)
	if err != nil {
		return ""
	}
	if local := parseLnkLocalBasePath(data); local != "" && (fileExists(local) || dirExists(local)) {
		if full, _ := extractWindowsAppsPackageFullName(local); full == "" {
			return ""
		}
	}
	_, familyName := parseLnkUWPAppUserModelID(data)
	return familyName
}

func resolveUWPQuickMeta(exePath string, pid uint32) (name, publisher, iconURI string, isUWP bool) {
	fullName, pkgRoot := extractWindowsAppsPackageFullName(exePath)
	var familyName string
	if fullName == "" && pid > 0 {
		fullName, familyName = queryProcessPackageIdentity(pid)
	}
	if fullName == "" && familyName == "" && strings.EqualFold(filepath.Ext(strings.TrimSpace(exePath)), ".lnk") {
		familyName = extractUWPFamilyFromLnk(exePath)
	}
	if fullName == "" && familyName != "" {
		fullName = findPackageFullNameByFamily(familyName)
	}
	if fullName == "" {
		return "", "", "", false
	}
	if pkgRoot == "" {
		pkgRoot = findPackagePathByFullName(fullName)
	}
	if pkgRoot == "" {
		pkgRoot = findAppxManifestRoot(exePath)
	}
	app, ok := buildWindowsAppFromPackageDir(context.Background(), fullName, familyName, pkgRoot, false)
	if !ok {
		return "", "", "", false
	}
	return app.Name, app.Publisher, app.IconDataURI, true
}

func resolveUWPTargetPackage(ctx context.Context, exePath, installFolder, shortcutPath string, pid uint32) (*WindowsApp, bool) {
	fullName, familyName := queryProcessPackageIdentity(pid)
	pathFull, pkgRoot := extractWindowsAppsPackageFullName(exePath)
	if pathFull == "" {
		pathFull, pkgRoot = extractWindowsAppsPackageFullName(installFolder)
	}
	if fullName == "" {
		fullName = pathFull
	}
	if familyName == "" {
		if shortcutPath != "" {
			familyName = extractUWPFamilyFromLnk(shortcutPath)
		}
		if familyName == "" {
			familyName = extractUWPFamilyFromLnk(exePath)
		}
	}
	if fullName == "" && familyName != "" {
		fullName = findPackageFullNameByFamily(familyName)
	}
	if familyName == "" && fullName != "" {
		familyName = derivePackageFamilyName(fullName, "", "")
	}
	if fullName == "" && familyName == "" {
		return nil, false
	}
	if pkgRoot == "" && fullName != "" {
		pkgRoot = findPackagePathByFullName(fullName)
	}
	if pkgRoot == "" {
		pkgRoot = findAppxManifestRoot(exePath)
	}

	if pkgRoot != "" && dirExists(pkgRoot) {
		if app, ok := buildWindowsAppFromPackageDir(ctx, fullName, familyName, pkgRoot, true); ok {
			return &app, true
		}
	}

	if apps, err := listWindowsApps(ctx); err == nil {
		normFolder := normalizeWinPath(pkgRoot)
		if normFolder == "" {
			normFolder = normalizeWinPath(installFolder)
		}
		for i := range apps {
			candidate := &apps[i]
			if fullName != "" && strings.EqualFold(candidate.PackageFullName, fullName) {
				copyApp := *candidate
				return &copyApp, true
			}
			if familyName != "" && strings.EqualFold(candidate.PackageFamilyName, familyName) {
				copyApp := *candidate
				return &copyApp, true
			}
			candLoc := normalizeWinPath(candidate.InstallLocation)
			if candLoc != "" && normFolder != "" && (normFolder == candLoc || strings.HasPrefix(normFolder, candLoc+`\`)) {
				copyApp := *candidate
				return &copyApp, true
			}
		}
	}

	if app, ok := buildWindowsAppFromPackageDir(ctx, fullName, familyName, pkgRoot, false); ok {
		return &app, true
	}
	return nil, false
}
