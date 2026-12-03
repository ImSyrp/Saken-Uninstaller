//go:build windows

package system

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

type browserEngine string

const (
	engineChromium browserEngine = "chromium"
	engineGecko    browserEngine = "gecko"
)

type browserDef struct {
	id            string
	name          string
	engine        browserEngine
	exeName       string
	userDataDir   string
	cacheDataDir  string
	singleProfile bool
	knownExePaths []string
	installedFn   func() bool
}

func hostBrowserCatalog() []browserDef {
	localApp := strings.TrimSpace(os.Getenv("LOCALAPPDATA"))
	roamingApp := strings.TrimSpace(os.Getenv("APPDATA"))
	progFiles := strings.TrimSpace(os.Getenv("ProgramFiles"))
	progFiles86 := strings.TrimSpace(os.Getenv("ProgramFiles(x86)"))
	homeDir, _ := os.UserHomeDir()
	scoopExe := func(appName, exe string) string {
		if strings.TrimSpace(homeDir) == "" {
			return ""
		}
		return filepath.Join(homeDir, "scoop", "apps", appName, "current", exe)
	}

	return []browserDef{
		{
			id:          "chrome",
			name:        "Google Chrome",
			engine:      engineChromium,
			exeName:     "chrome.exe",
			userDataDir: filepath.Join(localApp, "Google", "Chrome", "User Data"),
			knownExePaths: []string{
				filepath.Join(progFiles, "Google", "Chrome", "Application", "chrome.exe"),
				filepath.Join(progFiles86, "Google", "Chrome", "Application", "chrome.exe"),
				filepath.Join(localApp, "Google", "Chrome", "Application", "chrome.exe"),
				scoopExe("googlechrome", "chrome.exe"),
			},
		},
		{
			id:          "edge",
			name:        "Microsoft Edge",
			engine:      engineChromium,
			exeName:     "msedge.exe",
			userDataDir: filepath.Join(localApp, "Microsoft", "Edge", "User Data"),
			knownExePaths: []string{
				filepath.Join(progFiles86, "Microsoft", "Edge", "Application", "msedge.exe"),
				filepath.Join(progFiles, "Microsoft", "Edge", "Application", "msedge.exe"),
			},
		},
		{
			id:          "brave",
			name:        "Brave Browser",
			engine:      engineChromium,
			exeName:     "brave.exe",
			userDataDir: filepath.Join(localApp, "BraveSoftware", "Brave-Browser", "User Data"),
			knownExePaths: []string{
				filepath.Join(progFiles, "BraveSoftware", "Brave-Browser", "Application", "brave.exe"),
				filepath.Join(progFiles86, "BraveSoftware", "Brave-Browser", "Application", "brave.exe"),
				filepath.Join(localApp, "BraveSoftware", "Brave-Browser", "Application", "brave.exe"),
				filepath.Join(localApp, "Programs", "BraveSoftware", "Brave-Browser", "Application", "brave.exe"),
				scoopExe("brave", "brave.exe"),
			},
		},
		{
			id:            "opera",
			name:          "Opera",
			engine:        engineChromium,
			exeName:       "opera.exe",
			userDataDir:   filepath.Join(roamingApp, "Opera Software", "Opera Stable"),
			cacheDataDir:  filepath.Join(localApp, "Opera Software", "Opera Stable"),
			singleProfile: true,
			knownExePaths: []string{
				filepath.Join(localApp, "Programs", "Opera", "opera.exe"),
				filepath.Join(progFiles, "Opera", "opera.exe"),
			},
		},
		{
			id:            "operagx",
			name:          "Opera GX",
			engine:        engineChromium,
			exeName:       "opera.exe",
			userDataDir:   filepath.Join(roamingApp, "Opera Software", "Opera GX Stable"),
			cacheDataDir:  filepath.Join(localApp, "Opera Software", "Opera GX Stable"),
			singleProfile: true,
			knownExePaths: []string{
				filepath.Join(localApp, "Programs", "Opera GX", "opera.exe"),
				filepath.Join(progFiles, "Opera GX", "opera.exe"),
			},
		},
		{
			id:          "vivaldi",
			name:        "Vivaldi",
			engine:      engineChromium,
			exeName:     "vivaldi.exe",
			userDataDir: filepath.Join(localApp, "Vivaldi", "User Data"),
			knownExePaths: []string{
				filepath.Join(localApp, "Vivaldi", "Application", "vivaldi.exe"),
				filepath.Join(localApp, "Programs", "Vivaldi", "Application", "vivaldi.exe"),
				filepath.Join(progFiles, "Vivaldi", "Application", "vivaldi.exe"),
				scoopExe("vivaldi", "vivaldi.exe"),
			},
		},
		{
			id:           "firefox",
			name:         "Mozilla Firefox",
			engine:       engineGecko,
			exeName:      "firefox.exe",
			userDataDir:  filepath.Join(roamingApp, "Mozilla", "Firefox", "Profiles"),
			cacheDataDir: filepath.Join(localApp, "Mozilla", "Firefox", "Profiles"),
			knownExePaths: []string{
				filepath.Join(progFiles, "Mozilla Firefox", "firefox.exe"),
				filepath.Join(progFiles86, "Mozilla Firefox", "firefox.exe"),
				filepath.Join(localApp, "Mozilla Firefox", "firefox.exe"),
				scoopExe("firefox", "firefox.exe"),
			},
		},
		{
			id:           "librewolf",
			name:         "LibreWolf",
			engine:       engineGecko,
			exeName:      "librewolf.exe",
			userDataDir:  filepath.Join(roamingApp, "LibreWolf", "Profiles"),
			cacheDataDir: filepath.Join(localApp, "LibreWolf", "Profiles"),
			knownExePaths: []string{
				filepath.Join(progFiles, "LibreWolf", "librewolf.exe"),
				filepath.Join(progFiles86, "LibreWolf", "librewolf.exe"),
				filepath.Join(localApp, "LibreWolf", "librewolf.exe"),
				filepath.Join(localApp, "Programs", "LibreWolf", "librewolf.exe"),
				scoopExe("librewolf", "librewolf.exe"),
			},
		},
	}
}

