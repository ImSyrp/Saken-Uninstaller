//go:build windows

package system

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"
)

func TestScanSystemAndBrowserJunkScopes(t *testing.T) {
	provider := NewProvider()
	ctx := context.Background()

	sysCats, err := provider.ScanSystemJunk(ctx)
	if err != nil {
		t.Fatalf("ScanSystemJunk failed: %v", err)
	}
	if len(sysCats) == 0 {
		t.Fatal("expected at least one system junk category")
	}
	hasRecycle := false
	for _, cat := range sysCats {
		if cat.Group == "browser" {
			t.Fatalf("ScanSystemJunk unexpectedly included browser category: %s", cat.ID)
		}
		if cat.ID == "recycle_bin" {
			hasRecycle = true
		}
	}
	if !hasRecycle {
		t.Fatal("expected recycle_bin in ScanSystemJunk results")
	}

	browserCats, err := provider.ScanBrowserJunk(ctx)
	if err != nil {
		t.Fatalf("ScanBrowserJunk failed: %v", err)
	}
	for _, cat := range browserCats {
		if cat.Group != "browser" {
			t.Fatalf("ScanBrowserJunk unexpectedly included non-browser category %s (group=%q)", cat.ID, cat.Group)
		}
	}
}

func TestListInstalledAppsLightSkipsIcons(t *testing.T) {
	apps, err := listInstalledAppsLight(context.Background(), DefaultSettings())
	if err != nil {
		t.Fatalf("listInstalledAppsLight failed: %v", err)
	}
	for _, app := range apps {
		if app.IconDataURI != "" {
			t.Fatalf("expected IconDataURI to be empty in light mode, got non-empty for %s", app.Name)
		}
	}
}

func TestDuplicateStage2KeyFull64BitSize(t *testing.T) {
	const oneShift32 int64 = 1 << 32
	k1 := duplicateStage2Key(12345, "abcd")
	k2 := duplicateStage2Key(12345+oneShift32, "abcd")
	if k1 == k2 {
		t.Fatalf("expected distinct keys for sizes differing by 1<<32, both were %q", k1)
	}
}

func TestOpenSQLiteForInspectionZeroCopyAndWalFallback(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "Test #1 db.sqlite")

	rwDB, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("sql.Open create: %v", err)
	}
	if _, err := rwDB.Exec(`CREATE TABLE items (name TEXT); INSERT INTO items (name) VALUES ('saken');`); err != nil {
		_ = rwDB.Close()
		t.Fatalf("seed sqlite db: %v", err)
	}
	if err := rwDB.Close(); err != nil {
		t.Fatalf("close seeded db: %v", err)
	}

	ctx := context.Background()

	// Zero-copy direct read-only open when browser is closed and no WAL/journal exists.
	db, cleanup, locked, err := openSQLiteForInspection(ctx, dbPath, false)
	if err != nil || locked {
		t.Fatalf("openSQLiteForInspection direct failed: locked=%v err=%v", locked, err)
	}
	var got string
	if err := db.QueryRowContext(ctx, `SELECT name FROM items LIMIT 1`).Scan(&got); err != nil {
		cleanup()
		t.Fatalf("query direct sqlite db: %v", err)
	}
	cleanup()
	if got != "saken" {
		t.Fatalf("unexpected value %q, want saken", got)
	}

	// Fallback when -wal exists.
	walPath := dbPath + "-wal"
	if err := os.WriteFile(walPath, []byte{}, 0o600); err != nil {
		t.Fatalf("write dummy wal: %v", err)
	}
	dbWal, cleanupWal, lockedWal, err := openSQLiteForInspection(ctx, dbPath, false)
	if err != nil || lockedWal {
		t.Fatalf("openSQLiteForInspection wal fallback failed: locked=%v err=%v", lockedWal, err)
	}
	var gotWal string
	if err := dbWal.QueryRowContext(ctx, `SELECT name FROM items LIMIT 1`).Scan(&gotWal); err != nil {
		cleanupWal()
		t.Fatalf("query wal fallback db: %v", err)
	}
	cleanupWal()
	if gotWal != "saken" {
		t.Fatalf("unexpected wal fallback value %q", gotWal)
	}

	// Fallback when browserRunning == true.
	_ = os.Remove(walPath)
	dbRun, cleanupRun, lockedRun, err := openSQLiteForInspection(ctx, dbPath, true)
	if err != nil || lockedRun {
		t.Fatalf("openSQLiteForInspection running fallback failed: locked=%v err=%v", lockedRun, err)
	}
	cleanupRun()
	_ = dbRun
}

func TestIsMountedDrivePathCache(t *testing.T) {
	if !isMountedDrivePath(`C:\Windows\System32`) {
		t.Fatal("expected C:\\Windows\\System32 to be on a mounted drive")
	}
	if _, err := os.Stat(`Z:\`); err != nil {
		if isMountedDrivePath(`Z:\__nonexistent_drive_probe__`) {
			t.Fatal("expected unmounted drive letter to return false")
		}
	}
	if isMountedDrivePath(`1:\invalid`) {
		t.Fatal("expected non-alphabetic drive to return false")
	}
}

func BenchmarkIsProtectedPath(b *testing.B) {
	sample := `C:\Users\Example\AppData\Local\Temp\saken-cache\entry.tmp`
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		_ = isProtectedPath(sample)
	}
}

func BenchmarkNormalizeWinPath(b *testing.B) {
	sample := `C:\Program Files\Example App\bin\..\app.exe`
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		_ = normalizeWinPath(sample)
	}
}

func BenchmarkIsMountedDrivePath(b *testing.B) {
	sample := `C:\Program Files\Example App\app.exe`
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		_ = isMountedDrivePath(sample)
	}
}

func BenchmarkListInstalledAppsLight(b *testing.B) {
	ctx := context.Background()
	settings := DefaultSettings()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		if _, err := listInstalledAppsLight(ctx, settings); err != nil {
			b.Fatalf("listInstalledAppsLight: %v", err)
		}
	}
}
