//go:build windows

package system

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

func TestToExtendedWinPath(t *testing.T) {
	short := `C:\Temp\sample.tmp`
	if got := toExtendedWinPath(short); got != short {
		t.Fatalf("expected short path unchanged, got %q", got)
	}

	already := `\\?\C:\Temp\sample.tmp`
	if got := toExtendedWinPath(already); got != already {
		t.Fatalf("expected extended path unchanged, got %q", got)
	}

	deep := `C:\` + strings.Repeat("segment\\", 32) + "file.tmp"
	got := toExtendedWinPath(deep)
	if !strings.HasPrefix(got, `\\?\C:\`) {
		t.Fatalf("expected extended prefix for deep path, got %q", got)
	}
}

func TestCleanDirContentsSkipsLockedAndCleansReadOnly(t *testing.T) {
	root := t.TempDir()
	oldTime := time.Now().Add(-72 * time.Hour)

	normalFile := filepath.Join(root, "normal.tmp")
	roFile := filepath.Join(root, "readonly.tmp")
	lockedFile := filepath.Join(root, "locked.tmp")

	for _, p := range []string{normalFile, roFile, lockedFile} {
		if err := os.WriteFile(p, []byte("saken-test-payload"), 0o600); err != nil {
			t.Fatalf("write %s: %v", p, err)
		}
		if err := os.Chtimes(p, oldTime, oldTime); err != nil {
			t.Fatalf("chtimes %s: %v", p, err)
		}
	}

	roPtr, err := windows.UTF16PtrFromString(roFile)
	if err != nil {
		t.Fatalf("utf16 readonly path: %v", err)
	}
	if err := windows.SetFileAttributes(roPtr, windows.FILE_ATTRIBUTE_READONLY); err != nil {
		t.Fatalf("set readonly attribute: %v", err)
	}

	// Open with shareMode = 0 so Windows raises ERROR_SHARING_VIOLATION on os.Remove.
	lockPtr, err := windows.UTF16PtrFromString(lockedFile)
	if err != nil {
		t.Fatalf("utf16 locked path: %v", err)
	}
	handle, err := windows.CreateFile(
		lockPtr,
		windows.GENERIC_READ|windows.GENERIC_WRITE,
		0,
		nil,
		windows.OPEN_EXISTING,
		windows.FILE_ATTRIBUTE_NORMAL,
		0,
	)
	if err != nil {
		t.Fatalf("lock file handle: %v", err)
	}
	defer windows.CloseHandle(handle)

	settings := AppSettings{JunkDeleteToBin: false, JunkIgnoreRecentHours: 24, JunkIgnoreRecent24h: true}
	removed, skipped, failed, freed := cleanDirContentsWithProgress(context.Background(), root, settings, nil)
	if removed != 2 || skipped != 1 || failed != 0 {
		t.Fatalf("expected removed=2 skipped=1 failed=0, got removed=%d skipped=%d failed=%d", removed, skipped, failed)
	}
	if freed <= 0 {
		t.Fatalf("expected freed bytes > 0, got %d", freed)
	}
	if _, err := os.Stat(normalFile); !os.IsNotExist(err) {
		t.Fatalf("expected normal file removed")
	}
	if _, err := os.Stat(roFile); !os.IsNotExist(err) {
		t.Fatalf("expected read-only file removed")
	}
	if _, err := os.Stat(lockedFile); err != nil {
		t.Fatalf("expected locked file preserved, stat err=%v", err)
	}
}

func TestCleanJunkWithProgressAndCancellation(t *testing.T) {
	customDir := t.TempDir()
	oldTime := time.Now().Add(-72 * time.Hour)
	sample := filepath.Join(customDir, "cache.tmp")
	if err := os.WriteFile(sample, []byte("cached-bytes"), 0o600); err != nil {
		t.Fatalf("write sample: %v", err)
	}
	if err := os.Chtimes(sample, oldTime, oldTime); err != nil {
		t.Fatalf("chtimes sample: %v", err)
	}

	settings := AppSettings{
		JunkIncludedFolders:   []string{customDir},
		JunkIgnoreRecentHours: 24,
		JunkIgnoreRecent24h:   true,
	}

	var stages []string
	res, err := cleanJunkCategoriesWithProgress(context.Background(), []string{"custom_junk"}, settings, func(ev JunkProgressEvent) {
		stages = append(stages, ev.Stage)
	})
	if err != nil {
		t.Fatalf("cleanJunkCategoriesWithProgress: %v", err)
	}
	if res.Cancelled || res.RemovedCount != 1 || res.FailedCount != 0 {
		t.Fatalf("unexpected clean result: %+v", res)
	}
	if len(stages) < 3 || stages[0] != "cleaning" || stages[len(stages)-1] != "done" {
		t.Fatalf("expected cleaning...done stage sequence, got %v", stages)
	}

	// Pre-cancelled context must abort before deleting custom_junk.
	if err := os.WriteFile(sample, []byte("keep-me"), 0o600); err != nil {
		t.Fatalf("rewrite sample: %v", err)
	}
	if err := os.Chtimes(sample, oldTime, oldTime); err != nil {
		t.Fatalf("chtimes sample: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	var cancelStages []string
	cancelRes, err := cleanJunkCategoriesWithProgress(ctx, []string{"custom_junk"}, settings, func(ev JunkProgressEvent) {
		cancelStages = append(cancelStages, ev.Stage)
	})
	if err != nil {
		t.Fatalf("cancelled run returned error: %v", err)
	}
	if !cancelRes.Cancelled {
		t.Fatalf("expected Cancelled=true, got %+v", cancelRes)
	}
	if _, err := os.Stat(sample); err != nil {
		t.Fatalf("expected file untouched on pre-cancelled run, err=%v", err)
	}
	if len(cancelStages) == 0 || cancelStages[len(cancelStages)-1] != "cancelled" {
		t.Fatalf("expected cancelled stage emitted, got %v", cancelStages)
	}
}

func TestTrashFilesWithProgressAndCancellation(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "already-gone.bin")
	res, err := trashFilesToRecycleBinWithProgress(context.Background(), []string{missing}, nil)
	if err != nil {
		t.Fatalf("missing file trash failed: %v", err)
	}
	if res.FailedCount != 0 || res.RemovedCount != 0 {
		t.Fatalf("expected disappeared file ignored cleanly, got %+v", res)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var stages []string
	cancelRes, err := trashFilesToRecycleBinWithProgress(ctx, []string{missing}, func(ev JunkProgressEvent) {
		if ev.Operation != "trashFiles" {
			t.Fatalf("expected operation=trashFiles, got %q", ev.Operation)
		}
		stages = append(stages, ev.Stage)
	})
	if err != nil {
		t.Fatalf("cancelled trash returned err: %v", err)
	}
	if !cancelRes.Cancelled {
		t.Fatalf("expected Cancelled=true, got %+v", cancelRes)
	}
	if len(stages) == 0 || stages[len(stages)-1] != "cancelled" {
		t.Fatalf("expected cancelled stage emitted, got %v", stages)
	}
}

func TestCleanOrphanedFoldersWithProgressCancelled(t *testing.T) {
	dir := t.TempDir()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var stages []string
	res, err := cleanOrphanedFoldersWithProgress(ctx, []string{dir}, t.TempDir(), func(ev JunkProgressEvent) {
		if ev.Operation != "orphaned" {
			t.Fatalf("expected operation=orphaned, got %q", ev.Operation)
		}
		stages = append(stages, ev.Stage)
	})
	if err != nil {
		t.Fatalf("cancelled orphan clean returned err: %v", err)
	}
	if !res.Cancelled {
		t.Fatalf("expected Cancelled=true, got %+v", res)
	}
	if _, statErr := os.Stat(dir); statErr != nil {
		t.Fatalf("expected dir untouched on pre-cancelled run, err=%v", statErr)
	}
	if len(stages) == 0 || stages[len(stages)-1] != "cancelled" {
		t.Fatalf("expected cancelled stage emitted, got %v", stages)
	}
}

func TestRemoveSelectedLeftoversWithProgressSkipsLockedAndCancels(t *testing.T) {
	dir := t.TempDir()
	normalFile := filepath.Join(dir, "residue.log")
	lockedFile := filepath.Join(dir, "locked.dll")
	for _, p := range []string{normalFile, lockedFile} {
		if err := os.WriteFile(p, []byte("leftover-payload"), 0o600); err != nil {
			t.Fatalf("write %s: %v", p, err)
		}
	}

	lockPtr, err := windows.UTF16PtrFromString(lockedFile)
	if err != nil {
		t.Fatalf("utf16 locked path: %v", err)
	}
	handle, err := windows.CreateFile(
		lockPtr,
		windows.GENERIC_READ|windows.GENERIC_WRITE,
		0,
		nil,
		windows.OPEN_EXISTING,
		windows.FILE_ATTRIBUTE_NORMAL,
		0,
	)
	if err != nil {
		t.Fatalf("lock file handle: %v", err)
	}

	items := []LeftoverItem{
		{ID: "folder|1", Kind: LeftoverFolder, Path: dir, SizeBytes: 32, Risk: RiskSafe},
	}
	settings := AppSettings{DeleteLeftoversToBin: false, StopRunningProcesses: false}
	var stages []string
	res, err := removeSelectedLeftoversWithProgress(context.Background(), items, t.TempDir(), false, "SampleApp", settings, func(ev JunkProgressEvent) {
		if ev.Operation != "leftovers" {
			t.Fatalf("expected operation=leftovers, got %q", ev.Operation)
		}
		stages = append(stages, ev.Stage)
	})
	_ = windows.CloseHandle(handle)
	if err != nil {
		t.Fatalf("removeSelectedLeftoversWithProgress failed: %v", err)
	}
	if res.RemovedCount != 1 || res.SkippedCount != 1 || res.FailedCount != 0 {
		t.Fatalf("expected removed=1 skipped=1 failed=0, got %+v", res)
	}
	if len(stages) < 2 || stages[len(stages)-1] != "done" {
		t.Fatalf("expected done stage at end, got %v", stages)
	}

	cancelCtx, cancel := context.WithCancel(context.Background())
	cancel()
	var cancelStages []string
	cancelRes, err := removeSelectedLeftoversWithProgress(cancelCtx, items, t.TempDir(), false, "SampleApp", settings, func(ev JunkProgressEvent) {
		cancelStages = append(cancelStages, ev.Stage)
	})
	if err != nil {
		t.Fatalf("cancelled leftover clean failed: %v", err)
	}
	if !cancelRes.Cancelled {
		t.Fatalf("expected Cancelled=true, got %+v", cancelRes)
	}
	if len(cancelStages) == 0 || cancelStages[len(cancelStages)-1] != "cancelled" {
		t.Fatalf("expected cancelled stage, got %v", cancelStages)
	}
}

func TestDeletePathToRecycleBinValidationAndRoundTrip(t *testing.T) {
	for _, bad := range []string{
		"",
		"relative\\file.tmp",
		`C:\Users\*`,
		`C:\Users\?`,
		"C:\\Temp\\x\x00C:\\Windows",
		`C:\Windows\System32`,
		`\\?\C:\Windows\System32`,
	} {
		if err := deletePathToRecycleBin(bad); err == nil {
			t.Errorf("expected deletePathToRecycleBin(%q) to fail", bad)
		}
	}

	tmpDir := t.TempDir()
	missing := filepath.Join(tmpDir, "already_gone.tmp")
	if err := deletePathToRecycleBin(missing); err != nil {
		t.Fatalf("expected missing path to return nil, got %v", err)
	}

	sample := filepath.Join(tmpDir, "saken_test_recycle_sample.tmp")
	if err := os.WriteFile(sample, []byte("recycle-test"), 0o600); err != nil {
		t.Fatalf("write sample: %v", err)
	}
	if err := deletePathToRecycleBin(sample); err != nil {
		t.Fatalf("deletePathToRecycleBin(sample) failed: %v", err)
	}
	if _, err := os.Lstat(sample); !os.IsNotExist(err) {
		t.Fatalf("expected sample file removed into Recycle Bin, stat err=%v", err)
	}
}

func TestCleanDirContentsSkipsReparseJunction(t *testing.T) {
	base := t.TempDir()
	cleanRoot := filepath.Join(base, "clean_root")
	preciousDir := filepath.Join(base, "precious_target")
	if err := os.MkdirAll(cleanRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(preciousDir, 0o755); err != nil {
		t.Fatal(err)
	}

	oldTime := time.Now().Add(-72 * time.Hour)
	preciousFile := filepath.Join(preciousDir, "do_not_delete.txt")
	if err := os.WriteFile(preciousFile, []byte("keep-safe"), 0o600); err != nil {
		t.Fatal(err)
	}
	_ = os.Chtimes(preciousFile, oldTime, oldTime)

	junctionPath := filepath.Join(cleanRoot, "junction_link")
	if out, err := exec.Command("cmd.exe", "/c", "mklink", "/J", junctionPath, preciousDir).CombinedOutput(); err != nil {
		t.Fatalf("mklink /J failed: %v (%s)", err, string(out))
	}

	junkFile := filepath.Join(cleanRoot, "disposable.tmp")
	if err := os.WriteFile(junkFile, []byte("junk"), 0o600); err != nil {
		t.Fatal(err)
	}
	_ = os.Chtimes(junkFile, oldTime, oldTime)

	settings := AppSettings{JunkDeleteToBin: false, JunkIgnoreRecentHours: 24, JunkIgnoreRecent24h: true}
	removed, _, failed, _ := cleanDirContentsWithProgress(context.Background(), cleanRoot, settings, nil)
	if removed != 1 || failed != 0 {
		t.Fatalf("expected removed=1 failed=0, got removed=%d failed=%d", removed, failed)
	}
	if _, err := os.Lstat(junkFile); !os.IsNotExist(err) {
		t.Fatalf("expected junk file removed")
	}
	if _, err := os.Lstat(junctionPath); err != nil {
		t.Fatalf("expected NTFS junction link itself preserved, err=%v", err)
	}
	if _, err := os.Stat(preciousFile); err != nil {
		t.Fatalf("expected precious file behind NTFS junction preserved, err=%v", err)
	}
}
