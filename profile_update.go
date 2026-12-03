package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"saken/internal/system"
	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

const (
	profileSchemaVersion    = 1
	maxPortableProfileBytes = 2 << 20
	latestReleaseAPIURL     = "https://api.github.com/repos/ImSyrp/Saken-Uninstaller/releases/latest"
	releasesPageURL         = "https://github.com/ImSyrp/Saken-Uninstaller/releases"
)

// PortableProfile bundles Saken settings and user whitelists into one portable JSON file.
type PortableProfile struct {
	SchemaVersion         int                `json:"schemaVersion"`
	ExportedAt            string             `json:"exportedAt"`
	AppVersion            string             `json:"appVersion"`
	Settings              system.AppSettings `json:"settings"`
	IgnoredFolders        []string           `json:"ignoredFolders"`
	WhitelistedStartupIDs []string           `json:"whitelistedStartupIds"`
}

func defaultWhitelistPath() string {
	return filepath.Join(resolvePortableDataDir(), "whitelist.json")
}

func uniqueTrimmedStrings(items []string) []string {
	out := make([]string, 0, len(items))
	seen := make(map[string]struct{}, len(items))
	for _, raw := range items {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			continue
		}
		key := strings.ToLower(trimmed)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, trimmed)
	}
	return out
}

func buildPortableProfile(cfg system.AppSettings, whitelistPath string) PortableProfile {
	ignoredFolders, startupIDs := system.ReadWhitelistSnapshot(whitelistPath)
	return PortableProfile{
		SchemaVersion:         profileSchemaVersion,
		ExportedAt:            time.Now().UTC().Format(time.RFC3339),
		AppVersion:            appVersion,
		Settings:              normalizeSettings(cfg),
		IgnoredFolders:        uniqueTrimmedStrings(ignoredFolders),
		WhitelistedStartupIDs: uniqueTrimmedStrings(startupIDs),
	}
}

func readBoundedFile(path string, maxBytes int64) ([]byte, error) {
	info, lerr := os.Lstat(path)
	if lerr != nil {
		return nil, lerr
	}
	if info.Mode()&os.ModeSymlink != 0 || info.IsDir() || !info.Mode().IsRegular() {
		return nil, fmt.Errorf("refusing non-regular or symlinked file: %s", path)
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	raw, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(raw)) > maxBytes {
		return nil, fmt.Errorf("file exceeds maximum allowed size (%d bytes)", maxBytes)
	}
	return raw, nil
}

func applyPortableProfileJSON(raw []byte, whitelistPath string) (system.AppSettings, int, int, error) {
	cfg, ignored, startup, _, err := applyPortableProfileJSONWithReport(raw, whitelistPath)
	return cfg, ignored, startup, err
}

