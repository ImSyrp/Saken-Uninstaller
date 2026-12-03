package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"runtime"
	"strconv"
	"strings"

	"saken/internal/system"
)

func shouldRunCLI(args []string) bool {
	if len(args) < 2 {
		return false
	}
	switch strings.ToLower(strings.TrimSpace(args[1])) {
	case "cli", "--cli", "-h", "--help", "--version":
		return true
	default:
		return false
	}
}

func runCLI(args []string, app *App, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		printCLIUsage(stdout)
		return 0
	}

	first := strings.ToLower(strings.TrimSpace(args[0]))
	if first == "--version" {
		return handleCLIVersion(hasFlag(args[1:], "--json"), app, stdout)
	}
	if first == "-h" || first == "--help" {
		printCLIUsage(stdout)
		return 0
	}
	if first == "cli" || first == "--cli" {
		args = args[1:]
	}
	if len(args) == 0 {
		printCLIUsage(stdout)
		return 0
	}

	cmd := strings.ToLower(strings.TrimSpace(args[0]))
	switch cmd {
	case "help", "-h", "--help":
		printCLIUsage(stdout)
		return 0
	case "version", "--version":
		return handleCLIVersion(hasFlag(args[1:], "--json"), app, stdout)
	case "windows-apps":
		return runCLIWindowsApps(args[1:], app, stdout, stderr)
	case "extensions":
		return runCLIExtensions(args[1:], app, stdout, stderr)
	case "apps":
		return runCLIApps(args[1:], app, stdout, stderr)
	case "apply-list":
		return runCLIApplyList(args[1:], app, stdout, stderr)
	case "move":
		return runCLIMove(args[1:], app, stdout, stderr)
	case "tasks":
		return runCLITasks(args[1:], app, stdout, stderr)
	case "context-menu":
		return runCLIContextMenu(args[1:], app, stdout, stderr)
	case "traces":
		return runCLITraces(args[1:], app, stdout, stderr)
	case "autopilot":
		return runCLIAutoPilot(args[1:], app, stdout, stderr)
	default:
		fmt.Fprintf(stderr, "Unknown CLI command: %s\n\n", cmd)
		printCLIUsage(stderr)
		return 2
	}
}

func hasFlag(args []string, flagName string) bool {
	for _, a := range args {
		if strings.EqualFold(strings.TrimSpace(a), flagName) {
			return true
		}
	}
	return false
}

func parseValueFlagAndPositionals(args []string, valueFlags map[string]bool, boolFlags map[string]bool) (map[string]string, map[string]bool, []string, error) {
	vals := make(map[string]string)
	flags := make(map[string]bool)
	var positionals []string

	for i := 0; i < len(args); i++ {
		arg := args[i]
		lower := strings.ToLower(strings.TrimSpace(arg))
		if strings.HasPrefix(lower, "--") {
			if eq := strings.IndexByte(lower, '='); eq > 0 {
				key := lower[:eq]
				rawVal := arg[eq+1:]
				if !valueFlags[key] {
					return nil, nil, nil, fmt.Errorf("unknown or non-value flag: %s", key)
				}
				vals[key] = rawVal
				continue
			}
			if boolFlags[lower] {
				flags[lower] = true
				continue
			}
			if valueFlags[lower] {
				if i+1 >= len(args) {
					return nil, nil, nil, fmt.Errorf("flag %s requires a value", lower)
				}
				i++
				vals[lower] = args[i]
				continue
			}
			return nil, nil, nil, fmt.Errorf("unknown flag: %s", arg)
		}
		positionals = append(positionals, arg)
	}
	return vals, flags, positionals, nil
}

func writeJSONLine(w io.Writer, v any) int {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		return 1
	}
	return 0
}

func handleCLIVersion(asJSON bool, app *App, stdout io.Writer) int {
	elevated := false
	if app != nil && app.provider != nil {
		elevated = app.provider.PlatformInfo().IsElevated
	}
	if asJSON {
		return writeJSONLine(stdout, map[string]any{
			"name":     "Saken Uninstaller",
			"version":  appVersion,
			"arch":     runtime.GOARCH,
			"elevated": elevated,
		})
	}
	fmt.Fprintf(stdout, "Saken Uninstaller v%s (%s, elevated=%v)\n", appVersion, runtime.GOARCH, elevated)
	return 0
}

