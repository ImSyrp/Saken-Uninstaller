//go:build windows

package system

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestDiffInstallSnapshotsAndSafetyFilter(t *testing.T) {
	tmp := t.TempDir()
	existingFolder := filepath.Join(tmp, "ExistingApp")
	addedFolder := filepath.Join(tmp, "ContosoApp")
	addedShortcut := filepath.Join(tmp, "ContosoApp.lnk")

	winDir, sysDrive := normalizedWinDirAndDrive()

	before := &InstallSnapshot{
		Folders: map[string]string{
			normalizeWinPath(existingFolder): existingFolder,
		},
		Shortcuts: map[string]string{},
		RegKeys: map[string]string{
			`hklm\software\existing`: `HKLM\SOFTWARE\Existing`,
		},
		RunValues: map[string]InstallRunValue{},
	}

	after := &InstallSnapshot{
		Folders: map[string]string{
			normalizeWinPath(existingFolder): existingFolder,
			normalizeWinPath(addedFolder):    addedFolder,
			// Protected paths must never appear in diff results.
			normalizeWinPath(winDir):             winDir,
			normalizeWinPath(sysDrive + `\Users`): sysDrive + `\Users`,
		},
		Shortcuts: map[string]string{
			normalizeWinPath(addedShortcut): addedShortcut,
		},
		RegKeys: map[string]string{
			`hklm\software\existing`:                                     `HKLM\SOFTWARE\Existing`,
			`hklm\software\contoso`:                                      `HKLM\SOFTWARE\Contoso`,
			`hkcu\software\microsoft\windows\currentversion\uninstall\contoso`: `HKCU\Software\Microsoft\Windows\CurrentVersion\Uninstall\Contoso`,
			// Protected container keys must never appear.
			`hkcu\software\microsoft`: `HKCU\Software\Microsoft`,
		},
		RunValues: map[string]InstallRunValue{
			"hkcu\\software\\microsoft\\windows\\currentversion\\run\x00contosohelper": {
				Key:   `HKCU\Software\Microsoft\Windows\CurrentVersion\Run`,
				Value: "ContosoHelper",
			},
		},
	}

	items, truncated := DiffInstallSnapshots(before, after, 100)
	if truncated != 0 {
		t.Fatalf("expected truncated=0, got %d", truncated)
	}
	if len(items) != 5 {
		t.Fatalf("expected 5 safe added trace items, got %d: %+v", len(items), items)
	}

	capped, over := DiffInstallSnapshots(before, after, 3)
	if len(capped) != 3 || over != 2 {
		t.Fatalf("expected cap 3 + truncated 2, got len=%d truncated=%d", len(capped), over)
	}
}

func TestCaptureInstallSnapshotSmoke(t *testing.T) {
	start := time.Now()
	snap, err := CaptureInstallSnapshot(context.Background())
	if err != nil {
		t.Fatalf("CaptureInstallSnapshot: %v", err)
	}
	if len(snap.Folders) == 0 || len(snap.RegKeys) == 0 {
		t.Fatalf("expected non-empty baseline snapshot, got folders=%d regKeys=%d", len(snap.Folders), len(snap.RegKeys))
	}
	t.Logf("CaptureInstallSnapshot completed in %s (folders=%d, shortcuts=%d, regKeys=%d, runValues=%d)",
		time.Since(start), len(snap.Folders), len(snap.Shortcuts), len(snap.RegKeys), len(snap.RunValues))
}

func TestConvertInstallTraceToLeftovers(t *testing.T) {
	tmp := t.TempDir()
	appDir := filepath.Join(tmp, "ContosoApp")
	if err := os.MkdirAll(appDir, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", appDir, err)
	}
	if err := os.WriteFile(filepath.Join(appDir, "app.dat"), make([]byte, 128), 0o600); err != nil {
		t.Fatalf("write file: %v", err)
	}
	lnkPath := filepath.Join(tmp, "ContosoApp.lnk")
	if err := os.WriteFile(lnkPath, []byte("lnk"), 0o600); err != nil {
		t.Fatalf("write lnk: %v", err)
	}

	excludedDir := filepath.Join(tmp, "ExcludedApp")
	if err := os.MkdirAll(excludedDir, 0o755); err != nil {
		t.Fatalf("mkdir excluded: %v", err)
	}

	trace := InstallTraceRecord{
		ID:   "trace-1",
		Name: "ContosoApp",
		Items: []InstallTraceItem{
			{Kind: string(LeftoverFolder), Path: appDir},
			{Kind: string(LeftoverFolder), Path: filepath.Join(tmp, "AlreadyDeleted")},
			{Kind: string(LeftoverFolder), Path: excludedDir},
			{Kind: string(LeftoverShortcut), Path: lnkPath},
		},
	}

	settings := DefaultSettings()
	settings.ExcludedFolders = []string{excludedDir}

	leftovers := ConvertInstallTraceToLeftovers(context.Background(), trace, settings)
	if len(leftovers) != 2 {
		t.Fatalf("expected 2 live non-excluded leftovers, got %d: %+v", len(leftovers), leftovers)
	}
}
