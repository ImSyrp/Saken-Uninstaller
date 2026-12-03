//go:build windows

package system

import (
	"encoding/json"
	"encoding/xml"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"golang.org/x/sys/windows/registry"
)

var (
	vdfPathLineRegexp   = regexp.MustCompile(`"(?i)path"\s+"([^"]+)"`)
	kvPairRegexp        = regexp.MustCompile(`^\s*"([^"]+)"\s+"([^"]*)"\s*$`)
	steamAppIDRegexp    = regexp.MustCompile(`^[0-9]{1,20}$`)
	epicAppNameRegexp   = regexp.MustCompile(`^[A-Za-z0-9._:%+-]{1,128}$`)
	safePackageIDRegexp = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._+-]{0,127}$`)
)

func isSafeSinglePathSegment(seg string) bool {
	for _, r := range seg {
		if r < 0x20 || r == 0x7f {
			return false
		}
	}
	trimmed := strings.TrimSpace(seg)
	if trimmed == "" || trimmed == "." || trimmed == ".." {
		return false
	}
	return !strings.ContainsAny(trimmed, `/\:*?"<>|`)
}

func joinContainedPath(baseDir, rel string) (string, bool) {
	trimmedBase := strings.TrimSpace(baseDir)
	trimmedRel := strings.TrimSpace(rel)
	if trimmedBase == "" || trimmedRel == "" || hasUnsafePathChars(trimmedRel) {
		return "", false
	}
	if filepath.IsAbs(trimmedRel) || filepath.VolumeName(trimmedRel) != "" {
		return "", false
	}
	cleanBase := filepath.Clean(stripExtendedWinPrefix(trimmedBase))
	normBase := normalizeWinPath(cleanBase)
	if normBase == "" {
		return "", false
	}
	joined := filepath.Clean(filepath.Join(cleanBase, trimmedRel))
	normJoined := normalizeWinPath(joined)
	if normJoined == "" || !strings.HasPrefix(normJoined, normBase+`\`) {
		return "", false
	}
	return joined, true
}

func discoverExternalApps(existing []InstalledApp, extraPortableRoots []string) []InstalledApp {
	extra := make([]InstalledApp, 0, 32)
	seenDirs := make(map[string]struct{}, len(existing)*2)
	seenNames := make(map[string]struct{}, len(existing)*2)

	for _, app := range existing {
		if loc := normalizeWinPath(app.InstallLocation); loc != "" {
			seenDirs[loc] = struct{}{}
		}
		if normName := normalizeMatchToken(app.Name); normName != "" {
			seenNames[normName] = struct{}{}
		}
	}

	tagKnownLauncherGames(existing)
	extra = append(extra, discoverSteamApps(existing, seenDirs, seenNames)...)
	extra = append(extra, discoverEpicApps(existing, seenDirs, seenNames)...)
	extra = append(extra, discoverGOGApps(existing, seenDirs, seenNames)...)
	extra = append(extra, discoverOculusApps(seenDirs, seenNames)...)
	extra = append(extra, discoverChocolateyApps(seenNames)...)
	extra = append(extra, discoverScoopAndPortableApps(seenDirs, seenNames, extraPortableRoots)...)
	return extra
}

func normalizeMatchToken(raw string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(raw)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func parseSteamLibraryPaths(steamRoot string) []string {
	cleanRoot := filepath.Clean(strings.TrimSpace(steamRoot))
	seen := make(map[string]struct{})
	libs := make([]string, 0, 4)
	addLib := func(p string) {
		p = filepath.Clean(strings.ReplaceAll(strings.TrimSpace(p), `\\`, `\`))
		if p == "" || p == "." {
			return
		}
		norm := normalizeWinPath(p)
		if _, dup := seen[norm]; dup || !dirExists(p) {
			return
		}
		seen[norm] = struct{}{}
		libs = append(libs, p)
	}

	addLib(cleanRoot)
	vdfPath := filepath.Join(cleanRoot, "steamapps", "libraryfolders.vdf")
	if raw, err := os.ReadFile(vdfPath); err == nil {
		for _, match := range vdfPathLineRegexp.FindAllStringSubmatch(string(raw), -1) {
			if len(match) >= 2 {
				addLib(match[1])
			}
		}
	}
	return libs
}

func parseSteamACF(data []byte) (appID, name, installDir string, sizeBytes int64) {
	for _, line := range strings.Split(string(data), "\n") {
		m := kvPairRegexp.FindStringSubmatch(line)
		if len(m) < 3 {
			continue
		}
		switch strings.ToLower(m[1]) {
		case "appid":
			appID = strings.TrimSpace(m[2])
		case "name":
			name = strings.TrimSpace(m[2])
		case "installdir":
			installDir = strings.TrimSpace(m[2])
		case "sizeondisk":
			if parsed, err := strconv.ParseInt(strings.TrimSpace(m[2]), 10, 64); err == nil && parsed > 0 {
				sizeBytes = parsed
			}
		}
	}
	return
}

func discoverSteamApps(existing []InstalledApp, seenDirs, seenNames map[string]struct{}) []InstalledApp {
	steamRoot := ""
	if k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Valve\Steam`, registry.QUERY_VALUE); err == nil {
		steamRoot, _, _ = k.GetStringValue("SteamPath")
		_ = k.Close()
	}
	if steamRoot == "" {
		progX86 := strings.TrimSpace(os.Getenv("ProgramFiles(x86)"))
		if progX86 == "" {
			progX86 = `C:\Program Files (x86)`
		}
		candidate := filepath.Join(progX86, "Steam")
		if dirExists(candidate) {
			steamRoot = candidate
		}
	}
	if steamRoot == "" {
		return nil
	}

	libs := parseSteamLibraryPaths(steamRoot)
	out := make([]InstalledApp, 0, 16)

	for _, lib := range libs {
		appsDir := filepath.Join(lib, "steamapps")
		matches, err := filepath.Glob(filepath.Join(appsDir, "appmanifest_*.acf"))
		if err != nil {
			continue
		}
		for _, manifest := range matches {
			raw, readErr := os.ReadFile(manifest)
			if readErr != nil {
				continue
			}
			appID, name, installDir, sizeBytes := parseSteamACF(raw)
			if appID == "" || name == "" || !steamAppIDRegexp.MatchString(appID) {
				continue
			}
			// Skip Steamworks Common Redistributables metadata package.
			if appID == "228980" {
				continue
			}
			fullInstallDir := ""
			if installDir != "" {
				if joined, ok := joinContainedPath(filepath.Join(appsDir, "common"), installDir); ok {
					fullInstallDir = joined
				}
			}
			normDir := normalizeWinPath(fullInstallDir)

			matchedExisting := false
			for i := range existing {
				if (normDir != "" && normalizeWinPath(existing[i].InstallLocation) == normDir) ||
					strings.Contains(strings.ToLower(existing[i].UninstallString), "steam://uninstall/"+strings.ToLower(appID)) ||
					strings.EqualFold(existing[i].RegistryKey, `HKLM\SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall\Steam App `+appID) {
					existing[i].Source = "steam"
					if existing[i].SizeBytes == 0 && sizeBytes > 0 {
						existing[i].SizeBytes = sizeBytes
					}
					if existing[i].InstallLocation == "" && dirExists(fullInstallDir) {
						existing[i].InstallLocation = fullInstallDir
					}
					matchedExisting = true
					break
				}
			}
			if matchedExisting {
				continue
			}
			if normDir != "" {
				seenDirs[normDir] = struct{}{}
			}
			if tok := normalizeMatchToken(name); tok != "" {
				seenNames[tok] = struct{}{}
			}

			out = append(out, InstalledApp{
				ID:              "steam|" + appID,
				Name:            name,
				Publisher:       "Steam",
				InstallLocation: fullInstallDir,
				UninstallString: "steam://uninstall/" + appID,
				RegistryKey:     manifest,
				Arch:            "steam",
				SizeBytes:       sizeBytes,
				IsOrphaned:      fullInstallDir != "" && !dirExists(fullInstallDir),
				Source:          "steam",
			})
		}
	}
	return out
}