func buildSmartBrowserJunkSpecs() []junkSpec {
	return detectBrowserJunkSpecsWithRunning(hostBrowserCatalog(), runningProcessNames())
}

func detectBrowserJunkSpecs(browsers []browserDef) []junkSpec {
	return detectBrowserJunkSpecsWithRunning(browsers, nil)
}

func collectBrowserArtifactsForDef(b browserDef) (art browserArtifacts, userDir string, cacheRoot string, userExists bool, cacheExists bool) {
	userDir = strings.TrimSpace(b.userDataDir)
	cacheRoot = strings.TrimSpace(b.cacheDataDir)
	if cacheRoot == "" {
		cacheRoot = userDir
	}
	userExists = dirExists(userDir)
	cacheExists = dirExists(cacheRoot)
	if !userExists && !cacheExists {
		return art, userDir, cacheRoot, false, false
	}

	if b.engine == engineChromium {
		art = collectChromiumArtifacts(userDir, cacheRoot, b.singleProfile)
	} else {
		art = collectGeckoArtifacts(userDir, cacheRoot)
	}
	return art, userDir, cacheRoot, userExists, cacheExists
}

func detectBrowserJunkSpecsWithRunning(browsers []browserDef, running map[string]bool) []junkSpec {
	var specs []junkSpec

	for _, b := range browsers {
		art, userDir, cacheRoot, userExists, cacheExists := collectBrowserArtifactsForDef(b)
		if !userExists && !cacheExists {
			continue
		}

		isRunning := b.exeName != "" && running[strings.ToLower(b.exeName)]
		installed := isBrowserInstalled(b) || isRunning
		iconURI := resolveBrowserIconURI(b)

		if installed || len(art.cacheDirs) > 0 {
			cDirs := art.cacheDirs
			desc := "HTTP, code, and GPU shader caches (keeps active sessions & passwords untouched)"
			if !installed {
				desc = fmt.Sprintf("Orphaned cache files from uninstalled %s", b.name)
			}
			specs = append(specs, junkSpec{
				id:             "browser_" + b.id + "_cache",
				name:           "Web & GPU Cache",
				description:    desc,
				group:          "browser",
				browserName:    b.name,
				browserExe:     b.exeName,
				browserIcon:    iconURI,
				browserRunning: isRunning,
				orphaned:       !installed,
				risk:           RiskSafe,
				paths:          func() []string { return cDirs },
			})
		}

		if installed || len(art.historyFiles) > 0 {
			hFiles := art.historyFiles
			desc := "Visited URLs and navigation history (clears history without signing out sessions)"
			if !installed {
				desc = fmt.Sprintf("Orphaned browsing history left behind by uninstalled %s", b.name)
			}
			specs = append(specs, junkSpec{
				id:             "browser_" + b.id + "_history",
				name:           "Browsing History",
				description:    desc,
				group:          "browser",
				browserName:    b.name,
				browserExe:     b.exeName,
				browserIcon:    iconURI,
				browserRunning: isRunning,
				orphaned:       !installed,
				risk:           RiskSafe,
				filePaths:      func() []string { return hFiles },
			})
		}

		if installed || len(art.cookieFiles) > 0 || len(art.cookieDirs) > 0 {
			cDirs := art.cookieDirs
			cFiles := art.cookieFiles
			desc := "Session cookies, IndexedDB & site storage (signs out active websites)"
			if !installed {
				desc = fmt.Sprintf("Orphaned cookies & site storage left behind by uninstalled %s", b.name)
			}
			specs = append(specs, junkSpec{
				id:             "browser_" + b.id + "_cookies",
				name:           "Cookies & Site Storage",
				description:    desc,
				group:          "browser",
				browserName:    b.name,
				browserExe:     b.exeName,
				browserIcon:    iconURI,
				browserRunning: isRunning,
				orphaned:       !installed,
				risk:           RiskReview,
				paths:          func() []string { return cDirs },
				filePaths:      func() []string { return cFiles },
			})
		}

		if installed || len(art.formFiles) > 0 {
			fFiles := art.formFiles
			desc := "Saved form inputs and autofill entries (saved passwords are never touched)"
			if !installed {
				desc = fmt.Sprintf("Orphaned autofill form entries left behind by uninstalled %s", b.name)
			}
			specs = append(specs, junkSpec{
				id:             "browser_" + b.id + "_forms",
				name:           "Form & Autofill Data",
				description:    desc,
				group:          "browser",
				browserName:    b.name,
				browserExe:     b.exeName,
				browserIcon:    iconURI,
				browserRunning: isRunning,
				orphaned:       !installed,
				risk:           RiskReview,
				filePaths:      func() []string { return fFiles },
			})
		}

		if !installed {
			var orphanDirs []string
			if userExists && !isProtectedPath(userDir) {
				orphanDirs = append(orphanDirs, userDir)
			}
			if cacheExists && !strings.EqualFold(cacheRoot, userDir) && !isProtectedPath(cacheRoot) {
				orphanDirs = append(orphanDirs, cacheRoot)
			}
			if len(orphanDirs) > 0 {
				oDirs := orphanDirs
				specs = append(specs, junkSpec{
					id:             "browser_" + b.id + "_orphaned",
					name:           "Residual Profile Data",
					description:    fmt.Sprintf("%s is not installed — purge entire leftover profile, passwords & extensions", b.name),
					group:          "browser",
					browserName:    b.name,
					browserExe:     b.exeName,
					browserIcon:    iconURI,
					browserRunning: isRunning,
					orphaned:       true,
					risk:           RiskReview,
					paths:          func() []string { return oDirs },
				})
			}
		}
	}

	return specs
}

