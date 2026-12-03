//go:build windows

package system

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestIndexedCommandMatchesLegacyMatchesCommand(t *testing.T) {
	installDir := filepath.Join(t.TempDir(), "DemoApp")
	if err := os.MkdirAll(installDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	exePath := filepath.Join(installDir, "DemoApp.exe")
	app := InstalledApp{
		Name:            "DemoApp",
		Publisher:       "DemoVendor",
		InstallLocation: installDir,
		DisplayIcon:     exePath,
	}
	matchCtx := buildLeftoverMatchContext(app, "advanced")

	cases := []struct {
		raw  string
		want bool
	}{
		{raw: `"` + exePath + `" --minimized`, want: true},
		{raw: strings.ReplaceAll(exePath, `\`, `/`), want: true},
		{raw: filepath.Join(installDir, "helper", "worker.exe"), want: true},
		{raw: `"%SystemRoot%\System32\cmd.exe" /c echo hi`, want: false},
		{raw: `"C:\Program Files\OtherApp\Other.exe"`, want: false},
	}

	for _, tc := range cases {
		legacy := matchCtx.matchesCommand(tc.raw)
		indexed := matchCtx.matchesIndexedCommand(buildIndexedCommand(tc.raw))
		if legacy != tc.want || indexed != tc.want {
			t.Fatalf("command %q: legacy=%v indexed=%v want=%v", tc.raw, legacy, indexed, tc.want)
		}
	}

	exeCases := []struct {
		text string
		want bool
	}{
		{text: `DemoApp.exe --help`, want: true},
		{text: `NotDemoApp.exe --help`, want: false},
		{text: `cmd.exe /c notepad.exe`, want: false},
	}
	for _, tc := range exeCases {
		legacy := matchCtx.matchesExeReference(tc.text)
		lower := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(tc.text), "/", `\`))
		norm := normalizeWinPath(expandWindowsEnv(tc.text))
		indexed := matchCtx.matchesIndexedExeReference(buildIndexedCommand(tc.text), norm, lower)
		if legacy != tc.want || indexed != tc.want {
			t.Fatalf("exeRef %q: legacy=%v indexed=%v want=%v", tc.text, legacy, indexed, tc.want)
		}
	}
}

func TestLeftoverIndexQueryAllSubsystems(t *testing.T) {
	baseTmp := t.TempDir()
	installDir := filepath.Join(baseTmp, "PhantomSuite")
	otherDir := filepath.Join(baseTmp, "UnrelatedSuite")
	exePath := filepath.Join(installDir, "Phantom.exe")
	otherExe := filepath.Join(otherDir, "Other.exe")

	app := InstalledApp{
		Name:            "PhantomSuite",
		Publisher:       "PhantomCorp",
		InstallLocation: installDir,
		DisplayIcon:     exePath,
	}
	matchCtx := buildLeftoverMatchContext(app, "advanced")
	normExe := normalizeWinPath(exePath)
	normInstall := normalizeWinPath(installDir)

	modIdx := &leftoverModerateIndex{
		classes: []indexedClassEntry{
			{
				hiveIdx:        0,
				name:           "phantom",
				lowerName:      "phantom",
				fullPath:       `HKCU\Software\Classes\phantom`,
				commands:       []indexedCommand{buildIndexedCommand(`"` + exePath + `" "%1"`)},
				hasURLProtocol: true,
			},
			{
				hiveIdx:   0,
				name:      "other",
				lowerName: "other",
				fullPath:  `HKCU\Software\Classes\other`,
				commands:  []indexedCommand{buildIndexedCommand(`"` + otherExe + `" "%1"`)},
			},
		},
		extByProgID: [2]map[string][]indexedExtEntry{
			{
				"phantom": {{fullPath: `HKCU\Software\Classes\.phm`, progID: "phantom"}},
				"other":   {{fullPath: `HKCU\Software\Classes\.oth`, progID: "other"}},
			},
			make(map[string][]indexedExtEntry),
		},
		clients: []indexedClientEntry{
			{
				fullPath: `HKCU\Software\Clients\Mail\PhantomMail`,
				commands: []indexedCommand{buildIndexedCommand(exePath)},
			},
		},
		firewall: []indexedFirewallRule{
			{
				valName:      "{RULE-1}" + exePath,
				valData:      "v2.31|Action=Allow|Active=TRUE|Dir=In|Protocol=6|App=" + exePath + "|Name=PhantomSuite Rule|",
				appNormPaths: []string{normExe},
			},
			{
				valName:      "{RULE-2}" + otherExe,
				valData:      "v2.31|Action=Allow|Active=TRUE|Dir=In|Protocol=6|App=" + otherExe + "|Name=Other Rule|",
				appNormPaths: []string{normalizeWinPath(otherExe)},
			},
		},
		services: []indexedServiceEntry{
			{
				svcName:          "PhantomUpdater",
				lowerSvcName:     "phantomupdater",
				lowerDisplayName: "phantom updater",
				rawExe:           filepath.Join(installDir, "updater.exe"),
				normExe:          normInstall + `\updater.exe`,
				isAbsExe:         true,
			},
		},
		tasks: []indexedTaskEntry{
			{
				relPath:      `\PhantomCorp\PhantomTask`,
				lowerContent: strings.ToLower("<Command>" + exePath + "</Command>"),
			},
		},
		shortcuts: []indexedShortcutEntry{
			{
				path:       filepath.Join(baseTmp, "PhantomSuite.lnk"),
				baseNoExt:  "PhantomSuite",
				target:     exePath,
				normTarget: normExe,
			},
		},
	}

	advIdx := &leftoverAdvancedIndex{
		valueTraces: []indexedValueTrace{
			{
				regPath:           `HKCU\Software\Classes\Local Settings\Software\Microsoft\Windows\Shell\MuiCache`,
				valName:           exePath + `.FriendlyAppName`,
				valData:           "PhantomSuite",
				reason:            "Windows MuiCache application name cache",
				candidateNormPath: normExe,
			},
		},
		appPaths: []indexedAppPathEntry{
			{
				fullPath: `HKLM\SOFTWARE\Microsoft\Windows\CurrentVersion\App Paths\Phantom.exe`,
				defCmd:   buildIndexedCommand(exePath),
			},
		},
		taskCache: []indexedTaskCacheNode{
			{
				subName:  "PhantomSuite",
				fullPath: `HKLM\SOFTWARE\Microsoft\Windows NT\CurrentVersion\Schedule\TaskCache\Tree\PhantomSuite`,
				children: []indexedTaskCacheNode{
					{
						subName:  "ChildTaskShouldNotEmit",
						fullPath: `HKLM\SOFTWARE\Microsoft\Windows NT\CurrentVersion\Schedule\TaskCache\Tree\PhantomSuite\ChildTaskShouldNotEmit`,
					},
				},
			},
		},
		runMRU: []indexedRecentOrRunEntry{
			{
				valName:   "a",
				valueData: "Phantom.exe",
				lowerText: "phantom.exe",
				cmd:       buildIndexedCommand("Phantom.exe"),
			},
		},
		recentDocs: []indexedRecentOrRunEntry{
			{
				valName:   "0",
				valueData: exePath,
				lowerText: normExe,
				normPath:  normExe,
				cmd:       buildIndexedCommand(exePath),
			},
		},
	}

	var emitted []LeftoverItem
	addItem := func(item LeftoverItem) {
		emitted = append(emitted, item)
	}

	queryLeftoverModerateIndexForApp(context.Background(), app, matchCtx, modIdx, addItem)
	advIdx.queryAdvancedTraces(matchCtx, addItem)

	seenPaths := make(map[string]LeftoverItem, len(emitted))
	for _, it := range emitted {
		seenPaths[string(it.Kind)+":"+it.Path+":"+it.ValueName] = it
	}

	expectedKeys := []string{
		string(LeftoverRegistry) + `:` + `HKCU\Software\Classes\phantom` + `:`,
		string(LeftoverRegistry) + `:` + `HKCU\Software\Classes\.phm` + `:`,
		string(LeftoverRegistry) + `:` + `HKCU\Software\Clients\Mail\PhantomMail` + `:`,
		string(LeftoverFirewall) + `:` + firewallRulesRegPath + `:` + `{RULE-1}` + exePath,
		string(LeftoverService) + `:` + `PhantomUpdater` + `:`,
		string(LeftoverTask) + `:` + `\PhantomCorp\PhantomTask` + `:`,
		string(LeftoverShortcut) + `:` + filepath.Join(baseTmp, "PhantomSuite.lnk") + `:`,
		string(LeftoverRegistryValue) + `:` + `HKCU\Software\Classes\Local Settings\Software\Microsoft\Windows\Shell\MuiCache` + `:` + exePath + `.FriendlyAppName`,
		string(LeftoverRegistry) + `:` + `HKLM\SOFTWARE\Microsoft\Windows\CurrentVersion\App Paths\Phantom.exe` + `:`,
		string(LeftoverRegistry) + `:` + `HKLM\SOFTWARE\Microsoft\Windows NT\CurrentVersion\Schedule\TaskCache\Tree\PhantomSuite` + `:`,
		string(LeftoverRegistryValue) + `:` + `HKCU\Software\Microsoft\Windows\CurrentVersion\Explorer\RunMRU` + `:` + "a",
		string(LeftoverRegistryValue) + `:` + `HKCU\Software\Microsoft\Windows\CurrentVersion\Explorer\RecentDocs\.exe` + `:` + "0",
	}
	for _, key := range expectedKeys {
		if _, ok := seenPaths[key]; !ok {
			t.Fatalf("missing expected item %q in %+v", key, emitted)
		}
	}
	if _, leaked := seenPaths[string(LeftoverRegistry)+`:`+`HKCU\Software\Classes\.oth`+`:`]; leaked {
		t.Fatalf("unexpected unrelated extension leaked into results")
	}
	if _, childLeaked := seenPaths[string(LeftoverRegistry)+`:`+`HKLM\SOFTWARE\Microsoft\Windows NT\CurrentVersion\Schedule\TaskCache\Tree\PhantomSuite\ChildTaskShouldNotEmit`+`:`]; childLeaked {
		t.Fatalf("matched TaskCache parent should short-circuit child emission")
	}
}

func TestLeftoverIndexCacheReuseAndInvalidation(t *testing.T) {
	cache := newSystemCache()
	ctx := context.Background()

	first, err := cache.getLeftoverModerateIndex(ctx)
	if err != nil || first == nil {
		t.Fatalf("first getLeftoverModerateIndex failed: err=%v idx=%v", err, first)
	}
	second, err := cache.getLeftoverModerateIndex(ctx)
	if err != nil || second == nil {
		t.Fatalf("second getLeftoverModerateIndex failed: err=%v idx=%v", err, second)
	}
	if first != second {
		t.Fatalf("expected cache hit to reuse exact leftoverModerateIndex pointer")
	}

	cache.invalidate("leftovers")
	third, err := cache.getLeftoverModerateIndex(ctx)
	if err != nil || third == nil {
		t.Fatalf("third getLeftoverModerateIndex after invalidate failed: err=%v idx=%v", err, third)
	}
	if third == first {
		t.Fatalf("expected invalidate(\"leftovers\") to force fresh leftoverModerateIndex rebuild")
	}
}

func TestScanBatchLeftoversDeduplicatesAcrossApps(t *testing.T) {
	cache := newSystemCache()
	ctx := context.Background()

	emptyRes, err := scanBatchAppLeftoversWithCache(ctx, nil, "advanced", AppSettings{}, cache)
	if err != nil || len(emptyRes) != 0 {
		t.Fatalf("expected empty batch result without error, got len=%d err=%v", len(emptyRes), err)
	}

	apps := []InstalledApp{
		{Name: "ZxNonExistentSuiteAlpha991", Publisher: "ZxPhantomVendor991"},
		{Name: "ZxNonExistentSuiteBeta992", Publisher: "ZxPhantomVendor992"},
		{Name: "ZxNonExistentSuiteGamma993", Publisher: "ZxPhantomVendor993"},
	}
	items, err := scanBatchAppLeftoversWithCache(ctx, apps, "advanced", AppSettings{}, cache)
	if err != nil {
		t.Fatalf("scanBatchAppLeftoversWithCache failed: %v", err)
	}
	seen := make(map[string]struct{}, len(items))
	for _, it := range items {
		if _, dup := seen[it.ID]; dup && it.ID != "" {
			t.Fatalf("duplicate leftover item ID %q returned from batch scan", it.ID)
		}
		seen[it.ID] = struct{}{}
	}
}

func BenchmarkBuildLeftoverModerateIndex(b *testing.B) {
	ctx := context.Background()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		idx, err := buildLeftoverModerateIndex(ctx)
		if err != nil || idx == nil {
			b.Fatalf("buildLeftoverModerateIndex: err=%v", err)
		}
	}
}

func BenchmarkScanAppLeftoversWarmIndex(b *testing.B) {
	cache := newSystemCache()
	ctx := context.Background()
	if _, err := cache.getLeftoverModerateIndex(ctx); err != nil {
		b.Fatalf("warm mod index: %v", err)
	}
	if _, err := cache.getLeftoverAdvancedIndex(ctx); err != nil {
		b.Fatalf("warm adv index: %v", err)
	}

	app := InstalledApp{
		Name:      "ZxNonExistentBenchApp",
		Publisher: "ZxBenchVendor",
	}
	settings := AppSettings{}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := scanAppLeftoversWithCache(ctx, app, "advanced", settings, cache); err != nil {
			b.Fatalf("scanAppLeftoversWithCache: %v", err)
		}
	}
}

func BenchmarkScanBatchLeftovers5Apps(b *testing.B) {
	cache := newSystemCache()
	ctx := context.Background()
	if _, err := cache.getLeftoverModerateIndex(ctx); err != nil {
		b.Fatalf("warm mod index: %v", err)
	}
	if _, err := cache.getLeftoverAdvancedIndex(ctx); err != nil {
		b.Fatalf("warm adv index: %v", err)
	}

	apps := []InstalledApp{
		{Name: "ZxBenchAppOne", Publisher: "ZxVendorA"},
		{Name: "ZxBenchAppTwo", Publisher: "ZxVendorB"},
		{Name: "ZxBenchAppThree", Publisher: "ZxVendorC"},
		{Name: "ZxBenchAppFour", Publisher: "ZxVendorD"},
		{Name: "ZxBenchAppFive", Publisher: "ZxVendorE"},
	}
	settings := AppSettings{}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := scanBatchAppLeftoversWithCache(ctx, apps, "advanced", settings, cache); err != nil {
			b.Fatalf("scanBatchAppLeftoversWithCache: %v", err)
		}
	}
}
