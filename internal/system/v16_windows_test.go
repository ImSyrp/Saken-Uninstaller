//go:build windows

package system

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestParseSteamVDFAndACF(t *testing.T) {
	root := t.TempDir()
	libs := parseSteamLibraryPaths(root)
	if len(libs) != 1 {
		t.Fatalf("expected 1 existing steam root library, got %v", libs)
	}

	acf := `"AppState"
{
	"appid"		"730"
	"name"		"Counter-Strike 2"
	"installdir"	"Counter-Strike Global Offensive"
	"SizeOnDisk"	"34359738368"
}`
	appID, name, installDir, size := parseSteamACF([]byte(acf))
	if appID != "730" || name != "Counter-Strike 2" || installDir != "Counter-Strike Global Offensive" || size != 34359738368 {
		t.Fatalf("unexpected ACF parse result: id=%q name=%q dir=%q size=%d", appID, name, installDir, size)
	}
}

func TestClassifyWindowsFeatureSafety(t *testing.T) {
	if s, _ := classifyWindowsFeatureSafety("NetFx4-AdvSrvs"); s != "protected" {
		t.Fatalf("expected protected for NetFx4-AdvSrvs, got %q", s)
	}
	if s, _ := classifyWindowsFeatureSafety("Microsoft-Windows-Subsystem-Linux"); s != "caution" {
		t.Fatalf("expected caution for WSL, got %q", s)
	}
	if s, _ := classifyWindowsFeatureSafety("TelnetClient"); s != "safe" {
		t.Fatalf("expected safe for TelnetClient, got %q", s)
	}
}

func TestCleanOrphanedFoldersRefusesProtected(t *testing.T) {
	res, err := cleanOrphanedFolders([]string{`C:\Windows`, `C:\Program Files`, `C:\ProgramData`}, t.TempDir())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.RemovedCount != 0 || res.FailedCount != 3 {
		t.Fatalf("expected 0 removed and 3 refused, got removed=%d failed=%d", res.RemovedCount, res.FailedCount)
	}
}

func TestScanOrphanedFoldersSmoke(t *testing.T) {
	items, err := scanOrphanedProgramFolders(context.Background(), DefaultSettings())
	if err != nil {
		t.Fatalf("scanOrphanedProgramFolders failed: %v", err)
	}
	if items == nil {
		t.Fatal("expected non-nil slice")
	}
}