func applyPortableProfileJSONWithReport(raw []byte, whitelistPath string) (system.AppSettings, int, int, []string, error) {
	var rawMap map[string]json.RawMessage
	if err := json.Unmarshal(raw, &rawMap); err != nil {
		return system.AppSettings{}, 0, 0, nil, fmt.Errorf("invalid profile JSON: %w", err)
	}
	if _, hasVer := rawMap["schemaVersion"]; !hasVer {
		return system.AppSettings{}, 0, 0, nil, errors.New("missing required schemaVersion in profile JSON")
	}
	rawSettings, hasSettings := rawMap["settings"]
	if !hasSettings || !bytes.HasPrefix(bytes.TrimSpace(rawSettings), []byte("{")) {
		return system.AppSettings{}, 0, 0, nil, errors.New("missing or invalid settings object in profile JSON")
	}

	defaults := system.DefaultSettings()
	parsed := PortableProfile{
		Settings: defaults,
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return system.AppSettings{}, 0, 0, nil, fmt.Errorf("invalid profile JSON: %w", err)
	}
	if parsed.SchemaVersion != profileSchemaVersion {
		return system.AppSettings{}, 0, 0, nil, fmt.Errorf("unsupported profile version: %d", parsed.SchemaVersion)
	}

	var settingsMap map[string]json.RawMessage
	if err := json.Unmarshal(rawSettings, &settingsMap); err == nil {
		if _, hasHours := settingsMap["junkIgnoreRecentHours"]; !hasHours {
			if _, hasLegacyBool := settingsMap["junkIgnoreRecent24h"]; hasLegacyBool {
				if parsed.Settings.JunkIgnoreRecent24h {
					parsed.Settings.JunkIgnoreRecentHours = 24
				} else {
					parsed.Settings.JunkIgnoreRecentHours = 0
				}
			}
		}
	}

	// Never arm executable hooks, custom tools, or auto-elevation silently from an imported file.
	var stripped []string
	if parsed.Settings.AlwaysRunAsAdmin {
		parsed.Settings.AlwaysRunAsAdmin = false
		stripped = append(stripped, "alwaysRunAsAdmin")
	}
	if strings.TrimSpace(parsed.Settings.PreUninstallHook) != "" {
		parsed.Settings.PreUninstallHook = ""
		stripped = append(stripped, "preUninstallHook")
	}
	if strings.TrimSpace(parsed.Settings.PostUninstallHook) != "" {
		parsed.Settings.PostUninstallHook = ""
		stripped = append(stripped, "postUninstallHook")
	}
	if len(parsed.Settings.CustomTools) > 0 {
		parsed.Settings.CustomTools = []system.CustomWindowsTool{}
		stripped = append(stripped, "customTools")
	}

	mergedKeys := make([]string, 0, len(defaults.ExcludedRegistryKeys)+len(parsed.Settings.ExcludedRegistryKeys))
	seenKeys := make(map[string]struct{}, len(defaults.ExcludedRegistryKeys)+len(parsed.Settings.ExcludedRegistryKeys))
	for _, k := range append(append([]string(nil), defaults.ExcludedRegistryKeys...), parsed.Settings.ExcludedRegistryKeys...) {
		trimmed := strings.TrimSpace(k)
		if trimmed == "" {
			continue
		}
		low := strings.ToLower(trimmed)
		if _, dup := seenKeys[low]; dup {
			continue
		}
		seenKeys[low] = struct{}{}
		mergedKeys = append(mergedKeys, trimmed)
	}
	parsed.Settings.ExcludedRegistryKeys = mergedKeys

	normalized := normalizeSettings(parsed.Settings)
	ignored := uniqueTrimmedStrings(parsed.IgnoredFolders)
	startup := uniqueTrimmedStrings(parsed.WhitelistedStartupIDs)

	if err := system.WriteWhitelistSnapshot(whitelistPath, ignored, startup); err != nil {
		return system.AppSettings{}, 0, 0, nil, err
	}
	return normalized, len(ignored), len(startup), stripped, nil
}

// ExportPortableProfile prompts for a destination JSON file and saves settings + whitelists.
func (a *App) ExportPortableProfile() (system.ProfileExportResult, error) {
	dateStamp := time.Now().Format("20060102")
	savePath, err := wailsruntime.SaveFileDialog(a.contextOrBackground(), wailsruntime.SaveDialogOptions{
		Title:           a.localizedText("Export Saken Uninstaller Profile", "Exportar Perfil de Saken Uninstaller"),
		DefaultFilename: fmt.Sprintf("saken-profile-%s.json", dateStamp),
		Filters:         []wailsruntime.FileFilter{{DisplayName: a.localizedText("Saken Uninstaller Profile (*.json)", "Perfil de Saken Uninstaller (*.json)"), Pattern: "*.json"}},
	})
	if err != nil {
		return system.ProfileExportResult{}, err
	}
	if strings.TrimSpace(savePath) == "" {
		return system.ProfileExportResult{Cancelled: true}, nil
	}

	a.settingsMu.Lock()
	cfg := a.settings
	a.settingsMu.Unlock()

	profile := buildPortableProfile(cfg, defaultWhitelistPath())
	raw, err := json.MarshalIndent(profile, "", "  ")
	if err != nil {
		return system.ProfileExportResult{}, err
	}
	if err := system.WriteFileAtomic(savePath, raw, 0o600); err != nil {
		return system.ProfileExportResult{}, err
	}

	return system.ProfileExportResult{
		FilePath:           savePath,
		IgnoredFolders:     len(profile.IgnoredFolders),
		StartupWhitelisted: len(profile.WhitelistedStartupIDs),
	}, nil
}

