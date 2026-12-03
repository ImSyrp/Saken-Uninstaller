//go:build windows

package system

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestLauncherURIAndPackageManagerValidation(t *testing.T) {
	validURIs := []string{
		"steam://uninstall/570",
		"STEAM://uninstall/1234567",
		"uplay://uninstall/635",
		"com.epicgames.launcher://apps/Fortnite?action=uninstall",
		"com.epicgames.launcher://apps/App%3A123?action=uninstall",
	}
	for _, uri := range validURIs {
		if !isValidLauncherUninstallURI(uri) {
			t.Errorf("expected valid launcher URI %q", uri)
		}
	}

	invalidURIs := []string{
		"",
		"steam://uninstall/570 & calc.exe",
		"steam://uninstall/abc",
		"steam://run/570",
		"file:///C:/Windows/System32/cmd.exe",
		"com.epicgames.launcher://apps/Fortnite?action=install",
		"uplay://uninstall/635\" & calc",
	}
	for _, uri := range invalidURIs {
		if isValidLauncherUninstallURI(uri) {
			t.Errorf("expected unsafe launcher URI %q to be rejected", uri)
		}
	}

	if mgr, pkg, ok := parsePackageManagerUninstall("choco uninstall git -y"); !ok || mgr != "choco" || pkg != "git" {
		t.Fatalf("expected valid choco command, got ok=%v mgr=%q pkg=%q", ok, mgr, pkg)
	}
	if mgr, pkg, ok := parsePackageManagerUninstall("scoop uninstall jq"); !ok || mgr != "scoop" || pkg != "jq" {
		t.Fatalf("expected valid scoop command, got ok=%v mgr=%q pkg=%q", ok, mgr, pkg)
	}
	for _, badCmd := range []string{
		"choco uninstall git & calc.exe",
		"choco uninstall --all -y",
		"scoop uninstall jq -y",
		"scoop install jq",
		"cmd /c dir",
	} {
		if _, _, ok := parsePackageManagerUninstall(badCmd); ok {
			t.Errorf("expected unsafe package manager command %q to be rejected", badCmd)
		}
	}
}

func TestSourcePathContainmentAndSegments(t *testing.T) {
	if !isSafeSinglePathSegment("MyGame_1.0") {
		t.Fatal("expected valid folder segment to be allowed")
	}
	for _, bad := range []string{"", ".", "..", `..\evil`, "a/b", "foo*bar", "bar\n"} {
		if isSafeSinglePathSegment(bad) {
			t.Errorf("expected unsafe segment %q to be rejected", bad)
		}
	}

	base := filepath.Join(t.TempDir(), "common")
	if joined, ok := joinContainedPath(base, filepath.Join("Sub", "game.exe")); !ok || !strings.HasPrefix(joined, base) {
		t.Fatalf("expected valid relative path inside base, got ok=%v joined=%q", ok, joined)
	}
	for _, escape := range []string{`..\..\Windows\System32`, `C:\Windows\System32`, `\\server\share\x`, `a\*\b`, ""} {
		if joined, ok := joinContainedPath(base, escape); ok {
			t.Errorf("expected path escape %q to be rejected, got %q", escape, joined)
		}
	}
}

func TestFormatRegSZValueAndBackupFailClosedAndUnique(t *testing.T) {
	if got := formatRegSZValue(`C:\Apps\Demo "1"`); got != `"C:\\Apps\\Demo \"1\""` {
		t.Fatalf("unexpected plain reg SZ encoding: %q", got)
	}
	if got := formatRegSZValue("line1\r\nline2"); !strings.HasPrefix(got, "hex(1):") || strings.ContainsAny(got, "\r\n") {
		t.Fatalf("expected multiline string encoded as single-line hex(1):, got %q", got)
	}

	backupDir := t.TempDir()
	// Invalid registry root must fail-closed instead of returning an empty success.
	if _, err := exportRegistryBackup("bad", []string{`HKUNKNOWN\Software\Test`}, backupDir); err == nil {
		t.Fatal("expected invalid registry root to fail backup closed")
	}

	// Non-existent key under a valid hive is skipped cleanly with no file needed.
	path, err := exportRegistryBackup("missing", []string{`HKCU\Software\Saken_NonExistent_Test_Key_99999`}, backupDir)
	if err != nil || path != "" {
		t.Fatalf("expected non-existent key to return empty backup without error, got path=%q err=%v", path, err)
	}
}

