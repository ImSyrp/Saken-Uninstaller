//go:build windows

package system

import (
	"context"
	"testing"
)

func TestCleanUWPDisplayName(t *testing.T) {
	cases := map[string]string{
		"Microsoft.WindowsCalculator": "Windows Calculator",
		"Clipchamp.Clipchamp":         "Clipchamp",
		"Microsoft.XboxGamingOverlay": "XboxGamingOverlay",
		"Microsoft.Windows.Photos":    "Photos",
	}
	for input, want := range cases {
		if got := cleanUWPDisplayName(input); got != want {
			t.Errorf("cleanUWPDisplayName(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestClassifyWindowsAppSafety(t *testing.T) {
	if s, _ := classifyWindowsAppSafety("Microsoft.WindowsStore"); s != "protected" {
		t.Fatalf("expected protected for WindowsStore, got %q", s)
	}
	if s, _ := classifyWindowsAppSafety("Microsoft.WindowsTerminal"); s != "caution" {
		t.Fatalf("expected caution for WindowsTerminal, got %q", s)
	}
	if s, _ := classifyWindowsAppSafety("Microsoft.BingNews"); s != "safe" {
		t.Fatalf("expected safe for BingNews, got %q", s)
	}
}

func TestGetWindowsAppsSmoke(t *testing.T) {
	provider := NewProvider()
	apps, err := provider.GetWindowsApps(context.Background())
	if err != nil {
		t.Fatalf("GetWindowsApps returned error: %v", err)
	}
	if apps == nil {
		t.Fatal("expected non-nil WindowsApps slice")
	}
}

func TestHiddenCmdSetsNoWindowFlags(t *testing.T) {
	cmd := hiddenCmd(context.Background(), "cmd.exe", "/c", "echo", "ok")
	if cmd.SysProcAttr == nil {
		t.Fatal("expected SysProcAttr to be configured")
	}
	if !cmd.SysProcAttr.HideWindow {
		t.Fatal("expected HideWindow=true")
	}
	if cmd.SysProcAttr.CreationFlags&createNoWindow == 0 {
		t.Fatalf("expected CREATE_NO_WINDOW flag, got 0x%x", cmd.SysProcAttr.CreationFlags)
	}
}