func TestOrphanUWPProtectionRecencyAndWhitelist(t *testing.T) {
	openAITokens := extractUWPPackageTokens("OpenAI.Codex_26.1120.6357.0_x64__2p2nqsd0c76g0", "ChatGPT")
	tokenSet := make(map[string]bool, len(openAITokens))
	for _, tok := range openAITokens {
		tokenSet[tok] = true
	}
	if !tokenSet["openai"] || !tokenSet["chatgpt"] {
		t.Fatalf("expected openai and chatgpt UWP tokens, got %v", openAITokens)
	}

	minecraftTokens := extractUWPPackageTokens("Microsoft.MinecraftUWP_1.26.6501.0_x64__8wekyb3d8bbwe", "Minecraft for Windows")
	mcSet := make(map[string]bool, len(minecraftTokens))
	for _, tok := range minecraftTokens {
		mcSet[tok] = true
	}
	if !mcSet["minecraft"] {
		t.Fatalf("expected minecraft stem token from MinecraftUWP, got %v", minecraftTokens)
	}

	now := time.Now()
	if risk, _ := classifyOrphanFolderRisk(orphanFolderStats{fileCount: 0}, false, now); risk != RiskSafe {
		t.Fatalf("expected empty folder to be RiskSafe, got %s", risk)
	}
	if risk, _ := classifyOrphanFolderRisk(orphanFolderStats{fileCount: 3, onlySafeLeftovers: true, lastModified: now.AddDate(0, 0, -45)}, false, now); risk != RiskReview {
		t.Fatalf("expected <90d folder with only safe leftovers to be RiskReview, got %s", risk)
	}
	if risk, _ := classifyOrphanFolderRisk(orphanFolderStats{fileCount: 3, onlySafeLeftovers: false, lastModified: now.AddDate(0, 0, -120)}, false, now); risk != RiskReview {
		t.Fatalf("expected >90d folder with non-log/temp files to be RiskReview, got %s", risk)
	}
	if risk, _ := classifyOrphanFolderRisk(orphanFolderStats{fileCount: 3, onlySafeLeftovers: true, lastModified: now.AddDate(0, 0, -120)}, false, now); risk != RiskSafe {
		t.Fatalf("expected >90d folder with only log/temp leftovers to be RiskSafe, got %s", risk)
	}
	if risk, _ := classifyOrphanFolderRisk(orphanFolderStats{fileCount: 1, hasBins: true, onlySafeLeftovers: true, lastModified: now.AddDate(0, 0, -120)}, false, now); risk != RiskReview {
		t.Fatalf("expected folder with binaries to be RiskReview, got %s", risk)
	}
	if risk, _ := classifyOrphanFolderRisk(orphanFolderStats{fileCount: 0}, true, now); risk != RiskReview {
		t.Fatalf("expected dev tool folder even when empty to be RiskReview, got %s", risk)
	}

	isDev, active := checkDevToolFolder("node-gyp", func(bin string) (string, error) {
		if bin == "node" {
			return `C:\Program Files\nodejs\node.exe`, nil
		}
		return "", fmt.Errorf("not found")
	})
	if !isDev || !active {
		t.Fatalf("expected node-gyp with node in PATH to be active dev tool, got isDev=%v active=%v", isDev, active)
	}
	isDev2, active2 := checkDevToolFolder("ComposerSetup", func(string) (string, error) {
		return "", fmt.Errorf("not found")
	})
	if !isDev2 || active2 {
		t.Fatalf("expected ComposerSetup missing from PATH to be inactive dev tool, got isDev=%v active=%v", isDev2, active2)
	}

	whitelistPath := filepath.Join(t.TempDir(), "whitelist.json")
	samplePath := `C:\Users\tester\AppData\Roaming\Antigravity IDE`
	otherPath := `C:\Users\tester\AppData\Local\OldViewer`
	if err := addOrphanWhitelistPath(whitelistPath, samplePath); err != nil {
		t.Fatalf("addOrphanWhitelistPath failed: %v", err)
	}
	if err := addOrphanWhitelistPath(whitelistPath, otherPath); err != nil {
		t.Fatalf("second addOrphanWhitelistPath failed: %v", err)
	}
	if err := addOrphanWhitelistPath(whitelistPath, `c:\users\tester\appdata\roaming\antigravity ide`); err != nil {
		t.Fatalf("duplicate addOrphanWhitelistPath failed: %v", err)
	}
	loaded := loadOrphanWhitelist(whitelistPath)
	if len(loaded) != 2 {
		t.Fatalf("expected deduplicated whitelist of size 2, got %d (%v)", len(loaded), loaded)
	}
	if err := removeOrphanWhitelistPath(whitelistPath, samplePath); err != nil {
		t.Fatalf("removeOrphanWhitelistPath failed: %v", err)
	}
	afterRestore := loadOrphanWhitelist(whitelistPath)
	if len(afterRestore) != 1 {
		t.Fatalf("expected 1 path remaining after restore, got %d", len(afterRestore))
	}
	if _, ok := afterRestore[normalizeWinPath(otherPath)]; !ok {
		t.Fatalf("expected %q to stay in whitelist after restoring %q", otherPath, samplePath)
	}

	if err := addStartupWhitelistID(whitelistPath, "Services|WinDefend"); err != nil {
		t.Fatalf("addStartupWhitelistID failed: %v", err)
	}
	if err := addStartupWhitelistID(whitelistPath, "services|windefend"); err != nil {
		t.Fatalf("duplicate addStartupWhitelistID failed: %v", err)
	}
	if err := addStartupWhitelistID(whitelistPath, "HKCU Run|OneDrive"); err != nil {
		t.Fatalf("second addStartupWhitelistID failed: %v", err)
	}
	if gotStartup := loadStartupWhitelistIDs(whitelistPath); len(gotStartup) != 2 {
		t.Fatalf("expected 2 whitelisted startup IDs, got %d (%v)", len(gotStartup), gotStartup)
	}
	if err := removeStartupWhitelistID(whitelistPath, "services|windefend"); err != nil {
		t.Fatalf("removeStartupWhitelistID failed: %v", err)
	}
	if gotStartup := loadStartupWhitelistIDs(whitelistPath); len(gotStartup) != 1 || gotStartup[0] != "HKCU Run|OneDrive" {
		t.Fatalf("unexpected startup whitelist after restore: %v", gotStartup)
	}
	if stillFolders := loadOrphanWhitelist(whitelistPath); len(stillFolders) != 1 {
		t.Fatalf("expected folder whitelist to stay intact after startup whitelist writes, got %v", stillFolders)
	}
}

