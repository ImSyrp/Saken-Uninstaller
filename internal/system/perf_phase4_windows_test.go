//go:build windows

package system

import (
	"bytes"
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestFastWalkParallelMatchesFilepathWalk(t *testing.T) {
	root := t.TempDir()
	files := map[string]int{
		"root.bin":              0,
		"a/one.txt":             17,
		"a/sub1/two.bin":        1024,
		"b/three.bin":           4096,
		"b/sub2/deep/four.data": 8192,
		"skipme/ignored.bin":    65536,
		"skipme/sub/deep.bin":   4096,
	}
	for rel, sz := range files {
		full := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", full, err)
		}
		if err := os.WriteFile(full, bytes.Repeat([]byte("k"), sz), 0o644); err != nil {
			t.Fatalf("write %s: %v", full, err)
		}
	}

	var stdCount int64
	var stdBytes int64
	if err := filepath.WalkDir(root, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			if path != root && strings.EqualFold(d.Name(), "skipme") {
				return filepath.SkipDir
			}
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		stdCount++
		stdBytes += info.Size()
		return nil
	}); err != nil {
		t.Fatalf("WalkDir: %v", err)
	}

	var singleCount int64
	var singleBytes int64
	fastWalkSingle(context.Background(), root, fastWalkSingleOptions{
		onDir: func(_ string, name string, _ fastDirEntry) bool {
			return !strings.EqualFold(name, "skipme")
		},
		onFile: func(_ string, _ string, e fastDirEntry) bool {
			singleCount++
			singleBytes += e.size
			return true
		},
	})
	if singleCount != stdCount || singleBytes != stdBytes {
		t.Fatalf("fastWalkSingle mismatch: got (%d files, %d bytes), want (%d files, %d bytes)", singleCount, singleBytes, stdCount, stdBytes)
	}

	var parCount atomic.Int64
	var parBytes atomic.Int64
	reported := fastWalkParallel(context.Background(), []fastWalkSeed{{path: root, depth: 0}}, fastWalkParallelOptions{
		workers: 4,
		shouldEnterDir: func(_ string, name string, _ int, _ int) bool {
			return !strings.EqualFold(name, "skipme")
		},
		onFile: func(_ int, _ string, _ int, e fastDirEntry) {
			parCount.Add(1)
			parBytes.Add(e.size)
		},
	})
	if reported != stdCount || parCount.Load() != stdCount || parBytes.Load() != stdBytes {
		t.Fatalf("fastWalkParallel mismatch: got (reported=%d, count=%d, bytes=%d), want (%d, %d)", reported, parCount.Load(), parBytes.Load(), stdCount, stdBytes)
	}

	capped := fastWalkParallel(context.Background(), []fastWalkSeed{{path: root, depth: 0}}, fastWalkParallelOptions{
		workers:    4,
		maxEntries: 3,
		shouldEnterDir: func(_ string, name string, _ int, _ int) bool {
			return !strings.EqualFold(name, "skipme")
		},
	})
	if capped != 3 {
		t.Fatalf("expected capped count 3, got %d", capped)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	cancelledCount := fastWalkParallel(ctx, []fastWalkSeed{{path: root, depth: 0}}, fastWalkParallelOptions{workers: 4})
	if cancelledCount != 0 {
		t.Fatalf("expected cancelled count 0, got %d", cancelledCount)
	}
}

func TestOptimalDriveWorkersSmoke(t *testing.T) {
	w1 := optimalDriveWorkers(`C:\Windows`)
	w2 := optimalDriveWorkers(`c:\Users`)
	if w1 < 2 || w1 > 24 {
		t.Fatalf("unexpected worker count %d", w1)
	}
	if w1 != w2 {
		t.Fatalf("expected consistent cached worker count for C:, got %d vs %d", w1, w2)
	}
}

