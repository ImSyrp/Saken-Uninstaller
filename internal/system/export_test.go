package system

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestGenerateAppsJSONRespectsSelectedColumnsAndOrder(t *testing.T) {
	now := time.Date(2026, 11, 26, 21, 30, 0, 0, time.UTC)
	apps := []InstalledApp{
		{
			Name:            "Zoom Workplace",
			Publisher:       "Zoom Video Communications",
			Version:         "6.2.0",
			InstallDate:     "20261110",
			InstallLocation: `C:\Users\Demo\AppData\Roaming\Zoom`,
			UninstallString: `"C:\Users\Demo\AppData\Roaming\Zoom\bin\Uninstall.exe" /S`,
			Website:         "https://zoom.us",
			Arch:            "64-bit",
			SizeBytes:       314572800,
		},
		{
			Name:            "7-Zip",
			Publisher:       "Igor Pavlov",
			Version:         "24.08",
			UninstallString: `msiexec.exe /X{23170F69-40C1-2702-2408-000001000000}`,
			SizeBytes:       5242880,
		},
	}

	raw, err := GenerateAppsJSON(apps, []string{"application", "type", "size"}, now)
	if err != nil {
		t.Fatalf("GenerateAppsJSON failed: %v", err)
	}

	var parsed struct {
		ExportedAt   string                   `json:"exportedAt"`
		TotalApps    int                      `json:"totalApps"`
		Applications []map[string]interface{} `json:"applications"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		t.Fatalf("unmarshal generated JSON: %v", err)
	}

	if parsed.TotalApps != 2 || len(parsed.Applications) != 2 {
		t.Fatalf("expected 2 exported apps, got total=%d len=%d", parsed.TotalApps, len(parsed.Applications))
	}
	if parsed.Applications[0]["application"] != "7-Zip" || parsed.Applications[0]["type"] != "MSI" {
		t.Fatalf("expected alphabetical sorting starting with 7-Zip MSI, got %+v", parsed.Applications[0])
	}
	if len(parsed.Applications[1]) != 3 {
		t.Fatalf("expected strictly 3 selected columns in exported object, got %+v", parsed.Applications[1])
	}
	if _, hasWebsite := parsed.Applications[1]["website"]; hasWebsite {
		t.Fatalf("unexpected unselected column website in JSON output")
	}
}

func TestGenerateAppsHTMLContainsSearchAndEscapesHTML(t *testing.T) {
	now := time.Date(2026, 11, 26, 21, 30, 0, 0, time.UTC)
	apps := []InstalledApp{
		{
			Name:            `App <script>alert(1)</script>`,
			Publisher:       "Test Org",
			InstallDate:     "20261126",
			InstallLocation: `C:\Tools\App`,
			Website:         "https://example.com/about",
			HelpLink:        "https://example.com/help",
			SizeBytes:       2 * 1024 * 1024 * 1024,
			Source:          "portable",
		},
	}

	doc := GenerateAppsHTML(apps, []string{"application", "size", "type", "installDate", "website"}, now)
	if !strings.HasPrefix(doc, "<!DOCTYPE html>") {
		t.Fatalf("expected HTML5 doctype")
	}
	if strings.Contains(doc, "<script>alert(1)</script>") {
		t.Fatalf("expected unescaped script tag to be escaped in HTML output")
	}
	if !strings.Contains(doc, "App &lt;script&gt;alert(1)&lt;/script&gt;") {
		t.Fatalf("expected escaped app name in HTML output")
	}
	if !strings.Contains(doc, `id="searchInput"`) || !strings.Contains(doc, `2.00 GB`) || !strings.Contains(doc, `2026-11-26`) {
		t.Fatalf("expected search bar, formatted size, and formatted date in HTML output")
	}
	if !strings.Contains(doc, `href="https://example.com/about"`) {
		t.Fatalf("expected safe anchor link in HTML output")
	}

	outPath := filepath.Join(t.TempDir(), "apps.html")
	res, err := ExportAppsToFile(outPath, AppExportRequest{
		Format:  "html",
		Columns: []string{"application"},
		Apps:    apps,
	})
	if err != nil {
		t.Fatalf("ExportAppsToFile failed: %v", err)
	}
	if res.AppCount != 1 || res.Format != "html" {
		t.Fatalf("unexpected ExportAppsToFile result: %+v", res)
	}
	if _, statErr := os.Stat(outPath); statErr != nil {
		t.Fatalf("expected exported HTML file on disk: %v", statErr)
	}
}
