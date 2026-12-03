//go:build windows

package system

import (
	"context"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
)

func TestBuildDevGamingJunkSpecsOnlyExistingDirs(t *testing.T) {
	specs := buildDevGamingJunkSpecs()
	for _, spec := range specs {
		dirs := spec.paths()
		if len(dirs) == 0 {
			t.Fatalf("spec %s returned empty dirs", spec.id)
		}
		for _, d := range dirs {
			info, err := os.Stat(d)
			if err != nil || !info.IsDir() {
				t.Fatalf("spec %s included missing dir %s", spec.id, d)
			}
		}
	}
}

func TestScanSpaceRadarOnTempDir(t *testing.T) {
	root := t.TempDir()
	heavySub := filepath.Join(root, "Projects")
	if err := os.MkdirAll(heavySub, 0o755); err != nil {
		t.Fatal(err)
	}
	largeFile := filepath.Join(heavySub, "bundle.bin")
	f, err := os.Create(largeFile)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(12 * 1024 * 1024); err != nil {
		_ = f.Close()
		t.Fatal(err)
	}
	_ = f.Close()

	report, err := scanSpaceRadar(context.Background(), root, 10, DefaultSettings())
	if err != nil {
		t.Fatalf("scanSpaceRadar failed: %v", err)
	}
	if len(report.LargeFiles) != 1 || report.LargeFiles[0].Name != "bundle.bin" {
		t.Fatalf("expected bundle.bin in LargeFiles, got %+v", report.LargeFiles)
	}
	if len(report.HeavyFolders) != 1 || report.HeavyFolders[0].Name != "Projects" {
		t.Fatalf("expected Projects in HeavyFolders, got %+v", report.HeavyFolders)
	}
	if report.DevGamingCaches == nil || report.OldDownloads == nil {
		t.Fatal("expected non-nil slices on SpaceRadarReport")
	}
}

func TestTrashFilesRefusesProtectedPaths(t *testing.T) {
	winIni := filepath.Join(windowsRootDir(), "win.ini")
	res, err := trashFilesToRecycleBin([]string{`C:\Windows`, winIni, t.TempDir()})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.RemovedCount != 0 || res.FailedCount != 3 {
		t.Fatalf("expected 0 removed and 3 refused, got removed=%d failed=%d", res.RemovedCount, res.FailedCount)
	}
}

func TestRunDiagnosticsSmoke(t *testing.T) {
	provider := NewProvider()
	report, err := provider.RunDiagnostics(context.Background())
	if err != nil {
		t.Fatalf("RunDiagnostics returned error: %v", err)
	}
	if report.Score < 45 || report.Score > 100 {
		t.Fatalf("unexpected diagnostic score: %d", report.Score)
	}
	if len(report.Insights) == 0 && len(report.CorruptedApps) == 0 {
		t.Fatal("expected at least one diagnostic insight or corrupted app finding")
	}
}

func TestParseLnkLocalBasePath(t *testing.T) {
	target := `C:\Tools\demo.exe`
	linkInfoHdrSize := uint32(28)
	localBaseOff := linkInfoHdrSize
	linkInfoBody := append([]byte(target), 0, 0)
	linkInfoSize := linkInfoHdrSize + uint32(len(linkInfoBody))

	buf := make([]byte, lnkHeaderSize+int(linkInfoSize))
	binary.LittleEndian.PutUint32(buf[0:4], lnkHeaderSize)
	binary.LittleEndian.PutUint32(buf[20:24], lnkHasLinkInfo)
	binary.LittleEndian.PutUint32(buf[lnkHeaderSize:lnkHeaderSize+4], linkInfoSize)
	binary.LittleEndian.PutUint32(buf[lnkHeaderSize+4:lnkHeaderSize+8], linkInfoHdrSize)
	binary.LittleEndian.PutUint32(buf[lnkHeaderSize+16:lnkHeaderSize+20], localBaseOff)
	copy(buf[lnkHeaderSize+int(localBaseOff):], linkInfoBody)

	if got := parseLnkLocalBasePath(buf); got != target {
		t.Fatalf("parseLnkLocalBasePath got %q, want %q", got, target)
	}
}

func TestClassifyTargetSafetyProtectsSystem(t *testing.T) {
	winDir := windowsRootDir()
	explorer := filepath.Join(winDir, "explorer.exe")
	svchost := filepath.Join(winDir, "System32", "svchost.exe")

	if s, _ := classifyTargetSafety(explorer); s != "protected" {
		t.Fatalf("expected explorer.exe protected, got %q", s)
	}
	if s, _ := classifyTargetSafety(svchost); s != "protected" {
		t.Fatalf("expected svchost.exe protected, got %q", s)
	}
	if err := killTargetProcess(explorer); err == nil {
		t.Fatal("expected killTargetProcess to refuse explorer.exe")
	}
}

func TestListTargetCandidatesSmoke(t *testing.T) {
	cands, err := listTargetCandidates(context.Background())
	if err != nil {
		t.Fatalf("listTargetCandidates returned error: %v", err)
	}
	if cands == nil {
		t.Fatal("expected non-nil TargetCandidate slice")
	}
}
