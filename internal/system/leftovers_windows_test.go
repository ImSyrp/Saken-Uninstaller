//go:build windows

package system

import (
	"context"
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf16"
)

func TestDeduplicateLeftoversPrunesDescendants(t *testing.T) {
	rootFolder := `C:\Users\Demo\AppData\Roaming\Zoom`
	subFolder := `C:\Users\Demo\AppData\Roaming\Zoom\bin`
	nestedFile := `C:\Users\Demo\AppData\Roaming\Zoom\bin\Zoom.exe`
	desktopLnk := `C:\Users\Demo\Desktop\Zoom Workplace.lnk`
	regParent := `HKCU\Software\Zoom`
	regChild := `HKCU\Software\Zoom\ZoomChat`
	regVal := `HKCU\Software\Zoom`

	items := []LeftoverItem{
		{Kind: LeftoverFolder, Path: subFolder, Risk: RiskReview},
		{Kind: LeftoverFolder, Path: rootFolder, Risk: RiskSafe},
		{Kind: LeftoverFile, Path: nestedFile, Risk: RiskSafe},
		{Kind: LeftoverShortcut, Path: desktopLnk, Risk: RiskSafe},
		{Kind: LeftoverRegistry, Path: regChild, Risk: RiskReview},
		{Kind: LeftoverRegistry, Path: regParent, Risk: RiskReview},
		{Kind: LeftoverRegistryValue, Path: regVal, ValueName: "InstallDir", Risk: RiskReview},
		{Kind: LeftoverFirewall, Path: firewallRulesRegPath, ValueName: "Rule1", Risk: RiskSafe},
		{Kind: LeftoverFirewall, Path: firewallRulesRegPath, ValueName: "Rule2", Risk: RiskSafe},
	}

	got := deduplicateLeftovers(items)
	seen := make(map[string]bool)
	for _, it := range got {
		seen[it.ID] = true
	}

	if len(got) != 5 {
		t.Fatalf("expected 5 deduplicated items (parent folder, shortcut, parent reg, 2 firewall rules), got %d: %+v", len(got), got)
	}
	if !seen[`folder|c:\users\demo\appdata\roaming\zoom`] || !seen[`shortcut|c:\users\demo\desktop\zoom workplace.lnk`] {
		t.Fatalf("missing expected kept folder or desktop shortcut in %+v", got)
	}
	if seen[`folder|c:\users\demo\appdata\roaming\zoom\bin`] || seen[`file|c:\users\demo\appdata\roaming\zoom\bin\zoom.exe`] {
		t.Fatalf("expected descendant folder/file to be pruned: %+v", got)
	}
	if seen[`registry|hkcu\software\zoom\zoomchat`] || seen[`registry_value|hkcu\software\zoom|installdir`] {
		t.Fatalf("expected descendant registry key/value to be pruned: %+v", got)
	}
}

func TestBuildAppRootDirsAndFirewallMatch(t *testing.T) {
	zoomApp := InstalledApp{
		Name:            "Zoom Workplace",
		Publisher:       "Zoom Video Communications, Inc.",
		InstallLocation: `C:\Users\Demo\AppData\Roaming\Zoom\bin`,
		UninstallString: `"C:\Users\Demo\AppData\Roaming\Zoom\bin\Uninstall.exe"`,
	}
	matchCtx := buildLeftoverMatchContext(zoomApp, "moderate")

	hasZoomParent := false
	for _, dir := range matchCtx.appRootDirs {
		if dir == `c:\users\demo\appdata\roaming\zoom` {
			hasZoomParent = true
		}
		if dir == `c:\users\demo\appdata\roaming` {
			t.Fatalf("unexpected protected AppData parent promoted into appRootDirs: %+v", matchCtx.appRootDirs)
		}
	}
	if !hasZoomParent {
		t.Fatalf("expected \\Zoom parent folder derived from \\Zoom\\bin, got %+v", matchCtx.appRootDirs)
	}

	valName := `TCP Query User{A1B2C3D4-1111-2222-3333-444455556666}C:\users\demo\appdata\roaming\zoom\bin\Zoom.exe`
	valData := `v2.31|Action=Allow|Active=TRUE|Dir=In|Protocol=6|App=C:\Users\Demo\AppData\Roaming\Zoom\bin\Zoom.exe|Name=Zoom Meetings|`
	if !matchesFirewallRule(valName, valData, matchCtx) {
		t.Fatalf("expected firewall rule to match Zoom.exe")
	}

	details, summary := parseFirewallRuleDetails(valName, valData)
	if !strings.Contains(summary, "Zoom Meetings") || !strings.Contains(summary, "TCP") || len(details) < 5 {
		t.Fatalf("unexpected firewall summary/details: summary=%q details=%+v", summary, details)
	}
}

