//go:build windows

package system

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows/registry"
)

func TestIsInteractiveUserSID(t *testing.T) {
	tests := []struct {
		sid  string
		want bool
	}{
		{"S-1-5-21-1234567890-2345678901-3456789012-1001", true},
		{"S-1-12-1-2345678901-1234567890-3456789012-1002", true},
		{"S-1-5-21-1234567890-2345678901-3456789012-1001_Classes", false},
		{"S-1-12-1-2345678901_Classes", false},
		{".DEFAULT", false},
		{"S-1-5-18", false},
		{"S-1-5-19", false},
		{"S-1-5-20", false},
		{"", false},
	}

	for _, tc := range tests {
		if got := isInteractiveUserSID(tc.sid); got != tc.want {
			t.Errorf("isInteractiveUserSID(%q) = %v, want %v", tc.sid, got, tc.want)
		}
	}
}

func TestParseAndNormalizeHKURegistryPath(t *testing.T) {
	const sid = "S-1-5-21-1111111111-2222222222-3333333333-1002"
	for _, raw := range []string{
		`HKU\` + sid + `\Software\ContosoWidget`,
		`HKEY_USERS\` + sid + `\Software\ContosoWidget`,
	} {
		rootKey, rootName, subKey, err := parseRegistryPath(raw)
		if err != nil {
			t.Fatalf("parseRegistryPath(%q) returned unexpected error: %v", raw, err)
		}
		if rootKey != registry.USERS {
			t.Fatalf("parseRegistryPath(%q) rootKey = %v, want registry.USERS", raw, rootKey)
		}
		if rootName != "HKEY_USERS" {
			t.Fatalf("parseRegistryPath(%q) rootName = %q, want HKEY_USERS", raw, rootName)
		}
		if subKey != sid+`\Software\ContosoWidget` {
			t.Fatalf("parseRegistryPath(%q) subKey = %q", raw, subKey)
		}
		norm := normalizeRegKeyPath(raw)
		wantNorm := strings.ToLower(`hku\` + sid + `\software\contosowidget`)
		if norm != wantNorm {
			t.Fatalf("normalizeRegKeyPath(%q) = %q, want %q", raw, norm, wantNorm)
		}
	}
}

func TestHKURegistrySafetyGuards(t *testing.T) {
	const sid = "S-1-5-21-1111111111-2222222222-3333333333-1002"

	blockedKeys := []string{
		`HKU\.DEFAULT\Software\ContosoWidget`,
		`HKU\S-1-5-18\Software\ContosoWidget`,
		`HKU\S-1-5-19\Software\ContosoWidget`,
		`HKU\S-1-5-20\Software\ContosoWidget`,
		`HKU\` + sid,
		`HKEY_USERS\` + sid + `\`,
		`HKU\` + sid + `_Classes\Software\ContosoWidget`,
		`HKU\` + sid + `\Software`,
		`HKU\` + sid + `\Software\Microsoft`,
		`HKU\` + sid + `\Software\Microsoft\Windows\CurrentVersion\Run`,
		`HKU\` + sid + `\Software\Microsoft\Windows\CurrentVersion\Run\Contoso`,
		`HKU\` + sid + `\Software\Microsoft\Windows\CurrentVersion\Uninstall`,
		`HKU\` + sid + `\Software\Classes\CLSID`,
		`HKU\` + sid + `\Software\Policies`,
		`HKU\` + sid + `\Software\Clients`,
	}
	for _, key := range blockedKeys {
		if !isProtectedRegistryKey(key) {
			t.Errorf("isProtectedRegistryKey(%q) = false, want true", key)
		}
	}

	allowedKeys := []string{
		`HKU\` + sid + `\Software\ContosoWidget`,
		`HKEY_USERS\` + sid + `\Software\Contoso\Widget`,
		`HKU\` + sid + `\Software\Microsoft\Windows\CurrentVersion\Uninstall\ContosoWidget`,
		`HKU\` + sid + `\Software\Classes\Local Settings\Software\Microsoft\Windows\CurrentVersion\AppModel\SystemAppData\Contoso.App_8wekyb3d8bbwe`,
	}
	for _, key := range allowedKeys {
		if isProtectedRegistryKey(key) {
			t.Errorf("isProtectedRegistryKey(%q) = true, want false", key)
		}
	}

	if !isProtectedRegistryValueKey(`HKU\S-1-5-18\Software\Contoso`) {
		t.Error("expected system SID value target to be protected")
	}
	if !isProtectedRegistryValueKey(`HKU\` + sid) {
		t.Error("expected bare user SID root value target to be protected")
	}
	if isProtectedRegistryValueKey(`HKU\` + sid + `\Software\Contoso`) {
		t.Error("expected interactive user app software key value target to be allowed")
	}
}

func TestSecondaryUserPathProtectionAndExclusions(t *testing.T) {
	_, sysDriveRoot := normalizedWinDirAndDrive()

	blocked := []string{
		sysDriveRoot + `\Users\Alice`,
		sysDriveRoot + `\Users\Alice\AppData`,
		sysDriveRoot + `\Users\Alice\AppData\Roaming`,
		sysDriveRoot + `\Users\Alice\AppData\Local`,
		sysDriveRoot + `\Users\Alice\AppData\LocalLow`,
		sysDriveRoot + `\Users\Alice\AppData\Local\Temp`,
		sysDriveRoot + `\Users\Alice\AppData\Local\Packages`,
		sysDriveRoot + `\Users\Alice\Desktop`,
		sysDriveRoot + `\Users\Alice\AppData\Roaming\Microsoft\Windows\Start Menu\Programs`,
	}
	for _, p := range blocked {
		if !isProtectedPath(p) {
			t.Errorf("isProtectedPath(%q) = false, want true", p)
		}
	}

	allowed := []string{
		sysDriveRoot + `\Users\Alice\AppData\Roaming\ContosoWidget`,
		sysDriveRoot + `\Users\Alice\AppData\Local\Packages\Contoso.Widget_8wekyb3d8bbwe`,
	}
	for _, p := range allowed {
		if isProtectedPath(p) {
			t.Errorf("isProtectedPath(%q) = true, want false", p)
		}
	}

	settings := DefaultSettings()
	excludedItem := LeftoverItem{
		Kind: LeftoverRegistry,
		Path: `HKU\S-1-5-21-1111111111-2222222222-3333333333-1002\Software\Classes\CLSID\{1234}`,
	}
	if !isLeftoverExcluded(excludedItem, settings) {
		t.Error("expected HKCU CLSID default exclusion to also exclude HKU\\<SID>\\Software\\Classes\\CLSID")
	}
}

func TestScanSecondaryUserFoldersAndShortcuts(t *testing.T) {
	base := t.TempDir()
	aliceRoot := filepath.Join(base, "Alice")
	bobRoot := filepath.Join(base, "Bob")

	roamingDir := filepath.Join(aliceRoot, "AppData", "Roaming", "ContosoWidget")
	localDir := filepath.Join(bobRoot, "AppData", "Local", "ContosoWidget")
	tempDir := filepath.Join(aliceRoot, "AppData", "Local", "Temp", "ContosoWidget")
	uwpPkgDir := filepath.Join(aliceRoot, "AppData", "Local", "Packages", "Contoso.Widget_8wekyb3d8bbwe")
	for _, dir := range []string{roamingDir, localDir, tempDir, uwpPkgDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", dir, err)
		}
	}

	profiles := []windowsUserProfile{
		{SID: "S-1-5-21-1-2-3-1001", Username: "Alice", ProfileDir: aliceRoot},
		{SID: "S-1-5-21-1-2-3-1002", Username: "Bob", ProfileDir: bobRoot},
	}

	app := InstalledApp{
		Name:            "ContosoWidget",
		Publisher:       "Contoso",
		InstallLocation: filepath.Join(base, "ProgramFiles", "ContosoWidget"),
	}
	matchCtx := buildLeftoverMatchContext(app, "advanced")

	var items []LeftoverItem
	addItem := func(it LeftoverItem) {
		items = append(items, it)
	}
	scanSecondaryUserFolders(context.Background(), profiles, matchCtx, addItem)

	foundRoaming := false
	foundLocal := false
	foundTemp := false
	for _, it := range items {
		switch strings.ToLower(it.Path) {
		case strings.ToLower(roamingDir):
			foundRoaming = true
			if it.Account != "Alice" {
				t.Errorf("roaming item account = %q, want Alice", it.Account)
			}
		case strings.ToLower(localDir):
			foundLocal = true
			if it.Account != "Bob" {
				t.Errorf("local item account = %q, want Bob", it.Account)
			}
		case strings.ToLower(tempDir):
			foundTemp = true
			if it.Account != "Alice" || it.Risk != RiskReview {
				t.Errorf("temp item = %+v, want Account=Alice Risk=review", it)
			}
		}
	}
	if !foundRoaming || !foundLocal || !foundTemp {
		t.Fatalf("missing expected secondary user folder findings: roaming=%v local=%v temp=%v (got %d items)", foundRoaming, foundLocal, foundTemp, len(items))
	}

	uwpApps := []WindowsApp{{
		ID:                "Contoso.Widget_1.0.0.0_x64__8wekyb3d8bbwe",
		Name:              "Contoso Widget",
		PackageName:       "Contoso.Widget",
		PackageFamilyName: "Contoso.Widget_8wekyb3d8bbwe",
		PackageFullName:   "Contoso.Widget_1.0.0.0_x64__8wekyb3d8bbwe",
	}}
	settings := DefaultSettings()
	settings.ScanAllUserAccounts = true
	uwpItems, err := scanBatchWindowsAppLeftoversWithProfiles(
		context.Background(),
		uwpApps,
		filepath.Join(base, "CurrentUser", "AppData", "Local"),
		profiles,
		settings,
		false,
	)
	if err != nil {
		t.Fatalf("scanBatchWindowsAppLeftoversWithProfiles: %v", err)
	}
	if len(uwpItems) != 1 || !strings.EqualFold(uwpItems[0].Path, uwpPkgDir) || uwpItems[0].Account != "Alice" {
		t.Fatalf("unexpected secondary UWP leftover items: %+v", uwpItems)
	}
}

func TestDiscoverSecondaryUserProfilesExcludesCurrent(t *testing.T) {
	curSID := currentUserSID()
	curProfile := normalizeWinPath(os.Getenv("USERPROFILE"))
	profiles := discoverSecondaryUserProfiles()
	for _, p := range profiles {
		if !isInteractiveUserSID(p.SID) {
			t.Errorf("discovered non-interactive SID: %s", p.SID)
		}
		if curSID != "" && strings.EqualFold(p.SID, curSID) {
			t.Errorf("discovered current SID %s as secondary", p.SID)
		}
		if curProfile != "" && normalizeWinPath(p.ProfileDir) == curProfile {
			t.Errorf("discovered current profile %s as secondary", p.ProfileDir)
		}
	}
}
