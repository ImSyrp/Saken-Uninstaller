//go:build windows

package system

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSmartBrowserOrphanedDetection(t *testing.T) {
	tmp := t.TempDir()
	fakeChromeData := filepath.Join(tmp, "ChromeData")
	cacheDir := filepath.Join(fakeChromeData, "Default", "Cache")
	if err := os.MkdirAll(cacheDir, 0o755); err != nil {
		t.Fatalf("mkdir cache: %v", err)
	}
	if err := os.WriteFile(filepath.Join(fakeChromeData, "Default", "Cookies"), []byte("cookie-bytes"), 0o600); err != nil {
		t.Fatalf("write cookies: %v", err)
	}

	missingDir := filepath.Join(tmp, "NeverInstalledBrowser")
	specs := detectBrowserJunkSpecs([]browserDef{
		{
			id:          "fakechrome",
			name:        "Fake Chrome",
			engine:      engineChromium,
			userDataDir: fakeChromeData,
			installedFn: func() bool { return false },
		},
		{
			id:          "ghost",
			name:        "Ghost Browser",
			engine:      engineChromium,
			userDataDir: missingDir,
			installedFn: func() bool { return false },
		},
	})

	var hasCache, hasCookies, hasOrphaned bool
	for _, spec := range specs {
		if spec.browserName == "Ghost Browser" {
			t.Fatalf("unexpected spec for non-existent browser directory: %+v", spec)
		}
		if !spec.orphaned {
			t.Errorf("expected orphaned=true for uninstalled browser spec %s", spec.id)
		}
		switch spec.id {
		case "browser_fakechrome_cache":
			hasCache = true
		case "browser_fakechrome_cookies":
			hasCookies = true
		case "browser_fakechrome_orphaned":
			hasOrphaned = true
		}
	}

	if !hasCache || !hasCookies || !hasOrphaned {
		t.Fatalf("expected cache=%v cookies=%v orphaned=%v", hasCache, hasCookies, hasOrphaned)
	}
}

func TestWindowsToolsWhitelist(t *testing.T) {
	tools := getWindowsTools()
	if len(tools) == 0 {
		t.Fatal("expected non-empty Windows tools list")
	}
	if err := launchWindowsTool("not_a_real_tool_id"); err == nil {
		t.Fatal("expected error for unknown Windows tool ID")
	}
}

func TestScanJunkIncludesGroupsSmoke(t *testing.T) {
	provider := NewProvider()
	categories, err := provider.ScanJunk(context.Background())
	if err != nil {
		t.Fatalf("ScanJunk error: %v", err)
	}

	groups := make(map[string]bool)
	for _, cat := range categories {
		groups[cat.Group] = true
	}
	if !groups["system"] || !groups["windows"] {
		t.Fatalf("expected system and windows groups in ScanJunk, got %v", groups)
	}
}

func TestGetStartupItemsIncludesKindSmoke(t *testing.T) {
	provider := NewProvider()
	items, err := provider.GetStartupItems(context.Background())
	if err != nil {
		t.Fatalf("GetStartupItems error: %v", err)
	}
	for _, item := range items {
		if item.Kind != "registry" && item.Kind != "folder" && item.Kind != "service" {
			t.Fatalf("unexpected StartupItem kind %q for %s", item.Kind, item.Name)
		}
	}
}

func TestExpandWindowsEnvAndCoreServiceFilter(t *testing.T) {
	expanded := expandWindowsEnv(`%SystemRoot%\System32\alg.exe`)
	winDir := strings.ToLower(windowsRootDir())
	if !strings.HasPrefix(strings.ToLower(expanded), winDir+`\system32\`) {
		t.Fatalf("expected expanded System32 path, got %q", expanded)
	}
	if !isCoreWindowsServicePath(normalizeWinPath(expanded), winDir) {
		t.Fatalf("expected %q to be filtered as a core Windows service", expanded)
	}
}
