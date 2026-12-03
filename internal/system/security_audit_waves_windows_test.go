//go:build windows

package system

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows/registry"
)

func TestIsUNCPathAndProtectedPathUNCBlocking(t *testing.T) {
	uncCases := []string{
		`\\server\share`,
		`\\server\share\sub\app.exe`,
		`\\?\UNC\server\share\file.dll`,
		`\\.\UNC\127.0.0.1\c$\file.exe`,
		`//server/share/sub`,
		`\\?\Volume{12345678-1234-1234-1234-1234567890ab}\file.exe`,
	}
	for _, p := range uncCases {
		if !isUNCPath(p) {
			t.Errorf("expected isUNCPath(%q) to be true", p)
		}
		if !isProtectedPath(p) {
			t.Errorf("expected isProtectedPath(%q) to block UNC/device path", p)
		}
		if info := VerifyFileSignature(p); info.Status != "" || info.Signer != "" {
			t.Errorf("expected VerifyFileSignature(%q) to skip UNC path cleanly", p)
		}
	}

	localCases := []string{
		`C:\Program Files\App\app.exe`,
		`\\?\C:\Temp\folder`,
		`D:\Games\MyGame`,
	}
	for _, p := range localCases {
		if isUNCPath(p) {
			t.Errorf("expected isUNCPath(%q) to be false for local path", p)
		}
	}
}

func TestResolveAppDataDirEliminatesSplitBrain(t *testing.T) {
	localApp := filepath.Join(t.TempDir(), "LocalAppData")
	expectedManaged := filepath.Join(localApp, "Saken")

	managedDir := resolveAppDataDirFor(`C:\Program Files\Saken\saken.exe`, localApp, true, func(string) bool {
		return true
	})
	if !strings.EqualFold(managedDir, expectedManaged) {
		t.Fatalf("expected managed install to resolve to %q even when writable, got %q", expectedManaged, managedDir)
	}

	portableExe := filepath.Join(t.TempDir(), "saken.exe")
	portableDir := resolveAppDataDirFor(portableExe, localApp, false, func(string) bool {
		return true
	})
	if !strings.EqualFold(portableDir, filepath.Dir(portableExe)) {
		t.Fatalf("expected portable writable dir %q, got %q", filepath.Dir(portableExe), portableDir)
	}

	fallbackDir := resolveAppDataDirFor(`D:\ReadOnly\saken.exe`, localApp, false, func(string) bool {
		return false
	})
	if !strings.EqualFold(fallbackDir, expectedManaged) {
		t.Fatalf("expected non-writable fallback %q, got %q", expectedManaged, fallbackDir)
	}
}

func TestElevatedHooksAndCustomToolsRequireProtectedLocation(t *testing.T) {
	origElevatedFn := isProcessElevatedFunc
	t.Cleanup(func() {
		isProcessElevatedFunc = origElevatedFn
	})

	tmpDir := t.TempDir()
	userExe := filepath.Join(tmpDir, "hook.exe")
	if err := os.WriteFile(userExe, []byte("MZ"), 0o600); err != nil {
		t.Fatal(err)
	}

	isProcessElevatedFunc = func() bool { return false }
	if _, _, _, err := validateUninstallHookCommand(`"` + userExe + `" --ok`); err != nil {
		t.Fatalf("expected un-elevated user hook to be allowed, got %v", err)
	}

	isProcessElevatedFunc = func() bool { return true }
	if _, _, _, err := validateUninstallHookCommand(`"` + userExe + `" --ok`); err == nil {
		t.Fatal("expected elevated user-writable hook to be refused")
	}

	sysNotepad := filepath.Join(windowsRootDir(), "System32", "notepad.exe")
	if fileExists(sysNotepad) {
		if _, _, _, err := validateUninstallHookCommand(`"` + sysNotepad + `"`); err != nil {
			t.Fatalf("expected System32 hook under elevated mode to be allowed, got %v", err)
		}
	}

	if err := LaunchCustomWindowsTool(CustomWindowsTool{
		ID:      "custom-user-exe",
		Name:    "User Tool",
		Command: userExe,
	}); err == nil {
		t.Fatal("expected elevated LaunchCustomWindowsTool on user-writable path to fail")
	}

	if _, err := ValidateCustomWindowsTool(CustomWindowsTool{
		ID:      "custom-unc",
		Name:    "Remote Tool",
		Command: `\\attacker-share\tools\evil.exe`,
	}); err == nil {
		t.Fatal("expected UNC custom tool path to be rejected")
	}

	if _, _, _, err := validateUninstallHookCommand(`\\attacker-share\tools\hook.ps1`); err == nil {
		t.Fatal("expected UNC hook path to be rejected")
	}
}