func runningProcessNames() map[string]bool {
	names := make(map[string]bool)
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return names
	}
	defer windows.CloseHandle(snap)

	var entry windows.ProcessEntry32
	entry.Size = uint32(unsafe.Sizeof(entry))
	if err := windows.Process32First(snap, &entry); err != nil {
		return names
	}

	for {
		if entry.ProcessID > 4 {
			exe := strings.ToLower(strings.TrimSpace(windows.UTF16ToString(entry.ExeFile[:])))
			if exe != "" {
				names[exe] = true
			}
		}
		if err := windows.Process32Next(snap, &entry); err != nil {
			break
		}
	}
	return names
}

func isAllowedBrowserExe(exeName string) bool {
	clean := strings.ToLower(strings.TrimSpace(exeName))
	if clean == "" || strings.ContainsAny(clean, "\\/ \t\r\n") {
		return false
	}
	for _, b := range hostBrowserCatalog() {
		if strings.EqualFold(clean, b.exeName) {
			return true
		}
	}
	return false
}

func closeBrowserProcess(ctx context.Context, exeName string) error {
	clean := strings.ToLower(strings.TrimSpace(exeName))
	if !isAllowedBrowserExe(clean) {
		return fmt.Errorf("unsupported browser process: %s", exeName)
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}

	protectedPIDs := ownProcessFamilyPIDs()
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(snap)

	var entry windows.ProcessEntry32
	entry.Size = uint32(unsafe.Sizeof(entry))
	if err := windows.Process32First(snap, &entry); err != nil {
		return nil
	}

	terminated := false
	for {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		pid := entry.ProcessID
		if pid > 4 {
			if _, skip := protectedPIDs[pid]; !skip {
				procExe := strings.ToLower(strings.TrimSpace(windows.UTF16ToString(entry.ExeFile[:])))
				if strings.EqualFold(procExe, clean) {
					if fullPath, ok := queryProcessPath(pid); !ok {
						if terminatePIDAndWait(pid) {
							terminated = true
						}
					} else if safety, _ := classifyTargetSafety(fullPath); safety != "protected" {
						if terminatePIDAndWait(pid) {
							terminated = true
						}
					}
				}
			}
		}
		if err := windows.Process32Next(snap, &entry); err != nil {
			break
		}
	}

	if terminated {
		// Allow helper child processes to release locks on cache/cookie databases before rescanning.
		timer := time.NewTimer(250 * time.Millisecond)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-timer.C:
		}
	}
	return nil
}

