//go:build windows

package system

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

func TestIsProtectedPath(t *testing.T) {
	protected := []string{
		"",
		`C:\`,
		`C:\Windows`,
		`C:\Windows\System32`,
		`C:\Program Files`,
		`C:\Program Files (x86)`,
		`C:\ProgramData`,
		`C:\Users`,
		os.Getenv("APPDATA"),
		os.Getenv("LOCALAPPDATA"),
	}
	for _, p := range protected {
		if !isProtectedPath(p) {
			t.Errorf("expected path %q to be protected", p)
		}
	}

	allowed := []string{
		`C:\Program Files\ExampleApp`,
		`C:\Program Files (x86)\Vendor\ExampleApp`,
		filepath.Join(os.Getenv("APPDATA"), "ExampleApp"),
		filepath.Join(os.Getenv("LOCALAPPDATA"), "ExampleApp"),
	}
	for _, p := range allowed {
		if isProtectedPath(p) {
			t.Errorf("expected path %q to be allowed", p)
		}
	}
}

func TestParseWindowsCommand(t *testing.T) {
	exe, args := parseWindowsCommand(`"C:\Program Files\MyApp\uninstall.exe" /S --quiet`)
	if exe != `C:\Program Files\MyApp\uninstall.exe` || args != `/S --quiet` {
		t.Fatalf("quoted parse got exe=%q args=%q", exe, args)
	}

	exe, args = parseWindowsCommand(`msiexec.exe /I{12345678-1234-1234-1234-1234567890AB}`)
	if exe != "msiexec.exe" || args != `/I{12345678-1234-1234-1234-1234567890AB}` {
		t.Fatalf("msiexec parse got exe=%q args=%q", exe, args)
	}
}

func TestBuildQuietUninstallCommand(t *testing.T) {
	cases := []struct {
		name     string
		app      InstalledApp
		wantCmd  string
		wantBool bool
	}{
		{
			name:     "explicit quiet string",
			app:      InstalledApp{QuietUninstallString: `"C:\App\unins000.exe" /SILENT`},
			wantCmd:  `"C:\App\unins000.exe" /SILENT`,
			wantBool: true,
		},
		{
			name:     "msi guid conversion",
			app:      InstalledApp{UninstallString: `MsiExec.exe /I{12345678-1234-1234-1234-1234567890AB}`},
			wantCmd:  `msiexec.exe /X{12345678-1234-1234-1234-1234567890AB} /qn /norestart`,
			wantBool: true,
		},
		{
			name:     "inno setup",
			app:      InstalledApp{UninstallString: `"C:\App\unins000.exe"`},
			wantCmd:  `"C:\App\unins000.exe" /VERYSILENT /SUPPRESSMSGBOXES /NORESTART`,
			wantBool: true,
		},
		{
			name:     "inno setup existing verysilent still gets suppressmsgboxes",
			app:      InstalledApp{UninstallString: `"C:\App\unins001.exe" /VERYSILENT`},
			wantCmd:  `"C:\App\unins001.exe" /VERYSILENT /SUPPRESSMSGBOXES /NORESTART`,
			wantBool: true,
		},
		{
			name:     "chocolatey package",
			app:      InstalledApp{UninstallString: `choco uninstall git`, Source: "chocolatey"},
			wantCmd:  `choco uninstall git -y`,
			wantBool: true,
		},
		{
			name:     "nsis uninstall.exe not marked quiet ready",
			app:      InstalledApp{UninstallString: `"C:\App\uninstall.exe"`},
			wantCmd:  "",
			wantBool: false,
		},
		{
			name:     "nsis uninst.exe not marked quiet ready",
			app:      InstalledApp{UninstallString: `"C:\App\uninst.exe"`},
			wantCmd:  "",
			wantBool: false,
		},
		{
			name:     "custom gui only",
			app:      InstalledApp{UninstallString: `"C:\App\maintenancetool.exe"`},
			wantCmd:  "",
			wantBool: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gotCmd, gotOK := buildQuietUninstallCommand(tc.app)
			if gotOK != tc.wantBool || gotCmd != tc.wantCmd {
				t.Fatalf("got (%q, %v), want (%q, %v)", gotCmd, gotOK, tc.wantCmd, tc.wantBool)
			}
		})
	}
}

func TestBuildBestEffortQuietCommand(t *testing.T) {
	if cmd, ok := buildBestEffortQuietCommand(InstalledApp{UninstallString: `"C:\App\uninstall.exe"`}); !ok || cmd != `"C:\App\uninstall.exe" /S` {
		t.Fatalf("expected /S fallback for NSIS uninstall.exe, got (%q, %v)", cmd, ok)
	}
	if cmd, ok := buildBestEffortQuietCommand(InstalledApp{UninstallString: `"C:\App\custom.exe" /S`}); !ok || cmd != `"C:\App\custom.exe" /S` {
		t.Fatalf("expected existing /S preserved without duplication, got (%q, %v)", cmd, ok)
	}
	if cmd, ok := buildBestEffortQuietCommand(InstalledApp{UninstallString: "steam://uninstall/570"}); ok || cmd != "" {
		t.Fatalf("expected steam:// protocol not to append /S, got (%q, %v)", cmd, ok)
	}
	if cmd, ok := buildBestEffortQuietCommand(InstalledApp{UninstallString: "rundll32.exe setupapi.dll,InstallHinfSection"}); ok || cmd != "" {
		t.Fatalf("expected rundll32.exe not to append /S, got (%q, %v)", cmd, ok)
	}
}

func TestExtractMatchTokens(t *testing.T) {
	tokens := extractMatchTokens("Microsoft Visual Studio Code 1.95", "Microsoft Corporation", `C:\Program Files\VSCode`)
	joined := make(map[string]bool)
	for _, tok := range tokens {
		joined[tok] = true
	}

	for _, banned := range []string{"microsoft", "corporation", "1.95", "program"} {
		if joined[banned] {
			t.Errorf("stop word or version %q should have been filtered out", banned)
		}
	}
	if !joined["vscode"] || !joined["code"] || !joined["studio"] {
		t.Errorf("expected app tokens in %v", tokens)
	}
}

func TestGetInstalledAppsSmoke(t *testing.T) {
	provider := NewProvider()
	apps, err := provider.GetInstalledApps(context.Background())
	if err != nil {
		t.Fatalf("GetInstalledApps returned error: %v", err)
	}
	if apps == nil {
		t.Fatal("expected non-nil slice")
	}
	if len(apps) == 0 {
		t.Log("warning: zero installed apps returned on this host")
	}
}

func TestIsProtectedPathHardening(t *testing.T) {
	userProf := os.Getenv("USERPROFILE")
	localApp := os.Getenv("LOCALAPPDATA")

	blocked := []string{
		`\\?\C:\`,
		`\\?\C:\Windows\System32`,
		`\\.\C:\`,
		`..\..`,
		`..\..\Windows\System32`,
		`C:Windows`,
		`C:\*`,
		"C:\\safe\\x\x00C:\\Windows",
		`\\server\share`,
		`C:\$Recycle.Bin`,
		`C:\$Recycle.Bin\S-1-5-21`,
		`C:\System Volume Information`,
		`C:\Users\OtherUser`,
		`C:\Program Files\Common Files`,
		`C:\Program Files\WindowsApps`,
		filepath.Join(userProf, "AppData"),
		filepath.Join(userProf, "Desktop"),
		filepath.Join(userProf, "Downloads"),
		filepath.Join(userProf, "Documents"),
		filepath.Join(userProf, "Pictures"),
		filepath.Join(userProf, "OneDrive"),
		filepath.Join(localApp, "Programs"),
		filepath.Join(localApp, "Packages"),
	}
	for _, p := range blocked {
		if !isProtectedPath(p) {
			t.Errorf("expected hardened path %q to be protected", p)
		}
	}

	allowed := []string{
		filepath.Join(userProf, "Downloads", "installer.iso"),
		filepath.Join(localApp, "Packages", "DemoVendor.App_12345"),
		`\\?\` + filepath.Join(localApp, "ExampleApp"),
	}
	for _, p := range allowed {
		if isProtectedPath(p) {
			t.Errorf("expected explicit child path %q to be allowed", p)
		}
	}
}

func TestIsAllowedWindowsJunkHelpers(t *testing.T) {
	winRoot := windowsRootDir()
	winTemp := filepath.Join(winRoot, "Temp")
	winUpd := filepath.Join(winRoot, "SoftwareDistribution", "Download")

	if !isAllowedWindowsJunkRoot(winTemp) || !isAllowedWindowsJunkRoot(winUpd) {
		t.Fatalf("expected Windows Temp & Update roots to be allowed")
	}
	if isAllowedWindowsJunkRoot(filepath.Join(winRoot, "System32")) {
		t.Fatalf("did not expect System32 to be an allowed Windows junk root")
	}
	if !isAllowedWindowsJunkChild(filepath.Join(winTemp, "cache.tmp")) ||
		!isAllowedWindowsJunkChild(`\\?\`+filepath.Join(winUpd, "pkg.cab")) {
		t.Fatalf("expected files inside Windows Temp / Update cache to be allowed junk children")
	}
	if isAllowedWindowsJunkChild(winTemp) || isAllowedWindowsJunkChild(filepath.Join(winRoot, "System32", "cmd.exe")) {
		t.Fatalf("did not expect System32 file or root itself to be allowed junk child")
	}
}

func TestProtectedRegistryServiceAndTaskGuards(t *testing.T) {
	blockedReg := []string{
		`HKLM\`,
		`HKLM\SOFTWARE`,
		`HKCU\Software`,
		`HKLM\SOFTWARE\Classes`,
		`HKLM\SOFTWARE\Classes\http`,
		`HKLM\SOFTWARE\Classes\https`,
		`HKLM\SOFTWARE\Classes\.pdf`,
		`HKLM\SOFTWARE\Classes\.jpg`,
		`HKLM\SOFTWARE\Policies`,
		`HKLM\SOFTWARE\Microsoft`,
		`HKLM\SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall`,
		`HKCU\Software\Microsoft\Windows\CurrentVersion\Run`,
		`HKLM\SAM\Domains`,
	}
	for _, key := range blockedReg {
		if !isProtectedRegistryKey(key) {
			t.Errorf("expected registry key %q to be protected", key)
		}
	}

	allowedReg := []string{
		`HKCU\Software\AcmeTestApp`,
		`HKLM\SOFTWARE\Classes\AcmeCustomProgID`,
		`HKLM\SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall\AcmeTestApp`,
	}
	for _, key := range allowedReg {
		if isProtectedRegistryKey(key) {
			t.Errorf("expected registry key %q to be allowed", key)
		}
	}

	for _, badTask := range []string{"", "*", "?", `\`, `\Microsoft\Windows\UpdateOrchestrator\Schedule Scan`, `\Microsoft\Windows Defender\Scan`} {
		if isSafeScheduledTaskDeleteTarget(badTask) {
			t.Errorf("expected scheduled task %q to be blocked", badTask)
		}
	}
	if !isSafeScheduledTaskDeleteTarget(`\AcmeUpdater`) {
		t.Errorf("expected third-party scheduled task to be allowed")
	}

	for _, badSvc := range []string{"", "WinDefend", "BFE", "RpcSs", "../bad"} {
		if isSafeServiceDeleteTarget(badSvc) {
			t.Errorf("expected service %q to be blocked", badSvc)
		}
	}
}

func TestIsLeftoverExcludedAncestorGuard(t *testing.T) {
	settings := DefaultSettings()
	if !isLeftoverExcluded(LeftoverItem{Kind: LeftoverRegistry, Path: `HKLM\SOFTWARE\Classes`}, settings) {
		t.Fatalf("expected parent HKLM\\SOFTWARE\\Classes to be excluded when child CLSID is excluded")
	}
	settings.ExcludedFolders = []string{`C:\Apps\KeepMe`}
	if !isLeftoverExcluded(LeftoverItem{Kind: LeftoverFolder, Path: `C:\Apps`}, settings) {
		t.Fatalf("expected parent folder containing an excluded child to be excluded")
	}
}

func TestIsAllowedOrphanFolderDeleteTarget(t *testing.T) {
	userProf := os.Getenv("USERPROFILE")
	if !isAllowedOrphanFolderDeleteTarget(`C:\Program Files\GhostApp`) {
		t.Errorf("expected Program Files orphan child to be allowed")
	}
	if !isAllowedOrphanFolderDeleteTarget(`C:\ProgramData\GhostApp`) {
		t.Errorf("expected ProgramData orphan child to be allowed")
	}
	for _, blocked := range []string{
		filepath.Join(userProf, "Documents", "Work"),
		filepath.Join(userProf, "Desktop", "Notes"),
		`C:\Program Files\Common Files`,
		filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs"),
	} {
		if isAllowedOrphanFolderDeleteTarget(blocked) {
			t.Errorf("expected non-orphan path %q to be blocked", blocked)
		}
	}
}

func TestForcedTargetSafetyHelpers(t *testing.T) {
	if isDedicatedAppInstallDir(filepath.Join(os.Getenv("USERPROFILE"), "Downloads")) {
		t.Errorf("did not expect Downloads to qualify as a dedicated app install dir")
	}
	if !isDedicatedAppInstallDir(filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", "MyApp")) {
		t.Errorf("expected AppData\\Local\\Programs\\MyApp to qualify as a dedicated app install dir")
	}

	apps := []InstalledApp{
		{
			Name:            "Some MSI App",
			UninstallString: `C:\Windows\System32\msiexec.exe /X{11111111-1111-1111-1111-111111111111}`,
		},
	}
	if matched := findMatchingInstalledApp(apps, `C:\Windows\System32\cmd.exe`, `C:\Windows\System32`); matched != nil {
		t.Fatalf("expected System32 binary not to match MSI wrapper app, got %+v", matched)
	}
}

func TestNormalizeWinPathExpandsShortAncestorForNonExistentChild(t *testing.T) {
	longDir := filepath.Join(t.TempDir(), "LongApplicationFolderName")
	if err := os.MkdirAll(longDir, 0o755); err != nil {
		t.Fatal(err)
	}

	src, err := windows.UTF16PtrFromString(longDir)
	if err != nil {
		t.Fatal(err)
	}
	buf := make([]uint16, windows.MAX_LONG_PATH)
	n, err := windows.GetShortPathName(src, &buf[0], uint32(len(buf)))
	if err != nil || n == 0 || n >= uint32(len(buf)) {
		t.Skip("8.3 short paths unavailable on this volume")
	}
	shortDir := windows.UTF16ToString(buf[:n])
	if !strings.Contains(shortDir, "~") {
		t.Skip("8.3 short name generation disabled on this volume")
	}

	got := normalizeWinPath(filepath.Join(shortDir, "nested", "missing.exe"))
	want := normalizeWinPath(filepath.Join(longDir, "nested", "missing.exe"))
	if got != want {
		t.Fatalf("normalizeWinPath short-ancestor mismatch: got %q, want %q", got, want)
	}
}