func printCLIUsage(w io.Writer) {
	fmt.Fprintln(w, "Saken Uninstaller Headless CLI (Windows Apps, Browser Extensions, App Mover & Audit Traces)")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Usage:")
	fmt.Fprintln(w, "  saken.exe cli version [--json]")
	fmt.Fprintln(w, "  saken.exe cli windows-apps list [--query <text>] [--safe-only] [--json]")
	fmt.Fprintln(w, "  saken.exe cli windows-apps uninstall <target>... [--leftovers] [--dry-run] [--json]")
	fmt.Fprintln(w, "  saken.exe cli extensions list [--browser <name>] [--query <text>] [--json]")
	fmt.Fprintln(w, "  saken.exe cli extensions remove <target>... [--browser <name>] [--close-browsers] [--dry-run] [--json]")
	fmt.Fprintln(w, "  saken.exe cli apps list [--query <text>] [--regex] [--source <src>] [--unsigned] [--bundleware] [--json]")
	fmt.Fprintln(w, "  saken.exe cli apply-list <file.sakenlist|preset-id> [--dry-run] [--leftovers] [--concurrency <1..4>] [--timeout <sec>] [--json]")
	fmt.Fprintln(w, "  saken.exe cli move list [--json]")
	fmt.Fprintln(w, "  saken.exe cli move app <sourcePath> [--to <targetRoot>] [--dry-run] [--no-stop] [--json]")
	fmt.Fprintln(w, "  saken.exe cli move restore <recordId|originalPath> [--no-stop] [--json]")
	fmt.Fprintln(w, "  saken.exe cli tasks list [--orphaned] [--query <text>] [--json]")
	fmt.Fprintln(w, "  saken.exe cli context-menu list [--orphaned] [--scope <file|folder|background|drive>] [--query <text>] [--json]")
	fmt.Fprintln(w, "  saken.exe cli traces list [--json]")
	fmt.Fprintln(w, "  saken.exe cli autopilot status [--json]")
	fmt.Fprintln(w, "  saken.exe cli autopilot run [--dry-run] [--scheduled] [--no-elevate] [--json]")
}

func runCLIWindowsApps(args []string, app *App, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, "Missing subcommand for windows-apps (expected: list or uninstall)")
		return 2
	}
	sub := strings.ToLower(strings.TrimSpace(args[0]))
	vals, flags, pos, err := parseValueFlagAndPositionals(
		args[1:],
		map[string]bool{"--query": true},
		map[string]bool{"--safe-only": true, "--leftovers": true, "--dry-run": true, "--json": true},
	)
	if err != nil {
		fmt.Fprintln(stderr, err.Error())
		return 2
	}

	allApps, err := app.provider.GetWindowsApps(context.Background())
	if err != nil {
		fmt.Fprintf(stderr, "Failed to list Windows apps: %v\n", err)
		return 1
	}

	switch sub {
	case "list":
		q := strings.ToLower(strings.TrimSpace(vals["--query"]))
		safeOnly := flags["--safe-only"]
		filtered := make([]system.WindowsApp, 0, len(allApps))
		for _, item := range allApps {
			if safeOnly && item.Safety != "safe" {
				continue
			}
			if q != "" {
				haystack := strings.ToLower(item.Name + " " + item.PackageName + " " + item.PackageFullName + " " + item.Publisher)
				if !strings.Contains(haystack, q) {
					continue
				}
			}
			filtered = append(filtered, item)
		}
		if flags["--json"] {
			return writeJSONLine(stdout, filtered)
		}
		for _, item := range filtered {
			fmt.Fprintf(stdout, "%-36s | %-9s | %s\n", item.Name, item.Safety, item.PackageFullName)
		}
		fmt.Fprintf(stdout, "Total: %d Windows app(s)\n", len(filtered))
		return 0

	case "uninstall":
		if len(pos) == 0 {
			fmt.Fprintln(stderr, "Specify at least one Windows app name, PackageName, or PackageFullName")
			return 2
		}
		selected := matchCLIWindowsApps(allApps, pos)
		if len(selected) == 0 {
			fmt.Fprintln(stderr, "No matching Windows apps found")
			return 1
		}
		for _, item := range selected {
			if item.Safety == "protected" {
				fmt.Fprintf(stderr, "Refusing to uninstall protected Windows package: %s (%s)\n", item.Name, item.PackageFullName)
				return 1
			}
		}
		if flags["--dry-run"] {
			payload := struct {
				DryRun bool                `json:"dryRun"`
				Apps   []system.WindowsApp `json:"apps"`
			}{DryRun: true, Apps: selected}
			if flags["--json"] {
				return writeJSONLine(stdout, payload)
			}
			for _, item := range selected {
				fmt.Fprintf(stdout, "[dry-run] Would uninstall: %s (%s)\n", item.Name, item.PackageFullName)
			}
			return 0
		}

		res, remErr := app.RemoveWindowsApps(selected)
		if remErr != nil {
			fmt.Fprintf(stderr, "Windows app removal failed: %v\n", remErr)
			return 1
		}
		var leftoverRes *system.CleanResult
		if flags["--leftovers"] && res.RemovedCount > 0 {
			scanTargets := selected
			if len(res.RemovedItems) > 0 {
				removedSet := make(map[string]struct{}, len(res.RemovedItems))
				for _, ri := range res.RemovedItems {
					if key := strings.ToLower(strings.TrimSpace(ri.Path)); key != "" {
						removedSet[key] = struct{}{}
					}
				}
				filtered := make([]system.WindowsApp, 0, len(selected))
				for _, appItem := range selected {
					if _, ok := removedSet[strings.ToLower(strings.TrimSpace(appItem.PackageFullName))]; ok {
						filtered = append(filtered, appItem)
					}
				}
				scanTargets = filtered
			} else if res.FailedCount > 0 || res.SkippedCount > 0 {
				scanTargets = nil
			}
			if len(scanTargets) > 0 {
				if found, scanErr := app.provider.ScanBatchWindowsAppLeftovers(context.Background(), scanTargets); scanErr == nil {
					var safeOnly []system.LeftoverItem
					for _, item := range found {
						if item.Risk == system.RiskSafe && strings.TrimSpace(item.Account) == "" {
							safeOnly = append(safeOnly, item)
						}
					}
					if len(safeOnly) > 0 {
						subject := scanTargets[0].Name
						if len(scanTargets) > 1 {
							subject = fmt.Sprintf("%s (+%d)", scanTargets[0].Name, len(scanTargets)-1)
						}
						if lRes, lErr := app.RemoveLeftovers(safeOnly, true, subject); lErr == nil {
							leftoverRes = &lRes
						}
					}
				}
			}
		}

		if flags["--json"] {
			return writeJSONLine(stdout, struct {
				Result    system.CleanResult  `json:"result"`
				Leftovers *system.CleanResult `json:"leftovers,omitempty"`
			}{Result: res, Leftovers: leftoverRes})
		}
		fmt.Fprintf(stdout, "Removed %d Windows app(s), skipped %d, failed %d\n", res.RemovedCount, res.SkippedCount, res.FailedCount)
		if leftoverRes != nil {
			fmt.Fprintf(stdout, "Cleaned %d safe leftover trace(s)\n", leftoverRes.RemovedCount)
		}
		if res.FailedCount > 0 {
			return 1
		}
		return 0

	default:
		fmt.Fprintf(stderr, "Unknown windows-apps subcommand: %s\n", sub)
		return 2
	}
}