type browserArtifacts struct {
	cacheDirs    []string
	historyFiles []string
	cookieFiles  []string
	cookieDirs   []string
	formFiles    []string
}

func collectExistingFiles(profileDirs []string, relPaths []string) []string {
	var out []string
	for _, pDir := range profileDirs {
		for _, rel := range relPaths {
			candidate := filepath.Join(pDir, rel)
			if fileExists(candidate) {
				out = append(out, candidate)
			}
		}
	}
	return out
}

func collectExistingDirs(profileDirs []string, relPaths []string) []string {
	var out []string
	for _, pDir := range profileDirs {
		for _, rel := range relPaths {
			candidate := filepath.Join(pDir, rel)
			if dirExists(candidate) {
				out = append(out, candidate)
			}
		}
	}
	return out
}

func collectChromiumArtifacts(userDir, cacheRoot string, singleProfile bool) browserArtifacts {
	var profileDirs []string
	var cacheProfileDirs []string

	if singleProfile {
		if dirExists(userDir) {
			profileDirs = append(profileDirs, userDir)
		}
		if dirExists(cacheRoot) {
			cacheProfileDirs = append(cacheProfileDirs, cacheRoot)
		}
	} else {
		profileDirs = listMatchingSubdirs(userDir, func(name string) bool {
			return name == "Default" || strings.HasPrefix(name, "Profile ")
		})
		if strings.EqualFold(cacheRoot, userDir) {
			cacheProfileDirs = profileDirs
		} else {
			cacheProfileDirs = listMatchingSubdirs(cacheRoot, func(name string) bool {
				return name == "Default" || strings.HasPrefix(name, "Profile ")
			})
		}
	}

	return browserArtifacts{
		cacheDirs: collectExistingDirs(cacheProfileDirs, []string{
			"Cache",
			"Code Cache",
			"GPUCache",
			"GrShaderCache",
			"ShaderCache",
			"DawnCache",
			"DawnGraphiteCache",
			"DawnWebGPUCache",
			filepath.Join("Service Worker", "CacheStorage"),
		}),
		historyFiles: collectExistingFiles(profileDirs, []string{
			"History",
			"History-journal",
			"History-wal",
			"History-shm",
			"Visited Links",
			"Top Sites",
			"Top Sites-journal",
			"Top Sites-wal",
			"Top Sites-shm",
			"Media History",
			"Media History-journal",
			"Media History-wal",
			"Media History-shm",
		}),
		cookieFiles: collectExistingFiles(profileDirs, []string{
			filepath.Join("Network", "Cookies"),
			filepath.Join("Network", "Cookies-journal"),
			filepath.Join("Network", "Cookies-wal"),
			filepath.Join("Network", "Cookies-shm"),
			"Cookies",
			"Cookies-journal",
			"Cookies-wal",
			"Cookies-shm",
		}),
		cookieDirs: collectExistingDirs(profileDirs, []string{
			filepath.Join("Local Storage", "leveldb"),
			"Session Storage",
			"IndexedDB",
		}),
		formFiles: collectExistingFiles(profileDirs, []string{
			"Web Data",
			"Web Data-journal",
			"Web Data-wal",
			"Web Data-shm",
		}),
	}
}

