//go:build windows

package system

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestBrowserCookiesPreservesExtensionsSubdomainsSentinelAndRunning(t *testing.T) {
	chromeUser := filepath.Join(t.TempDir(), "ChromeUserData")
	chromeDef := filepath.Join(chromeUser, "Default")
	chromeNetwork := filepath.Join(chromeDef, "Network")
	chromeExtIDB := filepath.Join(chromeDef, "IndexedDB", "chrome-extension_abcdefghijklmnop_0.indexeddb.leveldb")
	chromeSiteIDB := filepath.Join(chromeDef, "IndexedDB", "https_tracker.example_0.indexeddb.leveldb")

	fxUser := filepath.Join(t.TempDir(), "FxProfiles")
	fxProf := filepath.Join(fxUser, "abc123.default-release")
	fxExtStorage := filepath.Join(fxProf, "storage", "default", "moz-extension+++wallet-uuid-123")
	fxSiteStorage := filepath.Join(fxProf, "storage", "default", "https+++tracker.example")

	for _, dir := range []string{chromeNetwork, chromeExtIDB, chromeSiteIDB, fxExtStorage, fxSiteStorage} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	chromeExtFile := filepath.Join(chromeExtIDB, "000001.ldb")
	chromeSiteFile := filepath.Join(chromeSiteIDB, "000001.ldb")
	fxExtFile := filepath.Join(fxExtStorage, "idb.sqlite")
	fxSiteFile := filepath.Join(fxSiteStorage, "idb.sqlite")
	for _, f := range []string{chromeExtFile, chromeSiteFile, fxExtFile, fxSiteFile} {
		if err := os.WriteFile(f, []byte("ext-or-site-data"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	cookiesDBPath := filepath.Join(chromeNetwork, "Cookies")
	cdb, err := sql.Open("sqlite", cookiesDBPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, stmt := range []string{
		"CREATE TABLE cookies (host_key TEXT, name TEXT, value TEXT)",
		"INSERT INTO cookies VALUES ('accounts.google.com', 'SID', '1')",
		"INSERT INTO cookies VALUES ('www.google.com', 'NID', '2')",
		"INSERT INTO cookies VALUES ('tracker.example', 'id', '3')",
	} {
		if _, err := cdb.Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}
	_ = cdb.Close()

	defs := []browserDef{
		{
			id:          "chrome",
			name:        "Google Chrome",
			engine:      engineChromium,
			exeName:     "chrome.exe",
			userDataDir: chromeUser,
			installedFn: func() bool { return true },
		},
		{
			id:           "firefox",
			name:         "Mozilla Firefox",
			engine:       engineGecko,
			exeName:      "firefox.exe",
			userDataDir:  fxUser,
			cacheDataDir: fxUser,
			installedFn:  func() bool { return true },
		},
	}

	ctx := t.Context()
	settings := DefaultSettings()

	// 1. Running browser guard skips SQLite / cookie cleaning cleanly.
	runningRes, err := cleanBrowserCategoriesFromDefsWithProgress(ctx, defs, map[string]bool{"chrome.exe": true}, []BrowserCleanTarget{
		{CategoryID: "browser_chrome_cookies"},
	}, settings, nil)
	if err != nil {
		t.Fatalf("cleanBrowserCategoriesFromDefsWithProgress running: %v", err)
	}
	if runningRes.SkippedCount != 1 {
		t.Fatalf("expected running chrome cookies skipped=1, got %+v", runningRes)
	}

	// 2. excludeAllSentinel prevents deleting any cookies even beyond inspection cap.
	if _, err := cleanBrowserCategoriesFromDefs(ctx, defs, []BrowserCleanTarget{
		{CategoryID: "browser_chrome_cookies", ExcludedIDs: []string{"accounts.google.com", excludeAllSentinel}},
	}, settings); err != nil {
		t.Fatalf("sentinel clean failed: %v", err)
	}

	// 3. Protecting google.com preserves BOTH accounts.google.com and www.google.com while deleting tracker.example,
	// and preserves chrome-extension_* and moz-extension+++* extension storage on BOTH selective & full clean.
	if _, err := cleanBrowserCategoriesFromDefs(ctx, defs, []BrowserCleanTarget{
		{CategoryID: "browser_chrome_cookies", ExcludedIDs: []string{"google.com"}},
		{CategoryID: "browser_firefox_cookies"},
	}, settings); err != nil {
		t.Fatalf("selective/full browser cookie clean failed: %v", err)
	}

	verifyDB, err := sql.Open("sqlite", cookiesDBPath)
	if err != nil {
		t.Fatal(err)
	}
	var remaining int
	if err := verifyDB.QueryRow("SELECT COUNT(*) FROM cookies").Scan(&remaining); err != nil || remaining != 2 {
		t.Fatalf("expected 2 protected google.com subdomain cookies remaining, got count=%d err=%v", remaining, err)
	}
	_ = verifyDB.Close()

	if !fileExists(chromeExtFile) {
		t.Fatalf("expected Chrome extension IndexedDB file to be preserved: %s", chromeExtFile)
	}
	if fileExists(chromeSiteFile) {
		t.Fatalf("expected unprotected Chrome site IndexedDB file to be cleaned: %s", chromeSiteFile)
	}
	if !fileExists(fxExtFile) {
		t.Fatalf("expected Firefox moz-extension storage file to be preserved: %s", fxExtFile)
	}
	if fileExists(fxSiteFile) {
		t.Fatalf("expected unprotected Firefox site storage file to be cleaned: %s", fxSiteFile)
	}
}

func TestRunningCustomBrowserNotMarkedOrphaned(t *testing.T) {
	fxUser := t.TempDir()
	defs := []browserDef{
		{
			id:           "firefox",
			name:         "Portable Firefox",
			engine:       engineGecko,
			exeName:      "firefox.exe",
			userDataDir:  fxUser,
			cacheDataDir: fxUser,
			installedFn:  func() bool { return false },
		},
	}

	specs := detectBrowserJunkSpecsWithRunning(defs, map[string]bool{"firefox.exe": true})
	for _, spec := range specs {
		if spec.orphaned || spec.id == "browser_firefox_orphaned" {
			t.Fatalf("expected running custom-path browser NOT to be marked orphaned, got %+v", spec)
		}
	}
}

func TestCleanJunkRefusesSensitiveBrowserCategories(t *testing.T) {
	specs := buildSmartBrowserJunkSpecs()
	var nonCacheBrowserID string
	for _, sp := range specs {
		if sp.group == "browser" && sp.id != "" && !bytes.HasSuffix([]byte(sp.id), []byte("_cache")) {
			nonCacheBrowserID = sp.id
			break
		}
	}
	if nonCacheBrowserID == "" {
		t.Skip("no non-cache browser junk categories discovered on host")
	}

	res, err := cleanJunkCategoriesWithProgress(context.Background(), []string{nonCacheBrowserID}, DefaultSettings(), nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.FailedCount == 0 || len(res.Errors) == 0 {
		t.Fatalf("expected CleanJunk to refuse direct deletion of sensitive browser category %q, got %+v", nonCacheBrowserID, res)
	}
}

func TestScanDuplicateFilesIgnoresHardlinksAndHonorsCancel(t *testing.T) {
	dir := t.TempDir()
	payload := bytes.Repeat([]byte("Z"), 16*1024)
	orig := filepath.Join(dir, "original.bin")
	hardlink := filepath.Join(dir, "hardlink.bin")

	if err := os.WriteFile(orig, payload, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(orig, hardlink); err != nil {
		t.Fatalf("os.Link failed: %v", err)
	}

	report, err := scanDuplicateFilesWithMinBytes(context.Background(), dir, 8*1024)
	if err != nil {
		t.Fatalf("scanDuplicateFilesWithMinBytes: %v", err)
	}
	if report.TotalGroups != 0 || len(report.Groups) != 0 {
		t.Fatalf("expected NTFS hardlink pair to be ignored (0 groups), got %+v", report.Groups)
	}

	cCtx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, hErr := hashFileFull(cCtx, orig); !errors.Is(hErr, context.Canceled) {
		t.Fatalf("expected context.Canceled from hashFileFull, got %v", hErr)
	}
}

func TestMatchFolderTokensDowngradesGenericRuntimesAndBlocksSubstrings(t *testing.T) {
	exact := buildExactNameSet("Python 3.11 (64-bit)", "")
	tokens := extractMatchTokens("Python 3.11 (64-bit)", "Python Software Foundation", "")

	if risk, matched := matchFolderTokens("Python", tokens, exact); !matched || risk != RiskReview {
		t.Fatalf("expected generic folder 'Python' to downgrade to RiskReview, got matched=%v risk=%s", matched, risk)
	}
	if _, matched := matchFolderTokens("OBS Studio", extractMatchTokens("Android Studio", "", ""), nil); matched {
		t.Fatalf("did not expect generic substring 'studio' to match 'OBS Studio'")
	}
	if _, matched := matchFolderTokens("GitHub Desktop", extractMatchTokens("Nextcloud Desktop", "", ""), nil); matched {
		t.Fatalf("did not expect generic substring 'desktop' to match 'GitHub Desktop'")
	}
}