func TestInspectFolderDetails(t *testing.T) {
	dir := t.TempDir()
	sub := filepath.Join(dir, "cache")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sub, "a.dat"), []byte("123456"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "app.cfg"), []byte("cfg"), 0o600); err != nil {
		t.Fatal(err)
	}

	entries, err := inspectLeftoverItem(context.Background(), LeftoverItem{
		Kind: LeftoverFolder,
		Path: dir,
	})
	if err != nil {
		t.Fatalf("inspectLeftoverItem failed: %v", err)
	}
	if len(entries) != 2 || entries[0].Label != "cache" || entries[0].Kind != "folder" || entries[0].SizeBytes != 6 {
		t.Fatalf("unexpected inspected folder entries: %+v", entries)
	}
}

func TestSanitizeBackupPrefixAndLeftoverPrefix(t *testing.T) {
	if got := sanitizeBackupPrefix("Zoom Workplace"); got != "Zoom_Workplace" {
		t.Fatalf("expected Zoom_Workplace, got %q", got)
	}
	if got := sanitizeBackupPrefix("App: v1/2 *? <test>"); got != "App_v1_2_test" {
		t.Fatalf("expected App_v1_2_test, got %q", got)
	}
	if got := sanitizeBackupPrefix("   ...___   "); got != "saken_backup" {
		t.Fatalf("expected saken_backup fallback, got %q", got)
	}
	if got := buildLeftoverBackupPrefix("Zoom Workplace"); got != "Zoom_Workplace_leftovers" {
		t.Fatalf("expected Zoom_Workplace_leftovers, got %q", got)
	}
	if got := buildLeftoverBackupPrefix(""); got != "saken_leftovers" {
		t.Fatalf("expected saken_leftovers fallback, got %q", got)
	}
}

func TestPublisherSubfolderLeftoverDetection(t *testing.T) {
	base := t.TempDir()
	roaming := filepath.Join(base, "AppData", "Roaming")
	local := filepath.Join(base, "AppData", "Local")
	progData := filepath.Join(base, "ProgramData")

	qviewRoaming := filepath.Join(roaming, "jurplel", "qView")
	qviewLocal := filepath.Join(local, "jurplel", "qView")
	qviewProgData := filepath.Join(progData, "jurplel", "qView")
	siblingTool := filepath.Join(roaming, "jurplel", "OtherTool")
	flatPublisher := filepath.Join(local, "SoloVendor")

	for _, dir := range []string{qviewRoaming, qviewLocal, qviewProgData, siblingTool, flatPublisher} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(flatPublisher, "qView.ini"), []byte("saved=1"), 0o600); err != nil {
		t.Fatal(err)
	}

	app := InstalledApp{
		Name:            "qView",
		Publisher:       "jurplel",
		InstallLocation: filepath.Join(base, "Program Files", "qView"),
	}
	matchCtx := buildLeftoverMatchContext(app, "advanced")

	var found []LeftoverItem
	scanLeftoverFoldersInRoots(t.Context(), []string{roaming, local, progData}, matchCtx, func(item LeftoverItem) {
		found = append(found, item)
	})

	byPath := make(map[string]LeftoverItem, len(found))
	for _, it := range found {
		byPath[normalizeWinPath(it.Path)] = it
	}

	for _, expectedDir := range []string{qviewRoaming, qviewLocal, qviewProgData} {
		it, ok := byPath[normalizeWinPath(expectedDir)]
		if !ok {
			t.Fatalf("expected publisher subfolder %q to be detected; got %+v", expectedDir, found)
		}
		if it.Risk != RiskReview {
			t.Fatalf("expected publisher subfolder %q to be tagged Review, got %s", expectedDir, it.Risk)
		}
	}

	if _, badParent := byPath[normalizeWinPath(filepath.Join(roaming, "jurplel"))]; badParent {
		t.Fatalf("did not expect parent publisher folder to be marked for deletion when sibling apps may exist")
	}
	if _, badSibling := byPath[normalizeWinPath(siblingTool)]; badSibling {
		t.Fatalf("did not expect sibling app folder %q to be matched", siblingTool)
	}

	// Verify flat publisher config folder detection when Publisher differs from DisplayName.
	flatApp := InstalledApp{
		Name:      "qView",
		Publisher: "SoloVendor",
	}
	flatCtx := buildLeftoverMatchContext(flatApp, "moderate")
	var flatFound []LeftoverItem
	scanLeftoverFoldersInRoots(t.Context(), []string{local}, flatCtx, func(item LeftoverItem) {
		flatFound = append(flatFound, item)
	})
	if len(flatFound) != 1 || normalizeWinPath(flatFound[0].Path) != normalizeWinPath(flatPublisher) || flatFound[0].Risk != RiskReview {
		t.Fatalf("expected flat publisher config folder as Review, got %+v", flatFound)
	}
}

