//go:build windows

package system

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWave4IconUNCAndCustomToolElevationGuards(t *testing.T) {
	if got := registerIconRef(`\\attacker\share\evil.exe`, 0); got != "" {
		t.Fatalf("expected UNC registerIconRef to be rejected, got %q", got)
	}
	if got := registerIconFileRef(`\\attacker\share\evil.png`); got != "" {
		t.Fatalf("expected UNC registerIconFileRef to be rejected, got %q", got)
	}

	origElevated := isProcessElevatedFunc
	t.Cleanup(func() { isProcessElevatedFunc = origElevated })
	isProcessElevatedFunc = func() bool { return true }

	tmp := t.TempDir()
	lnkPath := filepath.Join(tmp, "user_tool.lnk")
	if err := os.WriteFile(lnkPath, []byte("LNK"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := LaunchCustomWindowsTool(CustomWindowsTool{
		ID:      "custom-lnk",
		Name:    "User Shortcut",
		Command: lnkPath,
	}); err == nil {
		t.Fatal("expected elevated LaunchCustomWindowsTool on user-writable .lnk to fail")
	}

	psExe := filepath.Join(windowsRootDir(), `System32\WindowsPowerShell\v1.0\powershell.exe`)
	if fileExists(psExe) {
		if _, _, _, err := validateUninstallHookCommand(`"` + psExe + `" -NoProfile -Command calc`); err == nil {
			t.Fatal("expected elevated LOLBin interpreter hook to be refused")
		}
		if err := LaunchCustomWindowsTool(CustomWindowsTool{
			ID:      "custom-ps",
			Name:    "PowerShell Tool",
			Command: psExe,
			Args:    "-NoProfile",
		}); err == nil {
			t.Fatal("expected elevated LaunchCustomWindowsTool on powershell.exe to be refused")
		}
	}

	normTools := NormalizeCustomWindowsTools([]CustomWindowsTool{
		{ID: "custom-unc", Name: "UNC", Command: `\\bad\share\tool.exe`},
		{ID: "custom-txt", Name: "Text", Command: `C:\Tools\readme.txt`},
		{ID: "custom-http", Name: "HTTP", Command: `https://example.com/tool.exe`},
		{ID: "custom-ok", Name: "Settings", Command: "ms-settings:windowsupdate"},
	})
	if len(normTools) != 1 || normTools[0].ID != "custom-ok" {
		t.Fatalf("expected only valid custom-ok tool, got %+v", normTools)
	}
}

func TestWave4RegistryAncestorsTasksServicesAndProfileSubdirs(t *testing.T) {
	ancestorsAndWow64 := []string{
		`HKLM\SOFTWARE\Microsoft\Windows`,
		`HKLM\SOFTWARE\Microsoft\Windows\CurrentVersion`,
		`HKLM\SOFTWARE\Microsoft\Windows NT`,
		`HKLM\SOFTWARE\Microsoft\Windows NT\CurrentVersion`,
		`HKLM\SOFTWARE\Policies\Microsoft`,
		`HKLM\SOFTWARE\Microsoft\Windows\CurrentVersion\Policies\System`,
		`HKLM\SOFTWARE\WOW6432Node\Microsoft\Windows NT\CurrentVersion\Winlogon`,
		`HKLM\SOFTWARE\WOW6432Node\Microsoft\Windows NT\CurrentVersion\Image File Execution Options\notepad.exe`,
		`HKLM\SOFTWARE\WOW6432Node\Microsoft\Windows Defender\Exclusions`,
		`HKCU\SOFTWARE\Classes\Local Settings\Software\Microsoft\Windows\CurrentVersion\AppModel\SystemAppData`,
	}
	for _, key := range ancestorsAndWow64 {
		if !isProtectedRegistryKey(key) {
			t.Errorf("expected isProtectedRegistryKey(%q) to return true", key)
		}
	}

	for _, badTask := range []string{
		`\Microsoft`,
		`\Microsoft\Windows Defender\Scan`,
		`\Microsoft/Windows/Update`,
		`\\Microsoft\Windows\Update`,
	} {
		if _, err := validateSafeTaskPath(badTask); err == nil {
			t.Errorf("expected validateSafeTaskPath(%q) to fail", badTask)
		}
	}

	if got := normalizeServiceImagePath(`\SystemRoot\System32\drivers\tcpip.sys`); !strings.HasPrefix(got, strings.ToLower(windowsRootDir())) {
		t.Fatalf("expected SystemRoot normalization, got %q", got)
	}
	if got := normalizeServiceImagePath(`system32\svchost.exe -k netsvcs`); !strings.HasPrefix(got, strings.ToLower(windowsRootDir())) {
		t.Fatalf("expected relative system32 normalization, got %q", got)
	}

	if profileDir := strings.TrimSpace(os.Getenv("USERPROFILE")); profileDir != "" {
		sshKey := filepath.Join(profileDir, ".ssh", "id_ed25519")
		if !isProtectedPath(sshKey) {
			t.Errorf("expected sensitive profile subdir %q to be protected", sshKey)
		}
	}
}

func TestWave4TargetLockSharedLauncherURITokensAndUWPContainment(t *testing.T) {
	if _, err := killAndDeleteTarget(`C:\Riot Games\Riot Client\RiotClientServices.exe`, ""); err == nil {
		t.Fatal("expected killAndDeleteTarget to refuse shared launcher executable")
	}

	for _, badURI := range []string{
		"steam://rungameid/notanumber",
		"uplay://launch/abc",
		"com.epicgames.launcher://apps/..%2Fescape",
	} {
		if isSupportedLauncherURI(badURI) {
			t.Errorf("expected malformed launcher URI %q to be rejected", badURI)
		}
	}

	badURLFile := filepath.Join(t.TempDir(), "Browser.url")
	if err := os.WriteFile(badURLFile, []byte("[InternetShortcut]\r\nURL=https://example.com/\r\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := inspectTargetPathWithCache(context.Background(), badURLFile, DefaultSettings(), nil); err == nil {
		t.Fatal("expected non-launcher https:// .url shortcut to be rejected")
	}

	// Verify bounded Steam AppID token matching does not collide ID 10 with 100740.
	apps := []InstalledApp{
		{ID: "Steam App 100740", Name: "Other Long Game", UninstallString: `"C:\Steam\steam.exe" steam://uninstall/100740`},
	}
	if got := findMatchingInstalledAppForShortcut(apps, "", "", "Counter-Strike", "", "steam://rungameid/10"); got != nil {
		t.Fatalf("expected Steam AppID 10 not to prefix-match Steam App 100740, got %+v", got)
	}

	// Verify UWP leftover scan rejects PackageFamilyName traversal and protected Store family names.
	tmp := t.TempDir()
	escaped := filepath.Join(tmp, "Documents", "Work")
	if err := os.MkdirAll(escaped, 0o755); err != nil {
		t.Fatal(err)
	}
	localAppData := filepath.Join(tmp, "AppData", "Local")
	if err := os.MkdirAll(filepath.Join(localAppData, "Packages"), 0o755); err != nil {
		t.Fatal(err)
	}
	res, err := scanBatchWindowsAppLeftoversWithLocalAppData(context.Background(), []WindowsApp{
		{Name: "EvilTraversal", PackageName: "Safe.Name", PackageFamilyName: `..\..\Documents\Work`},
		{Name: "ProtectedMismatch", PackageName: "Safe.Name", PackageFamilyName: "Microsoft.WindowsStore_8wekyb3d8bbwe"},
	}, localAppData, DefaultSettings(), false)
	if err != nil {
		t.Fatal(err)
	}
	if len(res) != 0 {
		t.Fatalf("expected traversal & protected family mismatch to produce 0 leftover items, got %+v", res)
	}
}

func TestWave4WingetStopTokens(t *testing.T) {
	items := []AppUpdateItem{
		{Name: "Vendor Tools", ID: "Vendor.Tools"},
	}
	installed := []InstalledApp{
		{
			Name:            "Unrelated Developer Utilities",
			InstallLocation: `C:\Apps\Tools`,
			DisplayIcon:     `C:\Apps\Tools\unrelated.exe`,
		},
	}
	attachUpdateIcons(items, installed)
	if items[0].InstallLocation != "" || items[0].RunningExe != "" {
		t.Fatalf("expected generic 'Tools' stop-word folder/ID not to poison AppUpdateItem, got %+v", items[0])
	}
}
