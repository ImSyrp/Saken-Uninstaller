//go:build windows

package system

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDeletePathsToRecycleBinBatchRoundTrip(t *testing.T) {
	dir := t.TempDir()
	paths := make([]string, 0, 6)
	for i := 0; i < 5; i++ {
		p := filepath.Join(dir, "sample_"+string(rune('a'+i))+".txt")
		if err := os.WriteFile(p, []byte("saken-batch-recycle"), 0o644); err != nil {
			t.Fatalf("WriteFile %s: %v", p, err)
		}
		paths = append(paths, p)
	}
	protected := filepath.Join(windowsRootDir(), "System32", "notepad.exe")
	paths = append(paths, protected)

	errs := deletePathsToRecycleBinBatch(context.Background(), paths, false)
	if errs[protected] == nil {
		t.Fatalf("expected protected path %s to be rejected", protected)
	}
	for _, p := range paths[:5] {
		if errs[p] != nil {
			t.Fatalf("expected %s to recycle cleanly, got %v", p, errs[p])
		}
		if _, statErr := os.Stat(p); !os.IsNotExist(statErr) {
			t.Fatalf("expected %s to be removed from original folder, statErr=%v", p, statErr)
		}
	}
}

func TestResolveLnkTargetCOMSmoke(t *testing.T) {
	var sampleLnk string
	if appData := strings.TrimSpace(os.Getenv("APPDATA")); appData != "" {
		startMenu := filepath.Join(appData, "Microsoft", "Windows", "Start Menu", "Programs")
		_ = filepath.WalkDir(startMenu, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			if strings.EqualFold(filepath.Ext(d.Name()), ".lnk") {
				sampleLnk = path
				return filepath.SkipAll
			}
			return nil
		})
	}
	if sampleLnk == "" {
		t.Skip("no .lnk shortcut found in user Start Menu")
	}

	resolved, err := resolveLnkTargetCOM(context.Background(), sampleLnk)
	if err != nil {
		t.Fatalf("resolveLnkTargetCOM(%q) failed: %v", sampleLnk, err)
	}
	// Some advertised/UWP shortcuts have empty GetPath(), which is valid as long as COM succeeds without error.
	_ = resolved
}

func TestListWindowsAppsNativeSmoke(t *testing.T) {
	apps, err := listWindowsAppsNative(context.Background())
	if err != nil {
		t.Fatalf("listWindowsAppsNative failed: %v", err)
	}
	if len(apps) == 0 {
		t.Skip("no removable Microsoft Store apps returned on host")
	}

	winDirLower := strings.ToLower(filepath.Clean(windowsRootDir()))
	for _, app := range apps {
		locLower := strings.ToLower(filepath.Clean(app.InstallLocation))
		if strings.HasPrefix(locLower, winDirLower+`\`) {
			t.Fatalf("unexpected Windows system app returned: %s (%s)", app.Name, app.InstallLocation)
		}
		if app.PackageFullName == "" || app.PackageName == "" {
			t.Fatalf("missing package identifiers on %#v", app)
		}
	}
}

func TestQueryWMIFeaturesAndUpdatesNative(t *testing.T) {
	if got := normalizeHotFixDate("11/12/2025"); got != "2025-11-12" {
		t.Fatalf("normalizeHotFixDate(11/12/2025) = %q", got)
	}
	if got := normalizeHotFixDate("2025-11-12"); got != "2025-11-12" {
		t.Fatalf("normalizeHotFixDate(2025-11-12) = %q", got)
	}
	if got := normalizeHotFixDate("20251112"); got != "2025-11-12" {
		t.Fatalf("normalizeHotFixDate(20251112) = %q", got)
	}
	if got := normalizeHotFixDate("01db34a1b2c3d4e5"); got == "" {
		t.Fatal("expected non-empty date for valid 16-hex FILETIME")
	}

	ctx := context.Background()
	features, err := listWindowsFeaturesWMI(ctx)
	if err != nil {
		t.Fatalf("listWindowsFeaturesWMI failed: %v", err)
	}
	if len(features) == 0 {
		t.Fatal("expected at least one enabled Windows optional feature via WMI")
	}

	updates, err := listWindowsUpdatesWMI(ctx)
	if err != nil {
		t.Fatalf("listWindowsUpdatesWMI failed: %v", err)
	}
	if len(updates) == 0 {
		t.Skip("no Win32_QuickFixEngineering hotfixes reported on host")
	}
}

func TestQueryRunningServicesSingleSyscall(t *testing.T) {
	rt := queryRunningServices([]string{"EventLog", "RpcSs", "Schedule"})
	if len(rt) == 0 {
		t.Fatal("expected core Windows services to be returned by EnumServicesStatusEx")
	}
	hasRunningPID := false
	for _, info := range rt {
		if info.Running && info.PID > 0 {
			hasRunningPID = true
			break
		}
	}
	if !hasRunningPID {
		t.Fatalf("expected at least one core service running with PID > 0, got %#v", rt)
	}
}

func BenchmarkQueryRunningServices(b *testing.B) {
	keys := []string{"EventLog", "RpcSs", "Schedule", "WinDefend", "W32Time", "Spooler", "BITS", "Dhcp", "Dnscache", "LanmanWorkstation"}
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		_ = queryRunningServices(keys)
	}
}

func BenchmarkListWindowsAppsNative(b *testing.B) {
	ctx := context.Background()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		if _, err := listWindowsAppsNative(ctx); err != nil {
			b.Fatalf("listWindowsAppsNative: %v", err)
		}
	}
}

func BenchmarkListWindowsUpdatesNative(b *testing.B) {
	ctx := context.Background()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		if _, err := listWindowsUpdatesWMI(ctx); err != nil {
			b.Fatalf("listWindowsUpdatesWMI: %v", err)
		}
	}
}

func BenchmarkListWindowsFeaturesNative(b *testing.B) {
	ctx := context.Background()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		if _, err := listWindowsFeaturesWMI(ctx); err != nil {
			b.Fatalf("listWindowsFeaturesWMI: %v", err)
		}
	}
}
