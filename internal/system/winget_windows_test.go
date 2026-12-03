//go:build windows

package system

import (
	"bufio"
	"context"
	"strings"
	"testing"
)

func TestParseWingetUpgradeOutput(t *testing.T) {
	sample := "\r" +
		"   - \r" +
		"   \\ \r" +
		"Name                                                         Id                                     Version        Available      Source\r\n" +
		"-----------------------------------------------------------------------------------------------------------------------------------------\r\n" +
		"CrystalDiskInfo 9.7.2                                        XP8K4RGX25G3GM                         9.7.2          9.9.5          msstore\r\n" +
		"Git                                                          Git.Git                                2.56.0.2       2.56.1         winget\r\n" +
		"Microsoft Visual C++ v14 Redistributable (x64) - 14.51.36247 Microsoft.VCRedist.2015+.x64           14.51.36247.0  14.52.37029.0  winget\r\n" +
		"QGIS 3.44.14 'Solothurn'                                     OSGeo.QGIS_LTR                         3.44.14        3.44.15        winget\r\n" +
		"35 upgrades available.\r\n" +
		"2 package(s) have version numbers that cannot be determined.\r\n"

	items := parseWingetUpgradeOutput(sample)
	if len(items) != 4 {
		t.Fatalf("expected 4 parsed items, got %d: %+v", len(items), items)
	}

	if items[0].ID != "XP8K4RGX25G3GM" || items[0].Source != "msstore" || items[0].AvailableVersion != "9.9.5" {
		t.Fatalf("unexpected msstore item: %+v", items[0])
	}
	if items[1].ID != "Git.Git" || items[1].InstalledVersion != "2.56.0.2" {
		t.Fatalf("unexpected Git item: %+v", items[1])
	}
	if items[2].ID != "Microsoft.VCRedist.2015+.x64" {
		t.Fatalf("unexpected VCRedist item: %+v", items[2])
	}
	if items[3].ID != "OSGeo.QGIS_LTR" {
		t.Fatalf("unexpected QGIS item: %+v", items[3])
	}

	spanishSample := "Nombre                     Id                     Versión   Disponible Origen\n" +
		"-------------------------------------------------------------------------------\n" +
		"Node.js                    OpenJS.NodeJS.24       24.15.0   24.22.3    winget\n" +
		"1 actualizaciones disponibles.\n"
	esItems := parseWingetUpgradeOutput(spanishSample)
	if len(esItems) != 1 || esItems[0].ID != "OpenJS.NodeJS.24" || esItems[0].AvailableVersion != "24.22.3" {
		t.Fatalf("unexpected Spanish table parse result: %+v", esItems)
	}
}

func TestUpgradeAppRejectsInvalidID(t *testing.T) {
	badIDs := []string{
		"",
		"   ",
		"--all",
		"Git.Git & calc.exe",
		"Git.Git;whoami",
		"single",
	}
	for _, id := range badIDs {
		if id == "single" {
			// "single" is alphanumeric >= 2 chars (like an msstore id), verify isValidWingetID directly on bad ones only.
			continue
		}
		if err := upgradeAppPackage(t.Context(), id, nil); err == nil {
			t.Fatalf("expected error for invalid winget id %q", id)
		}
	}
}

func TestAttachUpdateIconsMatchesInstalledApps(t *testing.T) {
	installed := []InstalledApp{
		{
			Name:            "Mozilla Firefox (x64 en-US)",
			InstallLocation: `C:\Program Files\Mozilla Firefox`,
			IconDataURI:     "data:image/png;base64,firefox-icon",
		},
		{
			Name:            "WinRAR 7.12 (64-bit)",
			InstallLocation: `C:\Program Files\WinRAR`,
			IconDataURI:     "data:image/png;base64,winrar-icon",
		},
	}
	updates := []AppUpdateItem{
		{Name: "Mozilla Firefox", ID: "Mozilla.Firefox"},
		{Name: "WinRAR 7.12 (64-bit)", ID: "RARLab.WinRAR"},
		{Name: "Microsoft.VCRedist.2015+.x64", ID: "Microsoft.VCRedist.2015+.x64"},
	}

	attachUpdateIcons(updates, installed)
	if updates[0].IconDataURI != "data:image/png;base64,firefox-icon" {
		t.Fatalf("expected Firefox icon match, got %q", updates[0].IconDataURI)
	}
	if updates[1].IconDataURI != "data:image/png;base64,winrar-icon" {
		t.Fatalf("expected WinRAR icon match, got %q", updates[1].IconDataURI)
	}
	if updates[2].IconDataURI != "" {
		t.Fatalf("expected no icon for VCRedist fallback, got %q", updates[2].IconDataURI)
	}
}