func TestWriteFileAtomicCreatesAndReplacesCleanly(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "nested", "state.json")

	if err := WriteFileAtomic(target, []byte(`{"v":1}`), 0o600); err != nil {
		t.Fatalf("first WriteFileAtomic: %v", err)
	}
	if err := WriteFileAtomic(target, []byte(`{"v":2}`), 0o600); err != nil {
		t.Fatalf("overwrite WriteFileAtomic: %v", err)
	}
	got, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != `{"v":2}` {
		t.Fatalf("expected updated contents, got %q", string(got))
	}

	entries, err := os.ReadDir(filepath.Dir(target))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "state.json" {
		t.Fatalf("expected no leftover temp files, got %v", entries)
	}
}

func TestWingetMatchAvoidsGenericFalsePositivesAndDuplicateIDs(t *testing.T) {
	byPath := map[string]processUsage{
		normalizeWinPath(`C:\Users\Demo\AppData\Local\Programs\Microsoft VS Code\Code.exe`): {ProcessCount: 1},
		normalizeWinPath(`C:\Windows\System32\msedgewebview2.exe`):                           {ProcessCount: 2},
		normalizeWinPath(`C:\Apps\AndroidStudio\bin\studio64.exe`):                           {ProcessCount: 1},
	}

	obs := AppUpdateItem{Name: "OBS Studio", ID: "OBSProject.OBSStudio"}
	if running, exe := matchRunningProcessForUpdate(obs, byPath); running || exe != "" {
		t.Fatalf("expected OBS Studio not to match unrelated generic processes, got running=%v exe=%q", running, exe)
	}
	edgeUpdate := AppUpdateItem{Name: "Microsoft Edge WebView2 Runtime", ID: "Microsoft.EdgeWebView2Runtime"}
	if running, exe := matchRunningProcessForUpdate(edgeUpdate, byPath); running || exe != "" {
		t.Fatalf("expected msedgewebview2.exe never to match update kill targets, got running=%v exe=%q", running, exe)
	}

	reg := newWingetUpgradeRegistry()
	if err := reg.register("git.git", func() {}); err != nil {
		t.Fatalf("first register failed: %v", err)
	}
	if err := reg.register("git.git", func() {}); err == nil {
		t.Fatal("expected duplicate active package register to be rejected")
	}
	reg.unregister("git.git")
}

func TestStopProcessesAndServiceProtections(t *testing.T) {
	ownExe, err := os.Executable()
	if err == nil {
		if err := stopProcessesByExePath(ownExe); err == nil {
			t.Fatal("expected stopProcessesByExePath to refuse Saken's own executable")
		}
	}
	if err := stopProcessesByExePath(`C:\Windows\System32\svchost.exe`); err == nil {
		t.Fatal("expected stopProcessesByExePath to refuse System32 binary")
	}

	for _, svc := range []string{"", "WinDefend", "EventLog", "RpcSs", "bad|svc"} {
		if !isProtectedWindowsService(svc) {
			t.Errorf("expected service %q to be protected", svc)
		}
	}
}