// ImportPortableProfile restores settings and whitelists from a saved portable JSON profile.
func (a *App) ImportPortableProfile() (system.ProfileImportResult, error) {
	openPath, err := wailsruntime.OpenFileDialog(a.contextOrBackground(), wailsruntime.OpenDialogOptions{
		Title:   a.localizedText("Import Saken Uninstaller Profile", "Importar Perfil de Saken Uninstaller"),
		Filters: []wailsruntime.FileFilter{{DisplayName: a.localizedText("Saken Uninstaller Profile (*.json)", "Perfil de Saken Uninstaller (*.json)"), Pattern: "*.json"}},
	})
	if err != nil {
		return system.ProfileImportResult{}, err
	}
	if strings.TrimSpace(openPath) == "" {
		return system.ProfileImportResult{Cancelled: true}, nil
	}

	raw, err := readBoundedFile(openPath, maxPortableProfileBytes)
	if err != nil {
		return system.ProfileImportResult{}, err
	}

	cfg, ignoredCount, startupCount, stripped, err := applyPortableProfileJSONWithReport(raw, defaultWhitelistPath())
	if err != nil {
		return system.ProfileImportResult{}, err
	}
	if err := a.SaveSettings(cfg); err != nil {
		return system.ProfileImportResult{}, err
	}

	return system.ProfileImportResult{
		FilePath:                openPath,
		Settings:                a.GetSettings(),
		IgnoredFolders:          ignoredCount,
		StartupWhitelisted:      startupCount,
		StrippedSensitiveFields: stripped,
	}, nil
}

func parseSemverParts(raw string) ([3]int, bool) {
	clean := strings.TrimSpace(raw)
	clean = strings.TrimPrefix(strings.TrimPrefix(clean, "v"), "V")
	if idx := strings.IndexAny(clean, "-+"); idx >= 0 {
		clean = clean[:idx]
	}
	parts := strings.Split(clean, ".")
	if len(parts) < 2 || len(parts) > 3 {
		return [3]int{}, false
	}
	var out [3]int
	for i, p := range parts {
		n, err := strconv.Atoi(strings.TrimSpace(p))
		if err != nil || n < 0 {
			return [3]int{}, false
		}
		out[i] = n
	}
	return out, true
}

func compareSemver(current, latest string) bool {
	cur, okCur := parseSemverParts(current)
	lat, okLat := parseSemverParts(latest)
	if !okCur || !okLat {
		return false
	}
	for i := 0; i < 3; i++ {
		if lat[i] > cur[i] {
			return true
		}
		if lat[i] < cur[i] {
			return false
		}
	}
	return false
}

func sanitizeReleaseURL(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return releasesPageURL
	}
	u, err := url.Parse(trimmed)
	if err != nil || !strings.EqualFold(u.Scheme, "https") || !strings.EqualFold(u.Host, "github.com") || u.User != nil {
		return releasesPageURL
	}
	if !strings.HasPrefix(strings.ToLower(u.Path), "/imsyrp/saken-uninstaller/releases") {
		return releasesPageURL
	}
	return u.String()
}

// CheckSakenUpdate checks GitHub Releases on demand (no background polling).
func (a *App) CheckSakenUpdate() (system.AppUpdateCheckInfo, error) {
	info := system.AppUpdateCheckInfo{
		CurrentVersion: appVersion,
		LatestVersion:  appVersion,
		ReleaseURL:     releasesPageURL,
	}

	client := &http.Client{
		Timeout: 8 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return errors.New("stopped after 5 redirects")
			}
			if !strings.EqualFold(req.URL.Scheme, "https") {
				return errors.New("disallowed non-https redirect")
			}
			if !strings.EqualFold(req.URL.Host, "api.github.com") && !strings.EqualFold(req.URL.Host, "github.com") {
				return fmt.Errorf("disallowed redirect host: %s", req.URL.Host)
			}
			return nil
		},
	}
	req, err := http.NewRequestWithContext(a.contextOrBackground(), http.MethodGet, latestReleaseAPIURL, nil)
	if err != nil {
		return info, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "SakenUninstaller/"+appVersion)

	resp, err := client.Do(req)
	if err != nil {
		return info, err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		return info, nil
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return info, errors.New("GitHub Releases API returned HTTP " + strconv.Itoa(resp.StatusCode))
	}

	var release struct {
		TagName     string `json:"tag_name"`
		HTMLURL     string `json:"html_url"`
		PublishedAt string `json:"published_at"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&release); err != nil {
		return info, err
	}

	latest := strings.TrimPrefix(strings.TrimPrefix(strings.TrimSpace(release.TagName), "v"), "V")
	if latest != "" {
		info.LatestVersion = latest
		info.UpdateAvailable = compareSemver(appVersion, latest)
	}
	info.ReleaseURL = sanitizeReleaseURL(release.HTMLURL)
	info.PublishedAt = release.PublishedAt
	return info, nil
}