func matchCLIWindowsApps(all []system.WindowsApp, targets []string) []system.WindowsApp {
	seen := make(map[string]struct{})
	var out []system.WindowsApp
	for _, rawTarget := range targets {
		tLower := strings.ToLower(strings.TrimSpace(rawTarget))
		if tLower == "" {
			continue
		}
		for _, item := range all {
			if strings.EqualFold(item.PackageFullName, tLower) ||
				strings.EqualFold(item.PackageName, tLower) ||
				strings.EqualFold(item.Name, tLower) ||
				strings.Contains(strings.ToLower(item.Name), tLower) ||
				strings.Contains(strings.ToLower(item.PackageName), tLower) {
				if _, dup := seen[item.ID]; !dup {
					seen[item.ID] = struct{}{}
					out = append(out, item)
				}
			}
		}
	}
	return out
}

func runCLIExtensions(args []string, app *App, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, "Missing subcommand for extensions (expected: list or remove)")
		return 2
	}
	sub := strings.ToLower(strings.TrimSpace(args[0]))
	vals, flags, pos, err := parseValueFlagAndPositionals(
		args[1:],
		map[string]bool{"--browser": true, "--query": true},
		map[string]bool{"--close-browsers": true, "--dry-run": true, "--json": true},
	)
	if err != nil {
		fmt.Fprintln(stderr, err.Error())
		return 2
	}

	allExts, err := app.provider.GetBrowserExtensions(context.Background())
	if err != nil {
		fmt.Fprintf(stderr, "Failed to list browser extensions: %v\n", err)
		return 1
	}

	browserFilter := strings.ToLower(strings.TrimSpace(vals["--browser"]))

	switch sub {
	case "list":
		q := strings.ToLower(strings.TrimSpace(vals["--query"]))
		filtered := make([]system.BrowserExtension, 0, len(allExts))
		for _, ext := range allExts {
			if browserFilter != "" && !strings.Contains(strings.ToLower(ext.BrowserName+" "+ext.BrowserID), browserFilter) {
				continue
			}
			if q != "" {
				haystack := strings.ToLower(ext.Name + " " + ext.ExtensionID + " " + ext.BrowserName + " " + ext.ProfileName)
				if !strings.Contains(haystack, q) {
					continue
				}
			}
			filtered = append(filtered, ext)
		}
		if flags["--json"] {
			return writeJSONLine(stdout, filtered)
		}
		for _, ext := range filtered {
			privLabel := "standard"
			if ext.HighPrivilege {
				privLabel = "elevated"
			}
			fmt.Fprintf(stdout, "%-16s | %-30s | %-8s | %s\n", ext.BrowserName, ext.Name, privLabel, ext.ExtensionID)
		}
		fmt.Fprintf(stdout, "Total: %d browser extension(s)\n", len(filtered))
		return 0

	case "remove":
		if len(pos) == 0 {
			fmt.Fprintln(stderr, "Specify at least one extension ID or name")
			return 2
		}
		var selected []system.BrowserExtension
		seen := make(map[string]struct{})
		for _, rawTarget := range pos {
			tLower := strings.ToLower(strings.TrimSpace(rawTarget))
			if tLower == "" {
				continue
			}
			for _, ext := range allExts {
				if browserFilter != "" && !strings.Contains(strings.ToLower(ext.BrowserName+" "+ext.BrowserID), browserFilter) {
					continue
				}
				if strings.EqualFold(ext.ExtensionID, tLower) ||
					strings.EqualFold(ext.ID, tLower) ||
					strings.EqualFold(ext.Name, tLower) ||
					strings.Contains(strings.ToLower(ext.Name), tLower) {
					if _, dup := seen[ext.ID]; !dup {
						seen[ext.ID] = struct{}{}
						selected = append(selected, ext)
					}
				}
			}
		}
		if len(selected) == 0 {
			fmt.Fprintln(stderr, "No matching browser extensions found")
			return 1
		}
		if flags["--dry-run"] {
			if flags["--json"] {
				return writeJSONLine(stdout, struct {
					DryRun     bool                      `json:"dryRun"`
					Extensions []system.BrowserExtension `json:"extensions"`
				}{DryRun: true, Extensions: selected})
			}
			for _, ext := range selected {
				fmt.Fprintf(stdout, "[dry-run] Would remove: %s (%s — %s)\n", ext.Name, ext.BrowserName, ext.ExtensionID)
			}
			return 0
		}

		extIDs := make([]string, 0, len(selected))
		var closeExes []string
		seenExes := make(map[string]struct{})
		for _, ext := range selected {
			extIDs = append(extIDs, ext.ID)
			if flags["--close-browsers"] && strings.TrimSpace(ext.BrowserExe) != "" {
				lowExe := strings.ToLower(strings.TrimSpace(ext.BrowserExe))
				if _, ok := seenExes[lowExe]; !ok {
					seenExes[lowExe] = struct{}{}
					closeExes = append(closeExes, ext.BrowserExe)
				}
			}
		}

		res, remErr := app.RemoveBrowserExtensions(system.BrowserExtensionRemoveRequest{
			ExtensionIDs:     extIDs,
			CloseBrowserExes: closeExes,
		})
		if remErr != nil {
			fmt.Fprintf(stderr, "Browser extension removal failed: %v\n", remErr)
			return 1
		}
		if flags["--json"] {
			return writeJSONLine(stdout, res)
		}
		fmt.Fprintf(stdout, "Removed %d extension target(s), skipped %d, failed %d\n", res.RemovedCount, res.SkippedCount, res.FailedCount)
		if res.FailedCount > 0 {
			return 1
		}
		return 0

	default:
		fmt.Fprintf(stderr, "Unknown extensions subcommand: %s\n", sub)
		return 2
	}
}