func TestIsAllowedRecycleBinChildPolicy(t *testing.T) {
	allowed := []string{
		`C:\$Recycle.Bin\S-1-5-21-123456-789\$R1234.txt`,
		`C:\$Recycle.Bin\S-1-5-21-123456-789\$RDIR\nested\file.bin`,
		`D:\$Recycle.Bin\S-1-5-18\$I9999.tmp`,
	}
	for _, p := range allowed {
		if !isProtectedPath(p) {
			t.Errorf("expected standard policy to still block %q", p)
		}
		if !isDeletePathAllowed(p, deletePolicyAllowRecycleBinChild) {
			t.Errorf("expected recycle bin child policy to allow %q", p)
		}
	}

	blocked := []string{
		`C:\$Recycle.Bin`,
		`C:\$Recycle.Bin\`,
		`C:\$Recycle.Bin\S-1-5-21-123456-789`,
		`C:\$Recycle.Bin\S-1-5-21-123456-789\desktop.ini`,
		`C:\Windows\System32\cmd.exe`,
	}
	for _, p := range blocked {
		if isDeletePathAllowed(p, deletePolicyAllowRecycleBinChild) {
			t.Errorf("expected recycle bin child policy to block %q", p)
		}
	}
}

func TestCleanDirContentsRefusesRootJunction(t *testing.T) {
	base := t.TempDir()
	realTarget := filepath.Join(base, "real_target")
	if err := os.MkdirAll(realTarget, 0o755); err != nil {
		t.Fatal(err)
	}
	keepFile := filepath.Join(realTarget, "keep.txt")
	if err := os.WriteFile(keepFile, []byte("must-survive"), 0o600); err != nil {
		t.Fatal(err)
	}

	junction := filepath.Join(base, "cache_junction")
	cmd := exec.Command(systemExePath(`System32\cmd.exe`, "cmd.exe"), "/c", "mklink", "/J", junction, realTarget)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Skipf("mklink /J unavailable in test environment: %v (%s)", err, strings.TrimSpace(string(out)))
	}
	defer func() {
		_ = os.Remove(junction)
	}()

	settings := DefaultSettings()
	settings.JunkIgnoreRecentHours = 0
	settings.JunkIgnoreRecent24h = false

	removed, _, failed, _ := cleanDirContentsWithProgress(context.Background(), junction, settings, nil)
	if removed != 0 || failed != 0 {
		t.Fatalf("expected junction root to be skipped cleanly, got removed=%d failed=%d", removed, failed)
	}
	if _, err := os.Stat(keepFile); err != nil {
		t.Fatalf("expected file inside junction target to remain untouched: %v", err)
	}
}

func TestIsProtectedRegistryValueKey(t *testing.T) {
	blocked := []string{
		`HKLM\SAM\Domains`,
		`HKLM\SECURITY\Policy`,
		`HKLM\SYSTEM\CurrentControlSet\Control\Session Manager`,
		`HKLM\SOFTWARE\Microsoft\Windows NT\CurrentVersion\Winlogon`,
		`HKLM\SYSTEM\CurrentControlSet\Services\WinDefend`,
	}
	for _, k := range blocked {
		if !isProtectedRegistryValueKey(k) {
			t.Errorf("expected value deletion under %q to be blocked", k)
		}
	}

	allowed := []string{
		`HKCU\Software\Microsoft\Windows\CurrentVersion\Run`,
		`HKCU\Software\Microsoft\Windows\CurrentVersion\Explorer\RunMRU`,
		firewallRulesRegPath,
	}
	for _, k := range allowed {
		if isProtectedRegistryValueKey(k) {
			t.Errorf("expected value deletion under %q to be allowed", k)
		}
	}
}

func TestCleanupStaleSQLiteTempDirs(t *testing.T) {
	staleDir, err := os.MkdirTemp("", "saken-sql-audit-*")
	if err != nil {
		t.Fatal(err)
	}
	staleFile := filepath.Join(staleDir, "Cookies")
	if err := os.WriteFile(staleFile, []byte("tmp"), 0o600); err != nil {
		t.Fatal(err)
	}

	CleanupStaleSQLiteTempDirs()

	if _, err := os.Stat(staleDir); !os.IsNotExist(err) {
		t.Fatalf("expected stale SQLite temp dir %s to be cleaned up, stat err=%v", staleDir, err)
	}
}
