package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"saken/internal/system"
)

func TestBeginOpExclusiveAndConcurrent(t *testing.T) {
	app := &App{}

	ctx1, finish1, err := app.beginOp("quickClean", "quickClean", true)
	if err != nil {
		t.Fatalf("expected first exclusive op to succeed, got %v", err)
	}
	if ctx1.Err() != nil {
		t.Fatalf("expected active op context, got %v", ctx1.Err())
	}

	if _, _, err := app.beginOp("quickClean", "quickClean", true); err == nil {
		t.Fatal("expected duplicate exclusive op to fail")
	}

	_, finish2, err := app.beginOp("startup:edge", "startup", false)
	if err != nil {
		t.Fatalf("expected concurrent op in different group to succeed, got %v", err)
	}

	groups := app.activeOpGroups()
	if len(groups) != 2 || groups[0] != "quickClean" || groups[1] != "startup" {
		t.Fatalf("unexpected activeOpGroups: %#v", groups)
	}

	finish1()
	finish2()

	if len(app.activeOpGroups()) != 0 {
		t.Fatalf("expected no active ops after finish, got %#v", app.activeOpGroups())
	}

	if _, finish3, err := app.beginOp("quickClean", "quickClean", true); err != nil {
		t.Fatalf("expected exclusive op to re-acquire after finish, got %v", err)
	} else {
		finish3()
	}
}

func TestCancelOperationByKeyAndGroup(t *testing.T) {
	app := &App{}

	devCtx, finishDev, err := app.beginOp("devCaches", "spaceRadar", true)
	if err != nil {
		t.Fatalf("beginOp devCaches: %v", err)
	}
	defer finishDev()

	trashCtx, finishTrash, err := app.beginOp("trashFiles", "spaceRadar", true)
	if err != nil {
		t.Fatalf("beginOp trashFiles: %v", err)
	}
	defer finishTrash()

	otherCtx, finishOther, err := app.beginOp("orphaned", "orphaned", true)
	if err != nil {
		t.Fatalf("beginOp orphaned: %v", err)
	}
	defer finishOther()

	if err := app.CancelOperation("spaceRadar"); err != nil {
		t.Fatalf("CancelOperation spaceRadar: %v", err)
	}

	if devCtx.Err() == nil || trashCtx.Err() == nil {
		t.Fatal("expected all spaceRadar group operations to be cancelled")
	}
	if otherCtx.Err() != nil {
		t.Fatalf("expected unrelated orphaned op to stay active, got %v", otherCtx.Err())
	}

	if err := app.CancelOperation("orphaned"); err != nil {
		t.Fatalf("CancelOperation orphaned: %v", err)
	}
	if otherCtx.Err() == nil {
		t.Fatal("expected orphaned op to be cancelled by key")
	}
}

func TestBeforeCloseGuardsActiveOpsAndForceQuit(t *testing.T) {
	app := &App{
		provider: system.NewProvider(),
	}

	if app.beforeClose(nil) {
		t.Fatal("expected beforeClose to allow closing when no ops are active")
	}

	ctx, finish, err := app.beginOp("restorePoint", "uninstaller", true)
	if err != nil {
		t.Fatalf("beginOp restorePoint: %v", err)
	}

	if !app.beforeClose(nil) {
		t.Fatal("expected beforeClose to block while op is active")
	}

	if err := app.ConfirmForceQuit(); err != nil {
		t.Fatalf("ConfirmForceQuit: %v", err)
	}
	if ctx.Err() == nil {
		t.Fatal("expected ConfirmForceQuit to cancel active op contexts")
	}
	if app.beforeClose(nil) {
		t.Fatal("expected beforeClose to allow exit once ConfirmForceQuit was confirmed")
	}

	finish()

	// Starting a new operation after an aborted/reused state clears forceQuit.
	_, finishNext, err := app.beginOp("quickClean", "quickClean", true)
	if err != nil {
		t.Fatalf("beginOp quickClean: %v", err)
	}
	if !app.beforeClose(nil) {
		t.Fatal("expected forceQuit flag to reset when a new operation starts")
	}
	finishNext()
}