type oculusManifestJSON struct {
	CanonicalName string                 `json:"canonicalName"`
	DisplayName   string                 `json:"displayName"`
	LaunchFile    string                 `json:"launchFile"`
	IsCore        bool                   `json:"isCore"`
	Files         map[string]interface{} `json:"files"`
}

func discoverOculusApps(seenDirs, seenNames map[string]struct{}) []InstalledApp {
	libRoots := make([]string, 0, 2)
	if k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Oculus VR, LLC\Oculus\Libraries`, registry.ENUMERATE_SUB_KEYS); err == nil {
		if subs, err := k.ReadSubKeyNames(0); err == nil {
			for _, sub := range subs {
				if sk, err := registry.OpenKey(k, sub, registry.QUERY_VALUE); err == nil {
					if op, _, err := sk.GetStringValue("OriginalPath"); err == nil && dirExists(op) {
						libRoots = append(libRoots, op)
					}
					_ = sk.Close()
				}
			}
		}
		_ = k.Close()
	}

	prog := strings.TrimSpace(os.Getenv("ProgramFiles"))
	if prog == "" {
		prog = `C:\Program Files`
	}
	defaultOculusSoftware := filepath.Join(prog, "Oculus", "Software")
	if dirExists(defaultOculusSoftware) {
		libRoots = append(libRoots, defaultOculusSoftware)
	}

	var out []InstalledApp
	seenManifests := make(map[string]struct{})

	for _, root := range libRoots {
		manifestsDir := filepath.Join(root, "Manifests")
		matches, err := filepath.Glob(filepath.Join(manifestsDir, "*.json"))
		if err != nil {
			continue
		}
		for _, mf := range matches {
			if strings.HasSuffix(strings.ToLower(mf), "_assets.json") {
				continue
			}
			normMF := normalizeWinPath(mf)
			if _, dup := seenManifests[normMF]; dup {
				continue
			}
			seenManifests[normMF] = struct{}{}

			raw, err := os.ReadFile(mf)
			if err != nil {
				continue
			}
			var parsed oculusManifestJSON
			if err := json.Unmarshal(raw, &parsed); err != nil || parsed.IsCore {
				continue
			}
			canonicalName := strings.TrimSpace(parsed.CanonicalName)
			if !isSafeSinglePathSegment(canonicalName) {
				continue
			}
			name := strings.TrimSpace(parsed.DisplayName)
			if name == "" {
				name = canonicalName
			}
			if name == "" {
				continue
			}
			if tok := normalizeMatchToken(name); tok != "" {
				if _, dup := seenNames[tok]; dup {
					continue
				}
				seenNames[tok] = struct{}{}
			}
			appFolder, ok := joinContainedPath(filepath.Join(root, "Software"), canonicalName)
			if !ok || !dirExists(appFolder) {
				appFolder = ""
			} else {
				seenDirs[normalizeWinPath(appFolder)] = struct{}{}
			}
			displayIcon := ""
			if parsed.LaunchFile != "" && appFolder != "" {
				if cand, ok := joinContainedPath(appFolder, parsed.LaunchFile); ok && fileExists(cand) {
					displayIcon = cand
				}
			}

			out = append(out, InstalledApp{
				ID:              "oculus|" + canonicalName,
				Name:            name,
				Publisher:       "Meta / Oculus",
				InstallLocation: appFolder,
				RegistryKey:     mf,
				DisplayIcon:     displayIcon,
				Arch:            "oculus",
				Source:          "oculus",
			})
		}
	}
	return out
}

type epicManifestJSON struct {
	AppName             string `json:"AppName"`
	MainGameAppName     string `json:"MainGameAppName"`
	DisplayName         string `json:"DisplayName"`
	InstallLocation     string `json:"InstallLocation"`
	InstallSize         int64  `json:"InstallSize"`
	LaunchExecutable    string `json:"LaunchExecutable"`
	AppVersionString    string `json:"AppVersionString"`
	IsIncompleteInstall bool   `json:"bIsIncompleteInstall"`
}

func parseEpicManifestJSON(raw []byte) (epicManifestJSON, bool) {
	var item epicManifestJSON
	if err := json.Unmarshal(raw, &item); err != nil {
		return epicManifestJSON{}, false
	}
	if item.IsIncompleteInstall {
		return epicManifestJSON{}, false
	}
	if strings.TrimSpace(item.MainGameAppName) != "" &&
		!strings.EqualFold(strings.TrimSpace(item.MainGameAppName), strings.TrimSpace(item.AppName)) {
		// Skip standalone DLC manifests.
		return epicManifestJSON{}, false
	}
	if strings.TrimSpace(item.DisplayName) == "" || strings.TrimSpace(item.AppName) == "" {
		return epicManifestJSON{}, false
	}
	return item, true
}

func discoverEpicApps(existing []InstalledApp, seenDirs, seenNames map[string]struct{}) []InstalledApp {
	progData := strings.TrimSpace(os.Getenv("ProgramData"))
	if progData == "" {
		progData = `C:\ProgramData`
	}
	manifestsDir := filepath.Join(progData, "Epic", "EpicGamesLauncher", "Data", "Manifests")
	matches, err := filepath.Glob(filepath.Join(manifestsDir, "*.item"))
	if err != nil || len(matches) == 0 {
		return nil
	}

	out := make([]InstalledApp, 0, len(matches))
	for _, mf := range matches {
		raw, readErr := os.ReadFile(mf)
		if readErr != nil {
			continue
		}
		item, ok := parseEpicManifestJSON(raw)
		if !ok {
			continue
		}
		appName := strings.TrimSpace(item.AppName)
		if !epicAppNameRegexp.MatchString(appName) {
			continue
		}

		name := strings.TrimSpace(item.DisplayName)
		installLoc := strings.TrimSpace(item.InstallLocation)
		normLoc := normalizeWinPath(installLoc)
		normName := normalizeMatchToken(name)

		launchExe := ""
		if item.LaunchExecutable != "" && installLoc != "" {
			if cand, ok := joinContainedPath(installLoc, item.LaunchExecutable); ok && fileExists(cand) {
				launchExe = cand
			}
		}

		matched := false
		for i := range existing {
			existingLoc := normalizeWinPath(existing[i].InstallLocation)
			existingName := normalizeMatchToken(existing[i].Name)
			if (normLoc != "" && existingLoc == normLoc) || (normName != "" && existingName == normName) {
				existing[i].Source = "epic"
				if existing[i].SizeBytes == 0 && item.InstallSize > 0 {
					existing[i].SizeBytes = item.InstallSize
				}
				if existing[i].InstallLocation == "" && dirExists(installLoc) {
					existing[i].InstallLocation = installLoc
				}
				if existing[i].DisplayIcon == "" && launchExe != "" {
					existing[i].DisplayIcon = launchExe
				}
				matched = true
				break
			}
		}
		if matched {
			continue
		}

		if normLoc != "" {
			seenDirs[normLoc] = struct{}{}
		}
		if normName != "" {
			seenNames[normName] = struct{}{}
		}

		out = append(out, InstalledApp{
			ID:              "epic|" + appName,
			Name:            name,
			Publisher:       "Epic Games",
			Version:         strings.TrimSpace(item.AppVersionString),
			InstallLocation: installLoc,
			UninstallString: "com.epicgames.launcher://apps/" + appName + "?action=uninstall",
			RegistryKey:     mf,
			DisplayIcon:     launchExe,
			Arch:            "epic",
			SizeBytes:       item.InstallSize,
			IsOrphaned:      installLoc != "" && !dirExists(installLoc),
			Source:          "epic",
		})
	}
	return out
}

func discoverGOGApps(existing []InstalledApp, seenDirs, seenNames map[string]struct{}) []InstalledApp {
	out := make([]InstalledApp, 0, 8)
	for _, flag := range []uint32{registry.WOW64_32KEY, registry.WOW64_64KEY} {
		regPrefix := `HKLM\SOFTWARE\GOG.com\Games\`
		if flag == registry.WOW64_32KEY {
			regPrefix = `HKLM\SOFTWARE\WOW6432Node\GOG.com\Games\`
		}
		parent, err := registry.OpenKey(registry.LOCAL_MACHINE, `SOFTWARE\GOG.com\Games`, registry.QUERY_VALUE|registry.ENUMERATE_SUB_KEYS|flag)
		if err != nil {
			continue
		}
		subs, readErr := parent.ReadSubKeyNames(0)
		if readErr != nil {
			_ = parent.Close()
			continue
		}
		for _, subName := range subs {
			sk, openErr := registry.OpenKey(parent, subName, registry.QUERY_VALUE|flag)
			if openErr != nil {
				continue
			}
			name, _, _ := sk.GetStringValue("gameName")
			if name == "" {
				name, _, _ = sk.GetStringValue("GAMENAME")
			}
			installLoc, _, _ := sk.GetStringValue("path")
			exePath, _, _ := sk.GetStringValue("exe")
			ver, _, _ := sk.GetStringValue("ver")
			uninstallCmd, _, _ := sk.GetStringValue("uninstallCommand")
			_ = sk.Close()

			name = strings.TrimSpace(name)
			installLoc = strings.TrimSpace(strings.Trim(installLoc, `"`))
			if name == "" {
				continue
			}
			normLoc := normalizeWinPath(installLoc)
			normName := normalizeMatchToken(name)

			matched := false
			for i := range existing {
				if (normLoc != "" && normalizeWinPath(existing[i].InstallLocation) == normLoc) ||
					(normName != "" && normalizeMatchToken(existing[i].Name) == normName) {
					existing[i].Source = "gog"
					matched = true
					break
				}
			}
			if matched {
				continue
			}
			if normLoc != "" {
				if _, dup := seenDirs[normLoc]; dup {
					continue
				}
				seenDirs[normLoc] = struct{}{}
			}
			if normName != "" {
				if _, dup := seenNames[normName]; dup {
					continue
				}
				seenNames[normName] = struct{}{}
			}

			out = append(out, InstalledApp{
				ID:              "gog|" + subName,
				Name:            name,
				Publisher:       "GOG.com",
				Version:         strings.TrimSpace(ver),
				InstallLocation: installLoc,
				UninstallString: strings.TrimSpace(uninstallCmd),
				RegistryKey:     regPrefix + subName,
				DisplayIcon:     strings.TrimSpace(exePath),
				Arch:            "gog",
				IsOrphaned:      installLoc != "" && !dirExists(installLoc),
				Source:          "gog",
			})
		}
		_ = parent.Close()
	}
	return out
}

