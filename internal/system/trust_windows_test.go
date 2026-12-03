//go:build windows

package system

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestVerifyFileSignatureUnsignedAndMissing(t *testing.T) {
	if got := VerifyFileSignature(""); got.Status != "" || got.Verified {
		t.Fatalf("expected empty FileSignatureInfo for blank path, got %+v", got)
	}
	if got := VerifyFileSignature(filepath.Join(t.TempDir(), "does-not-exist.exe")); got.Status != "" || got.Verified {
		t.Fatalf("expected empty FileSignatureInfo for missing path, got %+v", got)
	}

	tmpDir := t.TempDir()
	dummyExe := filepath.Join(tmpDir, "unsigned-dummy.exe")
	if err := os.WriteFile(dummyExe, []byte("MZ-dummy-unsigned-binary"), 0o600); err != nil {
		t.Fatalf("write dummy exe: %v", err)
	}

	first := VerifyFileSignature(dummyExe)
	if first.Status != "unsigned" || first.Verified {
		t.Fatalf("expected unsigned dummy binary, got %+v", first)
	}

	start := time.Now()
	second := VerifyFileSignature(dummyExe)
	if second != first {
		t.Fatalf("cached result mismatch: got %+v, want %+v", second, first)
	}
	if time.Since(start) > 25*time.Millisecond {
		t.Fatalf("expected cached signature lookup to be near-instant, took %v", time.Since(start))
	}
}

func TestVerifyFileSignatureSystemBinarySmoke(t *testing.T) {
	sysRoot := os.Getenv("SystemRoot")
	if sysRoot == "" {
		sysRoot = `C:\Windows`
	}
	candidates := []string{
		filepath.Join(sysRoot, "explorer.exe"),
		filepath.Join(sysRoot, "System32", "notepad.exe"),
		filepath.Join(sysRoot, "System32", "WindowsPowerShell", "v1.0", "powershell.exe"),
	}

	var tested bool
	for _, p := range candidates {
		if _, err := os.Stat(p); err != nil {
			continue
		}
		tested = true
		start := time.Now()
		res := VerifyFileSignature(p)
		elapsed := time.Since(start)
		if res.Status == "" {
			t.Fatalf("expected non-empty Status for %s", p)
		}
		if res.Status == "signed" && !res.Verified {
			t.Fatalf("signed status must set Verified=true for %s", p)
		}
		if elapsed > 2*time.Second {
			t.Fatalf("offline verification of %s took too long: %v", p, elapsed)
		}
	}
	if !tested {
		t.Skip("no Windows system binary candidates found")
	}
}

func TestBundlewarePatternAndCoInstallHeuristics(t *testing.T) {
	if flagged, reason := classifyKnownBundlePattern(InstalledApp{
		Name:      "McAfee WebAdvisor",
		Publisher: "McAfee, LLC",
	}); !flagged || reason == "" {
		t.Fatalf("expected known bundleware pattern match, got flagged=%v reason=%q", flagged, reason)
	}

	if flagged, _ := classifyKnownBundlePattern(InstalledApp{
		Name:      "Visual Studio Code",
		Publisher: "Microsoft Corporation",
	}); flagged {
		t.Fatalf("did not expect Visual Studio Code to trigger known bundleware pattern")
	}

	baseTime := int64(1700000000)
	apps := []InstalledApp{
		{
			ID:              "main-installer",
			Name:            "Acme Media Studio",
			Publisher:       "Acme Corp",
			SignatureStatus: "signed",
		},
		{
			ID:              "suspicious-companion",
			Name:            "Fast Helper Bar",
			Publisher:       "QuickAds Ltd",
			SignatureStatus: "unsigned",
		},
		{
			ID:              "same-publisher-tool",
			Name:            "Acme Codec Pack",
			Publisher:       "Acme Corp.",
			SignatureStatus: "unsigned",
		},
		{
			ID:              "steam-game",
			Name:            "Indie Game",
			Publisher:       "Indie Studio",
			Source:          "steam",
			SignatureStatus: "unsigned",
		},
		{
			ID:              "late-unrelated",
			Name:            "Archive Utility",
			Publisher:       "Solo Dev",
			SignatureStatus: "unsigned",
		},
	}
	installTimes := map[string]int64{
		"main-installer":       baseTime,
		"suspicious-companion": baseTime + 45,
		"same-publisher-tool":  baseTime + 20,
		"steam-game":           baseTime + 15,
		"late-unrelated":       baseTime + 600,
	}

	flagged := ApplyCoInstallBundleHeuristics(apps, installTimes)
	if len(flagged) != 1 || flagged[0] != "suspicious-companion" {
		t.Fatalf("expected only suspicious-companion to be flagged, got %v", flagged)
	}
	if !apps[1].BundleFlag || apps[1].BundleReason == "" {
		t.Fatalf("expected BundleFlag & BundleReason on suspicious-companion, got %+v", apps[1])
	}
	if apps[0].BundleFlag || apps[2].BundleFlag || apps[3].BundleFlag || apps[4].BundleFlag {
		t.Fatalf("unexpected bundle flags on benign/trusted/out-of-window apps: %+v", apps)
	}
}