func runCLIApps(args []string, app *App, stdout, stderr io.Writer) int {
	if len(args) == 0 || !strings.EqualFold(strings.TrimSpace(args[0]), "list") {
		fmt.Fprintln(stderr, "Expected: apps list [--query <text>] [--regex] [--source <src>] [--unsigned] [--bundleware] [--json]")
		return 2
	}
	vals, flags, _, err := parseValueFlagAndPositionals(
		args[1:],
		map[string]bool{"--query": true, "--source": true},
		map[string]bool{"--regex": true, "--unsigned": true, "--bundleware": true, "--json": true},
	)
	if err != nil {
		fmt.Fprintln(stderr, err.Error())
		return 2
	}

	rawQuery := strings.TrimSpace(vals["--query"])
	var queryRe interface{ MatchString(string) bool }
	if flags["--regex"] && rawQuery != "" {
		compiled, reErr := system.CompilePresetCaseInsensitiveRegex(rawQuery)
		if reErr != nil {
			fmt.Fprintf(stderr, "Invalid regex pattern: %v\n", reErr)
			return 2
		}
		queryRe = compiled
	}

	allApps, err := app.provider.GetInstalledApps(context.Background())
	if err != nil {
		fmt.Fprintf(stderr, "Failed to list installed apps: %v\n", err)
		return 1
	}

	q := strings.ToLower(rawQuery)
	srcFilter := strings.ToLower(strings.TrimSpace(vals["--source"]))
	unsignedOnly := flags["--unsigned"]
	bundleOnly := flags["--bundleware"]
	filtered := make([]system.InstalledApp, 0, len(allApps))
	for _, item := range allApps {
		if srcFilter != "" && !strings.EqualFold(strings.TrimSpace(item.Source), srcFilter) {
			continue
		}
		if unsignedOnly && item.SignatureStatus != "unsigned" && item.SignatureStatus != "invalid" {
			continue
		}
		if bundleOnly && !item.BundleFlag {
			continue
		}
		if rawQuery != "" {
			if queryRe != nil {
				if !queryRe.MatchString(item.Name) &&
					!queryRe.MatchString(item.Publisher) &&
					!queryRe.MatchString(item.InstallLocation) {
					continue
				}
			} else {
				haystack := strings.ToLower(item.Name + " " + item.Publisher + " " + item.InstallLocation)
				if !strings.Contains(haystack, q) {
					continue
				}
			}
		}
		filtered = append(filtered, item)
	}

	if flags["--json"] {
		return writeJSONLine(stdout, filtered)
	}
	for _, item := range filtered {
		fmt.Fprintf(stdout, "%-40s | %-12s | %s\n", item.Name, item.Version, item.Publisher)
	}
	fmt.Fprintf(stdout, "Total: %d installed app(s)\n", len(filtered))
	return 0
}