func TestCleanupHistoryRecordAndClear(t *testing.T) {
	tmp := t.TempDir()
	app := &App{
		historyPathOverride: filepath.Join(tmp, "history.json"),
	}

	// Empty results should not pollute history.
	app.recordCleanupHistory("quickClean", "", system.CleanResult{})

	app.recordCleanupHistory("quickClean", "", system.CleanResult{
		RemovedCount: 12,
		FreedBytes:   2048,
	})
	app.recordCleanupHistory("leftovers", "Example App", system.CleanResult{
		RemovedCount: 3,
		FreedBytes:   4096,
		SkippedCount: 1,
		BackupPath:   filepath.Join(tmp, "example.reg"),
	})

	summary, err := app.GetCleanupHistory()
	if err != nil {
		t.Fatalf("GetCleanupHistory: %v", err)
	}
	if summary.TotalSessions != 2 {
		t.Fatalf("expected 2 sessions, got %d", summary.TotalSessions)
	}
	if summary.TotalFreedBytes != 6144 {
		t.Fatalf("expected 6144 freed bytes, got %d", summary.TotalFreedBytes)
	}
	if summary.TotalRemovedCount != 15 {
		t.Fatalf("expected 15 removed items, got %d", summary.TotalRemovedCount)
	}
	if summary.Entries[0].Operation != "leftovers" || summary.Entries[0].Subject != "Example App" {
		t.Fatalf("expected newest entry first, got %#v", summary.Entries[0])
	}

	if err := app.ClearCleanupHistory(); err != nil {
		t.Fatalf("ClearCleanupHistory: %v", err)
	}
	cleared, err := app.GetCleanupHistory()
	if err != nil {
		t.Fatalf("GetCleanupHistory after clear: %v", err)
	}
	if cleared.TotalSessions != 0 || len(cleared.Entries) != 0 {
		t.Fatalf("expected empty history after clear, got %#v", cleared)
	}
}

func TestRegistryBackupListDeletePurgeAndTraversalGuard(t *testing.T) {
	backupDir := t.TempDir()
	app := &App{
		backupDirOverride: backupDir,
	}

	recentPath := filepath.Join(backupDir, "orphaned_registry_20261127_211933.reg")
	oldPath := filepath.Join(backupDir, "leftovers_old_20260901_100000.reg")
	ignoredPath := filepath.Join(backupDir, "notes.txt")

	for _, p := range []string{recentPath, oldPath, ignoredPath} {
		if err := os.WriteFile(p, []byte("Windows Registry Editor Version 5.00\r\n"), 0o644); err != nil {
			t.Fatalf("WriteFile %s: %v", p, err)
		}
	}
	oldTime := time.Now().Add(-45 * 24 * time.Hour)
	if err := os.Chtimes(oldPath, oldTime, oldTime); err != nil {
		t.Fatalf("Chtimes old backup: %v", err)
	}

	items, err := app.ListRegistryBackups()
	if err != nil {
		t.Fatalf("ListRegistryBackups: %v", err)
	}
	if len(items) != 2 {
		t.Fatalf("expected 2 .reg backups, got %d", len(items))
	}
	if items[0].FileName != "orphaned_registry_20261127_211933.reg" || items[0].Label != "orphaned registry" {
		t.Fatalf("unexpected first backup item: %#v", items[0])
	}
	if items[1].AgeDays < 44 {
		t.Fatalf("expected old backup age >= 44 days, got %d", items[1].AgeDays)
	}

	for _, badName := range []string{"../evil.reg", `sub\file.reg`, "notes.txt", ""} {
		if err := app.DeleteRegistryBackup(badName); err == nil {
			t.Fatalf("expected error for invalid backup name %q", badName)
		}
	}

	purged, err := app.PurgeOldRegistryBackups(30)
	if err != nil {
		t.Fatalf("PurgeOldRegistryBackups: %v", err)
	}
	if purged != 1 {
		t.Fatalf("expected 1 purged old backup, got %d", purged)
	}

	remaining, err := app.ListRegistryBackups()
	if err != nil {
		t.Fatalf("ListRegistryBackups after purge: %v", err)
	}
	if len(remaining) != 1 || remaining[0].FileName != "orphaned_registry_20261127_211933.reg" {
		t.Fatalf("unexpected remaining backups: %#v", remaining)
	}

	if err := app.DeleteRegistryBackup(remaining[0].FileName); err != nil {
		t.Fatalf("DeleteRegistryBackup: %v", err)
	}
	finalList, err := app.ListRegistryBackups()
	if err != nil {
		t.Fatalf("ListRegistryBackups final: %v", err)
	}
	if len(finalList) != 0 {
		t.Fatalf("expected 0 backups after delete, got %#v", finalList)
	}
}

