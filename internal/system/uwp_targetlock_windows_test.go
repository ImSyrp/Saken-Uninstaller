//go:build windows

package system

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
	"unicode/utf16"
)

func TestUWPLeftoverScannerAndPackageFamilyName(t *testing.T) {
	if fam := derivePackageFamilyName("Microsoft.WindowsCalculator_11.2405.2.0_x64__8wekyb3d8bbwe", "Microsoft.WindowsCalculator", ""); fam != "Microsoft.WindowsCalculator_8wekyb3d8bbwe" {
		t.Fatalf("unexpected derived PackageFamilyName: %q", fam)
	}
	if fam := derivePackageFamilyName("Foo_1.0_x64__abc", "Foo", "Explicit.Family_abc"); fam != "Explicit.Family_abc" {
		t.Fatalf("expected explicit PackageFamilyName to win, got %q", fam)
	}

	localAppData := t.TempDir()
	pkgRoot := filepath.Join(localAppData, "Packages", "DemoVendor.TestApp_12345abc")
	otherRoot := filepath.Join(localAppData, "Packages", "DemoVendor.OtherApp_99999xyz")
	if err := os.MkdirAll(filepath.Join(pkgRoot, "LocalState"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(otherRoot, 0o755); err != nil {
		t.Fatal(err)
	}

	var found []LeftoverItem
	scanUWPLeftoverFolders(localAppData, "DemoVendor.TestApp_12345abc", func(item LeftoverItem) {
		found = append(found, item)
	})
	if len(found) != 1 || normalizeWinPath(found[0].Path) != normalizeWinPath(pkgRoot) || found[0].Risk != RiskSafe {
		t.Fatalf("expected exact PackageFamilyName folder as RiskSafe, got %+v", found)
	}

	if !matchesUWPAppModelSubkey("DemoVendor.TestApp_12345abc", "DemoVendor.TestApp_12345abc", "DemoVendor.TestApp_1.0_x64__12345abc") {
		t.Fatalf("expected AppModel subkey exact family match")
	}
	if !matchesUWPAppModelSubkey("DemoVendor.TestApp_1.0_x64__12345abc", "DemoVendor.TestApp_12345abc", "DemoVendor.TestApp_1.0_x64__12345abc") {
		t.Fatalf("expected AppModel subkey exact full-name match")
	}
	if matchesUWPAppModelSubkey("DemoVendor.TestApp", "DemoVendor.TestApp_12345abc", "DemoVendor.TestApp_1.0_x64__12345abc") {
		t.Fatalf("did not expect partial PackageName without publisher id to match AppModel subkey")
	}

	protectedLeftovers, err := scanWindowsAppLeftovers(t.Context(), WindowsApp{
		PackageName:     "Microsoft.WindowsStore",
		PackageFullName: "Microsoft.WindowsStore_22406.1401.6.0_x64__8wekyb3d8bbwe",
	}, DefaultSettings())
	if err != nil || len(protectedLeftovers) != 0 {
		t.Fatalf("expected protected Store package to return 0 leftovers, got err=%v items=%+v", err, protectedLeftovers)
	}
}

func TestTargetLockUWPPackageDetection(t *testing.T) {
	appleExe := `C:\Program Files\WindowsApps\AppleInc.AppleMusicWin_1.1792.39942.0_x64__nzyj5cx40ttqa\AppleMusic.exe`
	fullName, pkgRoot := extractWindowsAppsPackageFullName(appleExe)
	if fullName != "AppleInc.AppleMusicWin_1.1792.39942.0_x64__nzyj5cx40ttqa" ||
		pkgRoot != `C:\Program Files\WindowsApps\AppleInc.AppleMusicWin_1.1792.39942.0_x64__nzyj5cx40ttqa` {
		t.Fatalf("unexpected WindowsApps extraction for exe: fullName=%q pkgRoot=%q", fullName, pkgRoot)
	}

	dirFull, dirRoot := extractWindowsAppsPackageFullName(`C:\Program Files\WindowsApps\AppleInc.AppleMusicWin_1.1792.39942.0_x64__nzyj5cx40ttqa`)
	if dirFull != fullName || dirRoot != pkgRoot {
		t.Fatalf("unexpected WindowsApps extraction for package dir: full=%q root=%q", dirFull, dirRoot)
	}

	if noneFull, noneRoot := extractWindowsAppsPackageFullName(`C:\Program Files\App\app.exe`); noneFull != "" || noneRoot != "" {
		t.Fatalf("expected empty extraction for classic Win32 path, got %q / %q", noneFull, noneRoot)
	}

	if ver := parsePackageVersionFromFullName(fullName); ver != "1.1792.39942.0" {
		t.Fatalf("unexpected parsed UWP version: %q", ver)
	}

	tempRoot := t.TempDir()
	fakePkgDir := filepath.Join(tempRoot, "WindowsApps", "AppleInc.AppleMusicWin_1.1792.39942.0_x64__nzyj5cx40ttqa")
	if err := os.MkdirAll(fakePkgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	manifestXML := `<?xml version="1.0" encoding="utf-8"?>
<Package>
  <Properties>
    <DisplayName>Apple Music</DisplayName>
    <PublisherDisplayName>Apple Inc.</PublisherDisplayName>
  </Properties>
</Package>`
	if err := os.WriteFile(filepath.Join(fakePkgDir, "AppxManifest.xml"), []byte(manifestXML), 0o600); err != nil {
		t.Fatal(err)
	}

	builtApp, ok := buildWindowsAppFromPackageDir(t.Context(), fullName, "", fakePkgDir, true)
	if !ok {
		t.Fatalf("expected buildWindowsAppFromPackageDir to succeed")
	}
	if builtApp.Name != "Apple Music" ||
		builtApp.Publisher != "Apple Inc." ||
		builtApp.PackageFamilyName != "AppleInc.AppleMusicWin_nzyj5cx40ttqa" ||
		builtApp.PackageFullName != fullName ||
		builtApp.Version != "1.1792.39942.0" ||
		builtApp.Safety != "safe" {
		t.Fatalf("unexpected built WindowsApp from fake WindowsApps manifest: %+v", builtApp)
	}

	if lit := resolveAppxIndirectString(fullName, "AppleInc.AppleMusicWin", "  Apple Music  "); lit != "Apple Music" {
		t.Fatalf("expected literal display name passthrough, got %q", lit)
	}
	if missing := resolveAppxIndirectString("Fake.NonExistentPkg_1.0_x64__0000000000000", "Fake.NonExistentPkg", "ms-resource:AppDisplayName"); missing != "" {
		t.Fatalf("expected empty fallback for unresolvable PRI resource, got %q", missing)
	}

	// Verify UTF-16LE AppUserModelID extraction from UWP Desktop .lnk binaries (both even and odd byte alignments).
	for _, oddOffset := range []int{0, 1} {
		hdr := make([]byte, lnkHeaderSize+oddOffset)
		binary.LittleEndian.PutUint32(hdr[0:4], lnkHeaderSize)
		for _, r := range utf16.Encode([]rune("AppleInc.AppleMusicWin_nzyj5cx40ttqa!App\x00")) {
			hdr = binary.LittleEndian.AppendUint16(hdr, r)
		}
		aumid, fam := parseLnkUWPAppUserModelID(hdr)
		if aumid != "AppleInc.AppleMusicWin_nzyj5cx40ttqa!App" || fam != "AppleInc.AppleMusicWin_nzyj5cx40ttqa" {
			t.Fatalf("offset=%d parseLnkUWPAppUserModelID = (%q, %q)", oddOffset, aumid, fam)
		}
	}
	classicHdr := make([]byte, lnkHeaderSize+16)
	binary.LittleEndian.PutUint32(classicHdr[0:4], lnkHeaderSize)
	if aumid, fam := parseLnkUWPAppUserModelID(classicHdr); aumid != "" || fam != "" {
		t.Fatalf("expected empty AUMID for classic .lnk, got (%q, %q)", aumid, fam)
	}
}

func appendLnkUTF16StringData(buf []byte, s string) []byte {
	u16 := utf16.Encode([]rune(s))
	buf = binary.LittleEndian.AppendUint16(buf, uint16(len(u16)))
	for _, r := range u16 {
		buf = binary.LittleEndian.AppendUint16(buf, r)
	}
	return buf
}

func TestParseLnkMetadataExtractsArgumentsAndIcon(t *testing.T) {
	target := `C:\Program Files (x86)\Overwolf\OverwolfLauncher.exe`
	wantArgs := `-launchapp ipmlnnogholfmdmenfijjifldcpjoecappfccceh -from-desktop`
	wantIcon := `C:\Users\Demo\AppData\Local\Overwolf\AppShortcutIcons\ipmlnnogholfmdmenfijjifldcpjoecappfccceh.ico`

	linkInfoHdrSize := uint32(28)
	localBaseOff := linkInfoHdrSize
	linkInfoBody := append([]byte(target), 0, 0)
	linkInfoSize := linkInfoHdrSize + uint32(len(linkInfoBody))

	buf := make([]byte, lnkHeaderSize+int(linkInfoSize))
	binary.LittleEndian.PutUint32(buf[0:4], lnkHeaderSize)
	binary.LittleEndian.PutUint32(buf[20:24], lnkHasLinkInfo|lnkHasArguments|lnkHasIconLoc|lnkIsUnicode)
	binary.LittleEndian.PutUint32(buf[lnkHeaderSize:lnkHeaderSize+4], linkInfoSize)
	binary.LittleEndian.PutUint32(buf[lnkHeaderSize+4:lnkHeaderSize+8], linkInfoHdrSize)
	binary.LittleEndian.PutUint32(buf[lnkHeaderSize+16:lnkHeaderSize+20], localBaseOff)
	copy(buf[lnkHeaderSize+int(localBaseOff):], linkInfoBody)

	buf = appendLnkUTF16StringData(buf, wantArgs)
	buf = appendLnkUTF16StringData(buf, wantIcon)

	gotTarget, gotArgs, gotIcon := parseLnkMetadata(buf)
	if gotTarget != target || gotArgs != wantArgs || gotIcon != wantIcon {
		t.Fatalf("parseLnkMetadata mismatch:\ngot  target=%q args=%q icon=%q\nwant target=%q args=%q icon=%q",
			gotTarget, gotArgs, gotIcon, target, wantArgs, wantIcon)
	}
}

func TestFindMatchingInstalledAppPrefersLauncherChildApp(t *testing.T) {
	apps := []InstalledApp{
		{
			ID:              "overwolf-parent",
			Name:            "Overwolf",
			InstallLocation: `C:\Program Files (x86)\Overwolf\`,
			UninstallString: `"C:\Program Files (x86)\Overwolf\\OWUninstaller.exe" /S`,
		},
		{
			ID:              "ow_ipmlnnogholfmdmenfijjifldcpjoecappfccceh",
			Name:            "Valorant Tracker",
			UninstallString: `C:\Program Files (x86)\Overwolf\OWUninstaller.exe --uninstall-app=ipmlnnogholfmdmenfijjifldcpjoecappfccceh`,
			DisplayIcon:     `C:\Users\Demo\AppData\Local\Overwolf\Extensions\ipmlnnogholfmdmenfijjifldcpjoecappfccceh\1.32.12\assets/icons/LauncherIcon.ico`,
		},
		{
			ID:              "riot-client",
			Name:            "Riot Client",
			UninstallString: `"C:\Riot Games\Riot Client\RiotClientServices.exe" --uninstall-platform=win`,
		},
		{
			ID:              "valorant-game",
			Name:            "VALORANT",
			InstallLocation: `C:/Riot Games/VALORANT/live`,
			UninstallString: `"C:\Riot Games\Riot Client\RiotClientServices.exe" --uninstall-product=valorant --uninstall-patchline=live`,
		},
		{
			ID:              "Steam App 322170",
			Name:            "Geometry Dash",
			InstallLocation: `C:\Program Files (x86)\Steam\steamapps\common\Geometry Dash`,
			UninstallString: `"C:\Program Files (x86)\Steam\steam.exe" steam://uninstall/322170`,
		},
	}

	owMatch := findMatchingInstalledAppForShortcut(
		apps,
		`C:\Program Files (x86)\Overwolf\OverwolfLauncher.exe`,
		`C:\Program Files (x86)\Overwolf`,
		"Valorant Tracker",
		"-launchapp ipmlnnogholfmdmenfijjifldcpjoecappfccceh -from-desktop",
		"",
	)
	if owMatch == nil || owMatch.Name != "Valorant Tracker" {
		t.Fatalf("expected Valorant Tracker match instead of Overwolf, got %+v", owMatch)
	}

	riotMatch := findMatchingInstalledAppForShortcut(
		apps,
		`C:\Riot Games\Riot Client\RiotClientServices.exe`,
		`C:\Riot Games\Riot Client`,
		"VALORANT",
		"--launch-product=valorant --launch-patchline=live",
		"",
	)
	if riotMatch == nil || riotMatch.Name != "VALORANT" {
		t.Fatalf("expected VALORANT match instead of Riot Client, got %+v", riotMatch)
	}

	steamMatch := findMatchingInstalledAppForShortcut(
		apps,
		"",
		"",
		"Geometry Dash",
		"",
		"steam://rungameid/322170",
	)
	if steamMatch == nil || steamMatch.Name != "Geometry Dash" {
		t.Fatalf("expected Geometry Dash match from Steam .url, got %+v", steamMatch)
	}
}

func TestParseURLShortcutFile(t *testing.T) {
	urlFile := filepath.Join(t.TempDir(), "Geometry Dash.url")
	content := "[{000214A0-0000-0000-C000-000000000046}]\r\nProp3=19,0\r\n[InternetShortcut]\r\nIDList=\r\nIconIndex=0\r\nURL=steam://rungameid/322170\r\nIconFile=C:\\Program Files (x86)\\Steam\\steam\\games\\icon.ico\r\n"
	if err := os.WriteFile(urlFile, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	gotURL, gotIcon := parseURLShortcutFile(urlFile)
	if gotURL != "steam://rungameid/322170" || gotIcon != `C:\Program Files (x86)\Steam\steam\games\icon.ico` {
		t.Fatalf("parseURLShortcutFile got url=%q icon=%q", gotURL, gotIcon)
	}
}

func TestEpicNamespaceURITokensLauncherURIAndExtensionFolder(t *testing.T) {
	epicURI := "com.epicgames.launcher://apps/fn%3A4fe75bbc5a674f4f9b356b5c90567da5%3AFortnite?action=launch&silent=true"
	if !isSupportedLauncherURI(epicURI) || !isSupportedLauncherURI("steam://rungameid/322170") || !isSupportedLauncherURI("uplay://launch/1234") {
		t.Fatal("expected Steam, Epic, and Ubisoft launcher URIs to be accepted")
	}
	for _, bad := range []string{"", "https://example.com", "http://evil", "file:///C:/foo.exe", "steam://rungameid/1\n"} {
		if isSupportedLauncherURI(bad) {
			t.Errorf("expected isSupportedLauncherURI(%q) to be false", bad)
		}
	}

	apps := []InstalledApp{
		{
			ID:              "epic-launcher",
			Name:            "Epic Games Launcher",
			InstallLocation: `C:\Program Files (x86)\Epic Games`,
		},
		{
			ID:              "Fortnite",
			Name:            "Fortnite",
			InstallLocation: `C:\Program Files\Epic Games\Fortnite`,
			UninstallString: `com.epicgames.launcher://apps/Fortnite?action=uninstall`,
			DisplayIcon:     `C:\Program Files\Epic Games\Fortnite\FortniteGame\Binaries\Win64\FortniteBootstrapper.exe`,
		},
	}
	matched := findMatchingInstalledAppForShortcut(apps, "", "", "", "", epicURI)
	if matched == nil || matched.Name != "Fortnite" {
		t.Fatalf("expected Epic namespace URI to match Fortnite, got %+v", matched)
	}

	// Verify Overwolf extension folder is preferred over OpenLocation pointing at shared Overwolf dir.
	tmpRoot := t.TempDir()
	overwolfDir := filepath.Join(tmpRoot, "Overwolf")
	extVerDir := filepath.Join(tmpRoot, "Extensions", "ipmlnnogholfmdmenfijjifldcpjoecappfccceh", "1.32.12")
	assetsIconsDir := filepath.Join(extVerDir, "assets", "icons")
	if err := os.MkdirAll(overwolfDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(assetsIconsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	iconFile := filepath.Join(assetsIconsDir, "LauncherIcon.ico")
	if err := os.WriteFile(iconFile, []byte{0}, 0o600); err != nil {
		t.Fatal(err)
	}
	gotFolder := resolveAppFolderFromMatchedApp(&InstalledApp{
		Name:         "Valorant Tracker",
		OpenLocation: overwolfDir,
		DisplayIcon:  filepath.ToSlash(iconFile),
	})
	if normalizeWinPath(gotFolder) != normalizeWinPath(extVerDir) {
		t.Fatalf("expected Overwolf extension folder %q, got %q", extVerDir, gotFolder)
	}
}
