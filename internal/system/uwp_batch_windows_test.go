//go:build windows

package system

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRemoveWindowsAppsWithRunner(t *testing.T) {
	ctx := context.Background()
	var (
		executed []string
		stages   []string
	)

	apps := []WindowsApp{
		{ID: "a1", Name: "CoolApp", PackageName: "Contoso.CoolApp", PackageFullName: "Contoso.CoolApp_1.0.0_x64__8wekyb3d8bbwe", SizeBytes: 1024},
		{ID: "a1dup", Name: "CoolApp", PackageName: "Contoso.CoolApp", PackageFullName: "contoso.coolapp_1.0.0_x64__8wekyb3d8bbwe", SizeBytes: 1024},
		{ID: "prot", Name: "Microsoft Store", PackageName: "Microsoft.WindowsStore", PackageFullName: "Microsoft.WindowsStore_22401.1401.1.0_x64__8wekyb3d8bbwe", SizeBytes: 2048},
		{ID: "bad", Name: "BadID", PackageName: "Bad", PackageFullName: "invalid;rm -rf", SizeBytes: 512},
		{ID: "fail", Name: "BrokenApp", PackageName: "Contoso.BrokenApp", PackageFullName: "Contoso.BrokenApp_2.0.0_x64__8wekyb3d8bbwe", SizeBytes: 4096},
	}

	res, err := removeWindowsAppsWithRunner(ctx, apps, func(ev JunkProgressEvent) {
		if ev.Operation != "windowsAppsBatch" {
			t.Fatalf("unexpected operation tag: %s", ev.Operation)
		}
		stages = append(stages, ev.Stage)
	}, func(_ context.Context, pkg string) error {
		executed = append(executed, pkg)
		if strings.HasPrefix(pkg, "Contoso.BrokenApp") {
			return errors.New("mock appx failure")
		}
		return nil
	})
	if err != nil {
		t.Fatalf("removeWindowsAppsWithRunner failed: %v", err)
	}
	if len(executed) != 2 {
		t.Fatalf("expected 2 non-protected valid packages executed, got %v", executed)
	}
	if res.RemovedCount != 1 || res.SkippedCount != 2 || res.FailedCount != 1 || res.FreedBytes != 1024 {
		t.Fatalf("unexpected batch CleanResult: %+v", res)
	}
	if len(stages) == 0 || stages[len(stages)-1] != "done" {
		t.Fatalf("expected final done stage, got %v", stages)
	}
}

func TestRemoveWindowsAppsCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	res, err := removeWindowsAppsWithRunner(ctx, []WindowsApp{
		{ID: "a1", Name: "App1", PackageFullName: "Contoso.App1_1.0_x64__8wekyb3d8bbwe"},
	}, nil, func(context.Context, string) error {
		t.Fatal("runner must not be called when already cancelled")
		return nil
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !res.Cancelled {
		t.Fatalf("expected Cancelled=true")
	}
}

func TestScanBatchWindowsAppLeftoversSinglePass(t *testing.T) {
	tmp := t.TempDir()
	pkgRoot := filepath.Join(tmp, "Packages")
	famA := "Contoso.Alpha_8wekyb3d8bbwe"
	famB := "Contoso.Beta_8wekyb3d8bbwe"
	famProt := "Microsoft.WindowsStore_8wekyb3d8bbwe"

	for _, fam := range []string{famA, famB, famProt} {
		dir := filepath.Join(pkgRoot, fam, "LocalState")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		_ = os.WriteFile(filepath.Join(dir, "state.dat"), []byte("12345"), 0o600)
	}

	items, err := scanBatchWindowsAppLeftoversWithLocalAppData(context.Background(), []WindowsApp{
		{Name: "Alpha", PackageName: "Contoso.Alpha", PackageFullName: "Contoso.Alpha_1.0_x64__8wekyb3d8bbwe", PackageFamilyName: famA},
		{Name: "Alpha Dup", PackageName: "Contoso.Alpha", PackageFullName: "Contoso.Alpha_1.0_x64__8wekyb3d8bbwe", PackageFamilyName: famA},
		{Name: "Beta", PackageName: "Contoso.Beta", PackageFullName: "Contoso.Beta_1.0_x64__8wekyb3d8bbwe", PackageFamilyName: famB},
		{Name: "Store", PackageName: "Microsoft.WindowsStore", PackageFullName: "Microsoft.WindowsStore_1.0_x64__8wekyb3d8bbwe", PackageFamilyName: famProt},
	}, tmp, DefaultSettings(), false)
	if err != nil {
		t.Fatalf("scanBatchWindowsAppLeftoversWithLocalAppData failed: %v", err)
	}
	if len(items) != 2 {
		t.Fatalf("expected exactly 2 deduplicated non-protected folders, got %d (%+v)", len(items), items)
	}
}