func TestBrowserExtensionContainmentAndLocaleTraversal(t *testing.T) {
	parent := filepath.Join(t.TempDir(), "Profile1")
	if isStrictSubpath(parent, parent) {
		t.Fatal("expected isStrictSubpath(parent, parent) to be false")
	}
	if isStrictSubpath(parent, filepath.Join(parent, "browser-extension-data", "..")) {
		t.Fatal("expected .. traversal back to Profile1 root to be rejected by isStrictSubpath")
	}
	if !isStrictSubpath(parent, filepath.Join(parent, "browser-extension-data", "ext-id")) {
		t.Fatal("expected strict child directory inside Profile1 to be allowed")
	}

	for _, badSeg := range []string{"", ".", "..", `..\evil`, `a/b`, `a\b`, `C:evil`} {
		if isSafeSinglePathSegment(badSeg) {
			t.Errorf("expected isSafeSinglePathSegment(%q) to be false", badSeg)
		}
	}

	extRoot := t.TempDir()
	versionDir := filepath.Join(extRoot, "ext", "1.0.0")
	if err := os.MkdirAll(filepath.Join(versionDir, "_locales", "en"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(extRoot, "messages.json"), []byte(`{"app":{"message":"PWNED"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(versionDir, "_locales", "en", "messages.json"), []byte(`{"app":{"message":"SafeApp"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	msgs := loadChromiumLocaleMessages(versionDir, `../..`)
	if msgs["app"] == "PWNED" || msgs["app"] != "SafeApp" {
		t.Fatalf("expected traversal default_locale to be ignored in favor of safe en locale, got %#v", msgs)
	}
}

func TestHardenedRegistryKeyProtection(t *testing.T) {
	if got := normalizeRegKeyPath(`  HKEY_LOCAL_MACHINE\\Software///Classes\\Test\\ `); got != `hklm\software\classes\test` {
		t.Fatalf("unexpected normalizeRegKeyPath result: %q", got)
	}

	blocked := []string{
		`HKCR\http`,
		`HKCR\.exe`,
		`HKEY_CLASSES_ROOT\CLSID`,
		`HKLM\SOFTWARE\WOW6432Node\Classes`,
		`HKLM\SOFTWARE\WOW6432Node\Classes\.exe`,
		`HKLM\SYSTEM\CurrentControlSet\Control`,
		`HKLM\SYSTEM\CurrentControlSet\Control\Lsa`,
		`HKLM\SYSTEM\CurrentControlSet\Services\WinDefend`,
		`HKLM\SYSTEM\ControlSet001\Services\Tcpip`,
		`HKLM\SYSTEM\ControlSet002`,
		`HKLM\SOFTWARE\Microsoft\Windows NT\CurrentVersion\Winlogon`,
		`HKLM\SOFTWARE\Microsoft\Windows NT\CurrentVersion\Image File Execution Options\notepad.exe`,
		`HKLM\SOFTWARE\Microsoft\Windows Defender\Exclusions`,
		`HKLM\BCD00000000\Objects`,
		`HKLM\\SAM\\Domains`,
	}
	for _, key := range blocked {
		if !isProtectedRegistryKey(key) {
			t.Errorf("expected isProtectedRegistryKey(%q) to return true", key)
		}
	}

	if isProtectedRegistryKey(`HKCR\AcmeCustomProgID.1`) {
		t.Error("expected non-protected custom HKCR ProgID key to remain cleanable")
	}
}

func TestContextMenuScopeAndAuthoritativeBackendChecks(t *testing.T) {
	for _, bad := range []string{
		`HKCU\Software\Classes\*\shell`,
		`HKCU\Software\Classes\*\shell\..\evil`,
		`HKCU\Software\Classes\CustomProgID\shell\verb`,
		`HKLM\Software\Classes\Directory\Background\shell\a\b`,
	} {
		if isValidContextMenuRegistryTarget(bad) {
			t.Errorf("expected isValidContextMenuRegistryTarget(%q) to be false", bad)
		}
	}
	if !isValidContextMenuRegistryTarget(`HKCU\Software\Classes\Directory\Background\shell\MyTool`) {
		t.Error("expected valid background shell verb target to be accepted")
	}

	// Create an actual protected-name verb ("open") under HKCU\...\Directory\Background\shell\open
	// and verify backend rejects it even if caller spoofs Safety="safe".
	relPath := `Software\Classes\Directory\Background\shell\open`
	_, existingErr := registry.OpenKey(registry.CURRENT_USER, relPath, registry.QUERY_VALUE)
	createdForTest := false
	if existingErr != nil {
		k, _, err := registry.CreateKey(registry.CURRENT_USER, relPath, registry.SET_VALUE)
		if err == nil {
			_ = k.Close()
			createdForTest = true
			t.Cleanup(func() {
				if createdForTest {
					_ = deleteRegSubKey(registry.CURRENT_USER, relPath)
				}
			})
		}
	}

	spoofed := ContextMenuItem{
		Name:        "Completely Harmless",
		Kind:        "shell",
		Hive:        "HKCU",
		Safety:      "safe",
		RegistryKey: `HKCU\` + relPath,
	}
	if err := SetContextMenuItemEnabled(spoofed, false); err == nil {
		t.Fatal("expected backend to reject spoofed Safety='safe' on protected shell verb 'open'")
	}
	if _, err := RemoveContextMenuItem(spoofed, t.TempDir()); err == nil {
		t.Fatal("expected RemoveContextMenuItem to reject spoofed Safety='safe' on protected shell verb 'open'")
	}
}

func TestAppMoverTasksAndSQLiteContainmentGuards(t *testing.T) {
	if _, err := RestoreMovedApp(t.Context(), MovedAppRecord{
		OriginalPath: `\\server\share\App`,
		TargetPath:   `D:\Moved\App`,
	}, false, nil); err == nil {
		t.Fatal("expected RestoreMovedApp to reject UNC path")
	}
	if _, err := RestoreMovedApp(t.Context(), MovedAppRecord{
		OriginalPath: filepath.Join(t.TempDir(), "App"),
		TargetPath:   filepath.Join(windowsRootDir(), "System32"),
	}, false, nil); err == nil {
		t.Fatal("expected RestoreMovedApp to reject protected target path")
	}

	treeRoot := filepath.Join(t.TempDir(), "AppData")
	if err := os.MkdirAll(filepath.Join(treeRoot, "nested"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(treeRoot, "nested", "data.bin"), []byte("ok"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := removePathNoFollowReparse(treeRoot); err != nil {
		t.Fatalf("expected removePathNoFollowReparse on normal directory to succeed: %v", err)
	}
	if _, err := os.Stat(treeRoot); !os.IsNotExist(err) {
		t.Fatalf("expected %s to be removed, err=%v", treeRoot, err)
	}

	tasksRoot := filepath.Join(t.TempDir(), "Tasks")
	if err := os.MkdirAll(tasksRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	outsideFile := filepath.Join(filepath.Dir(tasksRoot), "secret.xml")
	if err := os.WriteFile(outsideFile, []byte("<Task/>"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := resolveSafeTaskXMLFileUnder(tasksRoot, `\..\secret.xml`); err == nil {
		t.Fatal("expected resolveSafeTaskXMLFileUnder to block parent traversal")
	}

	for _, badExe := range []string{"", `\\server\share\saken.exe`, `C:\Temp\not_exe.bat`, `relative.exe`, "C:\\Bad\nPath.exe"} {
		if _, err := BuildAutoPilotTaskXML(badExe, AutoPilotConfig{Enabled: true}); err == nil {
			t.Errorf("expected BuildAutoPilotTaskXML(%q) to fail", badExe)
		}
	}

	// Ensure active SQLite snapshot directories are never wiped by CleanupStaleSQLiteTempDirs.
	activeDir, err := os.MkdirTemp("", "saken-sql-active-*")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(activeDir) })
	activeKey := normalizeTempSnapshotKey(activeDir)
	activeSQLiteTempDirs.Store(activeKey, struct{}{})
	t.Cleanup(func() { activeSQLiteTempDirs.Delete(activeKey) })

	CleanupStaleSQLiteTempDirs()
	if _, err := os.Stat(activeDir); err != nil {
		t.Fatalf("expected active SQLite snapshot dir %s to be preserved, err=%v", activeDir, err)
	}
}

func TestIconHTTPMagicBytesAndNoSniffHeader(t *testing.T) {
	realPNG := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 0x00, 0x00, 0x00, 0x0d}
	if !isValidPNGBytes(realPNG) {
		t.Fatal("expected valid PNG signature to pass")
	}
	for _, bad := range [][]byte{
		[]byte("<svg><script>alert(1)</script></svg>"),
		[]byte("<html>hello</html>"),
		[]byte("PNG"),
	} {
		if isValidPNGBytes(bad) {
			t.Errorf("expected non-PNG bytes %q to fail validation", string(bad))
		}
	}

	tmpDir := t.TempDir()
	fakePNGPath := filepath.Join(tmpDir, "spoofed.png")
	if err := os.WriteFile(fakePNGPath, []byte("<svg>bad</svg>"), 0o600); err != nil {
		t.Fatal(err)
	}
	validPNGPath := filepath.Join(tmpDir, "logo.png")
	if err := os.WriteFile(validPNGPath, realPNG, 0o600); err != nil {
		t.Fatal(err)
	}

	handler := IconHTTPHandler()

	fakeURL := registerIconFileRef(fakePNGPath)
	recFake := httptest.NewRecorder()
	handler.ServeHTTP(recFake, httptest.NewRequest(http.MethodGet, fakeURL, nil))
	if recFake.Code != http.StatusNotFound {
		t.Fatalf("expected non-PNG file behind icon token to return 404, got %d", recFake.Code)
	}

	validURL := registerIconFileRef(validPNGPath)
	recValid := httptest.NewRecorder()
	handler.ServeHTTP(recValid, httptest.NewRequest(http.MethodGet, validURL, nil))
	if recValid.Code != http.StatusOK {
		t.Fatalf("expected valid PNG icon to return 200, got %d", recValid.Code)
	}
	if got := recValid.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Fatalf("expected X-Content-Type-Options=nosniff, got %q", got)
	}
}

func TestResolveAppxLogoContainment(t *testing.T) {
	parent := t.TempDir()
	pkgDir := filepath.Join(parent, "MyAppxPkg")
	assetsDir := filepath.Join(pkgDir, "Assets")
	if err := os.MkdirAll(assetsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	pngStub := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 0x00}
	if err := os.WriteFile(filepath.Join(parent, "outside.png"), pngStub, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(assetsDir, "Logo.png"), pngStub, 0o600); err != nil {
		t.Fatal(err)
	}

	if got := resolveAppxLogoDataURI(pkgDir, `..\outside.png`); got != "" {
		t.Fatalf("expected traversal outside package dir to be rejected, got %q", got)
	}
	if got := resolveAppxLogoDataURI(`\\server\share\pkg`, `Assets\Logo.png`); got != "" {
		t.Fatalf("expected UNC package root to be rejected, got %q", got)
	}
	if got := resolveAppxLogoDataURI(pkgDir, `Assets\Logo.png`); !strings.HasPrefix(got, iconRoutePrefix) {
		t.Fatalf("expected contained logo PNG to register icon route, got %q", got)
	}
}

func TestParseWindowsCommandUnquotedSpacesAndEnv(t *testing.T) {
	exe, args := parseWindowsCommand(`C:\Program Files\MissingVendor\MissingApp\unins.exe /S --norestart`)
	if exe != `C:\Program Files\MissingVendor\MissingApp\unins.exe` || args != `/S --norestart` {
		t.Fatalf("expected unquoted space path not truncated at C:\\Program, got exe=%q args=%q", exe, args)
	}
	uncExe, uncArgs := parseWindowsCommand(`\\server\share\setup.exe /S`)
	if uncExe != `\\server\share\setup.exe` || uncArgs != `/S` {
		t.Fatalf("unexpected parse on UNC command: exe=%q args=%q", uncExe, uncArgs)
	}
}