func runCLIApplyList(args []string, app *App, stdout, stderr io.Writer) int {
	vals, flags, pos, err := parseValueFlagAndPositionals(
		args,
		map[string]bool{"--concurrency": true, "--timeout": true},
		map[string]bool{"--dry-run": true, "--leftovers": true, "--json": true},
	)
	if err != nil {
		fmt.Fprintln(stderr, err.Error())
		return 2
	}
	if len(pos) != 1 || strings.TrimSpace(pos[0]) == "" {
		fmt.Fprintln(stderr, "Expected: apply-list <file.sakenlist|preset-id> [--dry-run] [--leftovers] [--concurrency <1..4>] [--timeout <sec>] [--json]")
		return 2
	}

	target := strings.TrimSpace(pos[0])
	preset, isBuiltIn := system.FindBuiltInPreset(target)
	if !isBuiltIn {
		info, statErr := os.Stat(target)
		if statErr != nil || info.IsDir() {
			fmt.Fprintf(stderr, "Preset file or built-in preset ID not found: %s\n", target)
			return 2
		}
		if info.Size() > 2*1024*1024 {
			fmt.Fprintln(stderr, "Preset file exceeds 2 MB limit")
			return 2
		}
		raw, readErr := os.ReadFile(target)
		if readErr != nil {
			fmt.Fprintf(stderr, "Failed to read preset file: %v\n", readErr)
			return 2
		}
		parsed, parseErr := system.ParsePresetListJSON(raw)
		if parseErr != nil {
			fmt.Fprintf(stderr, "Invalid preset file: %v\n", parseErr)
			return 2
		}
		preset = parsed
	}

	cfg := app.GetSettings()
	concurrency := cfg.BatchMaxConcurrency
	if concurrency < 1 || concurrency > 4 {
		concurrency = 2
	}
	if rawConc, ok := vals["--concurrency"]; ok {
		n, convErr := strconv.Atoi(strings.TrimSpace(rawConc))
		if convErr != nil || n < 1 || n > 4 {
			fmt.Fprintln(stderr, "--concurrency must be an integer between 1 and 4")
			return 2
		}
		concurrency = n
	}

	timeoutSec := cfg.UninstallTimeoutSec
	if timeoutSec < 0 {
		timeoutSec = 120
	}
	if rawTimeout, ok := vals["--timeout"]; ok {
		n, convErr := strconv.Atoi(strings.TrimSpace(rawTimeout))
		if convErr != nil || n < 0 || n > 600 {
			fmt.Fprintln(stderr, "--timeout must be an integer between 0 and 600")
			return 2
		}
		timeoutSec = n
	}

	allApps, err := app.provider.GetInstalledApps(context.Background())
	if err != nil {
		fmt.Fprintf(stderr, "Failed to inspect installed apps: %v\n", err)
		return 1
	}

	match := system.EvaluateUninstallPreset(allApps, preset)
	if len(match.RuleErrors) > 0 {
		fmt.Fprintf(stderr, "Preset contains invalid rules: %s\n", strings.Join(match.RuleErrors, "; "))
		return 2
	}

	if flags["--dry-run"] {
		if flags["--json"] {
			return writeJSONLine(stdout, struct {
				DryRun bool                       `json:"dryRun"`
				Preset system.UninstallPresetList `json:"preset"`
				Match  system.PresetMatchResult   `json:"match"`
			}{DryRun: true, Preset: preset, Match: match})
		}
		fmt.Fprintf(stdout, "[dry-run] Preset: %s (%d matched app(s), %d quiet-ready)\n", preset.Name, len(match.MatchedApps), match.QuietCount)
		for _, item := range match.MatchedApps {
			fmt.Fprintf(stdout, "  - %-38s | quiet=%v | %s\n", item.Name, item.HasQuietUninstall, item.Publisher)
		}
		return 0
	}

	if len(match.MatchedApps) == 0 {
		if flags["--json"] {
			return writeJSONLine(stdout, struct {
				Preset system.UninstallPresetList `json:"preset"`
				Match  system.PresetMatchResult   `json:"match"`
			}{Preset: preset, Match: match})
		}
		fmt.Fprintf(stdout, "Preset %q matched 0 installed applications.\n", preset.Name)
		return 0
	}

	batchRes, batchErr := app.BatchUninstallApps(system.BatchUninstallRequest{
		Apps:           match.MatchedApps,
		Quiet:          true,
		CreateBackup:   cfg.CreateRegistryBackup,
		MaxConcurrency: concurrency,
		TimeoutSeconds: timeoutSec,
		RunHooks:       true,
	})
	if batchErr != nil {
		fmt.Fprintf(stderr, "Batch uninstall failed: %v\n", batchErr)
		return 1
	}

	var leftoverRes system.CleanResult
	scanLeftovers := flags["--leftovers"] || preset.ScanLeftovers
	if scanLeftovers && (len(batchRes.CompletedAppIDs) > 0 || len(batchRes.TerminatedAppIDs) > 0) {
		doneSet := make(map[string]struct{}, len(batchRes.CompletedAppIDs)+len(batchRes.TerminatedAppIDs))
		for _, id := range batchRes.CompletedAppIDs {
			doneSet[id] = struct{}{}
		}
		for _, id := range batchRes.TerminatedAppIDs {
			doneSet[id] = struct{}{}
		}
		var doneApps []system.InstalledApp
		for _, item := range match.MatchedApps {
			if _, ok := doneSet[item.ID]; ok {
				doneApps = append(doneApps, item)
			}
		}
		if len(doneApps) > 0 {
			if scanned, scanErr := app.provider.ScanBatchLeftovers(context.Background(), doneApps, "moderate"); scanErr == nil {
				var safeLeftovers []system.LeftoverItem
				for _, lf := range scanned {
					if lf.Risk == system.RiskSafe {
						safeLeftovers = append(safeLeftovers, lf)
					}
				}
				if len(safeLeftovers) > 0 {
					leftoverRes, _ = app.provider.RemoveLeftovers(
						context.Background(),
						safeLeftovers,
						app.backupDir(),
						cfg.CreateRegistryBackup,
						preset.Name,
					)
				}
			}
		}
	}

	if flags["--json"] {
		return writeJSONLine(stdout, struct {
			Preset    system.UninstallPresetList  `json:"preset"`
			Match     system.PresetMatchResult    `json:"match"`
			Batch     system.BatchUninstallResult `json:"batch"`
			Leftovers system.CleanResult          `json:"leftovers"`
		}{Preset: preset, Match: match, Batch: batchRes, Leftovers: leftoverRes})
	}

	fmt.Fprintf(
		stdout,
		"Applied preset %q: %d completed, %d terminated, %d failed, %d leftovers cleaned (%d bytes freed)\n",
		preset.Name,
		len(batchRes.CompletedAppIDs),
		len(batchRes.TerminatedAppIDs),
		len(batchRes.FailedErrors),
		leftoverRes.RemovedCount,
		leftoverRes.FreedBytes,
	)
	if len(batchRes.FailedErrors) > 0 {
		return 1
	}
	return 0
}

