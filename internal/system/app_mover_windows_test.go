//go:build windows

package system

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

func TestListDriveVolumesFindsSystemDrive(t *testing.T) {
	volumes, err := ListDriveVolumes()
	if err != nil {
		t.Fatalf("ListDriveVolumes: %v", err)
	}
	if len(volumes) == 0 {
		t.Fatal("expected at least one local volume")
	}

	foundSys := false
	for _, v := range volumes {
		if v.IsSystemDrive {
			foundSys = true
			if !v.SupportsJunction || !strings.EqualFold(v.FileSystem, "NTFS") {
				t.Fatalf("expected NTFS system drive with junction support, got %+v", v)
			}
			if v.TotalBytes <= 0 || v.FreeBytes <= 0 {
				t.Fatalf("expected positive capacity metrics, got %+v", v)
			}
		}
	}
	if !foundSys {
		t.Fatalf("expected system drive in %+v", volumes)
	}
}

func TestCreateAndInspectNTFSJunction(t *testing.T) {
	tmp := t.TempDir()
	target := filepath.Join(tmp, "actual_app_dir")
	if err := os.MkdirAll(filepath.Join(target, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(target, "sub", "data.txt"), []byte("hello-junction"), 0o600); err != nil {
		t.Fatal(err)
	}

	link := filepath.Join(tmp, "orig_junction")
	if err := createDirectoryJunction(link, target); err != nil {
		t.Fatalf("createDirectoryJunction: %v", err)
	}

	resolved, err := readJunctionTarget(link)
	if err != nil {
		t.Fatalf("readJunctionTarget: %v", err)
	}
	if !strings.EqualFold(filepath.Clean(resolved), filepath.Clean(target)) {
		t.Fatalf("junction target mismatch: got %q want %q", resolved, target)
	}
	if !CheckJunctionHealth(link, target) {
		t.Fatal("expected CheckJunctionHealth to report true")
	}

	// Verify transparent Win32 read-through through the junction.
	got, err := os.ReadFile(filepath.Join(link, "sub", "data.txt"))
	if err != nil || string(got) != "hello-junction" {
		t.Fatalf("read through junction failed: err=%v data=%q", err, string(got))
	}
}

func TestPreviewAppMoveRejectsUnsafeTargets(t *testing.T) {
	tmp := t.TempDir()
	src := filepath.Join(tmp, "MyApp")
	if err := os.MkdirAll(src, 0o755); err != nil {
		t.Fatal(err)
	}

	for _, badSrc := range []string{"", `C:\`, `C:\Windows`, os.Getenv("ProgramFiles"), filepath.Join(tmp, "missing")} {
		pv := PreviewAppMove(AppMoveRequest{SourcePath: badSrc, TargetRoot: tmp})
		if pv.CanMove || pv.BlockReason == "" {
			t.Fatalf("expected source %q to be blocked, got %+v", badSrc, pv)
		}
	}

	// Target nested inside source must be blocked.
	nestedPv := PreviewAppMove(AppMoveRequest{
		SourcePath: src,
		TargetRoot: filepath.Join(src, "nested"),
	})
	if nestedPv.CanMove || nestedPv.BlockReason == "" {
		t.Fatalf("expected nested target to be blocked, got %+v", nestedPv)
	}
}

func TestMoveAndRestoreAppFolderRoundTrip(t *testing.T) {
	origMargin := appMoveSafetyMarginBytes
	appMoveSafetyMarginBytes = 0
	t.Cleanup(func() { appMoveSafetyMarginBytes = origMargin })

	tmp := t.TempDir()
	srcDir := filepath.Join(tmp, "OriginalRoot", "CoolGame")
	if err := os.MkdirAll(filepath.Join(srcDir, "assets"), 0o755); err != nil {
		t.Fatal(err)
	}
	payloadPath := filepath.Join(srcDir, "assets", "pak01.bin")
	if err := os.WriteFile(payloadPath, []byte("game-asset-payload-123456"), 0o600); err != nil {
		t.Fatal(err)
	}

	destRoot := filepath.Join(tmp, "MovedStore")
	var stages []string
	res, err := MoveAppFolder(context.Background(), AppMoveRequest{
		AppID:         "game-1",
		AppName:       "CoolGame",
		Publisher:     "Indie Studio",
		SourcePath:    srcDir,
		TargetRoot:    destRoot,
		StopProcesses: false,
	}, func(evt AppMoveProgressEvent) {
		stages = append(stages, evt.Stage)
	})
	if err != nil {
		t.Fatalf("MoveAppFolder: %v", err)
	}
	if !res.Record.JunctionHealthy || res.CopiedFiles != 1 || res.CopiedBytes == 0 {
		t.Fatalf("unexpected MoveAppResult: %+v", res)
	}
	if len(stages) < 4 || stages[len(stages)-1] != "done" {
		t.Fatalf("expected full move progress stages ending in done, got %v", stages)
	}

	// Junction must transparently serve original file path while Preview blocks re-moving a junction.
	if !isPathReparsePoint(srcDir) {
		t.Fatal("expected srcDir to now be an NTFS reparse point")
	}
	readBack, err := os.ReadFile(payloadPath)
	if err != nil || string(readBack) != "game-asset-payload-123456" {
		t.Fatalf("transparent junction read failed: err=%v val=%q", err, string(readBack))
	}
	if reMove := PreviewAppMove(AppMoveRequest{SourcePath: srcDir, TargetRoot: destRoot}); reMove.CanMove {
		t.Fatalf("expected re-moving an existing junction to be blocked, got %+v", reMove)
	}

	// Now restore back to real directory on original location.
	restoreRes, err := RestoreMovedApp(context.Background(), res.Record, false, nil)
	if err != nil {
		t.Fatalf("RestoreMovedApp: %v", err)
	}
	if !restoreRes.Restored || restoreRes.CopiedFiles != 1 {
		t.Fatalf("unexpected RestoreMovedApp result: %+v", restoreRes)
	}
	if isPathReparsePoint(srcDir) {
		t.Fatal("expected restored directory to be a normal non-reparse folder")
	}
	restoredBytes, err := os.ReadFile(payloadPath)
	if err != nil || string(restoredBytes) != "game-asset-payload-123456" {
		t.Fatalf("restored file mismatch: err=%v val=%q", err, string(restoredBytes))
	}
	if dirExists(res.Record.TargetPath) {
		t.Fatalf("expected moved target folder %s to be removed after restore", res.Record.TargetPath)
	}

	_ = runtime.GOOS
}

func TestDetectMoveWarningsAndForceReadOnlyCleanup(t *testing.T) {
	warnings := detectMoveWarnings(`C:\Riot Games\VALORANT`, `D:\SakenMovedApps\VALORANT`, "VALORANT")
	hasAnticheat := false
	for _, w := range warnings {
		if w == "anticheat" {
			hasAnticheat = true
		}
	}
	if !hasAnticheat {
		t.Fatalf("expected anticheat warning for VALORANT, got %v", warnings)
	}

	cleanWarnings := detectMoveWarnings(`C:\Tools\7-Zip`, `D:\SakenMovedApps\7-Zip`, "7-Zip")
	for _, w := range cleanWarnings {
		if w == "anticheat" {
			t.Fatalf("unexpected anticheat warning for 7-Zip: %v", cleanWarnings)
		}
	}

	roDir := filepath.Join(t.TempDir(), "ro_app")
	if err := os.MkdirAll(roDir, 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	roFile := filepath.Join(roDir, "locked.pak")
	if err := os.WriteFile(roFile, []byte("readonly"), 0o444); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	if ptr, err := windows.UTF16PtrFromString(roFile); err == nil {
		_ = windows.SetFileAttributes(ptr, windows.FILE_ATTRIBUTE_READONLY)
	}

	if err := removeDirForceReadOnly(roDir); err != nil {
		t.Fatalf("removeDirForceReadOnly: %v", err)
	}
	if _, err := os.Stat(roDir); !os.IsNotExist(err) {
		t.Fatalf("expected read-only directory to be removed, stat err=%v", err)
	}
}
