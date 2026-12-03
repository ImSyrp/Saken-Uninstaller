//go:build windows

package system

import (
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDefaultSettingsSaferDefaults(t *testing.T) {
	defaults := DefaultSettings()
	if !defaults.StopRunningProcesses {
		t.Fatalf("expected StopRunningProcesses to default to true")
	}
	if !defaults.DeleteLeftoversToBin {
		t.Fatalf("expected DeleteLeftoversToBin to default to true")
	}
	if !defaults.JunkIgnoreRecent24h || defaults.JunkIgnoreRecentHours != 24 {
		t.Fatalf("expected JunkIgnoreRecent24h=true and JunkIgnoreRecentHours=24, got bool=%v hours=%d", defaults.JunkIgnoreRecent24h, defaults.JunkIgnoreRecentHours)
	}
	if h := effectiveJunkIgnoreHours(AppSettings{JunkIgnoreRecentHours: 168}); h != 168 {
		t.Fatalf("expected explicit 168h cutoff, got %d", h)
	}
	if h := effectiveJunkIgnoreHours(AppSettings{JunkIgnoreRecent24h: true}); h != 24 {
		t.Fatalf("expected legacy JunkIgnoreRecent24h fallback to 24h, got %d", h)
	}
	if h := effectiveJunkIgnoreHours(AppSettings{}); h != 0 {
		t.Fatalf("expected 0h when both flags disabled, got %d", h)
	}
	if !defaults.CreateRegistryBackup {
		t.Fatalf("expected CreateRegistryBackup to default to true")
	}
	if !defaults.AskBackupOnUninstall {
		t.Fatalf("expected AskBackupOnUninstall to default to true")
	}
	if defaults.HeavyThresholdMB != 1024 {
		t.Fatalf("expected HeavyThresholdMB to default to 1024 (1 GB), got %d", defaults.HeavyThresholdMB)
	}
	if defaults.WindowsAppsHeavyThresholdMB != 100 {
		t.Fatalf("expected WindowsAppsHeavyThresholdMB to default to 100 (100 MB), got %d", defaults.WindowsAppsHeavyThresholdMB)
	}
	if !defaults.HunterMinimizeWindow {
		t.Fatalf("expected HunterMinimizeWindow to default to true")
	}
	if !defaults.HunterShowTooltip {
		t.Fatalf("expected HunterShowTooltip to default to true")
	}
	if !defaults.HunterAllowPortableCleanup {
		t.Fatalf("expected HunterAllowPortableCleanup to default to true")
	}
	if defaults.HunterClickAction != "menu" {
		t.Fatalf("expected HunterClickAction to default to %q, got %q", "menu", defaults.HunterClickAction)
	}
}

func TestParseEpicManifestAndGameTagging(t *testing.T) {
	gameJSON := []byte(`{
		"AppName": "Fortnite",
		"MainGameAppName": "Fortnite",
		"DisplayName": "Fortnite",
		"InstallLocation": "C:\\Program Files\\Epic Games\\Fortnite",
		"InstallSize": 64424509440,
		"LaunchExecutable": "FortniteLauncher.exe",
		"AppVersionString": "31.00",
		"bIsIncompleteInstall": false
	}`)
	parsed, ok := parseEpicManifestJSON(gameJSON)
	if !ok || parsed.DisplayName != "Fortnite" || parsed.InstallSize != 64424509440 {
		t.Fatalf("expected valid Epic game manifest, got ok=%v parsed=%+v", ok, parsed)
	}

	dlcJSON := []byte(`{
		"AppName": "FortniteHighRes",
		"MainGameAppName": "Fortnite",
		"DisplayName": "Fortnite High Resolution Textures",
		"bIsIncompleteInstall": false
	}`)
	if _, ok := parseEpicManifestJSON(dlcJSON); ok {
		t.Fatalf("expected DLC manifest to be skipped")
	}

	apps := []InstalledApp{
		{
			Name:            "VALORANT",
			UninstallString: `"C:\Riot Games\Riot Client\RiotClientServices.exe" --uninstall-product=valorant`,
			RegistryKey:     `HKCU\SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall\Riot Game valorant.live`,
			Source:          "registry",
		},
		{
			Name:            "Riot Client",
			UninstallString: `"C:\Riot Games\Riot Client\RiotClientServices.exe" --uninstall`,
			Source:          "registry",
		},
		{
			Name:            "Rainbow Six Siege",
			RegistryKey:     `HKLM\SOFTWARE\WOW6432Node\Microsoft\Windows\CurrentVersion\Uninstall\Uplay Install 635`,
			UninstallString: `uplay://uninstall/635`,
			Source:          "registry",
		},
	}
	tagKnownLauncherGames(apps)
	if apps[0].Source != "riot" {
		t.Fatalf("expected VALORANT to be tagged as riot, got %q", apps[0].Source)
	}
	if apps[1].Source != "registry" {
		t.Fatalf("expected Riot Client launcher itself to remain registry, got %q", apps[1].Source)
	}
	if apps[2].Source != "ubisoft" {
		t.Fatalf("expected Rainbow Six Siege to be tagged as ubisoft, got %q", apps[2].Source)
	}
}

func TestClassifyCorruptedApp(t *testing.T) {
	missingDir := filepath.Join(t.TempDir(), "MissingApp")

	missingFolderApp := InstalledApp{
		Name:            "Broken Folder App",
		InstallLocation: missingDir,
		UninstallString: "MsiExec.exe /X{11111111-2222-3333-4444-555555555555}",
	}
	corrupted, ok := classifyCorruptedApp(missingFolderApp)
	if !ok || corrupted.IssueCode != "missing_folder" || !corrupted.CanRepair || corrupted.FolderAlive {
		t.Fatalf("unexpected missing_folder classification: ok=%v item=%+v", ok, corrupted)
	}

	aliveDir := t.TempDir()
	missingUninstExe := filepath.Join(aliveDir, "uninstall.exe")
	missingUninstApp := InstalledApp{
		Name:            "Broken Uninstaller App",
		InstallLocation: aliveDir,
		UninstallString: `"` + missingUninstExe + `" /S`,
	}
	corrupted2, ok2 := classifyCorruptedApp(missingUninstApp)
	if !ok2 || corrupted2.IssueCode != "missing_uninstaller" || !corrupted2.FolderAlive || corrupted2.CanRepair {
		t.Fatalf("unexpected missing_uninstaller classification: ok=%v item=%+v", ok2, corrupted2)
	}

	realExe := filepath.Join(aliveDir, "uninst.exe")
	if err := os.WriteFile(realExe, []byte("ok"), 0o600); err != nil {
		t.Fatal(err)
	}
	healthyApp := InstalledApp{
		Name:            "Healthy App",
		InstallLocation: aliveDir,
		UninstallString: `"` + realExe + `"`,
	}
	if _, ok := classifyCorruptedApp(healthyApp); ok {
		t.Fatalf("expected healthy app not to be classified as corrupted")
	}

	sysApp := missingFolderApp
	sysApp.IsSystemComponent = true
	if _, ok := classifyCorruptedApp(sysApp); ok {
		t.Fatalf("expected system component not to be classified as corrupted")
	}

	winAppsEntries := []InstalledApp{
		{
			Name:            "Python 3.14.5",
			InstallLocation: aliveDir,
			UninstallString: `"C:\Users\demo\AppData\Local\Microsoft\WindowsApps\PythonSoftwareFoundation.PythonManager_3847v3x7pw1km\pymanager.exe" uninstall --yes --by-id "pythoncore-3.14-64"`,
		},
		{
			Name:            "Windows Terminal",
			InstallLocation: `C:\Program Files\WindowsApps\Microsoft.WindowsTerminal_1.20.0.0_x64__8wekyb3d8bbwe`,
			UninstallString: `powershell Remove-AppxPackage Microsoft.WindowsTerminal_1.20.0.0_x64__8wekyb3d8bbwe`,
		},
		{
			Name:            "MSIX Store Utility",
			InstallLocation: `C:\Users\demo\AppData\Local\Packages\Contoso.Utility_8wekyb3d8bbwe\LocalState`,
			UninstallString: `ms-appx://Contoso.Utility`,
		},
	}
	for _, entry := range winAppsEntries {
		if item, ok := classifyCorruptedApp(entry); ok {
			t.Fatalf("expected WindowsApps/MSIX app %q not to be classified as corrupted: %+v", entry.Name, item)
		}
		if detectOrphanedApp(entry) {
			t.Fatalf("expected WindowsApps/MSIX app %q not to be marked orphaned", entry.Name)
		}
	}
}

func TestComputeDiagnosticScore(t *testing.T) {
	heavyOnly := DiagnosticReport{
		HeavyAppsCount: 20,
		HeavyAppsBytes: 250 * 1024 * 1024 * 1024,
	}
	if score := computeDiagnosticScore(heavyOnly, 0); score != 100 {
		t.Fatalf("expected zero heavy-app penalty, got score %d", score)
	}

	degraded := DiagnosticReport{
		HeavyAppsCount:        15,
		HeavyAppsBytes:        120 * 1024 * 1024 * 1024,
		OrphanedAppsCount:     2,
		OrphanedBrowsersCount: 1,
		HeavyServicesCount:    3,
		ReclaimableJunkBytes:  800 * 1024 * 1024,
		BrowserCacheBytes:     3 * 1024 * 1024 * 1024,
		DevGamingCacheBytes:   2 * 1024 * 1024 * 1024,
	}
	score := computeDiagnosticScore(degraded, 2*1024*1024*1024)
	if score < 45 || score >= 85 {
		t.Fatalf("expected calibrated degraded score in [45, 85), got %d", score)
	}
}

func TestBrowserRunningDetectionAndCloseWhitelist(t *testing.T) {
	for _, valid := range []string{"chrome.exe", "BRAVE.EXE", "firefox.exe", "msedge.exe"} {
		if !isAllowedBrowserExe(valid) {
			t.Fatalf("expected browser executable %q to be allowed", valid)
		}
	}

	for _, invalid := range []string{"", "notepad.exe", "explorer.exe", "cmd.exe", `.\\chrome.exe`} {
		if isAllowedBrowserExe(invalid) {
			t.Fatalf("expected non-browser executable %q to be rejected", invalid)
		}
	}

	if err := closeBrowserProcess(t.Context(), "notepad.exe"); err == nil {
		t.Fatalf("expected closeBrowserProcess to reject notepad.exe")
	}
	if err := closeBrowserProcess(t.Context(), ""); err == nil {
		t.Fatalf("expected closeBrowserProcess to reject empty executable")
	}

	userDir := t.TempDir()
	cacheDir := filepath.Join(userDir, "Default", "Cache")
	if err := os.MkdirAll(cacheDir, 0o755); err != nil {
		t.Fatal(err)
	}

	specs := detectBrowserJunkSpecsWithRunning([]browserDef{
		{
			id:          "brave",
			name:        "Brave Browser",
			engine:      engineChromium,
			exeName:     "brave.exe",
			userDataDir: userDir,
			installedFn: func() bool { return true },
		},
	}, map[string]bool{"brave.exe": true})

	if len(specs) != 4 {
		t.Fatalf("expected 4 granular specs for installed browser, got %d", len(specs))
	}
	if specs[0].id != "browser_brave_cache" || specs[0].browserExe != "brave.exe" || !specs[0].browserRunning {
		t.Fatalf("expected browser_brave_cache running spec, got %+v", specs[0])
	}
}

func TestBrowserSQLiteInspectAndSelectiveClean(t *testing.T) {
	chromeRoot := t.TempDir()
	cacheDir := filepath.Join(chromeRoot, "Default", "Cache")
	gpuDir := filepath.Join(chromeRoot, "Default", "GPUCache")
	networkDir := filepath.Join(chromeRoot, "Default", "Network")
	for _, d := range []string{cacheDir, gpuDir, networkDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(cacheDir, "c1.bin"), []byte("12345"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(gpuDir, "g1.bin"), []byte("67890"), 0o600); err != nil {
		t.Fatal(err)
	}

	// Seed Chromium Cookies DB.
	cookiesPath := filepath.Join(networkDir, "Cookies")
	dbCookies, err := sql.Open("sqlite", cookiesPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := dbCookies.Exec(`
		CREATE TABLE cookies (host_key TEXT NOT NULL, name TEXT NOT NULL, value TEXT NOT NULL);
		INSERT INTO cookies VALUES ('.github.com', 'user_session', 'secret1'), ('github.com', 'logged_in', 'yes'), ('.ads.tracker.test', 'uid', '999');
	`); err != nil {
		t.Fatal(err)
	}
	_ = dbCookies.Close()

	// Seed Chromium History DB.
	historyPath := filepath.Join(chromeRoot, "Default", "History")
	dbHist, err := sql.Open("sqlite", historyPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := dbHist.Exec(`
		CREATE TABLE urls (id INTEGER PRIMARY KEY, url TEXT NOT NULL, visit_count INTEGER DEFAULT 1);
		CREATE TABLE visits (id INTEGER PRIMARY KEY, url INTEGER NOT NULL);
		INSERT INTO urls VALUES (1, 'https://github.com/org/repo', 5), (2, 'https://tracker.test/page', 2);
		INSERT INTO visits VALUES (10, 1), (11, 2);
	`); err != nil {
		t.Fatal(err)
	}
	_ = dbHist.Close()

	// Seed Chromium Web Data DB (forms + keywords to prove search keywords stay untouched).
	webDataPath := filepath.Join(chromeRoot, "Default", "Web Data")
	dbForms, err := sql.Open("sqlite", webDataPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := dbForms.Exec(`
		CREATE TABLE autofill (name TEXT NOT NULL, value TEXT NOT NULL);
		INSERT INTO autofill VALUES ('email', 'a@b.com'), ('email', 'c@d.com'), ('search', 'saken');
	`); err != nil {
		t.Fatal(err)
	}
	_ = dbForms.Close()

	// Seed Firefox places.sqlite with a bookmark and history visit.
	fxRoot := t.TempDir()
	fxProfile := filepath.Join(fxRoot, "abc.default-release")
	if err := os.MkdirAll(fxProfile, 0o755); err != nil {
		t.Fatal(err)
	}
	placesPath := filepath.Join(fxProfile, "places.sqlite")
	dbPlaces, err := sql.Open("sqlite", placesPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := dbPlaces.Exec(`
		CREATE TABLE moz_places (id INTEGER PRIMARY KEY, url TEXT NOT NULL, visit_count INTEGER DEFAULT 0, foreign_count INTEGER DEFAULT 0);
		CREATE TABLE moz_historyvisits (id INTEGER PRIMARY KEY, place_id INTEGER NOT NULL);
		CREATE TABLE moz_bookmarks (id INTEGER PRIMARY KEY, fk INTEGER);
		INSERT INTO moz_places VALUES (1, 'https://keep.bookmark.org/', 3, 1), (2, 'https://visited.only.org/', 4, 0);
		INSERT INTO moz_historyvisits VALUES (100, 1), (101, 2);
		INSERT INTO moz_bookmarks VALUES (10, 1);
	`); err != nil {
		t.Fatal(err)
	}
	_ = dbPlaces.Close()

	defs := []browserDef{
		{
			id:          "chrome",
			name:        "Google Chrome",
			engine:      engineChromium,
			exeName:     "chrome.exe",
			userDataDir: chromeRoot,
			installedFn: func() bool { return true },
		},
		{
			id:           "firefox",
			name:         "Mozilla Firefox",
			engine:       engineGecko,
			exeName:      "firefox.exe",
			userDataDir:  fxRoot,
			cacheDataDir: fxRoot,
			installedFn:  func() bool { return true },
		},
	}

	settings := DefaultSettings()
	ctx := t.Context()

	cacheInspect, err := inspectBrowserCategoryFromDefs(ctx, defs, nil, "browser_chrome_cache", settings)
	if err != nil || len(cacheInspect.Entries) != 2 {
		t.Fatalf("expected 2 cache folder entries, got err=%v entries=%+v", err, cacheInspect.Entries)
	}
	if got := formatCacheEntryLabel(filepath.Join(chromeRoot, "Default", "Service Worker", "CacheStorage"), chromeRoot); got != "Default / Service Worker" {
		t.Fatalf("expected 'Default / Service Worker', got %q", got)
	}
	if got := formatCacheEntryLabel(filepath.Join(chromeRoot, "Profile 1", "Service Worker", "CacheStorage"), chromeRoot); got != "Profile 1 / Service Worker" {
		t.Fatalf("expected 'Profile 1 / Service Worker', got %q", got)
	}

	cookieInspect, err := inspectBrowserCategoryFromDefs(ctx, defs, nil, "browser_chrome_cookies", settings)
	if err != nil || len(cookieInspect.Entries) != 2 || cookieInspect.Entries[0].Label != "github.com" || cookieInspect.Entries[0].ItemCount != 2 {
		t.Fatalf("unexpected cookie inspect: err=%v inspect=%+v", err, cookieInspect)
	}

	histInspect, err := inspectBrowserCategoryFromDefs(ctx, defs, nil, "browser_chrome_history", settings)
	if err != nil || len(histInspect.Entries) != 2 || histInspect.Entries[0].Label != "github.com" {
		t.Fatalf("unexpected history inspect: err=%v inspect=%+v", err, histInspect)
	}

	formsInspect, err := inspectBrowserCategoryFromDefs(ctx, defs, nil, "browser_chrome_forms", settings)
	if err != nil || len(formsInspect.Entries) != 2 || formsInspect.Entries[0].Label != "email" || formsInspect.Entries[0].ItemCount != 2 {
		t.Fatalf("unexpected forms inspect: err=%v inspect=%+v", err, formsInspect)
	}

	// Clean selectively: keep GPUCache, protect github.com in cookies & history, protect email in forms, clean Firefox history.
	_, err = cleanBrowserCategoriesFromDefs(ctx, defs, []BrowserCleanTarget{
		{CategoryID: "browser_chrome_cache", ExcludedIDs: []string{gpuDir}},
		{CategoryID: "browser_chrome_cookies", ExcludedIDs: []string{"github.com"}},
		{CategoryID: "browser_chrome_history", ExcludedIDs: []string{"github.com"}},
		{CategoryID: "browser_chrome_forms", ExcludedIDs: []string{"email"}},
		{CategoryID: "browser_firefox_history"},
	}, settings)
	if err != nil {
		t.Fatalf("cleanBrowserCategoriesFromDefs failed: %v", err)
	}

	if fileExists(filepath.Join(cacheDir, "c1.bin")) {
		t.Fatalf("expected c1.bin in Cache to be removed")
	}
	if !fileExists(filepath.Join(gpuDir, "g1.bin")) {
		t.Fatalf("expected excluded GPUCache file g1.bin to survive")
	}

	// Verify github.com cookies survived and tracker cookie was deleted.
	verifyDB, err := sql.Open("sqlite", cookiesPath)
	if err != nil {
		t.Fatal(err)
	}
	var remainingCookies int
	if err := verifyDB.QueryRow("SELECT COUNT(*) FROM cookies").Scan(&remainingCookies); err != nil || remainingCookies != 2 {
		t.Fatalf("expected 2 protected github.com cookies remaining, got count=%d err=%v", remainingCookies, err)
	}
	_ = verifyDB.Close()

	// Verify github.com URL survived and tracker URL was deleted.
	verifyHist, err := sql.Open("sqlite", historyPath)
	if err != nil {
		t.Fatal(err)
	}
	var remainingURLs int
	if err := verifyHist.QueryRow("SELECT COUNT(*) FROM urls").Scan(&remainingURLs); err != nil || remainingURLs != 1 {
		t.Fatalf("expected 1 protected URL remaining, got count=%d err=%v", remainingURLs, err)
	}
	_ = verifyHist.Close()

	// Verify email autofill entries survived while search was cleared.
	verifyForms, err := sql.Open("sqlite", webDataPath)
	if err != nil {
		t.Fatal(err)
	}
	var remainingForms int
	if err := verifyForms.QueryRow("SELECT COUNT(*) FROM autofill").Scan(&remainingForms); err != nil || remainingForms != 2 {
		t.Fatalf("expected 2 protected email autofill rows remaining, got count=%d err=%v", remainingForms, err)
	}
	_ = verifyForms.Close()

	// Verify Firefox places.sqlite cleared visits while preserving the bookmarked moz_places row.
	verifyFx, err := sql.Open("sqlite", placesPath)
	if err != nil {
		t.Fatal(err)
	}
	var visitsLeft, bookmarksLeft, placesLeft int
	_ = verifyFx.QueryRow("SELECT COUNT(*) FROM moz_historyvisits").Scan(&visitsLeft)
	_ = verifyFx.QueryRow("SELECT COUNT(*) FROM moz_bookmarks").Scan(&bookmarksLeft)
	_ = verifyFx.QueryRow("SELECT COUNT(*) FROM moz_places").Scan(&placesLeft)
	_ = verifyFx.Close()
	if visitsLeft != 0 || bookmarksLeft != 1 || placesLeft != 1 {
		t.Fatalf("expected Firefox history cleared while bookmark kept: visits=%d bookmarks=%d places=%d", visitsLeft, bookmarksLeft, placesLeft)
	}

	// Empty autofill table should fall back to listing the physical Web Data file rather than 0 entries.
	emptyFormsDir := t.TempDir()
	emptyProfile := filepath.Join(emptyFormsDir, "Default")
	if err := os.MkdirAll(emptyProfile, 0o755); err != nil {
		t.Fatal(err)
	}
	emptyWebData := filepath.Join(emptyProfile, "Web Data")
	dbEmpty, err := sql.Open("sqlite", emptyWebData)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := dbEmpty.Exec(`CREATE TABLE autofill (name TEXT NOT NULL, value TEXT NOT NULL);`); err != nil {
		t.Fatal(err)
	}
	_ = dbEmpty.Close()

	emptyInspect, err := inspectBrowserCategoryFromDefs(ctx, []browserDef{
		{
			id:          "chrome",
			name:        "Google Chrome",
			engine:      engineChromium,
			exeName:     "chrome.exe",
			userDataDir: emptyFormsDir,
			installedFn: func() bool { return true },
		},
	}, nil, "browser_chrome_forms", settings)
	if err != nil || len(emptyInspect.Entries) != 1 || emptyInspect.Entries[0].Label != "Default / Web Data" || emptyInspect.Entries[0].SizeBytes <= 0 {
		t.Fatalf("expected physical Web Data fallback entry, got err=%v inspect=%+v", err, emptyInspect)
	}
}

func TestPreviewUninstallCommand(t *testing.T) {
	dir := t.TempDir()
	realExe := filepath.Join(dir, "unins000.exe")
	if err := os.WriteFile(realExe, []byte("stub"), 0o600); err != nil {
		t.Fatal(err)
	}

	innoApp := InstalledApp{
		Name:            "Demo Inno App",
		UninstallString: `"` + realExe + `"`,
	}
	innoQuiet := previewUninstallCommand(innoApp, true)
	if !innoQuiet.ExistsOnDisk ||
		!strings.Contains(innoQuiet.Command, "/VERYSILENT") ||
		!strings.Contains(innoQuiet.Command, "/SUPPRESSMSGBOXES") ||
		!strings.Contains(innoQuiet.Command, "/NORESTART") {
		t.Fatalf("unexpected Inno quiet preview: %+v", innoQuiet)
	}

	nsisExe := filepath.Join(dir, "uninstall.exe")
	if err := os.WriteFile(nsisExe, []byte("stub"), 0o600); err != nil {
		t.Fatal(err)
	}
	nsisApp := InstalledApp{
		Name:            "Demo NSIS App",
		UninstallString: `"` + nsisExe + `"`,
	}
	if _, strictOK := buildQuietUninstallCommand(nsisApp); strictOK {
		t.Fatalf("expected NSIS uninstall.exe not to qualify as strict Quiet Ready")
	}
	nsisQuiet := previewUninstallCommand(nsisApp, true)
	if !nsisQuiet.ExistsOnDisk || !strings.HasSuffix(nsisQuiet.Command, "/S") {
		t.Fatalf("expected best-effort /S preview for NSIS context menu quiet mode, got %+v", nsisQuiet)
	}

	msiApp := InstalledApp{
		Name:            "Demo MSI App",
		UninstallString: "MsiExec.exe /I{11111111-2222-3333-4444-555555555555}",
	}
	msiQuiet := previewUninstallCommand(msiApp, true)
	if !msiQuiet.ExistsOnDisk || !strings.Contains(msiQuiet.Command, "/X{11111111-2222-3333-4444-555555555555} /qn /norestart") {
		t.Fatalf("unexpected MSI quiet preview: %+v", msiQuiet)
	}

	missingApp := InstalledApp{
		Name:            "Missing Uninstaller",
		UninstallString: `"` + filepath.Join(dir, "missing_uninst.exe") + `"`,
	}
	missingStd := previewUninstallCommand(missingApp, false)
	if missingStd.ExistsOnDisk {
		t.Fatalf("expected missing uninstaller ExistsOnDisk=false, got %+v", missingStd)
	}

	steamApp := InstalledApp{
		Name:            "Steam Game",
		UninstallString: "steam://uninstall/570",
	}
	if !previewUninstallCommand(steamApp, false).ExistsOnDisk {
		t.Fatalf("expected steam:// protocol preview to report ExistsOnDisk=true")
	}
}

func TestCleanVendorName(t *testing.T) {
	cases := map[string]string{
		"Valve Corporation":     "Valve",
		"Discord Inc.":          "Discord",
		"JetBrains s.r.o.":      "JetBrains",
		"Mozilla":               "Mozilla",
		"Microsoft Corporation": "", // "microsoft" is a generic tokenStopWord
	}
	for input, want := range cases {
		if got := cleanVendorName(input); got != want {
			t.Fatalf("cleanVendorName(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestIsIgnorableSurveyProcess(t *testing.T) {
	for _, ignorable := range []string{`C:\Program Files\Google\Chrome\Application\chrome.exe`, `msedge.exe`, `explorer.exe`} {
		if !isIgnorableSurveyProcess(ignorable) {
			t.Fatalf("expected %q to be ignorable survey/browser process", ignorable)
		}
	}
	for _, installer := range []string{`C:\Temp\unins000.exe`, `msiexec.exe`, `C:\Temp\au_.exe`} {
		if isIgnorableSurveyProcess(installer) {
			t.Fatalf("expected %q not to be ignored during uninstall wait", installer)
		}
	}
}

func TestRunAndWaitForProcessTreeWaitsForChild(t *testing.T) {
	cmdPath, err := execLookPathForTest("cmd.exe")
	if err != nil {
		t.Skip("cmd.exe unavailable")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	start := time.Now()
	// Parent cmd.exe exits immediately after spawning timeout/ping child process (~1s).
	code, err := runAndWaitForProcessTree(ctx, cmdPath, `cmd.exe /c start /b "" ping -n 2 127.0.0.1 >nul`, true)
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("runAndWaitForProcessTree failed: %v", err)
	}
	if code != 0 {
		t.Fatalf("expected exit code 0, got %d", code)
	}
	if elapsed < 500*time.Millisecond {
		t.Fatalf("expected process tree wait >= 500ms for child process, finished too early in %v", elapsed)
	}
}

func execLookPathForTest(name string) (string, error) {
	winDir := windowsRootDir()
	candidate := filepath.Join(winDir, "System32", name)
	if fileExists(candidate) {
		return candidate, nil
	}
	return "", os.ErrNotExist
}

func TestDetectOrphanedAppChecksBothFolderAndUninstaller(t *testing.T) {
	dir := t.TempDir()
	existingExe := filepath.Join(dir, "uninst.exe")
	if err := os.WriteFile(existingExe, []byte("ok"), 0o600); err != nil {
		t.Fatal(err)
	}
	missingExe := filepath.Join(dir, "missing-uninst.exe")
	missingDir := filepath.Join(dir, "removed-folder")

	// Folder exists on disk, but uninstaller binary is missing -> orphaned ghost entry.
	if !detectOrphanedApp(InstalledApp{
		Name:            "Ghost Uninstaller",
		InstallLocation: dir,
		UninstallString: `"` + missingExe + `" /S`,
	}) {
		t.Fatalf("expected app with existing folder and missing uninstaller binary to be orphaned")
	}

	// Both folder and uninstaller binary exist -> healthy app.
	if detectOrphanedApp(InstalledApp{
		Name:            "Healthy App",
		InstallLocation: dir,
		UninstallString: `"` + existingExe + `" /S`,
	}) {
		t.Fatalf("expected healthy app not to be orphaned")
	}

	// Missing install folder with msiexec -> orphaned.
	if !detectOrphanedApp(InstalledApp{
		Name:            "Broken MSI App",
		InstallLocation: missingDir,
		UninstallString: `MsiExec.exe /X{11111111-1111-1111-1111-111111111111}`,
	}) {
		t.Fatalf("expected app with missing install folder to be orphaned")
	}
}

func TestInstallDateNormalizationFallbackAndArchDetection(t *testing.T) {
	dateCases := map[string]string{
		"20260925":   "2026-09-25",
		"2025-07-21": "2025-07-21",
		"07/21/2025": "2025-07-21",
		"20269999":   "",
		"invalid":    "",
		"":           "",
	}
	for input, want := range dateCases {
		if got := normalizeInstallDate(input); got != want {
			t.Fatalf("normalizeInstallDate(%q) = %q, want %q", input, got, want)
		}
	}

	appDir := t.TempDir()
	exePath := filepath.Join(appDir, "app.exe")
	if err := os.WriteFile(exePath, []byte("ok"), 0o600); err != nil {
		t.Fatal(err)
	}
	if d := resolveDiskInstallDate(InstalledApp{InstallLocation: appDir}); len(d) != 10 || d[4] != '-' || d[7] != '-' {
		t.Fatalf("expected YYYY-MM-DD from InstallLocation, got %q", d)
	}
	if d := resolveDiskInstallDate(InstalledApp{UninstallString: `"` + exePath + `" /S`}); len(d) != 10 || d[4] != '-' || d[7] != '-' {
		t.Fatalf("expected YYYY-MM-DD from UninstallString parent dir, got %q", d)
	}

	if got := detectAppArch(InstalledApp{
		RegistryKey: `HKLM\SOFTWARE\WOW6432Node\Microsoft\Windows\CurrentVersion\Uninstall\WinRAR`,
	}, "64-bit"); got != "32-bit" {
		t.Fatalf("expected 32-bit for WOW6432Node key, got %q", got)
	}
	if got := detectAppArch(InstalledApp{
		InstallLocation: `C:\Program Files (x86)\WinRAR`,
	}, ""); got != "32-bit" {
		t.Fatalf("expected 32-bit for Program Files (x86), got %q", got)
	}
	if got := detectAppArch(InstalledApp{
		RegistryKey:     `HKCU\SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall\Zoom`,
		InstallLocation: `C:\Users\Demo\AppData\Roaming\Zoom\bin`,
	}, "64-bit"); got != "64-bit" {
		t.Fatalf("expected 64-bit for AppData HKCU app, got %q", got)
	}
}

func TestSettingsExcludedRegistryNormalizationAndProcessDirs(t *testing.T) {
	cfg := DefaultSettings()
	cfg.ExcludedRegistryKeys = []string{`HKEY_LOCAL_MACHINE\SOFTWARE\CustomVendor`}

	excludedItem := LeftoverItem{
		Kind: LeftoverRegistry,
		Path: `HKLM\SOFTWARE\CustomVendor\App`,
	}
	if !isLeftoverExcluded(excludedItem, cfg) {
		t.Fatalf("expected HKEY_LOCAL_MACHINE exclusion to match HKLM leftover item")
	}

	allowedItem := LeftoverItem{
		Kind: LeftoverRegistry,
		Path: `HKLM\SOFTWARE\OtherVendor\App`,
	}
	if isLeftoverExcluded(allowedItem, cfg) {
		t.Fatalf("did not expect unrelated registry item to be excluded")
	}

	dirs := appProcessStopDirs(InstalledApp{
		InstallLocation: `C:\Apps\Demo`,
		OpenLocation:    `C:\Apps\Demo\`,
		UninstallString: `"C:\Windows\System32\msiexec.exe" /X{11111111-1111-1111-1111-111111111111}`,
	})
	if len(dirs) != 1 || !strings.EqualFold(dirs[0], filepath.Clean(`C:\Apps\Demo`)) {
		t.Fatalf("expected single deduplicated unprotected stop dir, got %+v", dirs)
	}
}

func TestOrphanedRegistryHelpersAndBackupSafety(t *testing.T) {
	for _, protectedVendor := range []string{"Microsoft", "Windows", "Intel", "AMD", "NVIDIA", "Classes", "Policies", "WOW6432Node"} {
		if !isOrphanRegistryWhitelisted(protectedVendor) {
			t.Fatalf("expected %q to be protected/whitelisted for orphan registry scanning", protectedVendor)
		}
	}
	if isOrphanRegistryWhitelisted("GhostVendorApp") {
		t.Fatalf("did not expect GhostVendorApp to be whitelisted")
	}

	paths := extractDiskPathsFromRegValue(`"C:\Tools\GhostVendor\app.exe",0`)
	if len(paths) == 0 || !strings.EqualFold(paths[0], `C:\Tools\GhostVendor\app.exe`) {
		t.Fatalf("expected extracted path C:\\Tools\\GhostVendor\\app.exe, got %+v", paths)
	}
	if len(extractDiskPathsFromRegValue(`C:\Program Files\WindowsApps\Foo_1.0\foo.exe`)) != 0 {
		t.Fatalf("expected WindowsApps path to be ignored")
	}
	if len(extractDiskPathsFromRegValue(`https://example.com`)) != 0 {
		t.Fatalf("expected URL to be ignored")
	}

	rawValTarget := `regval::HKCU\Software\Classes\Local Settings\Software\Microsoft\Windows\Shell\MuiCache|C:\Old\Ghost.exe.FriendlyAppName`
	k, v, ok := parseRegValTarget(rawValTarget)
	if !ok || !strings.Contains(k, "MuiCache") || v != `C:\Old\Ghost.exe.FriendlyAppName` {
		t.Fatalf("unexpected parseRegValTarget result: ok=%v k=%q v=%q", ok, k, v)
	}
	if isSafeOrphanRegistryDeleteTarget(`HKCU\Software\Microsoft`) || isSafeOrphanRegistryDeleteTarget(`HKCU\Software`) {
		t.Fatalf("expected protected root/vendor registry key deletion to be blocked")
	}
	if !isSafeOrphanRegistryDeleteTarget(`HKCU\Software\GhostVendorApp`) {
		t.Fatalf("expected non-whitelisted app key HKCU\\Software\\GhostVendorApp to be allowed")
	}
}

func TestHunterSettingsDefaultsAndTooltipSubline(t *testing.T) {
	// Legacy config JSON lacking Target Lock capture fields should keep defaults when unmarshaled onto DefaultSettings.
	cfg := DefaultSettings()
	legacyJSON := `{"language":"es","askBackupOnUninstall":false}`
	if err := json.Unmarshal([]byte(legacyJSON), &cfg); err != nil {
		t.Fatalf("failed to unmarshal legacy config JSON: %v", err)
	}
	if cfg.Language != "es" || cfg.AskBackupOnUninstall {
		t.Fatalf("expected legacy fields to override defaults, got lang=%q ask=%v", cfg.Language, cfg.AskBackupOnUninstall)
	}
	if !cfg.HunterMinimizeWindow || !cfg.HunterShowTooltip || !cfg.HunterAllowPortableCleanup || cfg.HunterClickAction != "menu" {
		t.Fatalf("expected missing Target Lock keys to retain defaults, got min=%v tip=%v portable=%v action=%q",
			cfg.HunterMinimizeWindow, cfg.HunterShowTooltip, cfg.HunterAllowPortableCleanup, cfg.HunterClickAction)
	}

	if got := formatHunterTooltipSubline(&hunterTarget{PID: 4321, Publisher: "Acme Corp"}); got != "PID 4321 · Acme Corp" {
		t.Fatalf("unexpected PID+publisher tooltip subline: %q", got)
	}
	if got := formatHunterTooltipSubline(&hunterTarget{PID: 9001}); got != "PID 9001" {
		t.Fatalf("unexpected PID-only tooltip subline: %q", got)
	}
	if got := formatHunterTooltipSubline(&hunterTarget{PID: 0, Publisher: "Desktop shortcut"}); got != "Desktop shortcut" {
		t.Fatalf("unexpected shortcut tooltip subline: %q", got)
	}
}

func TestGetHunterStringsAllLocales(t *testing.T) {
	seenTitles := make(map[string]string)
	for _, tc := range []struct {
		raw        string
		wantTarget string
	}{
		{raw: "en", wantTarget: "Target"},
		{raw: "es", wantTarget: "Objetivo"},
		{raw: "pt-BR", wantTarget: "Alvo"},
		{raw: "zh-CN", wantTarget: "目标"},
		{raw: "ja", wantTarget: "ターゲット"},
		{raw: "ru", wantTarget: "Цель"},
	} {
		s := getHunterStrings(tc.raw)
		if s.TooltipTarget != tc.wantTarget {
			t.Fatalf("getHunterStrings(%q).TooltipTarget = %q, want %q", tc.raw, s.TooltipTarget, tc.wantTarget)
		}
		if s.UninstallAndTrace == "" || s.KillAndDelete == "" || s.PortableDisabledMsg == "" {
			t.Fatalf("getHunterStrings(%q) returned empty required field", tc.raw)
		}
		if prev, exists := seenTitles[s.ExitHunterMode]; exists && tc.raw != "en" {
			t.Fatalf("duplicate ExitHunterMode for %q and %q: %q", tc.raw, prev, s.ExitHunterMode)
		}
		seenTitles[s.ExitHunterMode] = tc.raw
	}
}