func TestDuplicateFinderV2TriPointAndSmallFiles(t *testing.T) {
	dir := t.TempDir()

	// Pair 1: 10 KB exact duplicates (<= 16 KB single-pass fast path).
	smallPayload := bytes.Repeat([]byte("S"), 10*1024)
	writeTestFile(t, filepath.Join(dir, "small_a.bin"), smallPayload)
	writeTestFile(t, filepath.Join(dir, "sub", "small_b.bin"), smallPayload)

	// Pair 2: 48 KB exact duplicates (> 16 KB tri-point + full BLAKE2b).
	largeBase := bytes.Repeat([]byte("L"), 48*1024)
	writeTestFile(t, filepath.Join(dir, "large_a.bin"), largeBase)
	writeTestFile(t, filepath.Join(dir, "sub", "large_b.bin"), largeBase)

	// Non-duplicate pair A: same size, identical head & tail, different middle byte.
	midA := append([]byte(nil), largeBase...)
	midB := append([]byte(nil), largeBase...)
	midA[24*1024] = 'X'
	midB[24*1024] = 'Y'
	writeTestFile(t, filepath.Join(dir, "mid_a.bin"), midA)
	writeTestFile(t, filepath.Join(dir, "mid_b.bin"), midB)

	// Non-duplicate pair B: same size, identical head & middle, different tail byte.
	tailA := append([]byte(nil), largeBase...)
	tailB := append([]byte(nil), largeBase...)
	tailA[len(tailA)-100] = '1'
	tailB[len(tailB)-100] = '2'
	writeTestFile(t, filepath.Join(dir, "tail_a.bin"), tailA)
	writeTestFile(t, filepath.Join(dir, "tail_b.bin"), tailB)

	// Hardlink pair: must be deduplicated by Stage 2 inode check.
	hardOrig := filepath.Join(dir, "hard_orig.bin")
	hardPayload := append([]byte(nil), largeBase...)
	hardPayload[0] = 'H'
	writeTestFile(t, hardOrig, hardPayload)
	if err := os.Link(hardOrig, filepath.Join(dir, "hard_link.bin")); err != nil {
		t.Fatalf("os.Link: %v", err)
	}

	report, err := scanDuplicateFilesWithMinBytes(context.Background(), dir, 8*1024)
	if err != nil {
		t.Fatalf("scanDuplicateFilesWithMinBytes: %v", err)
	}
	if report.TotalGroups != 2 {
		t.Fatalf("expected 2 duplicate groups, got %d (%+v)", report.TotalGroups, report.Groups)
	}
	wantReclaimable := int64(10*1024 + 48*1024)
	if report.ReclaimableBytes != wantReclaimable {
		t.Fatalf("expected reclaimable=%d, got %d", wantReclaimable, report.ReclaimableBytes)
	}
}

func TestScanSpaceRadarUnifiedDownloads(t *testing.T) {
	root := t.TempDir()
	dlDir := filepath.Join(root, "Downloads")
	heavyDir := filepath.Join(root, "HeavyProject")
	if err := os.MkdirAll(dlDir, 0o755); err != nil {
		t.Fatalf("mkdir downloads: %v", err)
	}
	if err := os.MkdirAll(heavyDir, 0o755); err != nil {
		t.Fatalf("mkdir heavy: %v", err)
	}

	oldFile := filepath.Join(dlDir, "old_installer.iso")
	writeSizedZeroFile(t, oldFile, 6*1024*1024)
	oldTime := time.Now().Add(-90 * 24 * time.Hour)
	if err := os.Chtimes(oldFile, oldTime, oldTime); err != nil {
		t.Fatalf("chtimes oldFile: %v", err)
	}

	recentFile := filepath.Join(dlDir, "recent_installer.iso")
	writeSizedZeroFile(t, recentFile, 6*1024*1024)

	bigBundle := filepath.Join(heavyDir, "bundle.bin")
	writeSizedZeroFile(t, bigBundle, 12*1024*1024)

	heavy, large, oldDL, scanned := walkRadarTreeUnified(context.Background(), root, 10*1024*1024, dlDir)
	if scanned != 3 {
		t.Fatalf("expected 3 scanned files, got %d", scanned)
	}
	if len(heavy) != 2 {
		t.Fatalf("expected 2 heavy folders (>=10 MB), got %d (%+v)", len(heavy), heavy)
	}
	if len(large) != 1 || !strings.EqualFold(large[0].Name, "bundle.bin") {
		t.Fatalf("expected bundle.bin in LargeFiles, got %+v", large)
	}
	if len(oldDL) != 1 || !strings.EqualFold(oldDL[0].Name, "old_installer.iso") || !oldDL[0].IsOldDownload {
		t.Fatalf("expected only old_installer.iso in OldDownloads, got %+v", oldDL)
	}
}

