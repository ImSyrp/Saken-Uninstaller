//go:build windows

package system

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows/registry"
)

const firewallRulesRegPath = `HKLM\SYSTEM\CurrentControlSet\Services\SharedAccess\Parameters\FirewallPolicy\FirewallRules`

type regScanRoot struct {
	key   registry.Key
	label string
	base  string
}

func extractRegistryVendorNames(publisher string) []string {
	vendorNames := make([]string, 0, 2)
	if rawPub := strings.TrimSpace(publisher); len(rawPub) >= 4 {
		if _, isStop := tokenStopWords[strings.ToLower(rawPub)]; !isStop {
			vendorNames = append(vendorNames, rawPub)
		}
	}
	if cleanedPub := cleanVendorName(publisher); cleanedPub != "" && !strings.EqualFold(cleanedPub, strings.TrimSpace(publisher)) {
		vendorNames = append(vendorNames, cleanedPub)
	}
	return vendorNames
}

func scanSoftwareRegistryRoots(
	ctx context.Context,
	roots []regScanRoot,
	vendorNames []string,
	matchCtx leftoverMatchContext,
	addItem func(LeftoverItem),
) {
	for _, r := range roots {
		if ctx != nil && ctx.Err() != nil {
			return
		}
		for _, tok := range matchCtx.appTokens {
			if isOrphanRegistryWhitelisted(tok) || isOrphanWhitelistedName(tok) {
				continue
			}
			candidate := r.base + `\` + tok
			fullPath := r.label + `\` + candidate
			if !isProtectedRegistryKey(fullPath) {
				if k, err := registry.OpenKey(r.key, candidate, registry.QUERY_VALUE); err == nil {
					_ = k.Close()
					addItem(LeftoverItem{
						Kind:   LeftoverRegistry,
						Path:   fullPath,
						Risk:   RiskReview,
						Reason: "Matching software registry key",
					})
				}
			}

			for _, pub := range vendorNames {
				vendorCandidate := r.base + `\` + pub + `\` + tok
				vendorFullPath := r.label + `\` + vendorCandidate
				if isProtectedRegistryKey(vendorFullPath) {
					continue
				}
				if k, err := registry.OpenKey(r.key, vendorCandidate, registry.QUERY_VALUE); err == nil {
					_ = k.Close()
					addItem(LeftoverItem{
						Kind:   LeftoverRegistry,
						Path:   vendorFullPath,
						Risk:   RiskReview,
						Reason: "Matching vendor software registry key",
					})
				}
			}
		}
	}
}

func scanClientsRegistryRoot(
	ctx context.Context,
	root registry.Key,
	subPath string,
	fullPrefix string,
	matchCtx leftoverMatchContext,
	addItem func(LeftoverItem),
) {
	clientsRoot, err := registry.OpenKey(root, subPath, registry.ENUMERATE_SUB_KEYS)
	if err != nil {
		return
	}
	defer clientsRoot.Close()

	cats, err := clientsRoot.ReadSubKeyNames(0)
	if err != nil {
		return
	}
	for _, cat := range cats {
		catKey, openErr := registry.OpenKey(clientsRoot, cat, registry.ENUMERATE_SUB_KEYS)
		if openErr != nil {
			continue
		}
		clients, _ := catKey.ReadSubKeyNames(0)
		for _, client := range clients {
			if ctx != nil && ctx.Err() != nil {
				_ = catKey.Close()
				return
			}
			if matchRegistryHandlerSubkey(catKey, client, matchCtx) {
				addItem(LeftoverItem{
					Kind:   LeftoverRegistry,
					Path:   fullPrefix + `\` + cat + `\` + client,
					Risk:   RiskSafe,
					Reason: "Application client registration pointing to uninstalled target",
				})
			}
		}
		_ = catKey.Close()
	}
}

func scanLeftoverRegistryDirect(ctx context.Context, app InstalledApp, matchCtx leftoverMatchContext, addItem func(LeftoverItem)) {
	if app.RegistryKey != "" {
		if root, _, subKey, err := parseRegistryPath(app.RegistryKey); err == nil {
			if k, openErr := registry.OpenKey(root, subKey, registry.QUERY_VALUE); openErr == nil {
				_ = k.Close()
				addItem(LeftoverItem{
					Kind:   LeftoverRegistry,
					Path:   app.RegistryKey,
					Risk:   RiskSafe,
					Reason: "Remaining uninstall registry key",
				})
			}
		}
	}

	if matchCtx.level == "safe" {
		return
	}

	roots := []regScanRoot{
		{registry.CURRENT_USER, "HKCU", `Software`},
		{registry.LOCAL_MACHINE, "HKLM", `SOFTWARE`},
		{registry.LOCAL_MACHINE, "HKLM", `SOFTWARE\WOW6432Node`},
	}
	scanSoftwareRegistryRoots(ctx, roots, extractRegistryVendorNames(app.Publisher), matchCtx, addItem)
}

func scanSecondaryUserRegistry(
	ctx context.Context,
	app InstalledApp,
	profiles []windowsUserProfile,
	matchCtx leftoverMatchContext,
	addItem func(LeftoverItem),
) {
	if len(profiles) == 0 {
		return
	}

	uninstallLeaf := ""
	normReg := normalizeRegKeyPath(app.RegistryKey)
	const hkcuUninstallPrefix = `hkcu\software\microsoft\windows\currentversion\uninstall\`
	if strings.HasPrefix(normReg, hkcuUninstallPrefix) {
		trimmed := strings.TrimSpace(app.RegistryKey)
		if idx := strings.LastIndex(trimmed, `\`); idx >= 0 && idx+1 < len(trimmed) {
			leaf := strings.TrimSpace(trimmed[idx+1:])
			if leaf != "" && !strings.Contains(leaf, `\`) {
				uninstallLeaf = leaf
			}
		}
	}

	vendorNames := extractRegistryVendorNames(app.Publisher)

	for _, prof := range profiles {
		if ctx != nil && ctx.Err() != nil {
			return
		}
		if !prof.HiveLoaded {
			continue
		}
		userAdd := withAccountTag(prof.Username, addItem)

		if uninstallLeaf != "" {
			subKey := prof.SID + `\Software\Microsoft\Windows\CurrentVersion\Uninstall\` + uninstallLeaf
			fullPath := `HKU\` + subKey
			if !isProtectedRegistryKey(fullPath) {
				if k, err := registry.OpenKey(registry.USERS, subKey, registry.QUERY_VALUE); err == nil {
					_ = k.Close()
					userAdd(LeftoverItem{
						Kind:   LeftoverRegistry,
						Path:   fullPath,
						Risk:   RiskSafe,
						Reason: "Remaining uninstall registry key",
					})
				}
			}
		}

		if matchCtx.level == "safe" {
			continue
		}

		scanSoftwareRegistryRoots(ctx, []regScanRoot{{registry.USERS, "HKU", prof.SID + `\Software`}}, vendorNames, matchCtx, userAdd)
		scanClientsRegistryRoot(ctx, registry.USERS, prof.SID+`\Software\Clients`, `HKU\`+prof.SID+`\Software\Clients`, matchCtx, userAdd)
	}
}

func scanLeftoverRegistry(ctx context.Context, app InstalledApp, matchCtx leftoverMatchContext, addItem func(LeftoverItem)) {
	scanLeftoverRegistryDirect(ctx, app, matchCtx, addItem)
	if matchCtx.level == "safe" {
		return
	}

	// Scan HKCU\Software\Clients\<Category>\<ClientName> for mail/media/browser handler registrations.
	scanClientsRegistryRoot(ctx, registry.CURRENT_USER, `Software\Clients`, `HKCU\Software\Clients`, matchCtx, addItem)
}

func scanLeftoverClassesAndProtocols(ctx context.Context, matchCtx leftoverMatchContext, addItem func(LeftoverItem)) {
	if len(matchCtx.appRootDirs) == 0 && len(matchCtx.exePaths) == 0 {
		return
	}

	type classesHive struct {
		root  registry.Key
		label string
		sub   string
	}
	hives := []classesHive{
		{registry.CURRENT_USER, "HKCU", `Software\Classes`},
		{registry.LOCAL_MACHINE, "HKLM", `SOFTWARE\Classes`},
	}

	for _, hive := range hives {
		if ctx.Err() != nil {
			return
		}
		parent, err := registry.OpenKey(hive.root, hive.sub, registry.ENUMERATE_SUB_KEYS)
		if err != nil {
			continue
		}
		names, err := parent.ReadSubKeyNames(0)
		if err != nil {
			_ = parent.Close()
			continue
		}

		matchedProgIDs := make(map[string]struct{})
		for _, subName := range names {
			if ctx.Err() != nil {
				_ = parent.Close()
				return
			}
			lower := strings.ToLower(subName)
			if isProtectedClassRootEntry(lower) {
				continue
			}
			if strings.HasPrefix(subName, "{") && strings.HasSuffix(subName, "}") {
				continue
			}
			if strings.HasPrefix(lower, ".") {
				continue
			}
			fullPath := hive.label + `\` + hive.sub + `\` + subName
			if isProtectedRegistryKey(fullPath) {
				continue
			}
			if matchRegistryHandlerSubkey(parent, subName, matchCtx) {
				matchedProgIDs[lower] = struct{}{}
				reason := "ProgID / file class handler pointing to uninstalled app"
				if hasRegValue(parent, subName, "URL Protocol") {
					reason = fmt.Sprintf("URL Protocol (%s://) pointing to uninstalled app", subName)
				}
				addItem(LeftoverItem{
					Kind:   LeftoverRegistry,
					Path:   fullPath,
					Risk:   RiskSafe,
					Reason: reason,
				})
			}
		}

		if len(matchedProgIDs) > 0 {
			for _, subName := range names {
				if !strings.HasPrefix(subName, ".") {
					continue
				}
				if isProtectedClassRootEntry(subName) {
					continue
				}
				fullExtPath := hive.label + `\` + hive.sub + `\` + subName
				if isProtectedRegistryKey(fullExtPath) {
					continue
				}
				extKey, openErr := registry.OpenKey(parent, subName, registry.QUERY_VALUE)
				if openErr != nil {
					continue
				}
				progID, _, _ := extKey.GetStringValue("")
				_ = extKey.Close()
				if _, ok := matchedProgIDs[strings.ToLower(strings.TrimSpace(progID))]; ok {
					addItem(LeftoverItem{
						Kind:   LeftoverRegistry,
						Path:   fullExtPath,
						Risk:   RiskReview,
						Reason: fmt.Sprintf("File extension association referencing %s", progID),
					})
				}
			}
		}
		_ = parent.Close()
	}
}

func matchRegistryHandlerSubkey(parent registry.Key, subName string, matchCtx leftoverMatchContext) bool {
	for _, rel := range []string{
		subName + `\shell\open\command`,
		subName + `\shell\edit\command`,
		subName + `\DefaultIcon`,
		subName + `\Application`,
	} {
		k, err := registry.OpenKey(parent, rel, registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		val, _, valErr := k.GetStringValue("")
		iconVal, _, iconErr := k.GetStringValue("ApplicationIcon")
		_ = k.Close()
		if valErr == nil && matchCtx.matchesCommand(val) {
			return true
		}
		if iconErr == nil && matchCtx.matchesCommand(iconVal) {
			return true
		}
	}
	return false
}

func hasRegValue(parent registry.Key, subName, valueName string) bool {
	k, err := registry.OpenKey(parent, subName, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	_, _, err = k.GetValue(valueName, nil)
	return err == nil || err == registry.ErrShortBuffer
}

func scanLeftoverFirewallRules(ctx context.Context, matchCtx leftoverMatchContext, addItem func(LeftoverItem)) {
	if len(matchCtx.appRootDirs) == 0 && len(matchCtx.exePaths) == 0 {
		return
	}
	const subKey = `SYSTEM\CurrentControlSet\Services\SharedAccess\Parameters\FirewallPolicy\FirewallRules`
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, subKey, registry.QUERY_VALUE)
	if err != nil {
		return
	}
	defer k.Close()

	valNames, err := k.ReadValueNames(0)
	if err != nil {
		return
	}

	for _, valName := range valNames {
		if ctx.Err() != nil {
			return
		}
		valData, _, valErr := k.GetStringValue(valName)
		if valErr != nil {
			continue
		}
		if matchesFirewallRule(valName, valData, matchCtx) {
			details, summary := parseFirewallRuleDetails(valName, valData)
			addItem(LeftoverItem{
				Kind:      LeftoverFirewall,
				Path:      firewallRulesRegPath,
				ValueName: valName,
				ValueData: valData,
				Risk:      RiskSafe,
				Reason:    summary,
				Details:   details,
			})
		}
	}
}

func matchesFirewallRule(valName, valData string, matchCtx leftoverMatchContext) bool {
	for _, part := range strings.Split(valData, "|") {
		kv := strings.SplitN(part, "=", 2)
		if len(kv) == 2 && strings.EqualFold(strings.TrimSpace(kv[0]), "App") {
			if matchCtx.matchesPath(kv[1]) {
				return true
			}
		}
	}
	if idx := strings.LastIndex(valName, "}"); idx >= 0 && idx+1 < len(valName) {
		if matchCtx.matchesPath(valName[idx+1:]) {
			return true
		}
	}
	return matchCtx.matchesCommand(valName)
}

func parseFirewallRuleDetails(valName, valData string) ([]LeftoverDetailEntry, string) {
	attrs := make(map[string]string)
	for _, part := range strings.Split(valData, "|") {
		kv := strings.SplitN(part, "=", 2)
		if len(kv) == 2 {
			attrs[strings.ToLower(strings.TrimSpace(kv[0]))] = strings.TrimSpace(kv[1])
		}
	}

	proto := attrs["protocol"]
	switch proto {
	case "6":
		proto = "TCP"
	case "17":
		proto = "UDP"
	case "1":
		proto = "ICMPv4"
	case "58":
		proto = "ICMPv6"
	}

	ruleName := attrs["name"]
	if ruleName == "" {
		ruleName = valName
	}

	summaryParts := []string{"Windows Firewall Rule"}
	if ruleName != "" {
		summaryParts = append(summaryParts, ruleName)
	}
	if proto != "" || attrs["dir"] != "" || attrs["action"] != "" {
		summaryParts = append(summaryParts, strings.TrimSpace(strings.Join([]string{proto, attrs["dir"], attrs["action"]}, " · ")))
	}

	details := make([]LeftoverDetailEntry, 0, 6)
	for _, pair := range []struct {
		label string
		val   string
	}{
		{"Rule Name", ruleName},
		{"Application", attrs["app"]},
		{"Protocol", proto},
		{"Direction", attrs["dir"]},
		{"Action", attrs["action"]},
		{"Active", attrs["active"]},
	} {
		if pair.val != "" {
			details = append(details, LeftoverDetailEntry{
				Label:  pair.label,
				Detail: pair.val,
				Kind:   "attr",
			})
		}
	}
	return details, strings.Join(summaryParts, " · ")
}

func scanLeftoverAdvancedTraces(ctx context.Context, app InstalledApp, matchCtx leftoverMatchContext, addItem func(LeftoverItem)) {
	type valueTraceKey struct {
		root   registry.Key
		label  string
		subKey string
		reason string
	}

	valueLocations := []valueTraceKey{
		{registry.CURRENT_USER, "HKCU", `Software\Classes\Local Settings\Software\Microsoft\Windows\Shell\MuiCache`, "Windows MuiCache application name cache"},
		{registry.CURRENT_USER, "HKCU", `Software\Microsoft\Windows\CurrentVersion\Explorer\FeatureUsage\AppSwitched`, "Windows Start/Taskbar FeatureUsage trace"},
		{registry.CURRENT_USER, "HKCU", `Software\Microsoft\Windows\CurrentVersion\Explorer\FeatureUsage\AppBadgeUpdated`, "Windows badge FeatureUsage trace"},
		{registry.CURRENT_USER, "HKCU", `Software\Microsoft\Windows\CurrentVersion\Explorer\FeatureUsage\ShowJumpView`, "Windows jump-list FeatureUsage trace"},
		{registry.CURRENT_USER, "HKCU", `Software\Microsoft\Windows NT\CurrentVersion\AppCompatFlags\Compatibility Assistant\Store`, "Program Compatibility Assistant history entry"},
		{registry.CURRENT_USER, "HKCU", `Software\Microsoft\Windows NT\CurrentVersion\AppCompatFlags\Layers`, "Compatibility layer setting for uninstalled binary"},
		{registry.LOCAL_MACHINE, "HKLM", `SOFTWARE\Microsoft\Windows NT\CurrentVersion\AppCompatFlags\Layers`, "System-wide compatibility layer setting"},
		{registry.CURRENT_USER, "HKCU", `SOFTWARE\Microsoft\Windows\CurrentVersion\Run`, "Orphaned per-user Run startup entry"},
		{registry.LOCAL_MACHINE, "HKLM", `SOFTWARE\Microsoft\Windows\CurrentVersion\Run`, "Orphaned machine-wide Run startup entry"},
	}

	for _, loc := range valueLocations {
		if ctx.Err() != nil {
			return
		}
		k, err := registry.OpenKey(loc.root, loc.subKey, registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		valNames, err := k.ReadValueNames(0)
		if err == nil {
			for _, valName := range valNames {
				if valName == "" {
					continue
				}
				valData, _, _ := k.GetStringValue(valName)
				candidatePath := strings.TrimSuffix(strings.TrimSuffix(valName, ".FriendlyAppName"), ".ApplicationCompany")
				if idx := strings.LastIndex(candidatePath, `*`); idx >= 0 && idx+1 < len(candidatePath) {
					if suffix := candidatePath[idx+1:]; strings.Contains(suffix, `\`) {
						candidatePath = suffix
					}
				}
				if matchCtx.matchesPath(candidatePath) || matchCtx.matchesCommand(valData) {
					addItem(LeftoverItem{
						Kind:      LeftoverRegistryValue,
						Path:      loc.label + `\` + loc.subKey,
						ValueName: valName,
						ValueData: valData,
						Risk:      RiskReview,
						Reason:    loc.reason,
					})
				}
			}
		}
		_ = k.Close()
	}

	// Scan App Paths subkeys (HKLM / HKCU).
	for _, spec := range []struct {
		root  registry.Key
		label string
	}{
		{registry.LOCAL_MACHINE, "HKLM"},
		{registry.CURRENT_USER, "HKCU"},
	} {
		const appPathsSub = `SOFTWARE\Microsoft\Windows\CurrentVersion\App Paths`
		parent, err := registry.OpenKey(spec.root, appPathsSub, registry.ENUMERATE_SUB_KEYS)
		if err != nil {
			continue
		}
		if subs, err := parent.ReadSubKeyNames(0); err == nil {
			for _, sub := range subs {
				sk, openErr := registry.OpenKey(parent, sub, registry.QUERY_VALUE)
				if openErr != nil {
					continue
				}
				defVal, _, _ := sk.GetStringValue("")
				pathVal, _, _ := sk.GetStringValue("Path")
				_ = sk.Close()
				if matchCtx.matchesCommand(defVal) || matchCtx.matchesPath(pathVal) {
					addItem(LeftoverItem{
						Kind:   LeftoverRegistry,
						Path:   spec.label + `\` + appPathsSub + `\` + sub,
						Risk:   RiskReview,
						Reason: "Windows App Paths alias referencing uninstalled binary",
					})
				}
			}
		}
		_ = parent.Close()
	}

	// Scan TaskCache\Tree entries (skipping built-in Microsoft\Windows tree).
	const taskTreeSub = `SOFTWARE\Microsoft\Windows NT\CurrentVersion\Schedule\TaskCache\Tree`
	if treeRoot, err := registry.OpenKey(registry.LOCAL_MACHINE, taskTreeSub, registry.ENUMERATE_SUB_KEYS); err == nil {
		scanTaskCacheSubtree(ctx, treeRoot, `HKLM\`+taskTreeSub, 0, matchCtx, addItem)
		_ = treeRoot.Close()
	}

	scanRunMRULeftovers(ctx, matchCtx, addItem)
	scanRecentDocsExeLeftovers(ctx, matchCtx, addItem)
}

func scanRunMRULeftovers(ctx context.Context, matchCtx leftoverMatchContext, addItem func(LeftoverItem)) {
	if ctx.Err() != nil {
		return
	}
	const runMRUSub = `Software\Microsoft\Windows\CurrentVersion\Explorer\RunMRU`
	k, err := registry.OpenKey(registry.CURRENT_USER, runMRUSub, registry.QUERY_VALUE)
	if err != nil {
		return
	}
	defer k.Close()

	valNames, err := k.ReadValueNames(0)
	if err != nil {
		return
	}
	for _, valName := range valNames {
		if ctx.Err() != nil {
			return
		}
		if valName == "" || strings.EqualFold(valName, "MRUList") {
			continue
		}
		rawCmd, _, valErr := k.GetStringValue(valName)
		if valErr != nil {
			continue
		}
		cleanCmd := strings.TrimSuffix(strings.TrimSpace(rawCmd), `\1`)
		if cleanCmd == "" {
			continue
		}
		if matchCtx.matchesExeReference(cleanCmd) {
			addItem(LeftoverItem{
				Kind:      LeftoverRegistryValue,
				Path:      `HKCU\` + runMRUSub,
				ValueName: valName,
				ValueData: cleanCmd,
				Risk:      RiskReview,
				Reason:    "Windows Run (Win+R) RunMRU history trace referencing uninstalled app",
			})
		}
	}
}

func scanRecentDocsExeLeftovers(ctx context.Context, matchCtx leftoverMatchContext, addItem func(LeftoverItem)) {
	if ctx.Err() != nil {
		return
	}
	const recentExeSub = `Software\Microsoft\Windows\CurrentVersion\Explorer\RecentDocs\.exe`
	k, err := registry.OpenKey(registry.CURRENT_USER, recentExeSub, registry.QUERY_VALUE)
	if err != nil {
		return
	}
	defer k.Close()

	valNames, err := k.ReadValueNames(0)
	if err != nil {
		return
	}
	for _, valName := range valNames {
		if ctx.Err() != nil {
			return
		}
		if valName == "" || strings.EqualFold(valName, "MRUListEx") {
			continue
		}
		raw, _, valErr := k.GetBinaryValue(valName)
		if valErr != nil || len(raw) < 2 {
			continue
		}
		decoded := decodeRecentDocsEntry(raw)
		if decoded == "" {
			continue
		}
		if matchCtx.matchesExeReference(decoded) {
			addItem(LeftoverItem{
				Kind:      LeftoverRegistryValue,
				Path:      `HKCU\` + recentExeSub,
				ValueName: valName,
				ValueData: decoded,
				Risk:      RiskReview,
				Reason:    "Windows RecentDocs\\.exe history trace referencing uninstalled executable",
			})
		}
	}
}

func decodeRecentDocsEntry(raw []byte) string {
	return readUTF16Z(raw)
}

func filterRunMRUList(mruList, removedName string) string {
	if mruList == "" || removedName == "" {
		return mruList
	}
	target := strings.ToLower(removedName)
	var b strings.Builder
	b.Grow(len(mruList))
	for _, r := range mruList {
		if strings.ToLower(string(r)) == target {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

func scanTaskCacheSubtree(
	ctx context.Context,
	key registry.Key,
	fullPath string,
	depth int,
	matchCtx leftoverMatchContext,
	addItem func(LeftoverItem),
) {
	if depth > 2 || ctx.Err() != nil {
		return
	}
	subs, err := key.ReadSubKeyNames(0)
	if err != nil {
		return
	}
	for _, sub := range subs {
		lower := strings.ToLower(sub)
		if depth == 0 && (lower == "microsoft") {
			continue
		}
		childPath := fullPath + `\` + sub
		if _, matched := matchFolderTokens(sub, matchCtx.tokens, matchCtx.exactTargets); matched {
			addItem(LeftoverItem{
				Kind:   LeftoverRegistry,
				Path:   childPath,
				Risk:   RiskReview,
				Reason: "Windows TaskCache registry entry matching uninstalled app",
			})
			continue
		}
		if child, openErr := registry.OpenKey(key, sub, registry.ENUMERATE_SUB_KEYS); openErr == nil {
			scanTaskCacheSubtree(ctx, child, childPath, depth+1, matchCtx, addItem)
			_ = child.Close()
		}
	}
}

func scanLeftoverServices(ctx context.Context, app InstalledApp, exactTargets map[string]struct{}, addItem func(LeftoverItem)) {
	const servicesRoot = `SYSTEM\CurrentControlSet\Services`
	parent, err := registry.OpenKey(registry.LOCAL_MACHINE, servicesRoot, registry.QUERY_VALUE|registry.ENUMERATE_SUB_KEYS)
	if err != nil {
		return
	}
	defer parent.Close()

	names, err := parent.ReadSubKeyNames(0)
	if err != nil {
		return
	}

	normInstall := normalizeWinPath(app.InstallLocation)
	hasInstallLoc := normInstall != "" && !isProtectedPath(normInstall)

	for _, svcName := range names {
		if ctx.Err() != nil {
			return
		}
		sub, openErr := registry.OpenKey(parent, svcName, registry.QUERY_VALUE)
		if openErr != nil {
			continue
		}
		imagePath, _, imgErr := sub.GetStringValue("ImagePath")
		displayName, _, _ := sub.GetStringValue("DisplayName")
		_ = sub.Close()
		if imgErr != nil || strings.TrimSpace(imagePath) == "" {
			continue
		}

		exe, _ := parseWindowsCommand(expandWindowsEnv(imagePath))
		normExe := normalizeWinPath(exe)

		if hasInstallLoc && normExe != "" && strings.HasPrefix(normExe, normInstall+`\`) {
			addItem(LeftoverItem{
				Kind:   LeftoverService,
				Path:   svcName,
				Risk:   RiskReview,
				Reason: fmt.Sprintf("Service binary points inside %s", app.InstallLocation),
			})
			continue
		}

		if filepath.IsAbs(exe) {
			_, svcMatch := exactTargets[strings.ToLower(svcName)]
			_, dispMatch := exactTargets[strings.ToLower(strings.TrimSpace(displayName))]
			if svcMatch || dispMatch {
				if _, statErr := os.Stat(exe); os.IsNotExist(statErr) {
					addItem(LeftoverItem{
						Kind:   LeftoverService,
						Path:   svcName,
						Risk:   RiskReview,
						Reason: "Orphaned Windows service with missing executable",
					})
				}
			}
		}
	}
}