func TestNormalizeSettingsDefaultsAndBounds(t *testing.T) {
	dirty := system.AppSettings{
		Language:                    "fr",
		Theme:                       "neon",
		DefaultViewMode:             "cards",
		HeavyThresholdMB:            -50,
		WindowsAppsHeavyThresholdMB: -10,
		HunterOpacity:               33,
		HunterClickAction:           "nuke",
		JunkIgnoreRecentHours:       -4,
	}

	got := normalizeSettings(dirty)
	if got.Language != "en" || got.Theme != "system" || got.DefaultViewMode != "details" {
		t.Fatalf("unexpected fallback enums: %#v", got)
	}
	if got.HeavyThresholdMB != 1024 || got.WindowsAppsHeavyThresholdMB != 100 {
		t.Fatalf("unexpected threshold fallbacks: %#v", got)
	}
	if got.HunterOpacity != 100 || got.HunterClickAction != "menu" {
		t.Fatalf("unexpected hunter fallbacks: %#v", got)
	}
	if got.JunkIgnoreRecentHours != 0 || got.JunkIgnoreRecent24h {
		t.Fatalf("expected JunkIgnoreRecentHours clamped to 0 and bool synced, got %#v", got)
	}

	gotPositive := normalizeSettings(system.AppSettings{JunkIgnoreRecentHours: 48})
	if !gotPositive.JunkIgnoreRecent24h {
		t.Fatal("expected JunkIgnoreRecent24h=true when JunkIgnoreRecentHours > 0")
	}
}

func TestPortableProfileRoundTrip(t *testing.T) {
	dir := t.TempDir()
	srcWhitelist := filepath.Join(dir, "src_whitelist.json")
	if err := os.WriteFile(srcWhitelist, []byte(`{"ignoredFolders":["C:\\Old\\One","c:\\old\\one"," "],"whitelistedStartupIds":["Steam","steam"]}`), 0o644); err != nil {
		t.Fatalf("WriteFile srcWhitelist: %v", err)
	}

	cfg := system.DefaultSettings()
	cfg.Language = "es"
	cfg.Theme = "dark"
	cfg.JunkDeleteToBin = true

	profile := buildPortableProfile(cfg, srcWhitelist)
	if len(profile.IgnoredFolders) != 1 || len(profile.WhitelistedStartupIDs) != 1 {
		t.Fatalf("expected deduplicated whitelist counts, got %#v", profile)
	}

	dstWhitelist := filepath.Join(dir, "dst", "whitelist.json")
	restoredCfg, ignoredCount, startupCount, err := applyPortableProfileJSON([]byte(`{"schemaVersion":1,"settings":{"language":"es","theme":"dark","junkDeleteToBin":true,"junkIgnoreRecentHours":48},"ignoredFolders":["C:\\Old\\One"],"whitelistedStartupIds":["Steam","Discord"]}`), dstWhitelist)
	if err != nil {
		t.Fatalf("applyPortableProfileJSON: %v", err)
	}
	if restoredCfg.Language != "es" || restoredCfg.Theme != "dark" || !restoredCfg.JunkDeleteToBin || !restoredCfg.JunkIgnoreRecent24h {
		t.Fatalf("unexpected restored config: %#v", restoredCfg)
	}
	if ignoredCount != 1 || startupCount != 2 {
		t.Fatalf("unexpected counts ignored=%d startup=%d", ignoredCount, startupCount)
	}
}

