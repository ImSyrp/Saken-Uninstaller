package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"saken/internal/system"
)

type fakeCLIProvider struct {
	system.Provider
	isElevated  bool
	windowsApps []system.WindowsApp
	extensions  []system.BrowserExtension
	apps        []system.InstalledApp
	batchRes    system.BatchUninstallResult
	leftovers   []system.LeftoverItem
	cleanRes    system.CleanResult
}

func (f *fakeCLIProvider) InvalidateCache(string) {}

func (f *fakeCLIProvider) PlatformInfo() system.PlatformInfo {
	return system.PlatformInfo{OS: "windows", Arch: runtime.GOARCH, IsElevated: f.isElevated}
}

func (f *fakeCLIProvider) GetWindowsApps(context.Context) ([]system.WindowsApp, error) {
	return f.windowsApps, nil
}

func (f *fakeCLIProvider) GetBrowserExtensions(context.Context) ([]system.BrowserExtension, error) {
	return f.extensions, nil
}

func (f *fakeCLIProvider) GetInstalledApps(context.Context) ([]system.InstalledApp, error) {
	return f.apps, nil
}

func (f *fakeCLIProvider) BatchUninstallApps(_ context.Context, _ system.BatchUninstallRequest, _ string, _ func(system.BatchUninstallProgressEvent)) (system.BatchUninstallResult, error) {
	return f.batchRes, nil
}

func (f *fakeCLIProvider) ScanBatchLeftovers(context.Context, []system.InstalledApp, string) ([]system.LeftoverItem, error) {
	return f.leftovers, nil
}

func (f *fakeCLIProvider) RemoveLeftovers(context.Context, []system.LeftoverItem, string, bool, string) (system.CleanResult, error) {
	return f.cleanRes, nil
}

func TestShouldRunCLIAndVersionHelp(t *testing.T) {
	if shouldRunCLI([]string{"saken.exe"}) {
		t.Fatal("GUI launch without args must not trigger CLI mode")
	}
	for _, args := range [][]string{
		{"saken.exe", "cli", "help"},
		{"saken.exe", "--cli", "version"},
		{"saken.exe", "--help"},
		{"saken.exe", "--version"},
	} {
		if !shouldRunCLI(args) {
			t.Fatalf("expected shouldRunCLI(%v) = true", args)
		}
	}

	app := &App{}
	var out, errBuf bytes.Buffer
	code := runCLI([]string{"cli", "version", "--json"}, app, &out, &errBuf)
	if code != 0 || errBuf.Len() != 0 {
		t.Fatalf("version --json failed: code=%d stderr=%s", code, errBuf.String())
	}
	var ver map[string]any
	if err := json.Unmarshal(out.Bytes(), &ver); err != nil {
		t.Fatalf("unmarshal version JSON: %v", err)
	}
	if ver["name"] != "Saken Uninstaller" || ver["version"] != appVersion || ver["arch"] != runtime.GOARCH {
		t.Fatalf("unexpected version JSON: %+v", ver)
	}
}