func tagKnownLauncherGames(existing []InstalledApp) {
	for i := range existing {
		app := &existing[i]
		if app.Source != "registry" || app.IsSystemComponent {
			continue
		}
		lowerName := strings.ToLower(strings.TrimSpace(app.Name))
		lowerReg := strings.ToLower(app.RegistryKey)
		lowerUninst := strings.ToLower(app.UninstallString)
		lowerLoc := strings.ToLower(app.InstallLocation)
		lowerPub := strings.ToLower(app.Publisher)

		switch {
		case (strings.Contains(lowerUninst, "riotclientservices.exe") || strings.Contains(lowerReg, `\riot game `)) &&
			lowerName != "riot client" && lowerName != "riot vanguard":
			app.Source = "riot"
		case strings.Contains(lowerReg, `\uplay install `) || strings.Contains(lowerUninst, "uplay://uninstall/"):
			app.Source = "ubisoft"
		case (strings.Contains(lowerLoc, `\ea games\`) || strings.Contains(lowerLoc, `\origin games\`)) &&
			lowerName != "ea app" && lowerName != "origin":
			app.Source = "ea"
		case strings.Contains(lowerUninst, "battle.net") && strings.Contains(lowerUninst, "--uninstall") &&
			lowerName != "battle.net":
			app.Source = "battlenet"
		case strings.Contains(lowerUninst, "epicgameslauncher") &&
			lowerName != "epic games launcher" && !strings.Contains(lowerName, "epic online services"):
			app.Source = "epic"
		case strings.Contains(lowerPub, "gog.com") || strings.Contains(lowerReg, `_is1`) && strings.Contains(lowerLoc, `\gog galaxy\games\`):
			app.Source = "gog"
		}
	}
}

type nuspecXML struct {
	Metadata struct {
		ID      string `xml:"id"`
		Version string `xml:"version"`
		Title   string `xml:"title"`
		Authors string `xml:"authors"`
	} `xml:"metadata"`
}

func discoverChocolateyApps(seenNames map[string]struct{}) []InstalledApp {
	chocoRoot := strings.TrimSpace(os.Getenv("ChocolateyInstall"))
	if chocoRoot == "" {
		progData := strings.TrimSpace(os.Getenv("ProgramData"))
		if progData == "" {
			progData = `C:\ProgramData`
		}
		chocoRoot = filepath.Join(progData, "chocolatey")
	}
	libDir := filepath.Join(chocoRoot, "lib")
	entries, err := os.ReadDir(libDir)
	if err != nil {
		return nil
	}

	out := make([]InstalledApp, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		pkgDir := filepath.Join(libDir, entry.Name())
		nuspecs, err := filepath.Glob(filepath.Join(pkgDir, "*.nuspec"))
		if err != nil || len(nuspecs) == 0 {
			continue
		}
		raw, err := os.ReadFile(nuspecs[0])
		if err != nil {
			continue
		}
		var doc nuspecXML
		if err := xml.Unmarshal(raw, &doc); err != nil {
			continue
		}
		id := strings.TrimSpace(doc.Metadata.ID)
		if id == "" || strings.EqualFold(id, "chocolatey") || strings.HasSuffix(strings.ToLower(id), ".install") || strings.HasSuffix(strings.ToLower(id), ".portable") {
			if strings.EqualFold(id, "chocolatey") {
				continue
			}
		}
		if id == "" {
			id = entry.Name()
		}
		if !safePackageIDRegexp.MatchString(id) {
			continue
		}
		title := strings.TrimSpace(doc.Metadata.Title)
		if title == "" {
			title = id
		}
		if tok := normalizeMatchToken(title); tok != "" {
			if _, dup := seenNames[tok]; dup {
				continue
			}
			seenNames[tok] = struct{}{}
		}

		uninstallCmd := "choco uninstall " + id + " -y"
		out = append(out, InstalledApp{
			ID:                   "chocolatey|" + id,
			Name:                 title,
			Publisher:            strings.TrimSpace(doc.Metadata.Authors),
			Version:              strings.TrimSpace(doc.Metadata.Version),
			InstallLocation:      pkgDir,
			UninstallString:      uninstallCmd,
			QuietUninstallString: uninstallCmd,
			RegistryKey:          nuspecs[0],
			Arch:                 "choco",
			HasQuietUninstall:    true,
			Source:               "chocolatey",
		})
	}
	return out
}

func discoverScoopAndPortableApps(seenDirs, seenNames map[string]struct{}, extraPortableRoots []string) []InstalledApp {
	var out []InstalledApp
	home, _ := os.UserHomeDir()

	// 1. Scoop apps
	if home != "" {
		scoopAppsDir := filepath.Join(home, "scoop", "apps")
		if entries, err := os.ReadDir(scoopAppsDir); err == nil {
			for _, entry := range entries {
				if !entry.IsDir() || strings.EqualFold(entry.Name(), "scoop") {
					continue
				}
				appName := entry.Name()
				if !safePackageIDRegexp.MatchString(appName) {
					continue
				}
				currentDir := filepath.Join(scoopAppsDir, appName, "current")
				if !dirExists(currentDir) {
					continue
				}
				if tok := normalizeMatchToken(appName); tok != "" {
					if _, dup := seenNames[tok]; dup {
						continue
					}
					seenNames[tok] = struct{}{}
				}
				seenDirs[normalizeWinPath(currentDir)] = struct{}{}
				cmd := "scoop uninstall " + appName
				out = append(out, InstalledApp{
					ID:                   "scoop|" + appName,
					Name:                 appName,
					Publisher:            "Scoop",
					InstallLocation:      currentDir,
					UninstallString:      cmd,
					QuietUninstallString: cmd,
					RegistryKey:          filepath.Join(scoopAppsDir, appName),
					DisplayIcon:          findBestExeInFolder(currentDir),
					Arch:                 "scoop",
					HasQuietUninstall:    true,
					Source:               "scoop",
				})
			}
		}
	}

	// 2. Standalone portable apps in common and user-configured folders
	defaultRoots := []string{
		`C:\Portable`,
		`C:\Tools`,
		filepath.Join(home, "Portable"),
		filepath.Join(home, "Tools"),
	}
	defaultRoots = append(defaultRoots, FilterSafePortableFolders(extraPortableRoots)...)
	portableRoots := uniqueExistingDirs(defaultRoots...)
	for _, root := range portableRoots {
		entries, err := os.ReadDir(root)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			if !entry.IsDir() {
				continue
			}
			appDir := filepath.Join(root, entry.Name())
			if isProtectedPath(appDir) {
				continue
			}
			normDir := normalizeWinPath(appDir)
			if _, dup := seenDirs[normDir]; dup {
				continue
			}
			exe := findBestExeInFolder(appDir)
			if exe == "" {
				continue
			}
			if tok := normalizeMatchToken(entry.Name()); tok != "" {
				if _, dup := seenNames[tok]; dup {
					continue
				}
				seenNames[tok] = struct{}{}
			}
			seenDirs[normDir] = struct{}{}
			out = append(out, InstalledApp{
				ID:              "portable|" + normDir,
				Name:            entry.Name(),
				Publisher:       "Portable",
				InstallLocation: appDir,
				RegistryKey:     appDir,
				DisplayIcon:     exe,
				Arch:            "portable",
				Source:          "portable",
			})
		}
	}
	return out
}
