//go:build windows

package system

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestBrowserExtensionsChromiumScanAndRemove(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()
	userData := filepath.Join(tmp, "User Data")
	profileDir := filepath.Join(userData, "Default")

	extA := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	extPolicy := "pppppppppppppppppppppppppppppppp"

	// Create localized Chromium extension with 128px PNG icon & high-risk permissions.
	verA := filepath.Join(profileDir, "Extensions", extA, "1.2.3_0")
	if err := os.MkdirAll(filepath.Join(verA, "_locales", "en"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(verA, "icons"), 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(verA, "icons", "icon128.png"), []byte("\x89PNG\r\n\x1a\ntest"), 0o600)
	_ = os.WriteFile(filepath.Join(verA, "_locales", "en", "messages.json"), []byte(`{"appName":{"message":"Sample Helper"},"appDesc":{"message":"Test helper ext"}}`), 0o600)
	_ = os.WriteFile(filepath.Join(verA, "manifest.json"), []byte(`{
		"manifest_version": 3,
		"name": "__MSG_appName__",
		"description": "__MSG_appDesc__",
		"version": "1.2.3",
		"default_locale": "en",
		"icons": {"128": "icons/icon128.png"},
		"permissions": ["storage", "tabs"],
		"host_permissions": ["<all_urls>"]
	}`), 0o600)
	// Also create Local Extension Settings dir to verify cleanup.
	localSettingsA := filepath.Join(profileDir, "Local Extension Settings", extA)
	_ = os.MkdirAll(localSettingsA, 0o755)
	_ = os.WriteFile(filepath.Join(localSettingsA, "000001.ldb"), []byte("payload-bytes"), 0o600)

	// Create policy-managed extension that must NOT be removable.
	verPolicy := filepath.Join(profileDir, "Extensions", extPolicy, "2.0.0")
	_ = os.MkdirAll(verPolicy, 0o755)
	_ = os.WriteFile(filepath.Join(verPolicy, "manifest.json"), []byte(`{"name":"Corp Policy","version":"2.0.0"}`), 0o600)

	// Preferences containing both extensions plus an unrelated browser setting that must survive pruning.
	prefs := map[string]any{
		"homepage": "https://example.com",
		"extensions": map[string]any{
			"settings": map[string]any{
				extA:      map[string]any{"state": 1, "location": 1},
				extPolicy: map[string]any{"state": 1, "location": 8},
			},
		},
	}
	prefsRaw, _ := json.Marshal(prefs)
	_ = os.WriteFile(filepath.Join(profileDir, "Preferences"), prefsRaw, 0o600)

	catalog := []browserDef{{
		id:          "testchrome",
		name:        "Test Chrome",
		engine:      engineChromium,
		exeName:     "chrome.exe",
		userDataDir: userData,
	}}

	exts, err := listBrowserExtensionsForCatalog(ctx, catalog, nil)
	if err != nil {
		t.Fatalf("listBrowserExtensionsForCatalog failed: %v", err)
	}
	if len(exts) != 2 {
		t.Fatalf("expected 2 extensions, got %d (%+v)", len(exts), exts)
	}

	var foundA, foundPolicy *BrowserExtension
	for i := range exts {
		if exts[i].ExtensionID == extA {
			foundA = &exts[i]
		} else if exts[i].ExtensionID == extPolicy {
			foundPolicy = &exts[i]
		}
	}
	if foundA == nil || foundPolicy == nil {
		t.Fatalf("missing expected extensions: %+v", exts)
	}
	if foundA.Name != "Sample Helper" || foundA.Description != "Test helper ext" {
		t.Fatalf("unexpected localization resolution: %+v", *foundA)
	}
	if !foundA.HighPrivilege || !foundA.Removable || foundA.IconDataURI == "" || foundA.SizeBytes == 0 {
		t.Fatalf("expected highPrivilege, removable, icon, and non-zero size for extA: %+v", *foundA)
	}
	if foundPolicy.Source != "policy" || foundPolicy.Removable {
		t.Fatalf("expected policy extension to be non-removable: %+v", *foundPolicy)
	}

	// Attempt removing BOTH; policy one must be skipped while extA is removed cleanly.
	settings := DefaultSettings()
	settings.JunkDeleteToBin = false
	res, err := removeBrowserExtensionsForCatalog(ctx, BrowserExtensionRemoveRequest{
		ExtensionIDs: []string{foundA.ID, foundPolicy.ID},
	}, catalog, settings, nil)
	if err != nil {
		t.Fatalf("removeBrowserExtensionsForCatalog failed: %v", err)
	}
	if res.RemovedCount == 0 || res.SkippedCount != 1 {
		t.Fatalf("unexpected clean result: %+v", res)
	}
	if dirExists(foundA.InstallPath) || dirExists(localSettingsA) {
		t.Fatalf("expected extA files to be deleted")
	}
	if !dirExists(foundPolicy.InstallPath) {
		t.Fatalf("policy extension should remain intact")
	}

	// Verify Preferences preserved homepage & policy key while dropping extA.
	updatedRaw, err := os.ReadFile(filepath.Join(profileDir, "Preferences"))
	if err != nil {
		t.Fatal(err)
	}
	var updated map[string]any
	if err := json.Unmarshal(updatedRaw, &updated); err != nil {
		t.Fatal(err)
	}
	if updated["homepage"] != "https://example.com" {
		t.Fatalf("expected homepage preserved, got %v", updated["homepage"])
	}
	extSettings := updated["extensions"].(map[string]any)["settings"].(map[string]any)
	if _, stillHasA := extSettings[extA]; stillHasA {
		t.Fatalf("expected extA pruned from Preferences")
	}
	if _, stillHasPolicy := extSettings[extPolicy]; !stillHasPolicy {
		t.Fatalf("expected extPolicy retained in Preferences")
	}
}

func TestBrowserExtensionsGeckoScanAndRemove(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()
	profilesRoot := filepath.Join(tmp, "Profiles")
	prof := filepath.Join(profilesRoot, "abc.default-release")
	extDir := filepath.Join(prof, "extensions")
	_ = os.MkdirAll(extDir, 0o755)

	xpiPath := filepath.Join(extDir, "uBlock0@raymondhill.net.xpi")
	_ = os.WriteFile(xpiPath, []byte("mock-xpi-archive"), 0o600)

	extJSON := map[string]any{
		"schemaVersion": 35,
		"addons": []map[string]any{
			{
				"id":       "uBlock0@raymondhill.net",
				"type":     "extension",
				"version":  "1.60.0",
				"active":   true,
				"location": "app-profile",
				"path":     xpiPath,
				"defaultLocale": map[string]any{
					"name":        "uBlock Origin",
					"description": "Efficient blocker",
				},
				"userPermissions": map[string]any{
					"permissions": []string{"webRequestBlocking"},
					"origins":     []string{"<all_urls>"},
				},
			},
			{
				"id":       "builtin@mozilla.org",
				"type":     "extension",
				"location": "app-builtin",
				"active":   true,
			},
		},
	}
	raw, _ := json.Marshal(extJSON)
	_ = os.WriteFile(filepath.Join(prof, "extensions.json"), raw, 0o600)

	catalog := []browserDef{{
		id:          "testfirefox",
		name:        "Test Firefox",
		engine:      engineGecko,
		exeName:     "firefox.exe",
		userDataDir: profilesRoot,
	}}

	exts, err := listBrowserExtensionsForCatalog(ctx, catalog, nil)
	if err != nil {
		t.Fatalf("listBrowserExtensionsForCatalog gecko failed: %v", err)
	}
	if len(exts) != 1 || exts[0].Name != "uBlock Origin" || !exts[0].HighPrivilege || !exts[0].Removable {
		t.Fatalf("unexpected gecko scan result: %+v", exts)
	}

	settings := DefaultSettings()
	settings.JunkDeleteToBin = false
	res, err := removeBrowserExtensionsForCatalog(ctx, BrowserExtensionRemoveRequest{
		ExtensionIDs: []string{exts[0].ID},
	}, catalog, settings, nil)
	if err != nil || res.RemovedCount != 1 {
		t.Fatalf("gecko removal failed: res=%+v err=%v", res, err)
	}
	if fileExists(xpiPath) {
		t.Fatalf("expected xpi file removed")
	}
	afterRaw, _ := os.ReadFile(filepath.Join(prof, "extensions.json"))
	if strings.Contains(string(afterRaw), "uBlock0@raymondhill.net") || !strings.Contains(string(afterRaw), "builtin@mozilla.org") {
		t.Fatalf("unexpected extensions.json after removal: %s", string(afterRaw))
	}
}

func TestBrowserExtensionsCacheAndLiveHostSpeed(t *testing.T) {
	ctx := context.Background()
	p := NewProvider().(*windowsProvider)

	coldStart := time.Now()
	exts, err := p.GetBrowserExtensions(ctx)
	coldMs := float64(time.Since(coldStart).Microseconds()) / 1000.0
	if err != nil {
		t.Fatalf("GetBrowserExtensions cold failed: %v", err)
	}

	warmStart := time.Now()
	extsWarm, err := p.GetBrowserExtensions(ctx)
	warmMs := float64(time.Since(warmStart).Microseconds()) / 1000.0
	if err != nil {
		t.Fatalf("GetBrowserExtensions warm failed: %v", err)
	}
	if len(exts) != len(extsWarm) {
		t.Fatalf("warm count mismatch: cold=%d warm=%d", len(exts), len(extsWarm))
	}
	t.Logf("Live GetBrowserExtensions: %d extensions | cold=%.2f ms | warm=%.2f ms", len(exts), coldMs, warmMs)

	p.InvalidateCache("browserExtensions")
	if _, ok := p.cache.browserExts.entry.get(); ok {
		t.Fatalf("expected browserExts cache invalidated")
	}
}