func TestCLIWindowsAppsAndExtensionsDryRunAndJSON(t *testing.T) {
	app := &App{
		settings: system.DefaultSettings(),
		provider: &fakeCLIProvider{
			windowsApps: []system.WindowsApp{
				{ID: "clipchamp", Name: "Clipchamp", PackageName: "Clipchamp.Clipchamp", PackageFullName: "Clipchamp.Clipchamp_2.0_x64__yxz26nhyzhsrt", Safety: "safe"},
				{ID: "shell", Name: "Windows Shell", PackageName: "Microsoft.Windows.ShellExperienceHost", PackageFullName: "Microsoft.Windows.ShellExperienceHost_1.0_neutral__cw5n1h2txyewy", Safety: "protected"},
			},
			extensions: []system.BrowserExtension{
				{ID: "edge:Default:abc", ExtensionID: "abc", Name: "AdGuard AdBlocker", BrowserName: "Edge", BrowserID: "edge", Removable: true},
				{ID: "chrome:Default:def", ExtensionID: "def", Name: "React DevTools", BrowserName: "Chrome", BrowserID: "chrome", HighPrivilege: true, Removable: true},
			},
			apps: []system.InstalledApp{
				{ID: "app1", Name: "Contoso Studio", Version: "1.2.3", Publisher: "Contoso"},
			},
		},
	}

	var out, errBuf bytes.Buffer
	if code := runCLI([]string{"cli", "windows-apps", "list", "--safe-only", "--json"}, app, &out, &errBuf); code != 0 {
		t.Fatalf("windows-apps list failed: code=%d err=%s", code, errBuf.String())
	}
	var listedUWP []system.WindowsApp
	if err := json.Unmarshal(out.Bytes(), &listedUWP); err != nil || len(listedUWP) != 1 || listedUWP[0].Name != "Clipchamp" {
		t.Fatalf("unexpected windows-apps list output: err=%v out=%s", err, out.String())
	}

	// Refuses uninstalling protected package.
	out.Reset()
	errBuf.Reset()
	if code := runCLI([]string{"cli", "windows-apps", "uninstall", "ShellExperienceHost", "--dry-run"}, app, &out, &errBuf); code == 0 {
		t.Fatal("expected non-zero exit when targeting protected Windows package")
	}

	// Allows dry-run on safe UWP package.
	out.Reset()
	errBuf.Reset()
	if code := runCLI([]string{"cli", "windows-apps", "uninstall", "Clipchamp", "--dry-run", "--json"}, app, &out, &errBuf); code != 0 {
		t.Fatalf("windows-apps dry-run failed: code=%d err=%s", code, errBuf.String())
	}
	if !strings.Contains(out.String(), `"dryRun": true`) || !strings.Contains(out.String(), "Clipchamp.Clipchamp") {
		t.Fatalf("unexpected dry-run JSON: %s", out.String())
	}

	// Browser filtering & dry-run for extensions.
	out.Reset()
	errBuf.Reset()
	if code := runCLI([]string{"cli", "extensions", "list", "--browser", "edge", "--json"}, app, &out, &errBuf); code != 0 {
		t.Fatalf("extensions list failed: code=%d err=%s", code, errBuf.String())
	}
	var exts []system.BrowserExtension
	if err := json.Unmarshal(out.Bytes(), &exts); err != nil || len(exts) != 1 || exts[0].BrowserID != "edge" {
		t.Fatalf("unexpected extensions list JSON: %s", out.String())
	}

	out.Reset()
	errBuf.Reset()
	if code := runCLI([]string{"cli", "extensions", "remove", "React", "--dry-run"}, app, &out, &errBuf); code != 0 {
		t.Fatalf("extensions remove dry-run failed: code=%d err=%s", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "[dry-run] Would remove: React DevTools") {
		t.Fatalf("unexpected extensions dry-run output: %s", out.String())
	}

	out.Reset()
	errBuf.Reset()
	if code := runCLI([]string{"cli", "apps", "list", "--query", "Contoso"}, app, &out, &errBuf); code != 0 {
		t.Fatalf("apps list failed: code=%d err=%s", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "Contoso Studio") {
		t.Fatalf("unexpected apps list output: %s", out.String())
	}
}

func TestInstallMonitorSessionAndTracePersistence(t *testing.T) {
	tmp := t.TempDir()
	app := &App{
		tracesPathOverride: filepath.Join(tmp, "saken.traces.json"),
		settings:           system.DefaultSettings(),
	}

	summary, err := app.StartInstallMonitor("Contoso Test App", "", false)
	if err != nil {
		t.Fatalf("StartInstallMonitor: %v", err)
	}
	if summary.AppName != "Contoso Test App" || summary.FolderCount == 0 {
		t.Fatalf("unexpected snapshot summary: %+v", summary)
	}
	if app.GetActiveInstallMonitor() == nil {
		t.Fatal("expected non-nil GetActiveInstallMonitor")
	}

	// Second concurrent start must be rejected cleanly.
	if _, err := app.StartInstallMonitor("Another", "", false); err == nil {
		t.Fatal("expected error starting duplicate monitor session")
	}

	record, err := app.FinishInstallMonitor()
	if err != nil {
		t.Fatalf("FinishInstallMonitor: %v", err)
	}
	if record.ID != summary.SessionID || record.Name != "Contoso Test App" {
		t.Fatalf("unexpected saved trace record: %+v", record)
	}
	if app.GetActiveInstallMonitor() != nil {
		t.Fatal("expected active monitor cleared after finish")
	}

	listed, err := app.ListInstallTraces()
	if err != nil || len(listed) != 1 || listed[0].ID != record.ID {
		t.Fatalf("ListInstallTraces unexpected: err=%v listed=%+v", err, listed)
	}

	// CLI traces list check.
	var out, errBuf bytes.Buffer
	if code := runCLI([]string{"cli", "traces", "list", "--json"}, app, &out, &errBuf); code != 0 {
		t.Fatalf("cli traces list failed: code=%d err=%s", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "Contoso Test App") {
		t.Fatalf("unexpected cli traces output: %s", out.String())
	}

	if err := app.DeleteInstallTrace(record.ID); err != nil {
		t.Fatalf("DeleteInstallTrace: %v", err)
	}
	afterDel, err := app.ListInstallTraces()
	if err != nil || len(afterDel) != 0 {
		t.Fatalf("expected 0 traces after delete, got %+v (err=%v)", afterDel, err)
	}
}

func TestCLIAppsRegexFiltersAndApplyList(t *testing.T) {
	tmp := t.TempDir()
	sakenListPath := filepath.Join(tmp, "cleanup.sakenlist")
	presetBytes, err := system.FormatPresetListJSON(system.UninstallPresetList{
		Name:          "Test Cleanup",
		Quiet:         true,
		ScanLeftovers: true,
		Rules: []system.UninstallPresetRule{
			{ID: "r1", NamePattern: `^contoso\s+helper$`, UseRegex: true},
		},
	})
	if err != nil {
		t.Fatalf("FormatPresetListJSON: %v", err)
	}
	if err := os.WriteFile(sakenListPath, presetBytes, 0o600); err != nil {
		t.Fatalf("WriteFile sakenlist: %v", err)
	}

	app := &App{
		settings: system.DefaultSettings(),
		provider: &fakeCLIProvider{
			apps: []system.InstalledApp{
				{
					ID:                "pup-1",
					Name:              "McAfee WebAdvisor",
					Publisher:         "McAfee",
					BundleFlag:        true,
					HasQuietUninstall: true,
					SignatureStatus:   "unsigned",
					Source:            "registry",
				},
				{
					ID:                "helper-1",
					Name:              "Contoso Helper",
					Publisher:         "Contoso",
					HasQuietUninstall: true,
					SignatureStatus:   "valid",
					Source:            "registry",
				},
			},
			batchRes: system.BatchUninstallResult{
				CompletedAppIDs: []string{"helper-1"},
			},
			leftovers: []system.LeftoverItem{
				{Path: filepath.Join(tmp, "leftover"), Risk: system.RiskSafe},
			},
			cleanRes: system.CleanResult{RemovedCount: 1, FreedBytes: 1024},
		},
	}

	// Regex + flags filtering in `cli apps list`.
	var out, errBuf bytes.Buffer
	if code := runCLI([]string{"cli", "apps", "list", "--query", "^contoso", "--regex", "--json"}, app, &out, &errBuf); code != 0 {
		t.Fatalf("apps list --regex failed: code=%d err=%s", code, errBuf.String())
	}
	var regexApps []system.InstalledApp
	if err := json.Unmarshal(out.Bytes(), &regexApps); err != nil || len(regexApps) != 1 || regexApps[0].ID != "helper-1" {
		t.Fatalf("unexpected --regex apps list: err=%v out=%s", err, out.String())
	}

	out.Reset()
	errBuf.Reset()
	if code := runCLI([]string{"cli", "apps", "list", "--unsigned", "--bundleware", "--json"}, app, &out, &errBuf); code != 0 {
		t.Fatalf("apps list --unsigned --bundleware failed: code=%d err=%s", code, errBuf.String())
	}
	var flaggedApps []system.InstalledApp
	if err := json.Unmarshal(out.Bytes(), &flaggedApps); err != nil || len(flaggedApps) != 1 || flaggedApps[0].ID != "pup-1" {
		t.Fatalf("unexpected --unsigned --bundleware output: err=%v out=%s", err, out.String())
	}

	// Invalid regex fails with usage exit code 2.
	out.Reset()
	errBuf.Reset()
	if code := runCLI([]string{"cli", "apps", "list", "--query", "[broken", "--regex"}, app, &out, &errBuf); code != 2 {
		t.Fatalf("expected exit 2 on invalid regex, got %d", code)
	}

	// Built-in preset dry-run via `cli apply-list bloatware-pup --dry-run --json`.
	out.Reset()
	errBuf.Reset()
	if code := runCLI([]string{"cli", "apply-list", "bloatware-pup", "--dry-run", "--json"}, app, &out, &errBuf); code != 0 {
		t.Fatalf("apply-list dry-run failed: code=%d err=%s", code, errBuf.String())
	}
	if !strings.Contains(out.String(), `"dryRun": true`) || !strings.Contains(out.String(), "McAfee WebAdvisor") {
		t.Fatalf("unexpected apply-list dry-run JSON: %s", out.String())
	}

	// File-based .sakenlist execution + leftovers cleanup.
	out.Reset()
	errBuf.Reset()
	if code := runCLI([]string{"cli", "apply-list", sakenListPath, "--leftovers", "--concurrency", "2", "--timeout", "60", "--json"}, app, &out, &errBuf); code != 0 {
		t.Fatalf("apply-list file execution failed: code=%d err=%s", code, errBuf.String())
	}
	if !strings.Contains(out.String(), `"removedCount": 1`) || !strings.Contains(out.String(), `"helper-1"`) {
		t.Fatalf("unexpected apply-list execution JSON: %s", out.String())
	}
}

func TestCLIMoveCommandsAndRoundTrip(t *testing.T) {
	tmp := t.TempDir()
	app := &App{
		settings:              system.DefaultSettings(),
		movedAppsPathOverride: filepath.Join(tmp, "saken.moved.json"),
		provider:              &fakeCLIProvider{},
	}

	var out, errBuf bytes.Buffer
	if code := runCLI([]string{"cli", "move", "list", "--json"}, app, &out, &errBuf); code != 0 {
		t.Fatalf("cli move list failed: code=%d err=%s", code, errBuf.String())
	}
	if !strings.Contains(out.String(), `"drives"`) || !strings.Contains(out.String(), `"movedApps"`) {
		t.Fatalf("unexpected move list JSON: %s", out.String())
	}

	srcDir := filepath.Join(tmp, "Apps", "SampleUtility")
	dstRoot := filepath.Join(tmp, "TargetStore")
	if err := os.MkdirAll(srcDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcDir, "app.dat"), []byte("cli-move-test"), 0o600); err != nil {
		t.Fatal(err)
	}

	out.Reset()
	errBuf.Reset()
	if code := runCLI([]string{"cli", "move", "app", srcDir, "--to", dstRoot, "--dry-run", "--json"}, app, &out, &errBuf); code != 0 {
		t.Fatalf("cli move app --dry-run failed: code=%d err=%s", code, errBuf.String())
	}
	if !strings.Contains(out.String(), `"dryRun": true`) || !strings.Contains(out.String(), "SampleUtility") {
		t.Fatalf("unexpected move dry-run output: %s", out.String())
	}

	if pv := app.PreviewAppMove(system.AppMoveRequest{SourcePath: srcDir, TargetRoot: dstRoot}); pv.CanMove {
		out.Reset()
		errBuf.Reset()
		if code := runCLI([]string{"cli", "move", "app", srcDir, "--to", dstRoot, "--no-stop", "--json"}, app, &out, &errBuf); code != 0 {
			t.Fatalf("cli move app failed: code=%d err=%s", code, errBuf.String())
		}
		var moveRes system.AppMoveResult
		if err := json.Unmarshal(out.Bytes(), &moveRes); err != nil || !moveRes.Record.JunctionHealthy {
			t.Fatalf("unexpected move JSON result: err=%v out=%s", err, out.String())
		}

		out.Reset()
		errBuf.Reset()
		if code := runCLI([]string{"cli", "move", "restore", moveRes.Record.ID, "--no-stop", "--json"}, app, &out, &errBuf); code != 0 {
			t.Fatalf("cli move restore failed: code=%d err=%s", code, errBuf.String())
		}
		if !strings.Contains(out.String(), `"restored": true`) {
			t.Fatalf("unexpected restore JSON: %s", out.String())
		}
	}
}

func TestCLITasksAndContextMenuListJSON(t *testing.T) {
	app := &App{
		settings: system.DefaultSettings(),
		provider: &fakeCLIProvider{},
	}

	var out, errBuf bytes.Buffer
	if code := runCLI([]string{"cli", "tasks", "list", "--orphaned", "--json"}, app, &out, &errBuf); code != 0 {
		t.Fatalf("cli tasks list failed: code=%d err=%s", code, errBuf.String())
	}
	var tasks []system.ScheduledTaskItem
	if err := json.Unmarshal(out.Bytes(), &tasks); err != nil {
		t.Fatalf("unmarshal tasks JSON: %v (out=%s)", err, out.String())
	}

	out.Reset()
	errBuf.Reset()
	if code := runCLI([]string{"cli", "context-menu", "list", "--scope", "file", "--json"}, app, &out, &errBuf); code != 0 {
		t.Fatalf("cli context-menu list failed: code=%d err=%s", code, errBuf.String())
	}
	var cmItems []system.ContextMenuItem
	if err := json.Unmarshal(out.Bytes(), &cmItems); err != nil {
		t.Fatalf("unmarshal context-menu JSON: %v (out=%s)", err, out.String())
	}
}

func TestShouldAutoElevateGuardsLoopAndCLI(t *testing.T) {
	cfg := system.DefaultSettings()
	prov := &fakeCLIProvider{isElevated: false}
	app := &App{settings: cfg, provider: prov}

	if app.ShouldAutoElevate([]string{"saken.exe"}) {
		t.Fatal("expected ShouldAutoElevate=false when AlwaysRunAsAdmin is disabled")
	}

	app.settings.AlwaysRunAsAdmin = true
	if !app.ShouldAutoElevate([]string{"saken.exe"}) {
		t.Fatal("expected ShouldAutoElevate=true for non-elevated GUI launch when AlwaysRunAsAdmin=true")
	}
	if app.ShouldAutoElevate([]string{"saken.exe", "--elevate-attempted"}) {
		t.Fatal("expected ShouldAutoElevate=false when --elevate-attempted is present to prevent UAC loops")
	}
	if app.ShouldAutoElevate([]string{"saken.exe", "--no-auto-elevate"}) {
		t.Fatal("expected ShouldAutoElevate=false when --no-auto-elevate is present")
	}
	if app.ShouldAutoElevate([]string{"saken.exe", "cli", "apps", "list"}) {
		t.Fatal("expected ShouldAutoElevate=false for headless CLI invocations")
	}

	prov.isElevated = true
	if app.ShouldAutoElevate([]string{"saken.exe"}) {
		t.Fatal("expected ShouldAutoElevate=false when already elevated")
	}
}
