package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"saken/internal/system"
)

func TestDetailedHistoryRecordCapAndDelete(t *testing.T) {
	tmp := t.TempDir()
	histPath := filepath.Join(tmp, "history.json")

	// Seed a legacy entry without Items/Publisher/Version to verify backward compatibility.
	legacy := `[{"id":"legacy-1","timestamp":1700000000,"operation":"quickClean","freedBytes":1024,"removedCount":3,"skippedCount":0,"cancelled":false}]`
	if err := os.WriteFile(histPath, []byte(legacy), 0o600); err != nil {
		t.Fatalf("write legacy history: %v", err)
	}

	app := &App{
		historyPathOverride: histPath,
	}

	manyItems := make([]system.HistoryRemovedItem, 0, maxHistoryEntryItems+15)
	for i := 0; i < maxHistoryEntryItems+15; i++ {
		manyItems = append(manyItems, system.HistoryRemovedItem{
			Kind:      "folder",
			Path:      filepath.Join(`C:\Temp\App`, string(rune('a'+(i%26)))),
			Account:   "Alice",
			SizeBytes: 100,
		})
	}

	app.recordDetailedHistory(system.CleanupHistoryEntry{
		Operation:    "uninstall",
		Subject:      "Contoso Studio",
		Publisher:    "Contoso Inc.",
		Version:      "2.4.1",
		FreedBytes:   4096,
		RemovedCount: len(manyItems),
		Items:        manyItems,
	})

	app.recordCleanupHistory("windowsApps", "Contoso Store", system.CleanResult{
		RemovedCount: 1,
		FreedBytes:   2048,
		RemovedItems: []system.HistoryRemovedItem{{
			Kind:      "package",
			Path:      "Contoso.Store_1.0.0.0_x64__8wekyb3d8bbwe",
			Label:     "Contoso Store",
			SizeBytes: 2048,
		}},
	})

	summary, err := app.GetCleanupHistory()
	if err != nil {
		t.Fatalf("GetCleanupHistory: %v", err)
	}
	if summary.TotalSessions != 3 {
		t.Fatalf("TotalSessions = %d, want 3", summary.TotalSessions)
	}
	if summary.TotalUninstalls != 2 {
		t.Fatalf("TotalUninstalls = %d, want 2", summary.TotalUninstalls)
	}
	if summary.TotalFreedBytes != 1024+4096+2048 {
		t.Fatalf("TotalFreedBytes = %d, want 7168", summary.TotalFreedBytes)
	}

	uninstallEntry := summary.Entries[1]
	if uninstallEntry.Subject != "Contoso Studio" || uninstallEntry.Publisher != "Contoso Inc." || uninstallEntry.Version != "2.4.1" {
		t.Fatalf("unexpected uninstall metadata: %+v", uninstallEntry)
	}
	if len(uninstallEntry.Items) != maxHistoryEntryItems {
		t.Fatalf("len(uninstallEntry.Items) = %d, want %d", len(uninstallEntry.Items), maxHistoryEntryItems)
	}
	if uninstallEntry.TruncatedItems != 15 {
		t.Fatalf("TruncatedItems = %d, want 15", uninstallEntry.TruncatedItems)
	}

	if err := app.DeleteCleanupHistoryEntry(uninstallEntry.ID); err != nil {
		t.Fatalf("DeleteCleanupHistoryEntry: %v", err)
	}
	afterDelete, err := app.GetCleanupHistory()
	if err != nil {
		t.Fatalf("GetCleanupHistory after delete: %v", err)
	}
	if afterDelete.TotalSessions != 2 || afterDelete.TotalUninstalls != 1 {
		t.Fatalf("unexpected summary after delete: sessions=%d uninstalls=%d", afterDelete.TotalSessions, afterDelete.TotalUninstalls)
	}
	for _, entry := range afterDelete.Entries {
		if entry.ID == uninstallEntry.ID {
			t.Fatalf("deleted entry %s still present", uninstallEntry.ID)
		}
	}
}