func runCLIMove(args []string, app *App, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, "Missing subcommand for move (expected: list, app, or restore)")
		return 2
	}
	sub := strings.ToLower(strings.TrimSpace(args[0]))
	switch sub {
	case "list":
		_, flags, _, err := parseValueFlagAndPositionals(args[1:], map[string]bool{}, map[string]bool{"--json": true})
		if err != nil {
			fmt.Fprintln(stderr, err.Error())
			return 2
		}
		drives, driveErr := app.ListDriveVolumes()
		if driveErr != nil {
			fmt.Fprintf(stderr, "Failed to list drives: %v\n", driveErr)
			return 1
		}
		moved, moveErr := app.ListMovedApps()
		if moveErr != nil {
			fmt.Fprintf(stderr, "Failed to read moved apps: %v\n", moveErr)
			return 1
		}
		if flags["--json"] {
			return writeJSONLine(stdout, struct {
				Drives    []system.DriveVolumeInfo `json:"drives"`
				MovedApps []system.MovedAppRecord  `json:"movedApps"`
			}{Drives: drives, MovedApps: moved})
		}
		fmt.Fprintln(stdout, "Drives:")
		for _, d := range drives {
			fmt.Fprintf(stdout, "  %s %-18s | %-6s | junction=%v\n", d.Letter, d.Label, d.FileSystem, d.SupportsJunction)
		}
		fmt.Fprintf(stdout, "Moved Apps (%d):\n", len(moved))
		for _, m := range moved {
			fmt.Fprintf(stdout, "  %s | %s -> %s | healthy=%v\n", m.ID, m.OriginalPath, m.TargetPath, m.JunctionHealthy)
		}
		return 0

	case "app":
		vals, flags, pos, err := parseValueFlagAndPositionals(
			args[1:],
			map[string]bool{"--to": true},
			map[string]bool{"--dry-run": true, "--no-stop": true, "--json": true},
		)
		if err != nil {
			fmt.Fprintln(stderr, err.Error())
			return 2
		}
		if len(pos) != 1 || strings.TrimSpace(pos[0]) == "" {
			fmt.Fprintln(stderr, "Expected: move app <sourcePath> [--to <targetRoot>] [--dry-run] [--no-stop] [--json]")
			return 2
		}
		req := system.AppMoveRequest{
			SourcePath:    pos[0],
			TargetRoot:    vals["--to"],
			StopProcesses: !flags["--no-stop"],
		}
		preview := app.PreviewAppMove(req)
		if flags["--dry-run"] {
			if flags["--json"] {
				return writeJSONLine(stdout, struct {
					DryRun  bool                  `json:"dryRun"`
					Preview system.AppMovePreview `json:"preview"`
				}{DryRun: true, Preview: preview})
			}
			fmt.Fprintf(stdout, "[dry-run] %s -> %s (canMove=%v, files=%d, bytes=%d)\n",
				preview.SourcePath, preview.TargetPath, preview.CanMove, preview.FileCount, preview.SourceBytes)
			if preview.BlockReason != "" {
				fmt.Fprintf(stdout, "Blocked: %s\n", preview.BlockReason)
			}
			return 0
		}
		res, moveErr := app.MoveAppFolder(req)
		if moveErr != nil {
			fmt.Fprintf(stderr, "Move failed: %v\n", moveErr)
			return 1
		}
		if flags["--json"] {
			return writeJSONLine(stdout, res)
		}
		fmt.Fprintf(stdout, "Moved %s -> %s (%d files, %d bytes, id=%s)\n",
			res.Record.OriginalPath, res.Record.TargetPath, res.CopiedFiles, res.CopiedBytes, res.Record.ID)
		return 0

	case "restore":
		_, flags, pos, err := parseValueFlagAndPositionals(
			args[1:],
			map[string]bool{},
			map[string]bool{"--no-stop": true, "--json": true},
		)
		if err != nil {
			fmt.Fprintln(stderr, err.Error())
			return 2
		}
		if len(pos) != 1 || strings.TrimSpace(pos[0]) == "" {
			fmt.Fprintln(stderr, "Expected: move restore <recordId|originalPath> [--no-stop] [--json]")
			return 2
		}
		res, restErr := app.RestoreMovedApp(pos[0], !flags["--no-stop"])
		if restErr != nil {
			fmt.Fprintf(stderr, "Restore failed: %v\n", restErr)
			return 1
		}
		if flags["--json"] {
			return writeJSONLine(stdout, res)
		}
		fmt.Fprintf(stdout, "Restored %s (%d files, %d bytes)\n", res.Record.OriginalPath, res.CopiedFiles, res.CopiedBytes)
		return 0

	default:
		fmt.Fprintf(stderr, "Unknown move subcommand: %s\n", sub)
		return 2
	}
}