func TestParseWingetProgressLineAndSplitter(t *testing.T) {
	scanner := bufio.NewScanner(strings.NewReader("Downloading...\r18.4 MB / 42.1 MB\r\nInstalling...\n"))
	scanner.Split(splitCRorLF)
	var splitTokens []string
	for scanner.Scan() {
		splitTokens = append(splitTokens, scanner.Text())
	}
	if len(splitTokens) != 3 || splitTokens[0] != "Downloading..." || splitTokens[1] != "18.4 MB / 42.1 MB" || splitTokens[2] != "Installing..." {
		t.Fatalf("unexpected splitCRorLF tokens: %#v", splitTokens)
	}

	if stage, pct, detail, ok := parseWingetProgressLine("  ████░░  18.4 MB / 42.1 MB  ", "preparing"); !ok || stage != "downloading" || pct != 44 || detail != "18.4 MB / 42.1 MB" {
		t.Fatalf("unexpected MB transfer parse: stage=%q pct=%d detail=%q ok=%v", stage, pct, detail, ok)
	}
	if stage, pct, detail, ok := parseWingetProgressLine("512 KB / 2 MB", "preparing"); !ok || stage != "downloading" || pct != 25 || detail != "512 KB / 2 MB" {
		t.Fatalf("unexpected KB/MB transfer parse: stage=%q pct=%d detail=%q ok=%v", stage, pct, detail, ok)
	}
	if stage, pct, _, ok := parseWingetProgressLine("Descargando 73%", "preparing"); !ok || stage != "downloading" || pct != 73 {
		t.Fatalf("unexpected explicit percent parse: stage=%q pct=%d ok=%v", stage, pct, ok)
	}
	if stage, pct, _, ok := parseWingetProgressLine("Successfully verified installer hash", "downloading"); !ok || stage != "verifying" || pct != 100 {
		t.Fatalf("unexpected verifying parse: stage=%q pct=%d ok=%v", stage, pct, ok)
	}
	if stage, pct, _, ok := parseWingetProgressLine("Starting package install...", "verifying"); !ok || stage != "installing" || pct != -1 {
		t.Fatalf("unexpected installing parse: stage=%q pct=%d ok=%v", stage, pct, ok)
	}
	if stage, _, _, ok := parseWingetProgressLine("Instalando paquete silenciosamente", "verifying"); !ok || stage != "installing" {
		t.Fatalf("unexpected Spanish installing parse: stage=%q ok=%v", stage, ok)
	}
	for _, noise := range []string{"-", "\\", "|", "/"} {
		if _, _, _, ok := parseWingetProgressLine(noise, "downloading"); ok {
			t.Fatalf("expected spinner noise %q not to match progress", noise)
		}
	}
}

func TestCancelAppUpgradeHelper(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	key := strings.ToLower("EpicGames.EpicGamesLauncher")
	defaultWingetUpgrades.register(key, cancel)
	defer defaultWingetUpgrades.unregister(key)

	if err := cancelAppUpgrade("epicgames.epicgameslauncher"); err != nil {
		t.Fatalf("cancelAppUpgrade returned unexpected error: %v", err)
	}
	select {
	case <-ctx.Done():
	default:
		t.Fatalf("expected cancelAppUpgrade to cancel the registered upgrade context")
	}
}

func TestMatchRunningProcessForUpdate(t *testing.T) {
	byPath := map[string]processUsage{
		normalizeWinPath(`C:\Users\Demo\AppData\Roaming\Telegram Desktop\Telegram.exe`): {
			ProcessCount: 1,
		},
		normalizeWinPath(`C:\Program Files\WindowsApps\28017CharlesMilette.TranslucentTB_2026.2.0.0_x64__v826wp6bftszj\TranslucentTB.exe`): {
			ProcessCount: 1,
		},
		normalizeWinPath(`C:\Windows\System32\svchost.exe`): {
			ProcessCount: 12,
		},
	}

	tg := AppUpdateItem{
		Name:            "Telegram Desktop",
		ID:              "Telegram.TelegramDesktop",
		InstallLocation: `C:\Users\Demo\AppData\Roaming\Telegram Desktop`,
	}
	if running, exe := matchRunningProcessForUpdate(tg, byPath); !running || !strings.Contains(exe, "telegram.exe") {
		t.Fatalf("expected Telegram Desktop to match InstallLocation process, got running=%v exe=%q", running, exe)
	}

	ttb := AppUpdateItem{
		Name: "TranslucentTB",
		ID:   "CharlesMilette.TranslucentTB",
	}
	if running, exe := matchRunningProcessForUpdate(ttb, byPath); !running || !strings.Contains(exe, "translucenttb.exe") {
		t.Fatalf("expected TranslucentTB Store app to match token fallback, got running=%v exe=%q", running, exe)
	}

	other := AppUpdateItem{
		Name: "WinRAR 7.12 (64-bit)",
		ID:   "RARLab.WinRAR",
	}
	if running, exe := matchRunningProcessForUpdate(other, byPath); running || exe != "" {
		t.Fatalf("expected non-running WinRAR not to match, got running=%v exe=%q", running, exe)
	}

	sysApp := AppUpdateItem{
		Name: "svchost",
		ID:   "Microsoft.SvcHost",
	}
	if running, exe := matchRunningProcessForUpdate(sysApp, byPath); running || exe != "" {
		t.Fatalf("expected protected System32 binary never to match, got running=%v exe=%q", running, exe)
	}
}