func TestExportCleanupHistoryJSONAndHTML(t *testing.T) {
	tmp := t.TempDir()
	summary := system.CleanupHistorySummary{
		TotalFreedBytes:   5120,
		TotalRemovedCount: 2,
		TotalSessions:     1,
		TotalUninstalls:   1,
		Entries: []system.CleanupHistoryEntry{{
			ID:           "uninstall-1",
			Timestamp:    1700000100,
			Operation:    "uninstall",
			Subject:      `<script>alert("xss")</script>Widget`,
			Publisher:    "Contoso & Co.",
			Version:      "1.0",
			FreedBytes:   5120,
			RemovedCount: 2,
			BackupPath:   filepath.Join(tmp, "widget_20261201_120000.reg"),
			Items: []system.HistoryRemovedItem{{
				Kind:      "registry",
				Path:      `HKU\S-1-5-21-1-2-3-1002\Software\Contoso\<evil>`,
				Account:   "Alice",
				SizeBytes: 0,
			}},
		}},
	}

	jsonPath := filepath.Join(tmp, "audit.json")
	jsonRes, err := exportCleanupHistoryToFile(jsonPath, "json", summary)
	if err != nil {
		t.Fatalf("export json: %v", err)
	}
	if jsonRes.Format != "json" || jsonRes.EntryCount != 1 {
		t.Fatalf("unexpected jsonRes: %+v", jsonRes)
	}
	rawJSON, err := os.ReadFile(jsonPath)
	if err != nil {
		t.Fatalf("read exported json: %v", err)
	}
	var decoded struct {
		AppVersion string                       `json:"appVersion"`
		Summary    system.CleanupHistorySummary `json:"summary"`
	}
	if err := json.Unmarshal(rawJSON, &decoded); err != nil {
		t.Fatalf("unmarshal exported json: %v", err)
	}
	if decoded.Summary.TotalUninstalls != 1 || len(decoded.Summary.Entries) != 1 || len(decoded.Summary.Entries[0].Items) != 1 {
		t.Fatalf("unexpected decoded summary: %+v", decoded.Summary)
	}

	htmlPath := filepath.Join(tmp, "audit.html")
	htmlRes, err := exportCleanupHistoryToFile(htmlPath, "html", summary)
	if err != nil {
		t.Fatalf("export html: %v", err)
	}
	if htmlRes.Format != "html" || htmlRes.EntryCount != 1 {
		t.Fatalf("unexpected htmlRes: %+v", htmlRes)
	}
	rawHTML, err := os.ReadFile(htmlPath)
	if err != nil {
		t.Fatalf("read exported html: %v", err)
	}
	htmlStr := string(rawHTML)
	if strings.Contains(htmlStr, `<script>alert("xss")</script>`) {
		t.Fatal("exported HTML failed to escape raw script tag")
	}
	if !strings.Contains(htmlStr, `&lt;script&gt;alert(&#34;xss&#34;)&lt;/script&gt;Widget`) {
		t.Fatal("exported HTML missing escaped subject text")
	}
	if !strings.Contains(htmlStr, "@Alice") {
		t.Fatal("exported HTML missing account attribution")
	}
}

