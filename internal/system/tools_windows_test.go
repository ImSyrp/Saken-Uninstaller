//go:build windows

package system

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestExpandedBuiltinWindowsToolsAndCache(t *testing.T) {
	first := getWindowsTools()
	if len(first) < 16 {
		t.Fatalf("expected at least 16 built-in Windows tools, got %d", len(first))
	}

	required := map[string]bool{
		"reliability": false,
		"taskschd":    false,
		"firewall":    false,
		"sysprops":    false,
	}
	for _, tool := range first {
		if _, wanted := required[tool.ID]; wanted {
			required[tool.ID] = true
		}
		if tool.IsCustom {
			t.Errorf("built-in tool %q should not be marked IsCustom", tool.ID)
		}
	}
	for id, seen := range required {
		if !seen {
			t.Errorf("missing expected built-in tool %q", id)
		}
	}

	// Mutating returned slice must not mutate cached built-in slice.
	first[0].Name = "mutated"
	second := getWindowsTools()
	if second[0].Name == "mutated" {
		t.Fatal("getWindowsTools returned shared backing slice instead of a copy")
	}
}

func TestValidateCustomWindowsTool(t *testing.T) {
	tmp := t.TempDir()
	fakeExe := filepath.Join(tmp, "procexp64.exe")
	fakeMsc := filepath.Join(tmp, "custom.msc")
	fakeCpl := filepath.Join(tmp, "custom.cpl")
	fakeLnk := filepath.Join(tmp, "custom.lnk")
	fakeTxt := filepath.Join(tmp, "notes.txt")
	for _, p := range []string{fakeExe, fakeMsc, fakeCpl, fakeLnk, fakeTxt} {
		if err := os.WriteFile(p, []byte("stub"), 0o600); err != nil {
			t.Fatalf("write %s: %v", p, err)
		}
	}

	validCases := []CustomWindowsTool{
		{Name: "Process Explorer", Command: `"` + fakeExe + `"`, Args: `/t /e`, Description: "Sysinternals"},
		{Name: "Console", Command: fakeMsc},
		{Name: "Control Applet", Command: fakeCpl},
		{Name: "Shortcut", Command: fakeLnk},
		{Name: "Storage Sense", Command: "ms-settings:storagesense"},
	}
	for _, tc := range validCases {
		got, err := ValidateCustomWindowsTool(tc)
		if err != nil {
			t.Fatalf("ValidateCustomWindowsTool(%+v) unexpected error: %v", tc, err)
		}
		if got.ID == "" || got.Name != tc.Name {
			t.Fatalf("unexpected normalized tool: %+v", got)
		}
		resolved := ResolveCustomWindowsTool(got)
		if !resolved.IsCustom || resolved.Category != "Custom" {
			t.Fatalf("ResolveCustomWindowsTool(%+v) invalid metadata: %+v", got, resolved)
		}
	}

	invalidCases := []CustomWindowsTool{
		{Name: "", Command: fakeExe},
		{Name: "Missing", Command: filepath.Join(tmp, "does-not-exist.exe")},
		{Name: "URL", Command: "https://example.com/tool.exe"},
		{Name: "Text", Command: fakeTxt},
		{Name: "ShellCmd", Command: fakeExe, Args: `/c calc & notepad`},
		{Name: "PipeCmd", Command: fakeExe + `|cmd`},
		{Name: "BadURIArgs", Command: "ms-settings:windowsupdate", Args: "/extra"},
	}
	for _, tc := range invalidCases {
		if _, err := ValidateCustomWindowsTool(tc); err == nil {
			t.Errorf("ValidateCustomWindowsTool(%+v) expected error, got nil", tc)
		}
	}
}

func TestSplitToolCommandArgsAndNormalize(t *testing.T) {
	gotArgs := SplitToolCommandArgs(`--flag "C:\Program Files\My App\cfg.json" /quiet`)
	wantArgs := []string{"--flag", `C:\Program Files\My App\cfg.json`, "/quiet"}
	if !reflect.DeepEqual(gotArgs, wantArgs) {
		t.Fatalf("SplitToolCommandArgs = %#v, want %#v", gotArgs, wantArgs)
	}

	raw := []CustomWindowsTool{
		{ID: "custom-1", Name: "One", Command: `C:\Tools\one.exe`},
		{ID: "custom-1", Name: "Duplicate", Command: `C:\Tools\dup.exe`},
		{ID: "invalid-id", Name: "BadPrefix", Command: `C:\Tools\bad.exe`},
		{ID: "custom-2", Name: "ShellInjected", Command: `C:\Tools\a.exe & calc`},
		{ID: "custom-3", Name: "ValidSettings", Command: "ms-settings:appsfeatures"},
	}
	norm := NormalizeCustomWindowsTools(raw)
	if len(norm) != 2 || norm[0].ID != "custom-1" || norm[1].ID != "custom-3" {
		t.Fatalf("NormalizeCustomWindowsTools = %+v", norm)
	}
}
