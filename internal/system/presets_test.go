package system

import (
	"strings"
	"testing"
)

func TestBuiltInPresetsAndLookup(t *testing.T) {
	presets := BuiltInUninstallPresets()
	if len(presets) < 4 {
		t.Fatalf("expected at least 4 built-in presets, got %d", len(presets))
	}

	seenIDs := make(map[string]bool)
	for _, p := range presets {
		if p.ID == "" || p.Name == "" || !p.BuiltIn || len(p.Rules) == 0 {
			t.Fatalf("invalid built-in preset definition: %+v", p)
		}
		if seenIDs[p.ID] {
			t.Fatalf("duplicate built-in preset ID: %s", p.ID)
		}
		seenIDs[p.ID] = true
	}

	if got, ok := FindBuiltInPreset("BLOATWARE-PUP"); !ok || got.ID != "bloatware-pup" {
		t.Fatalf("expected case-insensitive lookup for bloatware-pup, got ok=%v preset=%+v", ok, got)
	}
	if _, ok := FindBuiltInPreset("does-not-exist"); ok {
		t.Fatal("expected unknown preset lookup to return false")
	}
}

func TestEvaluateUninstallPresetRulesExclusionsAndSystemProtection(t *testing.T) {
	apps := []InstalledApp{
		{
			ID:                "pup-1",
			Name:              "McAfee WebAdvisor",
			Publisher:         "McAfee, LLC",
			BundleFlag:        true,
			HasQuietUninstall: true,
			SizeBytes:         42000,
			SignatureStatus:   "valid",
		},
		{
			ID:                "runtime-ms",
			Name:              "Microsoft Visual C++ 2022 Redistributable",
			Publisher:         "Microsoft Corporation",
			BundleFlag:        true,
			HasQuietUninstall: true,
			SizeBytes:         25000,
			SignatureStatus:   "valid",
		},
		{
			ID:                "sys-comp",
			Name:              "WildTangent System Helper",
			Publisher:         "OEM",
			IsSystemComponent: true,
			SizeBytes:         9000,
		},
		{
			ID:                "unsigned-1",
			Name:              "Acme Legacy Tool",
			Publisher:         "Acme Corp",
			HasQuietUninstall: true,
			SignatureStatus:   "unsigned",
			SizeBytes:         15000,
		},
		{
			ID:                "steam-1",
			Name:              "Portal 2",
			Publisher:         "Valve",
			Source:            "steam",
			HasQuietUninstall: true,
			SizeBytes:         8000000,
		},
	}

	bloatPreset, ok := FindBuiltInPreset("bloatware-pup")
	if !ok {
		t.Fatal("missing bloatware-pup preset")
	}

	res := EvaluateUninstallPreset(apps, bloatPreset)
	if len(res.RuleErrors) != 0 {
		t.Fatalf("unexpected rule errors: %v", res.RuleErrors)
	}
	if len(res.MatchedApps) != 1 || res.MatchedApps[0].ID != "pup-1" {
		t.Fatalf("expected only pup-1 to match bloatware-pup, got %+v", res.MatchedApps)
	}
	if res.SkippedCount != 1 {
		t.Fatalf("expected 1 excluded app (runtime-ms), got SkippedCount=%d", res.SkippedCount)
	}
	if res.TotalBytes != 42000 || res.QuietCount != 1 {
		t.Fatalf("unexpected totals: bytes=%d quiet=%d", res.TotalBytes, res.QuietCount)
	}

	unsignedPreset, _ := FindBuiltInPreset("unsigned-quiet")
	unsignedRes := EvaluateUninstallPreset(apps, unsignedPreset)
	if len(unsignedRes.MatchedIDs) != 1 || unsignedRes.MatchedIDs[0] != "unsigned-1" {
		t.Fatalf("expected unsigned-1 to match unsigned-quiet, got %+v", unsignedRes.MatchedIDs)
	}

	// Custom regex + invalid regex reporting.
	custom := UninstallPresetList{
		Name: "Mixed Rules",
		Rules: []UninstallPresetRule{
			{ID: "r1", NamePattern: "^portal\\s+2$", UseRegex: true},
			{ID: "bad", NamePattern: "[unclosed", UseRegex: true},
		},
	}
	customRes := EvaluateUninstallPreset(apps, custom)
	if len(customRes.RuleErrors) != 1 {
		t.Fatalf("expected 1 invalid regex diagnostic, got %v", customRes.RuleErrors)
	}
	if len(customRes.MatchedIDs) != 1 || customRes.MatchedIDs[0] != "steam-1" {
		t.Fatalf("expected steam-1 match alongside invalid rule diagnostic, got %+v", customRes.MatchedIDs)
	}
}

func TestPresetJSONFormatAndParseValidation(t *testing.T) {
	input := UninstallPresetList{
		Name:          "Workstation Cleanup",
		Description:   "Removes old tools",
		Quiet:         true,
		ScanLeftovers: true,
		Rules: []UninstallPresetRule{
			{NamePattern: "Tool", UseRegex: false},
		},
	}

	raw, err := FormatPresetListJSON(input)
	if err != nil {
		t.Fatalf("FormatPresetListJSON failed: %v", err)
	}
	if !strings.Contains(string(raw), `"schemaVersion": 1`) {
		t.Fatalf("expected schemaVersion in JSON output: %s", string(raw))
	}

	parsed, err := ParsePresetListJSON(raw)
	if err != nil {
		t.Fatalf("ParsePresetListJSON failed: %v", err)
	}
	if parsed.Name != input.Name || len(parsed.Rules) != 1 || parsed.Rules[0].ID != "rule-1" {
		t.Fatalf("unexpected parsed preset: %+v", parsed)
	}

	if _, err := ParsePresetListJSON([]byte(`{"name":"","rules":[{"id":"r1"}]}`)); err == nil {
		t.Fatal("expected error for empty preset name")
	}
	if _, err := ParsePresetListJSON([]byte(`{"name":"Empty","rules":[]}`)); err == nil {
		t.Fatal("expected error for preset with no rules")
	}
}