func TestAdvancedRunMRUAndRecentDocsHelpers(t *testing.T) {
	app := InstalledApp{
		Name:            "qView",
		Publisher:       "jurplel",
		InstallLocation: `C:\Program Files\qView`,
		UninstallString: `"C:\Program Files\qView\uninstall.exe"`,
	}
	matchCtx := buildLeftoverMatchContext(app, "advanced")

	exeSet := make(map[string]bool)
	for _, e := range matchCtx.exeNames {
		exeSet[e] = true
	}
	if !exeSet["qview.exe"] {
		t.Fatalf("expected qview.exe in exeNames, got %+v", matchCtx.exeNames)
	}
	if exeSet["uninstall.exe"] {
		t.Fatalf("did not expect generic uninstall.exe in exeNames, got %+v", matchCtx.exeNames)
	}

	for _, positive := range []string{
		"qView.exe",
		`"C:\Users\demo\Downloads\qView.exe" photo.png`,
		"qview.exe",
	} {
		if !matchCtx.matchesExeReference(positive) {
			t.Fatalf("expected %q to match exe reference", positive)
		}
	}
	for _, negative := range []string{
		"myqview.exe",
		"qview.exe.bak",
		"uninstall.exe",
		"notepad.exe",
	} {
		if matchCtx.matchesExeReference(negative) {
			t.Fatalf("did not expect %q to match exe reference", negative)
		}
	}

	// Encode UTF-16LE "qView.exe\0" followed by synthetic PIDL bytes like Explorer RecentDocs\.exe.
	words := utf16.Encode([]rune("qView.exe\x00"))
	binVal := make([]byte, 0, len(words)*2+6)
	for _, w := range words {
		binVal = binary.LittleEndian.AppendUint16(binVal, w)
	}
	binVal = append(binVal, 0x14, 0x00, 0x1F, 0x50, 0xE0, 0x4F)

	decoded := decodeRecentDocsEntry(binVal)
	if decoded != "qView.exe" || !matchCtx.matchesExeReference(decoded) {
		t.Fatalf("unexpected decoded RecentDocs entry: %q", decoded)
	}

	if got := filterRunMRUList("cba", "b"); got != "ca" {
		t.Fatalf("filterRunMRUList(\"cba\", \"b\") = %q, want \"ca\"", got)
	}
}

func TestPopulateLeftoverMetadataCancelledContextDoesNotDeadlock(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	tmp := t.TempDir()
	items := make([]LeftoverItem, 0, 32)
	for i := 0; i < 32; i++ {
		items = append(items, LeftoverItem{
			Kind: LeftoverFolder,
			Path: filepath.Join(tmp, "missing-folder"),
		})
	}

	done := make(chan struct{})
	go func() {
		populateLeftoverMetadata(ctx, items)
		close(done)
	}()

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatalf("populateLeftoverMetadata deadlocked on cancelled context")
	}
}