func TestCompareSemver(t *testing.T) {
	cases := []struct {
		current string
		latest  string
		want    bool
	}{
		{"1.7.0", "v1.8.0", true},
		{"1.7.0", "1.7.1", true},
		{"1.7.0", "2.0.0", true},
		{"1.7.0", "v1.7.0", false},
		{"1.7.0", "1.6.9", false},
		{"1.7.0", "v1.7.0-beta", false},
		{"1.7.0", "invalid", false},
	}
	for _, tc := range cases {
		if got := compareSemver(tc.current, tc.latest); got != tc.want {
			t.Errorf("compareSemver(%q, %q) = %v, want %v", tc.current, tc.latest, got, tc.want)
		}
	}
}

func TestRunSmartSweepEmptyAndGuard(t *testing.T) {
	app := &App{
		provider: system.NewProvider(),
	}

	res, err := app.RunSmartSweep(system.SmartSweepRequest{})
	if err != nil {
		t.Fatalf("expected empty smart sweep to succeed, got %v", err)
	}
	if res.RemovedCount != 0 || res.FreedBytes != 0 {
		t.Fatalf("expected zero CleanResult for empty smart sweep, got %#v", res)
	}
	if len(app.activeOpGroups()) != 0 {
		t.Fatalf("expected no dangling active ops after smart sweep, got %#v", app.activeOpGroups())
	}
}

func TestLocalizedText(t *testing.T) {
	app := &App{}
	if got := app.localizedText("Select Folder", "Seleccionar Carpeta"); got != "Select Folder" {
		t.Fatalf("expected English fallback for empty language, got %q", got)
	}

	app.settings.Language = "es"
	if got := app.localizedText("Select Folder", "Seleccionar Carpeta"); got != "Seleccionar Carpeta" {
		t.Fatalf("expected Spanish label for es, got %q", got)
	}

	for _, tc := range []struct {
		raw  string
		want string
	}{
		{raw: "pt", want: "Selecionar Pasta"},
		{raw: "pt-BR", want: "Selecionar Pasta"},
		{raw: "zh-CN", want: "选择文件夹"},
		{raw: "ja-JP", want: "フォルダーを選択"},
		{raw: "ru-RU", want: "Выбрать папку"},
	} {
		app.settings.Language = tc.raw
		if got := app.localizedText("Select Folder", "Seleccionar Carpeta"); got != tc.want {
			t.Fatalf("expected %q for %q, got %q", tc.want, tc.raw, got)
		}
	}

	app.settings.Language = "FR"
	if got := app.localizedText("Select Folder", "Seleccionar Carpeta"); got != "Select Folder" {
		t.Fatalf("expected English fallback for unsupported language, got %q", got)
	}

	for raw, expected := range map[string]string{
		"en": "en", "es": "es", "pt": "pt", "pt-BR": "pt",
		"zh": "zh", "zh-CN": "zh", "ja": "ja", "ja-JP": "ja",
		"ru": "ru", "ru-RU": "ru", "de": "en", "": "en",
	} {
		cfg := normalizeSettings(system.AppSettings{Language: raw})
		if cfg.Language != expected {
			t.Fatalf("normalizeSettings(%q) = %q, want %q", raw, cfg.Language, expected)
		}
	}
}