func runCLITasks(args []string, app *App, stdout, stderr io.Writer) int {
	if len(args) == 0 || !strings.EqualFold(strings.TrimSpace(args[0]), "list") {
		fmt.Fprintln(stderr, "Expected: tasks list [--orphaned] [--query <text>] [--json]")
		return 2
	}
	vals, flags, _, err := parseValueFlagAndPositionals(
		args[1:],
		map[string]bool{"--query": true},
		map[string]bool{"--orphaned": true, "--json": true},
	)
	if err != nil {
		fmt.Fprintln(stderr, err.Error())
		return 2
	}
	allTasks, err := app.GetScheduledTasks()
	if err != nil {
		fmt.Fprintf(stderr, "Failed to inspect scheduled tasks: %v\n", err)
		return 1
	}

	q := strings.ToLower(strings.TrimSpace(vals["--query"]))
	orphanedOnly := flags["--orphaned"]
	filtered := make([]system.ScheduledTaskItem, 0, len(allTasks))
	for _, item := range allTasks {
		if orphanedOnly && !item.IsOrphaned {
			continue
		}
		if q != "" {
			haystack := strings.ToLower(item.Name + " " + item.TaskPath + " " + item.Author + " " + item.Command)
			if !strings.Contains(haystack, q) {
				continue
			}
		}
		filtered = append(filtered, item)
	}
	if flags["--json"] {
		return writeJSONLine(stdout, filtered)
	}
	for _, item := range filtered {
		fmt.Fprintf(stdout, "%-32s | enabled=%-5v | orphaned=%-5v | %s\n", item.Name, item.Enabled, item.IsOrphaned, item.TaskPath)
	}
	fmt.Fprintf(stdout, "Total: %d scheduled task(s)\n", len(filtered))
	return 0
}