func writeTestFile(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", path, err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func writeSizedZeroFile(t *testing.T, path string, size int64) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatalf("create %s: %v", path, err)
	}
	if err := f.Truncate(size); err != nil {
		_ = f.Close()
		t.Fatalf("truncate %s: %v", path, err)
	}
	if err := f.Close(); err != nil {
		t.Fatalf("close %s: %v", path, err)
	}
}

func createBenchTree(b *testing.B, dirs, filesPerDir int) string {
	b.Helper()
	root := b.TempDir()
	payload := bytes.Repeat([]byte("A"), 256)
	for d := 0; d < dirs; d++ {
		sub := filepath.Join(root, fmt.Sprintf("bucket_%02d", d%6), fmt.Sprintf("dir_%03d", d))
		if err := os.MkdirAll(sub, 0o755); err != nil {
			b.Fatalf("mkdir: %v", err)
		}
		for f := 0; f < filesPerDir; f++ {
			p := filepath.Join(sub, fmt.Sprintf("file_%03d.dat", f))
			if err := os.WriteFile(p, payload, 0o644); err != nil {
				b.Fatalf("write: %v", err)
			}
		}
	}
	return root
}

func BenchmarkWalkDirStdlib(b *testing.B) {
	root := createBenchTree(b, 30, 50)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		var totalBytes int64
		var count int64
		_ = filepath.WalkDir(root, func(_ string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			info, infoErr := d.Info()
			if infoErr == nil && info.Mode().IsRegular() {
				totalBytes += info.Size()
				count++
			}
			return nil
		})
		if count == 0 || totalBytes == 0 {
			b.Fatalf("unexpected empty walk")
		}
	}
}

func BenchmarkFastWalkSingle(b *testing.B) {
	root := createBenchTree(b, 30, 50)
	ctx := context.Background()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		var totalBytes int64
		var count int64
		fastWalkSingle(ctx, root, fastWalkSingleOptions{
			onFile: func(_ string, _ string, e fastDirEntry) bool {
				totalBytes += e.size
				count++
				return true
			},
		})
		if count == 0 || totalBytes == 0 {
			b.Fatalf("unexpected empty walk")
		}
	}
}

func BenchmarkFastWalkParallel(b *testing.B) {
	root := createBenchTree(b, 30, 50)
	ctx := context.Background()
	workers := optimalDriveWorkers(root)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		var totalBytes atomic.Int64
		count := fastWalkParallel(ctx, []fastWalkSeed{{path: root, depth: 0}}, fastWalkParallelOptions{
			workers: workers,
			onFile: func(_ int, _ string, _ int, e fastDirEntry) {
				totalBytes.Add(e.size)
			},
		})
		if count == 0 || totalBytes.Load() == 0 {
			b.Fatalf("unexpected empty walk")
		}
	}
}

func BenchmarkDuplicateFinderV2(b *testing.B) {
	root := b.TempDir()
	for i := 0; i < 80; i++ {
		buf := bytes.Repeat([]byte{byte(i)}, 32*1024)
		p := filepath.Join(root, fmt.Sprintf("sub_%d", i%8), fmt.Sprintf("unique_%03d.bin", i))
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, buf, 0o644); err != nil {
			b.Fatalf("write unique: %v", err)
		}
	}
	for i := 0; i < 10; i++ {
		buf := bytes.Repeat([]byte{byte(200 + i)}, 32*1024)
		for copyIdx := 0; copyIdx < 2; copyIdx++ {
			p := filepath.Join(root, fmt.Sprintf("dup_%d", copyIdx), fmt.Sprintf("dup_%02d.bin", i))
			_ = os.MkdirAll(filepath.Dir(p), 0o755)
			if err := os.WriteFile(p, buf, 0o644); err != nil {
				b.Fatalf("write dup: %v", err)
			}
		}
	}

	ctx := context.Background()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		rep, err := scanDuplicateFilesWithMinBytes(ctx, root, 16*1024)
		if err != nil {
			b.Fatalf("scanDuplicateFilesWithMinBytes: %v", err)
		}
		if rep.TotalGroups != 10 {
			b.Fatalf("expected 10 groups, got %d", rep.TotalGroups)
		}
	}
}