func TestNewestRegBackupSince(t *testing.T) {
	backupDir := t.TempDir()
	app := &App{backupDirOverride: backupDir}

	oldReg := filepath.Join(backupDir, "old_20260101_000000.reg")
	recentReg := filepath.Join(backupDir, "recent_20261201_120000.reg")
	noteTxt := filepath.Join(backupDir, "notes.txt")

	for _, p := range []string{oldReg, recentReg, noteTxt} {
		if err := os.WriteFile(p, []byte("Windows Registry Editor Version 5.00\r\n"), 0o600); err != nil {
			t.Fatalf("write %s: %v", p, err)
		}
	}

	now := time.Now()
	oldTime := now.Add(-10 * time.Minute)
	if err := os.Chtimes(oldReg, oldTime, oldTime); err != nil {
		t.Fatalf("chtimes oldReg: %v", err)
	}
	recentTime := now.Add(-500 * time.Millisecond)
	if err := os.Chtimes(recentReg, recentTime, recentTime); err != nil {
		t.Fatalf("chtimes recentReg: %v", err)
	}
	newerTxtTime := now.Add(time.Second)
	if err := os.Chtimes(noteTxt, newerTxtTime, newerTxtTime); err != nil {
		t.Fatalf("chtimes noteTxt: %v", err)
	}

	got := app.newestRegBackupSince(now)
	if !strings.EqualFold(got, recentReg) {
		t.Fatalf("newestRegBackupSince = %q, want %q", got, recentReg)
	}
}

func TestCustomWindowsToolCRUDAndProfileRoundTrip(t *testing.T) {
	tmp := t.TempDir()
	fakeExe := filepath.Join(tmp, "mytool.exe")
	if err := os.WriteFile(fakeExe, []byte("exe"), 0o600); err != nil {
		t.Fatalf("write fakeExe: %v", err)
	}

	app := &App{
		provider:             system.NewProvider(),
		settings:             system.DefaultSettings(),
		settingsPathOverride: filepath.Join(tmp, "saken.config.json"),
	}

	saved, err := app.SaveCustomWindowsTool(system.CustomWindowsTool{
		Name:        "My Portable Tool",
		Command:     fakeExe,
		Args:        `--mode "safe"`,
		Description: "Custom helper",
	})
	if err != nil {
		t.Fatalf("SaveCustomWindowsTool create: %v", err)
	}
	if !saved.IsCustom || saved.Category != "Custom" || saved.ID == "" {
		t.Fatalf("unexpected saved WindowsTool: %+v", saved)
	}

	updated, err := app.SaveCustomWindowsTool(system.CustomWindowsTool{
		ID:          saved.ID,
		Name:        "My Portable Tool v2",
		Command:     fakeExe,
		Description: "Updated description",
	})
	if err != nil {
		t.Fatalf("SaveCustomWindowsTool update: %v", err)
	}
	if updated.ID != saved.ID || updated.Name != "My Portable Tool v2" {
		t.Fatalf("unexpected updated tool: %+v", updated)
	}

	allTools := app.GetWindowsTools()
	found := false
	for _, item := range allTools {
		if item.ID == saved.ID && item.Name == "My Portable Tool v2" {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("GetWindowsTools missing updated custom tool %s", saved.ID)
	}

	whitelistPath := filepath.Join(tmp, "whitelist.json")
	profile := buildPortableProfile(app.GetSettings(), whitelistPath)
	if len(profile.Settings.CustomTools) != 1 || profile.Settings.CustomTools[0].ID != saved.ID {
		t.Fatalf("expected customTools to be included in exported profile, got %+v", profile.Settings.CustomTools)
	}
	rawProfile, err := json.Marshal(profile)
	if err != nil {
		t.Fatalf("marshal portable profile: %v", err)
	}
	restoredCfg, _, _, stripped, err := applyPortableProfileJSONWithReport(rawProfile, whitelistPath)
	if err != nil {
		t.Fatalf("applyPortableProfileJSONWithReport: %v", err)
	}
	if len(restoredCfg.CustomTools) != 0 || len(stripped) != 1 || stripped[0] != "customTools" {
		t.Fatalf("expected customTools to be stripped safely on profile import, cfg=%+v stripped=%v", restoredCfg.CustomTools, stripped)
	}

	if err := app.DeleteCustomWindowsTool(saved.ID); err != nil {
		t.Fatalf("DeleteCustomWindowsTool: %v", err)
	}
	if len(app.GetSettings().CustomTools) != 0 {
		t.Fatalf("expected 0 custom tools after delete, got %+v", app.GetSettings().CustomTools)
	}
}