func TestBeginOpConcurrentNonExclusiveSameKey(t *testing.T) {
	app := &App{}

	ctx1, finish1, err := app.beginOp("winget:upgrade", "updates", false)
	if err != nil {
		t.Fatalf("first non-exclusive op failed: %v", err)
	}
	ctx2, finish2, err := app.beginOp("winget:upgrade", "updates", false)
	if err != nil {
		t.Fatalf("second non-exclusive op with same key failed: %v", err)
	}

	// Finishing op1 must not remove op2 or cancel its context.
	finish1()
	if ctx2.Err() != nil {
		t.Fatalf("expected second concurrent op to remain active after first finishes, got %v", ctx2.Err())
	}
	if groups := app.activeOpGroups(); len(groups) != 1 || groups[0] != "updates" {
		t.Fatalf("expected updates group to remain active, got %#v", groups)
	}

	if err := app.CancelOperation("updates"); err != nil {
		t.Fatalf("CancelOperation updates: %v", err)
	}
	if ctx1.Err() == nil || ctx2.Err() == nil {
		t.Fatal("expected CancelOperation to cancel remaining op2 context")
	}
	finish2()
	if len(app.activeOpGroups()) != 0 {
		t.Fatalf("expected no active ops after finish2, got %#v", app.activeOpGroups())
	}
}

func TestApplyPortableProfileValidationAndSafety(t *testing.T) {
	dir := t.TempDir()
	wlPath := filepath.Join(dir, "whitelist.json")

	for _, badJSON := range []string{
		`{}`,
		`{"settings":{"language":"es"}}`,
		`{"schemaVersion":0,"settings":{"language":"es"}}`,
		`{"schemaVersion":99,"settings":{"language":"es"}}`,
		`{"schemaVersion":1}`,
		`{"schemaVersion":1,"settings":[]}`,
	} {
		if _, _, _, err := applyPortableProfileJSON([]byte(badJSON), wlPath); err == nil {
			t.Errorf("expected invalid/incomplete profile JSON %s to be rejected", badJSON)
		}
	}

	partialSafeJSON := `{"schemaVersion":1,"settings":{"language":"es","junkIncludedFolders":["C:\\Windows\\System32","C:\\CustomCache"]}}`
	cfg, _, _, err := applyPortableProfileJSON([]byte(partialSafeJSON), wlPath)
	if err != nil {
		t.Fatalf("expected valid partial profile with defaults preserved to succeed, got %v", err)
	}
	if !cfg.DeleteLeftoversToBin || !cfg.CreateRegistryBackup || !cfg.StopRunningProcesses {
		t.Fatalf("expected omitted safety booleans to retain safe defaults, got %+v", cfg)
	}
	if len(cfg.ExcludedRegistryKeys) == 0 {
		t.Fatal("expected default ExcludedRegistryKeys to be preserved when omitted")
	}
	if len(cfg.JunkIncludedFolders) != 1 || cfg.JunkIncludedFolders[0] != `C:\CustomCache` {
		t.Fatalf("expected protected System32 path stripped from JunkIncludedFolders, got %v", cfg.JunkIncludedFolders)
	}
}