func runCLIContextMenu(args []string, app *App, stdout, stderr io.Writer) int {
	if len(args) == 0 || !strings.EqualFold(strings.TrimSpace(args[0]), "list") {
		fmt.Fprintln(stderr, "Expected: context-menu list [--orphaned] [--scope <file|folder|background|drive>] [--query <text>] [--json]")
		return 2
	}
	vals, flags, _, err := parseValueFlagAndPositionals(
		args[1:],
		map[string]bool{"--query": true, "--scope": true},
		map[string]bool{"--orphaned": true, "--json": true},
	)
	if err != nil {
		fmt.Fprintln(stderr, err.Error())
		return 2
	}
	allItems, err := app.GetContextMenuItems()
	if err != nil {
		fmt.Fprintf(stderr, "Failed to inspect Explorer context menu entries: %v\n", err)
		return 1
	}

	q := strings.ToLower(strings.TrimSpace(vals["--query"]))
	scopeFilter := strings.ToLower(strings.TrimSpace(vals["--scope"]))
	orphanedOnly := flags["--orphaned"]
	filtered := make([]system.ContextMenuItem, 0, len(allItems))
	for _, item := range allItems {
		if scopeFilter != "" && !strings.EqualFold(item.Scope, scopeFilter) {
			continue
		}
		if orphanedOnly && !item.IsOrphaned {
			continue
		}
		if q != "" {
			haystack := strings.ToLower(item.Name + " " + item.Publisher + " " + item.RegistryKey + " " + item.BinaryPath)
			if !strings.Contains(haystack, q) {
				continue
			}
		}
		filtered = append(filtered, item)
	}
	if flags["--json"] {
		return writeJSONLine(stdout, filtered)
	}
	for _, item := range filtered {
		fmt.Fprintf(stdout, "%-10s | %-7s | %-28s | enabled=%-5v | %s\n", item.Scope, item.Kind, item.Name, item.Enabled, item.RegistryKey)
	}
	fmt.Fprintf(stdout, "Total: %d context menu item(s)\n", len(filtered))
	return 0
}

func runCLITraces(args []string, app *App, stdout, stderr io.Writer) int {
	if len(args) == 0 || !strings.EqualFold(strings.TrimSpace(args[0]), "list") {
		fmt.Fprintln(stderr, "Expected: traces list [--json]")
		return 2
	}
	_, flags, _, err := parseValueFlagAndPositionals(args[1:], map[string]bool{}, map[string]bool{"--json": true})
	if err != nil {
		fmt.Fprintln(stderr, err.Error())
		return 2
	}
	traces, err := app.ListInstallTraces()
	if err != nil {
		fmt.Fprintf(stderr, "Failed to read install traces: %v\n", err)
		return 1
	}
	if flags["--json"] {
		return writeJSONLine(stdout, traces)
	}
	for _, tr := range traces {
		fmt.Fprintf(stdout, "%-24s | %-30s | %d items\n", tr.ID, tr.Name, len(tr.Items))
	}
	fmt.Fprintf(stdout, "Total: %d saved install trace(s)\n", len(traces))
	return 0
}

func runCLIAutoPilot(args []string, app *App, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, "Missing subcommand for autopilot (expected: status or run)")
		return 2
	}
	sub := strings.ToLower(strings.TrimSpace(args[0]))
	_, flags, _, err := parseValueFlagAndPositionals(
		args[1:],
		map[string]bool{},
		map[string]bool{"--dry-run": true, "--scheduled": true, "--no-elevate": true, "--json": true},
	)
	if err != nil {
		fmt.Fprintln(stderr, err.Error())
		return 2
	}

	switch sub {
	case "status":
		state, stErr := app.GetAutoPilotState()
		if stErr != nil {
			fmt.Fprintf(stderr, "Failed to read Auto-Pilot state: %v\n", stErr)
			return 1
		}
		if flags["--json"] {
			return writeJSONLine(stdout, state)
		}
		fmt.Fprintf(stdout, "Auto-Pilot enabled=%v mode=%s frequency=%s taskInstalled=%v nextRun=%s lifetimeFreed=%d\n",
			state.Config.Enabled, state.Config.Mode, state.Config.Frequency, state.TaskInstalled, state.NextRunTime, state.TotalLifetimeFreed)
		return 0

	case "run":
		app.autoPilotMu.Lock()
		store, loadErr := app.loadAutoPilotStoreLocked()
		app.autoPilotMu.Unlock()
		if loadErr != nil {
			fmt.Fprintf(stderr, "Failed to load Auto-Pilot config: %v\n", loadErr)
			return 1
		}
		trigger := "cli"
		if flags["--scheduled"] {
			trigger = "scheduled"
		}
		rec, runErr := app.executeAutoPilot(context.Background(), store.Config, trigger, flags["--dry-run"])
		if flags["--json"] {
			if code := writeJSONLine(stdout, rec); code != 0 {
				return code
			}
			if runErr != nil {
				return 1
			}
			return 0
		}
		if runErr != nil {
			fmt.Fprintf(stderr, "Auto-Pilot %s failed: %v\n", trigger, runErr)
			return 1
		}
		fmt.Fprintf(stdout, "Auto-Pilot %s (%s): status=%s reclaimable=%d freed=%d removed=%d\n",
			trigger, rec.Mode, rec.Status, rec.ReclaimableBytes, rec.FreedBytes, rec.RemovedFiles)
		return 0

	default:
		fmt.Fprintf(stderr, "Unknown autopilot subcommand: %s\n", sub)
		return 2
	}
}
