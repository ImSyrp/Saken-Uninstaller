//go:build windows

package system

import (
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestClassifyNotificationOrigin(t *testing.T) {
	tests := []struct {
		origin string
		host   string
		want   string
	}{
		{"https://mail.google.com", "mail.google.com", "trusted"},
		{"https://discord.com", "discord.com", "trusted"},
		{"http://push-updates.example.com", "push-updates.example.com", "suspicious"},
		{"https://198.51.100.42", "198.51.100.42", "suspicious"},
		{"https://xn--gogle-1qa.com", "xn--gogle-1qa.com", "suspicious"},
		{"https://promo-alert.xyz", "promo-alert.xyz", "suspicious"},
		{"https://verify-human-captcha.com", "verify-human-captcha.com", "suspicious"},
		{"https://a1b2c3d49876.sub.cdn-edge.net", "a1b2c3d49876.sub.cdn-edge.net", "suspicious"},
		{"https://example.org", "example.org", "normal"},
	}

	for _, tc := range tests {
		gotLevel, gotReason := classifyNotificationOrigin(tc.origin, tc.host)
		if gotLevel != tc.want {
			t.Fatalf("classifyNotificationOrigin(%q, %q) = (%q, %q), want %q", tc.origin, tc.host, gotLevel, gotReason, tc.want)
		}
		if tc.want == "suspicious" && strings.TrimSpace(gotReason) == "" {
			t.Fatalf("expected non-empty suspicious reason for %q", tc.origin)
		}
	}
}

func TestBrowserNotificationsScanAndRevokeRemoveAndBlock(t *testing.T) {
	ctx := context.Background()
	tmpRoot := t.TempDir()

	chromeUserData := filepath.Join(tmpRoot, "ChromeUserData")
	chromeProfile := filepath.Join(chromeUserData, "Default")
	if err := os.MkdirAll(chromeProfile, 0o755); err != nil {
		t.Fatalf("mkdir chrome profile: %v", err)
	}

	prefPayload := map[string]any{
		"profile": map[string]any{
			"name": "Personal",
			"content_settings": map[string]any{
				"exceptions": map[string]any{
					"geolocation": map[string]any{
						"https://maps.google.com:443,*": map[string]any{"setting": 1},
					},
					"notifications": map[string]any{
						"https://mail.google.com:443,*":        map[string]any{"setting": 1, "last_modified": "13350000000000000"},
						"https://win-free-prize.xyz:443,*":     map[string]any{"setting": 1, "last_modified": "13350000000000000"},
						"https://blocked-already.example,*":    map[string]any{"setting": 2},
						"chrome://settings,*":                  map[string]any{"setting": 1},
					},
				},
			},
		},
		"custom_unrelated": "preserve-me",
	}
	rawPrefs, err := json.Marshal(prefPayload)
	if err != nil {
		t.Fatalf("marshal prefs: %v", err)
	}
	prefPath := filepath.Join(chromeProfile, "Preferences")
	if err := os.WriteFile(prefPath, rawPrefs, 0o600); err != nil {
		t.Fatalf("write Preferences: %v", err)
	}

	ffProfiles := filepath.Join(tmpRoot, "FirefoxProfiles")
	ffDefault := filepath.Join(ffProfiles, "abc123.default-release")
	if err := os.MkdirAll(ffDefault, 0o755); err != nil {
		t.Fatalf("mkdir firefox profile: %v", err)
	}
	ffDBPath := filepath.Join(ffDefault, "permissions.sqlite")
	setupTestFirefoxPermsDB(t, ffDBPath)

	catalog := []browserDef{
		{
			id:          "chrome",
			name:        "Google Chrome",
			engine:      engineChromium,
			exeName:     "chrome.exe",
			userDataDir: chromeUserData,
		},
		{
			id:          "firefox",
			name:        "Mozilla Firefox",
			engine:      engineGecko,
			exeName:     "firefox.exe",
			userDataDir: ffProfiles,
		},
	}

	sites, err := listBrowserNotificationsForCatalog(ctx, catalog, map[string]bool{})
	if err != nil {
		t.Fatalf("listBrowserNotificationsForCatalog failed: %v", err)
	}
	if len(sites) != 5 {
		t.Fatalf("expected 5 non-internal sites (3 chrome + 2 firefox), got %d: %+v", len(sites), sites)
	}

	byHost := make(map[string]BrowserNotificationSite, len(sites))
	for _, s := range sites {
		byHost[s.Host] = s
	}
	if byHost["win-free-prize.xyz"].RiskLevel != "suspicious" {
		t.Fatalf("expected win-free-prize.xyz to be suspicious, got %+v", byHost["win-free-prize.xyz"])
	}
	if byHost["mail.google.com"].RiskLevel != "trusted" || byHost["mail.google.com"].LastModified <= 0 {
		t.Fatalf("expected mail.google.com to be trusted with unix timestamp, got %+v", byHost["mail.google.com"])
	}
	if byHost["github.com"].Engine != "gecko" || byHost["github.com"].Permission != "allow" {
		t.Fatalf("unexpected firefox github entry: %+v", byHost["github.com"])
	}

	backupDir := filepath.Join(tmpRoot, "backups")

	// Mode "block": update chrome suspicious site and firefox spam site to permission=2 (block).
	blockRes, err := revokeBrowserNotificationsForCatalog(
		ctx,
		BrowserNotificationRevokeRequest{
			SiteIDs: []string{byHost["win-free-prize.xyz"].ID, byHost["push-captcha.top"].ID},
			Mode:    "block",
		},
		catalog,
		backupDir,
		nil,
	)
	if err != nil {
		t.Fatalf("block mode failed: %v", err)
	}
	if blockRes.RemovedCount != 2 || len(blockRes.RemovedItems) != 2 {
		t.Fatalf("expected 2 updated sites in block mode, got %+v", blockRes)
	}

	// Verify backup files were created.
	backupFiles, err := os.ReadDir(filepath.Join(backupDir, "browser-notifications"))
	if err != nil || len(backupFiles) < 2 {
		t.Fatalf("expected >= 2 backup files, got err=%v entries=%d", err, len(backupFiles))
	}

	// Mode "allow": switch a previously blocked entry (setting=2) back to allow (setting=1).
	allowRes, err := revokeBrowserNotificationsForCatalog(
		ctx,
		BrowserNotificationRevokeRequest{
			SiteIDs: []string{byHost["blocked-already.example"].ID},
			Mode:    "allow",
		},
		catalog,
		backupDir,
		nil,
	)
	if err != nil {
		t.Fatalf("allow mode failed: %v", err)
	}
	if allowRes.RemovedCount != 1 {
		t.Fatalf("expected 1 updated site in allow mode, got %+v", allowRes)
	}
	afterAllow, err := listBrowserNotificationsForCatalog(ctx, catalog, map[string]bool{})
	if err != nil {
		t.Fatalf("re-scan after allow failed: %v", err)
	}
	foundAllowed := false
	for _, s := range afterAllow {
		if s.Host == "blocked-already.example" {
			foundAllowed = s.Permission == "allow"
			break
		}
	}
	if !foundAllowed {
		t.Fatalf("expected blocked-already.example permission to become 'allow', got %+v", afterAllow)
	}

	// Mode "remove": delete chrome suspicious site & firefox spam site, leaving trusted/unrelated intact.
	removeRes, err := revokeBrowserNotificationsForCatalog(
		ctx,
		BrowserNotificationRevokeRequest{
			SiteIDs: []string{byHost["win-free-prize.xyz"].ID, byHost["push-captcha.top"].ID},
			Mode:    "remove",
		},
		catalog,
		backupDir,
		nil,
	)
	if err != nil {
		t.Fatalf("remove mode failed: %v", err)
	}
	if removeRes.RemovedCount != 2 {
		t.Fatalf("expected 2 removed sites, got %+v", removeRes)
	}

	after, err := listBrowserNotificationsForCatalog(ctx, catalog, map[string]bool{})
	if err != nil {
		t.Fatalf("re-scan failed: %v", err)
	}
	if len(after) != 3 {
		t.Fatalf("expected 3 remaining notification sites, got %d: %+v", len(after), after)
	}

	// Verify unrelated keys in Preferences and unrelated cookie row in Firefox survived.
	updatedRaw, err := os.ReadFile(prefPath)
	if err != nil {
		t.Fatalf("read updated Preferences: %v", err)
	}
	var updatedJSON map[string]any
	if err := json.Unmarshal(updatedRaw, &updatedJSON); err != nil {
		t.Fatalf("parse updated Preferences: %v", err)
	}
	if updatedJSON["custom_unrelated"] != "preserve-me" {
		t.Fatalf("unrelated top-level key lost: %v", updatedJSON)
	}

	db, err := sql.Open("sqlite", ffDBPath)
	if err != nil {
		t.Fatalf("reopen sqlite: %v", err)
	}
	defer db.Close()
	var cookieRows int
	if err := db.QueryRow("SELECT count(*) FROM moz_perms WHERE type = 'cookie'").Scan(&cookieRows); err != nil || cookieRows != 1 {
		t.Fatalf("expected cookie permission row preserved, count=%d err=%v", cookieRows, err)
	}
}

func setupTestFirefoxPermsDB(t *testing.T, dbPath string) {
	t.Helper()
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	defer db.Close()

	stmts := []string{
		`CREATE TABLE moz_perms (id INTEGER PRIMARY KEY, origin TEXT, type TEXT, permission INTEGER, modificationTime INTEGER);`,
		`INSERT INTO moz_perms (origin, type, permission, modificationTime) VALUES ('https://github.com', 'desktop-notification', 1, 1700000000000);`,
		`INSERT INTO moz_perms (origin, type, permission, modificationTime) VALUES ('https://push-captcha.top', 'desktop-notification', 1, 1700000001000);`,
		`INSERT INTO moz_perms (origin, type, permission, modificationTime) VALUES ('about:home', 'desktop-notification', 1, 1700000002000);`,
		`INSERT INTO moz_perms (origin, type, permission, modificationTime) VALUES ('https://example.org', 'cookie', 1, 1700000003000);`,
	}
	for _, stmt := range stmts {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatalf("exec %q: %v", stmt, err)
		}
	}
}