func collectGeckoArtifacts(userDir, cacheRoot string) browserArtifacts {
	cacheProfiles := listMatchingSubdirs(cacheRoot, func(string) bool { return true })
	userProfiles := listMatchingSubdirs(userDir, func(string) bool { return true })

	return browserArtifacts{
		cacheDirs: collectExistingDirs(cacheProfiles, []string{
			"cache2",
			"startupCache",
			"shader-cache",
			"thumbnails",
		}),
		historyFiles: collectExistingFiles(userProfiles, []string{
			"places.sqlite",
		}),
		cookieFiles: collectExistingFiles(userProfiles, []string{
			"cookies.sqlite",
			"cookies.sqlite-wal",
			"cookies.sqlite-shm",
			"webappsstore.sqlite",
			"webappsstore.sqlite-wal",
			"webappsstore.sqlite-shm",
		}),
		cookieDirs: collectExistingDirs(userProfiles, []string{
			filepath.Join("storage", "default"),
		}),
		formFiles: collectExistingFiles(userProfiles, []string{
			"formhistory.sqlite",
			"formhistory.sqlite-wal",
			"formhistory.sqlite-shm",
		}),
	}
}

func listMatchingSubdirs(root string, match func(string) bool) []string {
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil
	}
	var out []string
	for _, entry := range entries {
		if entry.IsDir() && match(entry.Name()) {
			out = append(out, filepath.Join(root, entry.Name()))
		}
	}
	return out
}

func resolveBrowserExePath(b browserDef) string {
	for _, candidate := range b.knownExePaths {
		if fileExists(candidate) {
			return candidate
		}
	}

	if b.exeName != "" {
		appPathKey := `SOFTWARE\Microsoft\Windows\CurrentVersion\App Paths\` + b.exeName
		for _, root := range []registry.Key{registry.LOCAL_MACHINE, registry.CURRENT_USER} {
			for _, flag := range []uint32{0, registry.WOW64_64KEY, registry.WOW64_32KEY} {
				if root == registry.CURRENT_USER && flag != 0 {
					continue
				}
				k, err := registry.OpenKey(root, appPathKey, registry.QUERY_VALUE|flag)
				if err != nil {
					continue
				}
				exePath, _, valErr := k.GetStringValue("")
				_ = k.Close()
				cleaned := strings.Trim(strings.TrimSpace(exePath), `"`)
				if valErr == nil && fileExists(cleaned) {
					return cleaned
				}
			}
		}
	}

	return ""
}

func resolveBrowserIconURI(b browserDef) string {
	if b.installedFn != nil {
		return ""
	}
	exePath := resolveBrowserExePath(b)
	if exePath == "" {
		return ""
	}
	return registerIconRef(exePath, 0)
}

func isBrowserInstalled(b browserDef) bool {
	if b.installedFn != nil {
		return b.installedFn()
	}
	return resolveBrowserExePath(b) != ""
}

func dirExists(path string) bool {
	if strings.TrimSpace(path) == "" {
		return false
	}
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

func fileExists(path string) bool {
	if strings.TrimSpace(path) == "" {
		return false
	}
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}