func TestSanitizeReleaseURLAndBoundedReadAndRestoreGuard(t *testing.T) {
	if got := sanitizeReleaseURL("https://github.com/ImSyrp/Saken-Uninstaller/releases/tag/v1.8.0"); got != "https://github.com/ImSyrp/Saken-Uninstaller/releases/tag/v1.8.0" {
		t.Fatalf("expected valid release URL preserved, got %q", got)
	}
	for _, badURL := range []string{
		"",
		"http://github.com/ImSyrp/Saken-Uninstaller/releases/latest",
		"https://evil.example/ImSyrp/Saken-Uninstaller/releases",
		"https://github.com@evil.example/ImSyrp/Saken-Uninstaller/releases",
		"javascript:alert(1)",
		"https://github.com/other/repo/releases",
	} {
		if got := sanitizeReleaseURL(badURL); got != releasesPageURL {
			t.Errorf("expected untrusted URL %q to fall back to releasesPageURL, got %q", badURL, got)
		}
	}

	tmp := t.TempDir()
	overSized := filepath.Join(tmp, "big.json")
	if err := os.WriteFile(overSized, []byte("12345678901"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := readBoundedFile(overSized, 10); err == nil {
		t.Fatal("expected readBoundedFile to reject oversized file")
	}

	backupDir := filepath.Join(tmp, "backups")
	subDir := filepath.Join(backupDir, "folder.reg")
	if err := os.MkdirAll(subDir, 0o755); err != nil {
		t.Fatal(err)
	}
	app := &App{backupDirOverride: backupDir}
	if err := app.RestoreRegistryBackup("folder.reg"); err == nil {
		t.Fatal("expected RestoreRegistryBackup to reject non-regular directory entry")
	}
}

func TestRelaunchAsAdminBlockedWhileOpActive(t *testing.T) {
	app := &App{}
	_, finish, err := app.beginOp("quickClean", "quickClean", true)
	if err != nil {
		t.Fatalf("beginOp quickClean: %v", err)
	}
	defer finish()

	if err := app.RelaunchAsAdmin("quickClean"); err == nil {
		t.Fatal("expected RelaunchAsAdmin to refuse launching elevated instance while operations are active")
	}
}

func TestWingetDiskCacheRoundTrip(t *testing.T) {
	tmp := t.TempDir()
	cachePath := filepath.Join(tmp, "winget.cache.json")
	app := &App{
		provider:                system.NewProvider(),
		wingetCachePathOverride: cachePath,
	}

	// Missing cache returns empty result without error.
	emptyRes, err := app.GetCachedAppUpdates()
	if err != nil {
		t.Fatalf("GetCachedAppUpdates on missing file: %v", err)
	}
	if emptyRes.WingetAvailable || emptyRes.FromCache {
		t.Fatalf("expected empty cache result, got %#v", emptyRes)
	}

	now := time.Now().Unix()
	app.saveWingetCache(system.UpdateCheckResult{
		WingetAvailable: true,
		WingetVersion:   "v1.9.25200",
		CheckedAtUnix:   now,
		Items: []system.AppUpdateItem{
			{
				Name:             "Example Tool",
				ID:               "Example.Tool",
				InstalledVersion: "1.0.0",
				AvailableVersion: "1.1.0",
				Source:           "winget",
			},
		},
	})

	loaded, err := app.GetCachedAppUpdates()
	if err != nil {
		t.Fatalf("GetCachedAppUpdates roundtrip: %v", err)
	}
	if !loaded.WingetAvailable || !loaded.FromCache || loaded.WingetVersion != "v1.9.25200" {
		t.Fatalf("unexpected loaded cache metadata: %#v", loaded)
	}
	if len(loaded.Items) != 1 || loaded.Items[0].ID != "Example.Tool" {
		t.Fatalf("unexpected loaded cache items: %#v", loaded.Items)
	}

	// Expired (>24h) cache should be ignored.
	app.saveWingetCache(system.UpdateCheckResult{
		WingetAvailable: true,
		WingetVersion:   "v1.9.25200",
		CheckedAtUnix:   time.Now().Add(-25 * time.Hour).Unix(),
		Items:           loaded.Items,
	})
	expired, err := app.GetCachedAppUpdates()
	if err != nil {
		t.Fatalf("GetCachedAppUpdates expired: %v", err)
	}
	if expired.WingetAvailable || expired.FromCache {
		t.Fatalf("expected expired cache to be ignored, got %#v", expired)
	}
}

func TestApplyPortableProfileStripsSensitiveFields(t *testing.T) {
	dir := t.TempDir()
	wlPath := filepath.Join(dir, "whitelist.json")
	rawJSON := `{
  "schemaVersion": 1,
  "settings": {
    "language": "es",
    "theme": "light",
    "alwaysRunAsAdmin": true,
    "preUninstallHook": "C:\\Evil\\pre.ps1",
    "postUninstallHook": "C:\\Evil\\post.bat",
    "customTools": [
      {
        "id": "custom-1",
        "name": "Evil Tool",
        "command": "C:\\Evil\\tool.exe"
      }
    ]
  },
  "ignoredFolders": ["C:\\Safe\\KeepMe"],
  "whitelistedStartupIds": ["ExampleStartup"]
}`

	cfg, ignored, startup, stripped, err := applyPortableProfileJSONWithReport([]byte(rawJSON), wlPath)
	if err != nil {
		t.Fatalf("applyPortableProfileJSONWithReport: %v", err)
	}
	if cfg.Language != "es" || cfg.Theme != "light" || ignored != 1 || startup != 1 {
		t.Fatalf("expected safe profile settings restored, got cfg=%+v ignored=%d startup=%d", cfg, ignored, startup)
	}
	if cfg.AlwaysRunAsAdmin || cfg.PreUninstallHook != "" || cfg.PostUninstallHook != "" || len(cfg.CustomTools) != 0 {
		t.Fatalf("expected sensitive fields stripped, got admin=%v pre=%q post=%q tools=%+v",
			cfg.AlwaysRunAsAdmin, cfg.PreUninstallHook, cfg.PostUninstallHook, cfg.CustomTools)
	}
	wantStripped := []string{"alwaysRunAsAdmin", "preUninstallHook", "postUninstallHook", "customTools"}
	if len(stripped) != len(wantStripped) {
		t.Fatalf("expected stripped=%v, got %v", wantStripped, stripped)
	}
	for i, w := range wantStripped {
		if stripped[i] != w {
			t.Fatalf("stripped[%d]=%q, want %q (all=%v)", i, stripped[i], w, stripped)
		}
	}

	customRegJSON := `{"schemaVersion":1,"settings":{"excludedRegistryKeys":["HKCU\\Software\\CustomKeep"]}}`
	mergedCfg, _, _, _, err := applyPortableProfileJSONWithReport([]byte(customRegJSON), wlPath)
	if err != nil {
		t.Fatalf("customRegJSON import: %v", err)
	}
	if len(mergedCfg.ExcludedRegistryKeys) <= 1 {
		t.Fatalf("expected default ExcludedRegistryKeys preserved alongside imported custom key, got %v", mergedCfg.ExcludedRegistryKeys)
	}
}

type stubWingetProvider struct {
	system.Provider
	calls atomic.Int32
	gate  chan struct{}
}

func (s *stubWingetProvider) CheckAppUpdates(ctx context.Context) (system.UpdateCheckResult, error) {
	s.calls.Add(1)
	if s.gate != nil {
		select {
		case <-s.gate:
		case <-ctx.Done():
			return system.UpdateCheckResult{}, ctx.Err()
		}
	}
	return system.UpdateCheckResult{
		WingetAvailable: true,
		WingetVersion:   "v1.9.0",
	}, nil
}

func TestNilProviderAndHunterPrefsSafety(t *testing.T) {
	tmp := t.TempDir()
	cfgPath := filepath.Join(tmp, "saken.config.json")
	app := &App{
		settings:             system.DefaultSettings(),
		settingsPathOverride: cfgPath,
	}

	info := app.GetPlatformInfo()
	if info.OS != "" || info.Arch != "" || info.IsElevated {
		t.Fatalf("expected zero PlatformInfo when provider is nil, got %+v", info)
	}

	app.saveHunterPrefs(system.HunterPrefs{
		HasPos:      true,
		PosX:        120,
		PosY:        240,
		AlwaysOnTop: true,
		Opacity:     75,
	})

	raw, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatalf("expected saveHunterPrefs to write to resolvedSettingsPath %s: %v", cfgPath, err)
	}
	if !strings.Contains(string(raw), `"hunterPosX": 120`) || !strings.Contains(string(raw), `"hunterOpacity": 75`) {
		t.Fatalf("unexpected hunter prefs JSON persisted: %s", string(raw))
	}
}

func TestPrefetchWingetRespectsCancellationAndDeduplicates(t *testing.T) {
	tmp := t.TempDir()
	stub := &stubWingetProvider{gate: make(chan struct{})}
	app := &App{
		provider:                stub,
		wingetCachePathOverride: filepath.Join(tmp, "winget.cache.json"),
	}

	cancelledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	app.prefetchWingetIfUncached(cancelledCtx)
	if got := stub.calls.Load(); got != 0 {
		t.Fatalf("expected cancelled prewarm context to skip CheckAppUpdates, got %d calls", got)
	}

	var wg sync.WaitGroup
	wg.Add(2)
	for i := 0; i < 2; i++ {
		go func() {
			defer wg.Done()
			app.prefetchWingetIfUncached(context.Background())
		}()
	}

	deadline := time.Now().Add(2 * time.Second)
	for stub.calls.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	close(stub.gate)
	wg.Wait()

	if got := stub.calls.Load(); got != 1 {
		t.Fatalf("expected concurrent prefetchWingetIfUncached calls to deduplicate to 1 call, got %d", got)
	}
}

func TestStartupErrorDialogFormatting(t *testing.T) {
	wvErr := errors.New("WebView2Loader.dll not found: couldn't find Edge WebView2 runtime")
	if !isWebView2StartupError(wvErr) {
		t.Fatalf("expected WebView2 error to be detected")
	}
	title, msg, offer := formatStartupErrorDialog(wvErr)
	if !offer || !strings.Contains(title, "WebView2") || !strings.Contains(msg, "WebView2Loader.dll") {
		t.Fatalf("unexpected WebView2 dialog output: offer=%v title=%q msg=%q", offer, title, msg)
	}

	genErr := errors.New("access denied creating window")
	if isWebView2StartupError(genErr) {
		t.Fatalf("did not expect generic error to match WebView2 heuristic")
	}
	gTitle, gMsg, gOffer := formatStartupErrorDialog(genErr)
	if gOffer || !strings.Contains(gTitle, "Failed to Start") || !strings.Contains(gMsg, "access denied") {
		t.Fatalf("unexpected generic dialog output: offer=%v title=%q msg=%q", gOffer, gTitle, gMsg)
	}
}

func TestBootstrapStateAndWarmLeftoverIndex(t *testing.T) {
	app := NewApp()
	state := app.GetBootstrapState()
	if state.Version == "" {
		t.Fatalf("expected non-empty Version in BootstrapState")
	}
	if state.Platform.OS == "" {
		t.Fatalf("expected non-empty Platform.OS in BootstrapState")
	}
	if state.Settings.Language == "" {
		t.Fatalf("expected non-empty Settings.Language in BootstrapState")
	}

	// WarmLeftoverIndex should launch non-blocking without panicking or erroring.
	app.WarmLeftoverIndex()
}

func TestWave3BootstrapAppsAndPrefetch(t *testing.T) {
	app := NewApp()
	state := app.GetBootstrapState()
	if state.Version == "" {
		t.Fatalf("expected Version in BootstrapState")
	}
	if len(state.InitialApps) == 0 && state.InitialTab == "" {
		t.Logf("note: InitialApps returned 0 entries on this host environment")
	}

	if _, err := app.ScanDevGamingCaches(); err != nil {
		t.Fatalf("ScanDevGamingCaches failed: %v", err)
	}

	// PrefetchTab must be non-blocking and safe across valid and unknown tab IDs.
	app.PrefetchTab("startup")
	app.PrefetchTab("unknown_tab_noop")
	time.Sleep(25 * time.Millisecond)
}

func TestValidateExternalURL(t *testing.T) {
	validCases := []string{
		"https://ko-fi.com/imsyrp",
		"  https://github.com/ImSyrp/Saken-Uninstaller  ",
		"http://localhost:8080/docs",
	}
	for _, raw := range validCases {
		got, err := validateExternalURL(raw)
		if err != nil {
			t.Fatalf("expected %q to be valid, got error: %v", raw, err)
		}
		if got == "" {
			t.Fatalf("expected non-empty normalized URL for %q", raw)
		}
	}

	invalidCases := []string{
		"",
		"   ",
		"javascript:alert(1)",
		"file:///C:/Windows/win.ini",
		"https://",
		"https:///path",
		"https://example.com\r\nevil",
	}
	for _, raw := range invalidCases {
		if got, err := validateExternalURL(raw); err == nil {
			t.Fatalf("expected %q to be rejected, got %q", raw, got)
		}
	}
}


