//go:build windows

package system

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestParseInstallerIdentity(t *testing.T) {
	cases := []struct {
		file    string
		wantKey string
		wantVer string
		wantCue bool
	}{
		{"VSCodeUserSetup-x64-1.95.2.exe", "visual studio code", "1.95.2", true},
		{"node-v20.11.0-x64.msi", "node js", "20.11.0", true},
		{"DiscordSetup (1).exe", "discord", "", true},
		{"7z2408-x64.exe", "7-zip", "2408", false},
		{"portable-viewer.exe", "portable viewer", "", false},
	}

	for _, tc := range cases {
		gotKey, gotVer, gotCue := parseInstallerIdentity(tc.file)
		if gotKey != tc.wantKey || gotVer != tc.wantVer || gotCue != tc.wantCue {
			t.Fatalf("parseInstallerIdentity(%q) = (%q, %q, %v), want (%q, %q, %v)",
				tc.file, gotKey, gotVer, gotCue, tc.wantKey, tc.wantVer, tc.wantCue)
		}
	}
}

func TestScanAndCleanObsoleteInstallers(t *testing.T) {
	ctx := context.Background()
	tmpRoot := t.TempDir()
	downloads := filepath.Join(tmpRoot, "Downloads")
	if err := os.MkdirAll(downloads, 0o755); err != nil {
		t.Fatalf("mkdir downloads: %v", err)
	}

	now := time.Now()
	makeFile := func(name string, age time.Duration) string {
		p := filepath.Join(downloads, name)
		data := make([]byte, 600*1024)
		if err := os.WriteFile(p, data, 0o600); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
		ts := now.Add(-age)
		if err := os.Chtimes(p, ts, ts); err != nil {
			t.Fatalf("chtimes %s: %v", name, err)
		}
		return p
	}

	// Superseded pair in same folder: old 1.90.0 vs newer 1.95.2 (both older than 10m).
	oldVSCode := makeFile("VSCodeUserSetup-x64-1.90.0.exe", 48*time.Hour)
	newVSCode := makeFile("VSCodeUserSetup-x64-1.95.2.exe", 24*time.Hour)
	// Already installed MSI.
	nodeMSI := makeFile("node-v20.11.0-x64.msi", 72*time.Hour)
	// Stale installer (> 30 days) for an uninstalled app.
	staleApp := makeFile("LegacyToolSetup-1.2.0.exe", 45*24*time.Hour)
	// Recent file (< 10m) must be skipped.
	recentSetup := makeFile("FreshSetup-1.0.0.exe", 2*time.Minute)
	// Portable tool with no installer cue and no duplicate must be skipped.
	portableTool := makeFile("MyPortableTool.exe", 60*24*time.Hour)

	apps := []InstalledApp{
		{Name: "Microsoft Visual Studio Code (User)", Version: "1.95.2"},
		{Name: "Node.js", Version: "20.11.0"},
	}
	roots := []installerScanRoot{
		{source: "downloads", path: downloads, maxDepth: 2, minBytes: minInstallerFileBytes, minAge: minInstallerAge},
	}

	found, err := scanObsoleteInstallersInDirs(ctx, roots, apps, now)
	if err != nil {
		t.Fatalf("scanObsoleteInstallersInDirs failed: %v", err)
	}

	byPath := make(map[string]ObsoleteInstallerItem, len(found))
	for _, item := range found {
		byPath[item.Path] = item
	}

	if item, ok := byPath[oldVSCode]; !ok || item.Category != "superseded" || !item.Recommended || item.SupersededBy != "VSCodeUserSetup-x64-1.95.2.exe" {
		t.Fatalf("expected oldVSCode flagged as superseded, got ok=%v item=%+v", ok, item)
	}
	if item, ok := byPath[newVSCode]; !ok || item.Category != "already_installed" || !item.Recommended {
		t.Fatalf("expected newest VSCode flagged as already_installed, got ok=%v item=%+v", ok, item)
	}
	if item, ok := byPath[nodeMSI]; !ok || item.Category != "already_installed" || !item.Recommended {
		t.Fatalf("expected nodeMSI flagged as already_installed, got ok=%v item=%+v", ok, item)
	}
	if item, ok := byPath[staleApp]; !ok || item.Category != "stale_installer" || item.Recommended {
		t.Fatalf("expected staleApp flagged as non-recommended stale_installer, got ok=%v item=%+v", ok, item)
	}
	if _, ok := byPath[recentSetup]; ok {
		t.Fatalf("recent file should be ignored, but was returned")
	}
	if _, ok := byPath[portableTool]; ok {
		t.Fatalf("standalone portable .exe should be ignored, but was returned")
	}

	// Clean obsolete installers (permanent mode in test temp root) + reject external/Windows paths.
	externalPath := filepath.Join(t.TempDir(), "outside-setup.exe")
	_ = os.WriteFile(externalPath, []byte("x"), 0o600)

	cleanRes, err := cleanObsoleteInstallersWithProgress(
		ctx,
		ObsoleteInstallerCleanRequest{
			Paths: []string{
				oldVSCode,
				nodeMSI,
				externalPath,
				`C:\Windows\Installer\secret.msi`,
			},
			Permanent: true,
		},
		[]string{downloads},
		nil,
	)
	if err != nil {
		t.Fatalf("cleanObsoleteInstallersWithProgress failed: %v", err)
	}
	if cleanRes.RemovedCount != 2 || cleanRes.FailedCount != 2 {
		t.Fatalf("expected 2 removed and 2 rejected, got %+v", cleanRes)
	}
	if len(cleanRes.RemovedItems) != 2 || cleanRes.RemovedItems[0].Kind != "installer" {
		t.Fatalf("expected installer HistoryRemovedItem entries, got %+v", cleanRes.RemovedItems)
	}
	if fileExists(oldVSCode) || fileExists(nodeMSI) {
		t.Fatalf("expected cleaned installers to be deleted from disk")
	}
	if !fileExists(externalPath) {
		t.Fatalf("external path should not have been deleted")
	}
}
