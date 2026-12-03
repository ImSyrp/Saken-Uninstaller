//go:build windows

package system

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestFilterSafePortableFolders(t *testing.T) {
	validUserDir := filepath.Join(t.TempDir(), "PortableApps")
	_ = os.MkdirAll(validUserDir, 0o755)

	got := FilterSafePortableFolders([]string{
		validUserDir,
		strings.ToLower(validUserDir), // case-insensitive duplicate
		`C:\`,
		`D:\`,
		`C:\Windows\System32`,
		`relative\portable`,
		"C:\\bad|path",
	})

	if len(got) != 1 || !strings.EqualFold(got[0], filepath.Clean(validUserDir)) {
		t.Fatalf("FilterSafePortableFolders returned %v, want only %q", got, validUserDir)
	}
}

func TestDiscoverCustomPortableApps(t *testing.T) {
	root := t.TempDir()
	toolDir := filepath.Join(root, "CoolPortable")
	if err := os.MkdirAll(toolDir, 0o755); err != nil {
		t.Fatalf("mkdir portable tool: %v", err)
	}
	exePath := filepath.Join(toolDir, "CoolPortable.exe")
	if err := os.WriteFile(exePath, []byte("MZ"), 0o600); err != nil {
		t.Fatalf("write exe: %v", err)
	}

	dupDir := filepath.Join(root, "AlreadyRegistered")
	if err := os.MkdirAll(dupDir, 0o755); err != nil {
		t.Fatalf("mkdir dup tool: %v", err)
	}
	_ = os.WriteFile(filepath.Join(dupDir, "AlreadyRegistered.exe"), []byte("MZ"), 0o600)

	existing := []InstalledApp{
		{Name: "AlreadyRegistered", InstallLocation: dupDir},
	}
	seenDirs := map[string]struct{}{normalizeWinPath(dupDir): {}}
	seenNames := map[string]struct{}{normalizeMatchToken("AlreadyRegistered"): {}}

	found := discoverScoopAndPortableApps(seenDirs, seenNames, []string{root})
	_ = existing

	var matched bool
	for _, app := range found {
		if app.Name == "CoolPortable" && app.Source == "portable" && strings.EqualFold(app.InstallLocation, toolDir) {
			matched = true
		}
		if app.Name == "AlreadyRegistered" {
			t.Fatalf("registered app should not be duplicated as portable")
		}
	}
	if !matched {
		t.Fatalf("expected CoolPortable discovered from custom root, got %+v", found)
	}
}

func TestParallelBatchUninstallMSISafe(t *testing.T) {
	apps := []InstalledApp{
		{ID: "exe-1", Name: "Exe One", UninstallString: `C:\Apps\One\uninst.exe`, InstallLocation: `C:\Apps\One`},
		{ID: "exe-2", Name: "Exe Two", UninstallString: `C:\Apps\Two\uninst.exe`, InstallLocation: `C:\Apps\Two`},
		{ID: "msi-1", Name: "MSI One", UninstallString: `msiexec.exe /x {11111111-1111-1111-1111-111111111111}`},
		{ID: "msi-2", Name: "MSI Two", UninstallString: `msiexec.exe /x {22222222-2222-2222-2222-222222222222}`},
	}

	var (
		curExe atomic.Int32
		maxExe atomic.Int32
		curMSI atomic.Int32
		maxMSI atomic.Int32
		evMu   sync.Mutex
		stages []string
	)

	runner := func(ctx context.Context, app InstalledApp, _ UninstallOptions, _ string, _ AppSettings) error {
		if strings.HasPrefix(app.ID, "msi-") {
			c := curMSI.Add(1)
			for {
				prev := maxMSI.Load()
				if c <= prev || maxMSI.CompareAndSwap(prev, c) {
					break
				}
			}
			time.Sleep(45 * time.Millisecond)
			curMSI.Add(-1)
			return nil
		}

		c := curExe.Add(1)
		for {
			prev := maxExe.Load()
			if c <= prev || maxExe.CompareAndSwap(prev, c) {
				break
			}
		}
		time.Sleep(60 * time.Millisecond)
		curExe.Add(-1)
		return nil
	}

	res, err := runBatchUninstallWithRunner(
		context.Background(),
		BatchUninstallRequest{
			Apps:           apps,
			Quiet:          true,
			MaxConcurrency: 3,
			TimeoutSeconds: 0,
		},
		"",
		DefaultSettings(),
		func(ev BatchUninstallProgressEvent) {
			evMu.Lock()
			stages = append(stages, ev.AppID+":"+ev.Stage)
			evMu.Unlock()
		},
		runner,
	)
	if err != nil {
		t.Fatalf("runBatchUninstallWithRunner failed: %v", err)
	}
	if len(res.CompletedAppIDs) != 4 || len(res.FailedErrors) != 0 {
		t.Fatalf("unexpected batch result: %+v", res)
	}
	if maxExe.Load() < 2 {
		t.Fatalf("expected non-MSI .exe uninstallers to run in parallel (maxExe=%d)", maxExe.Load())
	}
	if maxMSI.Load() != 1 {
		t.Fatalf("expected MSI uninstallers serialized exclusively (maxMSI=%d)", maxMSI.Load())
	}
	if len(stages) == 0 {
		t.Fatalf("expected progress events")
	}
}

func TestBatchUninstallHangGuardAndTerminate(t *testing.T) {
	prevTick := watchdogTickInterval
	watchdogTickInterval = 40 * time.Millisecond
	defer func() { watchdogTickInterval = prevTick }()

	apps := []InstalledApp{
		{ID: "hung-app", Name: "Hung Setup", UninstallString: `C:\Apps\Hung\uninst.exe`, InstallLocation: `C:\Apps\Hung`},
	}

	var hungSeen atomic.Bool
	runner := func(ctx context.Context, app InstalledApp, _ UninstallOptions, _ string, _ AppSettings) error {
		<-ctx.Done()
		return ctx.Err()
	}

	res, err := runBatchUninstallWithRunner(
		context.Background(),
		BatchUninstallRequest{
			Apps:           apps,
			Quiet:          true,
			MaxConcurrency: 1,
			TimeoutSeconds: 1,
		},
		"",
		DefaultSettings(),
		func(ev BatchUninstallProgressEvent) {
			if ev.AppID == "hung-app" && ev.Stage == "hung" && hungSeen.CompareAndSwap(false, true) {
				if termErr := terminateActiveUninstall(ev.AppID); termErr != nil {
					t.Errorf("terminateActiveUninstall failed: %v", termErr)
				}
			}
		},
		runner,
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !hungSeen.Load() {
		t.Fatalf("expected Hang Guard 'hung' event to fire")
	}
	if len(res.TerminatedAppIDs) != 1 || res.TerminatedAppIDs[0] != "hung-app" {
		t.Fatalf("expected hung-app in TerminatedAppIDs, got %+v", res)
	}
}

func TestValidateAndRunUninstallHook(t *testing.T) {
	origElevated := isProcessElevatedFunc
	t.Cleanup(func() { isProcessElevatedFunc = origElevated })
	isProcessElevatedFunc = func() bool { return false }

	if _, _, _, err := validateUninstallHookCommand(`C:\Windows\System32\cmd.exe & calc.exe`); err == nil {
		t.Fatalf("expected shell operator injection rejected")
	}
	if _, _, _, err := validateUninstallHookCommand(filepath.Join(t.TempDir(), "missing.cmd")); err == nil {
		t.Fatalf("expected missing script rejected")
	}

	tmpDir := t.TempDir()
	hookPath := filepath.Join(tmpDir, "hook.cmd")
	outPath := filepath.Join(tmpDir, "hook_out.txt")
	script := "@echo off\r\necho %SAKEN_HOOK_PHASE%^|%SAKEN_APP_NAME%^|%SAKEN_APP_ID% > \"" + outPath + "\"\r\n"
	if err := os.WriteFile(hookPath, []byte(script), 0o600); err != nil {
		t.Fatalf("write hook script: %v", err)
	}

	app := InstalledApp{
		ID:      "test-id-1",
		Name:    "HookTestApp",
		Version: "1.0",
	}
	if err := runUninstallHook(context.Background(), "pre", hookPath, app); err != nil {
		t.Fatalf("runUninstallHook failed: %v", err)
	}
	raw, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatalf("read hook output: %v", err)
	}
	line := strings.TrimSpace(string(raw))
	if !strings.Contains(line, "pre|HookTestApp|test-id-1") {
		t.Fatalf("unexpected hook env output: %q", line)
	}

	isProcessElevatedFunc = func() bool { return true }
	if _, _, _, err := validateUninstallHookCommand(hookPath); err == nil {
		t.Fatalf("expected unprotected/interpreter elevated uninstall hook rejected")
	}
}
