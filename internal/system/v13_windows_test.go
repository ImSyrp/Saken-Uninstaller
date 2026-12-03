//go:build windows

package system

import (
	"os"
	"strings"
	"testing"
)

func TestDefaultSettingsThemeIsSystem(t *testing.T) {
	defaults := DefaultSettings()
	if defaults.Theme != "system" {
		t.Fatalf("expected default theme 'system', got %q", defaults.Theme)
	}
}

func TestWindowsToolsIncludeNativeIconsSmoke(t *testing.T) {
	tools := getWindowsTools()
	iconCount := 0
	for _, tool := range tools {
		if strings.HasPrefix(tool.IconDataURI, "data:image/png;base64,") {
			iconCount++
		}
	}
	if iconCount == 0 {
		t.Fatal("expected native icons to be extracted for Windows Tools")
	}
}

func TestRunningProcessMetricsSmoke(t *testing.T) {
	byPath, byPID := runningProcessMetrics()
	if len(byPath) == 0 || len(byPID) == 0 {
		t.Fatal("expected running process metrics to be populated")
	}
	pid := uint32(os.Getpid())
	if mem := byPID[pid]; mem == 0 {
		t.Fatalf("expected non-zero WorkingSetSize for current test process PID %d", pid)
	}
}

func TestClassifyStartupSafety(t *testing.T) {
	cases := []struct {
		name      string
		cmd       string
		svcKey    string
		protected uint64
		want      string
	}{
		{"WinDefend", `"C:\ProgramData\Microsoft\Windows Defender\Platform\4.18\MsMpEng.exe"`, "WinDefend", 2, "protected"},
		{"CustomPPL", `"C:\Program Files\Security\agent.exe"`, "AgentSvc", 1, "protected"},
		{"NVIDIA LocalSystem Container", `"C:\Program Files\NVIDIA Corporation\NvContainer\nvcontainer.exe"`, "NvContainerLocalSystem", 0, "caution"},
		{"Energy Server Service queencreek", `"C:\Program Files\Intel\SUR\QUEENCREEK\x64\esrv_svc.exe"`, "ESRV_SVC_QUEENCREEK", 0, "caution"},
		{"Apache2.4", `"C:\xampp\apache\bin\httpd.exe" -k runservice`, "Apache2.4", 0, "safe"},
	}

	for _, tc := range cases {
		got, reason := classifyStartupSafety(tc.name, tc.cmd, tc.svcKey, tc.protected)
		if got != tc.want || reason == "" {
			t.Errorf("%s: got (%q, %q), want %q", tc.name, got, reason, tc.want)
		}
	}
}