func TestInspectOrphanedFolder(t *testing.T) {
	dir := t.TempDir()
	sub := filepath.Join(dir, "logs")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sub, "small.log"), []byte("hi"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "big.bin"), []byte("0123456789abcdef"), 0o600); err != nil {
		t.Fatal(err)
	}

	res, err := inspectOrphanedFolder(t.Context(), dir)
	if err != nil {
		t.Fatalf("inspectOrphanedFolder failed: %v", err)
	}
	if res.TotalFiles != 2 || res.TotalBytes != 18 || len(res.Files) != 2 {
		t.Fatalf("unexpected folder inspection summary: %+v", res)
	}
	if res.Files[0].Name != "big.bin" || res.Files[0].Extension != ".bin" || res.Files[1].RelativePath != "logs/small.log" {
		t.Fatalf("unexpected sorted file entries: %+v", res.Files)
	}
}

func TestListIgnoredOrphanedFoldersPrunesMissingEntries(t *testing.T) {
	tempRoot := t.TempDir()
	existingDir := filepath.Join(tempRoot, "ExistingApp")
	if err := os.MkdirAll(existingDir, 0o755); err != nil {
		t.Fatal(err)
	}
	missingDir := filepath.Join(tempRoot, "DeletedApp")
	whitelistPath := filepath.Join(tempRoot, "whitelist.json")

	if err := addOrphanWhitelistPath(whitelistPath, existingDir); err != nil {
		t.Fatal(err)
	}
	if err := addOrphanWhitelistPath(whitelistPath, missingDir); err != nil {
		t.Fatal(err)
	}
	if err := addStartupWhitelistID(whitelistPath, "HKCU Run|Sample"); err != nil {
		t.Fatal(err)
	}

	items, err := listIgnoredOrphanedFoldersFromFile(t.Context(), whitelistPath)
	if err != nil {
		t.Fatalf("listIgnoredOrphanedFoldersFromFile failed: %v", err)
	}
	if len(items) != 1 || normalizeWinPath(items[0].Path) != normalizeWinPath(existingDir) {
		t.Fatalf("expected only existing dir %q, got %+v", existingDir, items)
	}

	// Read-only listing must not silently mutate/prune whitelist.json.
	savedFolders := loadOrphanWhitelistPaths(whitelistPath)
	if len(savedFolders) != 2 {
		t.Fatalf("expected missing folder preserved in whitelist.json without silent pruning, got %v", savedFolders)
	}
	savedStartup := loadStartupWhitelistIDs(whitelistPath)
	if len(savedStartup) != 1 || savedStartup[0] != "HKCU Run|Sample" {
		t.Fatalf("expected startup whitelist preserved, got %v", savedStartup)
	}
}
