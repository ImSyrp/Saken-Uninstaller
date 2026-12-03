//go:build windows

package system

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseDisplayIconSpec(t *testing.T) {
	p, idx := parseDisplayIconSpec(`"C:\Program Files\App\app.exe",-101`)
	if p != `C:\Program Files\App\app.exe` || idx != -101 {
		t.Fatalf("quoted spec got (%q, %d)", p, idx)
	}

	p, idx = parseDisplayIconSpec(`C:\App\icon.ico,0`)
	if p != `C:\App\icon.ico` || idx != 0 {
		t.Fatalf("unquoted spec got (%q, %d)", p, idx)
	}

	p, idx = parseDisplayIconSpec(`C:\App\plain.exe`)
	if p != `C:\App\plain.exe` || idx != 0 {
		t.Fatalf("plain spec got (%q, %d)", p, idx)
	}
}

func TestExtractIconDataURISmoke(t *testing.T) {
	explorer := filepath.Join(windowsRootDir(), "explorer.exe")
	uri := extractIconDataURI(explorer, 0)
	if !strings.HasPrefix(uri, "data:image/png;base64,") {
		t.Fatalf("expected PNG data URI for explorer.exe, got %q", uri)
	}
}

func TestGetInstalledAppsPopulatesIconsSmoke(t *testing.T) {
	provider := NewProvider()
	apps, err := provider.GetInstalledApps(context.Background())
	if err != nil {
		t.Fatalf("GetInstalledApps returned error: %v", err)
	}
	if len(apps) == 0 {
		t.Skip("no installed apps found on host")
	}

	iconCount := 0
	for _, app := range apps {
		if app.IconDataURI != "" {
			iconCount++
		}
	}
	if iconCount == 0 {
		t.Fatal("expected at least one application icon to be extracted")
	}
}
