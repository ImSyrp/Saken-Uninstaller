//go:build windows

package system

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

var contextMenuScopes = []struct {
	scope   string
	shell   string
	shellex string
}{
	{scope: "file", shell: `Software\Classes\*\shell`, shellex: `Software\Classes\*\shellex\ContextMenuHandlers`},
	{scope: "folder", shell: `Software\Classes\Directory\shell`, shellex: `Software\Classes\Directory\shellex\ContextMenuHandlers`},
	{scope: "background", shell: `Software\Classes\Directory\Background\shell`, shellex: `Software\Classes\Directory\Background\shellex\ContextMenuHandlers`},
	{scope: "drive", shell: `Software\Classes\Drive\shell`, shellex: `Software\Classes\Drive\shellex\ContextMenuHandlers`},
}

var protectedShellVerbNames = map[string]struct{}{
	"open":              {},
	"openwith":          {},
	"open with":         {},
	"runas":             {},
	"runasuser":         {},
	"print":             {},
	"printto":           {},
	"explore":           {},
	"find":              {},
	"cmd":               {},
	"powershell":        {},
	"updateencryption":  {},
	"pintostartscreen":  {},
	"troubleshoot":      {},
	"windows.share":     {},
	"windows.burn":      {},
	"windows.play":      {},
	"windows.slideshow": {},
}

var protectedShellHandlerNames = map[string]struct{}{
	"openwith":         {},
	"open with":        {},
	"sharing":          {},
	"modernsharing":    {},
	"sendto":           {},
	"new":              {},
	"encryptionmenu":   {},
	"offline files":    {},
	"copyaspathmenu":   {},
	"pintostartscreen": {},
	"epp":              {},
	"workfolders":      {},
}

var protectedShellHandlerDLLs = map[string]struct{}{
	"shell32.dll":          {},
	"windows.storage.dll":  {},
	"explorerframe.dll":    {},
	"ntshrui.dll":          {},
	"twext.dll":            {},
	"workfoldersshell.dll": {},
	"zipfldr.dll":          {},
	"cabview.dll":          {},
	"wpdshext.dll":         {},
	"cscui.dll":            {},
	"efsadu.dll":           {},
	"fvecpl.dll":           {},
	"appresolver.dll":      {},
	"syncui.dll":           {},
	"iacenc.dll":           {},
}

// expandWinEnvVars expands Windows %VAR% references case-insensitively.
func expandWinEnvVars(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if !strings.Contains(trimmed, "%") {
		return trimmed
	}
	envMap := make(map[string]string)
	for _, entry := range os.Environ() {
		if eq := strings.IndexByte(entry, '='); eq > 0 {
			envMap[strings.ToUpper(entry[:eq])] = entry[eq+1:]
		}
	}
	var out strings.Builder
	for i := 0; i < len(trimmed); {
		if trimmed[i] == '%' {
			if end := strings.IndexByte(trimmed[i+1:], '%'); end > 0 {
				name := strings.ToUpper(trimmed[i+1 : i+1+end])
				if val, ok := envMap[name]; ok {
					out.WriteString(val)
					i += end + 2
					continue
				}
			}
		}
		out.WriteByte(trimmed[i])
		i++
	}
	return out.String()
}

// extractContextMenuBinary isolates a local binary path (.exe/.dll/.cmd/.bat/.msc) from a command string.
func extractContextMenuBinary(rawCmd string) string {
	expanded := strings.TrimSpace(expandWinEnvVars(rawCmd))
	if expanded == "" {
		return ""
	}

	if strings.HasPrefix(expanded, `"`) {
		if end := strings.IndexByte(expanded[1:], '"'); end > 0 {
			return filepath.Clean(expanded[1 : 1+end])
		}
	}

	lower := strings.ToLower(expanded)
	for _, ext := range []string{".exe", ".dll", ".bat", ".cmd", ".msc", ".vbs", ".ps1"} {
		idx := strings.Index(lower, ext)
		if idx <= 0 {
			continue
		}
		end := idx + len(ext)
		if end == len(expanded) || expanded[end] == ' ' || expanded[end] == '\t' || expanded[end] == '"' {
			candidate := strings.TrimSpace(strings.Trim(expanded[:end], `"`))
			if filepath.IsAbs(candidate) {
				return filepath.Clean(candidate)
			}
			return candidate
		}
	}

	fields := strings.Fields(expanded)
	if len(fields) > 0 && filepath.IsAbs(fields[0]) {
		return filepath.Clean(fields[0])
	}
	return ""
}

func readBlockedCLSIDs(root registry.Key) map[string]bool {
	blocked := make(map[string]bool)
	k, err := registry.OpenKey(root, `Software\Microsoft\Windows\CurrentVersion\Shell Extensions\Blocked`, registry.QUERY_VALUE)
	if err != nil {
		return blocked
	}
	defer k.Close()

	names, err := k.ReadValueNames(0)
	if err != nil {
		return blocked
	}
	for _, name := range names {
		if msiGUIDRegexp.MatchString(name) {
			blocked[strings.ToLower(strings.TrimSpace(name))] = true
		}
	}
	return blocked
}

func resolveCLSIDInprocBinary(clsid string) string {
	trimmed := strings.TrimSpace(clsid)
	if !msiGUIDRegexp.MatchString(trimmed) {
		return ""
	}
	for _, view := range []uint32{registry.WOW64_64KEY, registry.WOW64_32KEY} {
		k, err := registry.OpenKey(registry.CLASSES_ROOT, `CLSID\`+trimmed+`\InprocServer32`, registry.QUERY_VALUE|view)
		if err != nil {
			continue
		}
		val, _, valErr := k.GetStringValue("")
		_ = k.Close()
		if valErr != nil {
			continue
		}
		expanded := strings.TrimSpace(strings.Trim(expandWinEnvVars(val), `"`))
		if expanded != "" {
			return filepath.Clean(expanded)
		}
	}
	return ""
}

func isLocalBinaryMissing(binaryPath string) bool {
	clean := strings.TrimSpace(strings.Trim(binaryPath, `"`))
	if clean == "" || !filepath.IsAbs(clean) || strings.HasPrefix(clean, `\\`) {
		return false
	}
	_, err := os.Stat(toExtendedWinPath(clean))
	return os.IsNotExist(err)
}

func classifyContextMenuSafety(item *ContextMenuItem) {
	lowerName := strings.ToLower(strings.TrimSpace(item.Name))
	lowerBin := strings.ToLower(strings.TrimSpace(item.BinaryPath))
	baseBin := strings.ToLower(filepath.Base(lowerBin))

	if item.Kind == "shell" {
		if _, core := protectedShellVerbNames[lowerName]; core {
			item.Safety = "protected"
			return
		}
	} else {
		if _, core := protectedShellHandlerNames[lowerName]; core {
			item.Safety = "protected"
			return
		}
		if _, coreDLL := protectedShellHandlerDLLs[baseBin]; coreDLL {
			item.Safety = "protected"
			return
		}
	}

	winDir, _ := normalizedWinDirAndDrive()
	if lowerBin != "" && winDir != "" && strings.HasPrefix(normalizeWinPath(lowerBin), winDir+`\`) {
		if strings.Contains(strings.ToLower(item.SignatureSigner), "microsoft") {
			item.Safety = "protected"
			return
		}
	}

	if item.IsOrphaned || strings.EqualFold(item.Hive, "HKCU") {
		item.Safety = "safe"
		return
	}
	if item.Kind == "shellex" && strings.EqualFold(item.Hive, "HKLM") {
		item.Safety = "caution"
		return
	}
	item.Safety = "safe"
}

func cleanShellVerbDisplayName(subKeyName, muiVerb, defaultVal string) string {
	for _, raw := range []string{muiVerb, defaultVal} {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" || strings.HasPrefix(trimmed, "@") {
			continue
		}
		return strings.ReplaceAll(trimmed, "&", "")
	}
	return subKeyName
}

func scanShellVerbsInKey(
	root registry.Key,
	hiveName string,
	subKey string,
	scope string,
	isElevated bool,
	sigCache map[string]FileSignatureInfo,
) []ContextMenuItem {
	parent, err := registry.OpenKey(root, subKey, registry.ENUMERATE_SUB_KEYS|registry.QUERY_VALUE)
	if err != nil {
		return nil
	}
	defer parent.Close()

	names, err := parent.ReadSubKeyNames(0)
	if err != nil {
		return nil
	}

	out := make([]ContextMenuItem, 0, len(names))
	for _, verb := range names {
		verbKeyPath := subKey + `\` + verb
		vk, openErr := registry.OpenKey(root, verbKeyPath, registry.QUERY_VALUE)
		if openErr != nil {
			continue
		}
		muiVerb, _, _ := vk.GetStringValue("MUIVerb")
		defVal, _, _ := vk.GetStringValue("")
		_, _, legErr := vk.GetValue("LegacyDisable", nil)
		_ = vk.Close()

		cmdStr := ""
		if ck, cmdErr := registry.OpenKey(root, verbKeyPath+`\command`, registry.QUERY_VALUE); cmdErr == nil {
			cmdStr, _, _ = ck.GetStringValue("")
			_ = ck.Close()
		}

		binPath := extractContextMenuBinary(cmdStr)
		orphaned := isLocalBinaryMissing(binPath)
		var sig FileSignatureInfo
		if binPath != "" && !orphaned && filepath.IsAbs(binPath) {
			if cached, ok := sigCache[strings.ToLower(binPath)]; ok {
				sig = cached
			} else {
				sig = VerifyFileSignature(binPath)
				sigCache[strings.ToLower(binPath)] = sig
			}
		}

		fullRegKey := hiveName + `\` + verbKeyPath
		item := ContextMenuItem{
			ID:              "cm:" + strings.ToLower(fullRegKey),
			Name:            cleanShellVerbDisplayName(verb, muiVerb, defVal),
			Scope:           scope,
			Kind:            "shell",
			Hive:            hiveName,
			RegistryKey:     fullRegKey,
			Command:         strings.TrimSpace(cmdStr),
			BinaryPath:      binPath,
			Publisher:       sig.Signer,
			SignatureStatus: sig.Status,
			SignatureSigner: sig.Signer,
			Enabled:         legErr != nil,
			IsOrphaned:      orphaned,
			NeedsAdmin:      strings.EqualFold(hiveName, "HKLM") && !isElevated,
		}
		classifyContextMenuSafety(&item)
		out = append(out, item)
	}
	return out
}

func scanShellexHandlersInKey(
	root registry.Key,
	hiveName string,
	subKey string,
	scope string,
	blockedMap map[string]bool,
	isElevated bool,
	sigCache map[string]FileSignatureInfo,
) []ContextMenuItem {
	parent, err := registry.OpenKey(root, subKey, registry.ENUMERATE_SUB_KEYS|registry.QUERY_VALUE)
	if err != nil {
		return nil
	}
	defer parent.Close()

	names, err := parent.ReadSubKeyNames(0)
	if err != nil {
		return nil
	}

	out := make([]ContextMenuItem, 0, len(names))
	for _, handlerName := range names {
		handlerKeyPath := subKey + `\` + handlerName
		hk, openErr := registry.OpenKey(root, handlerKeyPath, registry.QUERY_VALUE)
		if openErr != nil {
			continue
		}
		defVal, _, _ := hk.GetStringValue("")
		_ = hk.Close()

		clsid := msiGUIDRegexp.FindString(defVal)
		if clsid == "" {
			clsid = msiGUIDRegexp.FindString(handlerName)
		}

		binPath := resolveCLSIDInprocBinary(clsid)
		orphaned := clsid != "" && (binPath == "" || isLocalBinaryMissing(binPath))
		var sig FileSignatureInfo
		if binPath != "" && !orphaned && filepath.IsAbs(binPath) {
			if cached, ok := sigCache[strings.ToLower(binPath)]; ok {
				sig = cached
			} else {
				sig = VerifyFileSignature(binPath)
				sigCache[strings.ToLower(binPath)] = sig
			}
		}

		enabled := true
		if clsid != "" && blockedMap[strings.ToLower(clsid)] {
			enabled = false
		}

		fullRegKey := hiveName + `\` + handlerKeyPath
		item := ContextMenuItem{
			ID:              "cm:" + strings.ToLower(fullRegKey),
			Name:            handlerName,
			Scope:           scope,
			Kind:            "shellex",
			Hive:            hiveName,
			RegistryKey:     fullRegKey,
			CLSID:           clsid,
			BinaryPath:      binPath,
			Publisher:       sig.Signer,
			SignatureStatus: sig.Status,
			SignatureSigner: sig.Signer,
			Enabled:         enabled,
			IsOrphaned:      orphaned,
			NeedsAdmin:      strings.EqualFold(hiveName, "HKLM") && !isElevated,
		}
		classifyContextMenuSafety(&item)
		out = append(out, item)
	}
	return out
}

func resolvePackagedRootFolder(pkgFullName string) string {
	subKey := `Local Settings\Software\Microsoft\Windows\CurrentVersion\AppModel\Repository\Packages\` + pkgFullName
	for _, root := range []registry.Key{registry.CLASSES_ROOT, registry.LOCAL_MACHINE, registry.CURRENT_USER} {
		path := subKey
		if root == registry.LOCAL_MACHINE || root == registry.CURRENT_USER {
			path = `Software\Classes\` + subKey
		}
		k, err := registry.OpenKey(root, path, registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		folder, _, valErr := k.GetStringValue("PackageRootFolder")
		_ = k.Close()
		if valErr == nil && strings.TrimSpace(folder) != "" {
			return filepath.Clean(strings.TrimSpace(folder))
		}
	}
	return ""
}

func formatPackagedMenuLabel(pkgFullName, dllPath string) string {
	basePkg := pkgFullName
	if idx := strings.IndexByte(pkgFullName, '_'); idx > 0 {
		basePkg = pkgFullName[:idx]
	}
	parts := strings.Split(basePkg, ".")
	appPart := parts[len(parts)-1]
	dllBase := strings.TrimSuffix(filepath.Base(dllPath), filepath.Ext(dllPath))
	if dllBase != "" && !strings.EqualFold(dllBase, appPart) {
		return fmt.Sprintf("%s (%s)", appPart, dllBase)
	}
	return basePkg
}

// scanWin11PackagedContextMenus discovers Windows 11 modern IExplorerCommand handlers declared in PackagedCom + AppxManifest.xml.
func scanWin11PackagedContextMenus(
	ctx context.Context,
	blockedHKCU map[string]bool,
	blockedHKLM map[string]bool,
	sigCache map[string]FileSignatureInfo,
) []ContextMenuItem {
	const packagedRoot = `SOFTWARE\Classes\PackagedCom\Package`
	rootKey, err := registry.OpenKey(registry.LOCAL_MACHINE, packagedRoot, registry.ENUMERATE_SUB_KEYS)
	if err != nil {
		return nil
	}
	defer rootKey.Close()

	pkgs, err := rootKey.ReadSubKeyNames(0)
	if err != nil {
		return nil
	}

	out := make([]ContextMenuItem, 0, 16)
	seenCLSID := make(map[string]bool)

	for _, pkg := range pkgs {
		if ctx != nil && ctx.Err() != nil {
			break
		}
		classKey, openErr := registry.OpenKey(registry.LOCAL_MACHINE, packagedRoot+`\`+pkg+`\Class`, registry.ENUMERATE_SUB_KEYS)
		if openErr != nil {
			continue
		}
		clsids, clsidErr := classKey.ReadSubKeyNames(0)
		_ = classKey.Close()
		if clsidErr != nil || len(clsids) == 0 {
			continue
		}

		pkgFolder := resolvePackagedRootFolder(pkg)
		manifestRaw := ""
		if pkgFolder != "" {
			manifestPath := filepath.Join(pkgFolder, "AppxManifest.xml")
			if info, statErr := os.Stat(manifestPath); statErr == nil && info.Size() > 0 && info.Size() <= 512*1024 {
				if raw, readErr := os.ReadFile(manifestPath); readErr == nil {
					manifestRaw = strings.ToLower(string(raw))
				}
			}
		}
		if manifestRaw == "" || !strings.Contains(manifestRaw, "fileexplorercontextmenus") {
			continue
		}

		isCoreShell := strings.HasPrefix(strings.ToLower(pkg), "microsoft.windows.shellexperiencehost") ||
			strings.HasPrefix(strings.ToLower(pkg), "microsoftwindows.")

		for _, clsid := range clsids {
			cleanGUID := msiGUIDRegexp.FindString(clsid)
			if cleanGUID == "" {
				continue
			}
			lowGUID := strings.ToLower(cleanGUID)
			bareGUID := strings.Trim(lowGUID, "{}")
			if seenCLSID[lowGUID] || (!strings.Contains(manifestRaw, lowGUID) && !strings.Contains(manifestRaw, bareGUID)) {
				continue
			}

			ck, cErr := registry.OpenKey(registry.LOCAL_MACHINE, packagedRoot+`\`+pkg+`\Class\`+clsid, registry.QUERY_VALUE)
			if cErr != nil {
				continue
			}
			dllPath, _, _ := ck.GetStringValue("DllPath")
			_ = ck.Close()
			dllPath = strings.TrimSpace(expandWinEnvVars(strings.Trim(dllPath, `"`)))
			if dllPath == "" {
				continue
			}
			if !filepath.IsAbs(dllPath) && pkgFolder != "" {
				dllPath = filepath.Join(pkgFolder, dllPath)
			}
			dllPath = filepath.Clean(dllPath)

			seenCLSID[lowGUID] = true
			orphaned := isLocalBinaryMissing(dllPath)
			var sig FileSignatureInfo
			if !orphaned && filepath.IsAbs(dllPath) {
				if cached, ok := sigCache[strings.ToLower(dllPath)]; ok {
					sig = cached
				} else {
					sig = VerifyFileSignature(dllPath)
					sigCache[strings.ToLower(dllPath)] = sig
				}
			}

			enabled := !blockedHKCU[lowGUID] && !blockedHKLM[lowGUID]
			safety := "safe"
			if isCoreShell {
				safety = "protected"
			}

			out = append(out, ContextMenuItem{
				ID:              "cm:win11:" + lowGUID,
				Name:            formatPackagedMenuLabel(pkg, dllPath),
				Scope:           "win11",
				Kind:            "win11",
				Hive:            "HKCU",
				RegistryKey:     `HKLM\` + packagedRoot + `\` + pkg + `\Class\` + cleanGUID,
				CLSID:           cleanGUID,
				BinaryPath:      dllPath,
				Publisher:       sig.Signer,
				SignatureStatus: sig.Status,
				SignatureSigner: sig.Signer,
				Enabled:         enabled,
				IsOrphaned:      orphaned,
				Safety:          safety,
				NeedsAdmin:      false,
			})
		}
	}
	return out
}

// ListContextMenuItems scans HKCU and HKLM Explorer context menu verbs, COM handlers, and Windows 11 PackagedCom menus.
func ListContextMenuItems(ctx context.Context) ([]ContextMenuItem, error) {
	isElevated := windows.GetCurrentProcessToken().IsElevated()
	blockedHKCU := readBlockedCLSIDs(registry.CURRENT_USER)
	blockedHKLM := readBlockedCLSIDs(registry.LOCAL_MACHINE)
	sigCache := make(map[string]FileSignatureInfo)

	hives := []struct {
		key     registry.Key
		name    string
		blocked map[string]bool
	}{
		{key: registry.CURRENT_USER, name: "HKCU", blocked: blockedHKCU},
		{key: registry.LOCAL_MACHINE, name: "HKLM", blocked: blockedHKLM},
	}

	items := make([]ContextMenuItem, 0, 64)
	for _, hive := range hives {
		for _, spec := range contextMenuScopes {
			if ctx != nil && ctx.Err() != nil {
				return nil, ctx.Err()
			}
			items = append(items, scanShellVerbsInKey(hive.key, hive.name, spec.shell, spec.scope, isElevated, sigCache)...)
			items = append(items, scanShellexHandlersInKey(hive.key, hive.name, spec.shellex, spec.scope, hive.blocked, isElevated, sigCache)...)
		}
	}
	items = append(items, scanWin11PackagedContextMenus(ctx, blockedHKCU, blockedHKLM, sigCache)...)

	sort.Slice(items, func(i, j int) bool {
		if items[i].IsOrphaned != items[j].IsOrphaned {
			return items[i].IsOrphaned
		}
		if items[i].Scope != items[j].Scope {
			return items[i].Scope < items[j].Scope
		}
		li, lj := strings.ToLower(items[i].Name), strings.ToLower(items[j].Name)
		if li == lj {
			return items[i].ID < items[j].ID
		}
		return li < lj
	})
	return items, nil
}

func parseContextMenuScopeTarget(regPath string) (hive string, scopePrefix string, leaf string, expectedKind string, ok bool) {
	if strings.ContainsAny(regPath, "\x00\r\n?") || strings.Contains(regPath, "..") {
		return "", "", "", "", false
	}
	norm := normalizeRegKeyPath(regPath)
	if norm == "" {
		return "", "", "", "", false
	}
	for _, hivePrefix := range []struct {
		norm string
		name string
	}{
		{norm: `hkcu\`, name: "HKCU"},
		{norm: `hklm\`, name: "HKLM"},
	} {
		if !strings.HasPrefix(norm, hivePrefix.norm) {
			continue
		}
		rest := norm[len(hivePrefix.norm):]
		for _, spec := range contextMenuScopes {
			for _, candidate := range []struct {
				prefix string
				kind   string
			}{
				{prefix: strings.ToLower(spec.shell) + `\`, kind: "shell"},
				{prefix: strings.ToLower(spec.shellex) + `\`, kind: "shellex"},
			} {
				if !strings.HasPrefix(rest, candidate.prefix) {
					continue
				}
				leaf = strings.TrimSpace(rest[len(candidate.prefix):])
				if leaf == "" || leaf == "." || leaf == ".." || strings.ContainsAny(leaf, `\*?`) {
					return "", "", "", "", false
				}
				return hivePrefix.name, hivePrefix.norm + strings.TrimSuffix(candidate.prefix, `\`), leaf, candidate.kind, true
			}
		}
	}
	return "", "", "", "", false
}

func isValidContextMenuRegistryTarget(regPath string) bool {
	_, _, _, _, ok := parseContextMenuScopeTarget(regPath)
	return ok
}

func isProtectedWin11PackageName(pkg string) bool {
	low := strings.ToLower(strings.TrimSpace(pkg))
	return strings.HasPrefix(low, "microsoft.windows.shellexperiencehost") ||
		strings.HasPrefix(low, "microsoftwindows.")
}

func readPackagedComCLSIDEntry(pkg, clsid string) (dllPath string, found bool) {
	subKey := `SOFTWARE\Classes\PackagedCom\Package\` + pkg + `\Class\` + clsid
	ck, err := registry.OpenKey(registry.LOCAL_MACHINE, subKey, registry.QUERY_VALUE)
	if err != nil {
		return "", false
	}
	rawDll, _, _ := ck.GetStringValue("DllPath")
	_ = ck.Close()

	cleaned := strings.TrimSpace(expandWinEnvVars(strings.Trim(rawDll, `"`)))
	if cleaned != "" {
		if !filepath.IsAbs(cleaned) {
			if pkgFolder := resolvePackagedRootFolder(pkg); pkgFolder != "" {
				cleaned = filepath.Join(pkgFolder, cleaned)
			}
		}
		cleaned = filepath.Clean(cleaned)
	}
	return cleaned, true
}

func findPackagedComCLSID(clsid, pkgHint string) (pkg string, dllPath string, found bool) {
	if pkgHint != "" {
		if d, ok := readPackagedComCLSIDEntry(pkgHint, clsid); ok {
			return pkgHint, d, true
		}
	}
	const packagedRoot = `SOFTWARE\Classes\PackagedCom\Package`
	rootKey, err := registry.OpenKey(registry.LOCAL_MACHINE, packagedRoot, registry.ENUMERATE_SUB_KEYS)
	if err != nil {
		return "", "", false
	}
	defer rootKey.Close()

	pkgs, err := rootKey.ReadSubKeyNames(0)
	if err != nil {
		return "", "", false
	}
	for _, p := range pkgs {
		if d, ok := readPackagedComCLSIDEntry(p, clsid); ok {
			return p, d, true
		}
	}
	return "", "", false
}

func resolveAuthoritativeContextMenuTarget(item ContextMenuItem) (ContextMenuItem, error) {
	kind := strings.ToLower(strings.TrimSpace(item.Kind))
	if kind == "win11" {
		clsid := msiGUIDRegexp.FindString(item.CLSID)
		if clsid == "" || !strings.EqualFold(clsid, strings.TrimSpace(item.CLSID)) {
			return ContextMenuItem{}, fmt.Errorf("context menu handler %s has no valid CLSID to block", item.Name)
		}
		if _, coreHandler := protectedShellHandlerNames[strings.ToLower(strings.TrimSpace(item.Name))]; coreHandler {
			return ContextMenuItem{}, fmt.Errorf("refusing to modify protected Windows Explorer handler: %s", item.Name)
		}

		pkgHint := ""
		if strings.TrimSpace(item.RegistryKey) != "" {
			norm := normalizeRegKeyPath(item.RegistryKey)
			const packagedPrefix = `hklm\software\classes\packagedcom\package\`
			if hasUnsafePathChars(item.RegistryKey) || strings.Contains(item.RegistryKey, "..") || !strings.HasPrefix(norm, packagedPrefix) {
				return ContextMenuItem{}, fmt.Errorf("invalid Windows 11 context menu registry key: %s", item.RegistryKey)
			}
			rest := norm[len(packagedPrefix):]
			pkg, classTail, hasClass := strings.Cut(rest, `\class\`)
			if !hasClass || pkg == "" || strings.Contains(pkg, `\`) || !strings.EqualFold(classTail, clsid) {
				return ContextMenuItem{}, fmt.Errorf("invalid Windows 11 PackagedCom target: %s", item.RegistryKey)
			}
			if isProtectedWin11PackageName(pkg) {
				return ContextMenuItem{}, fmt.Errorf("refusing to modify protected Windows Explorer handler: %s", item.Name)
			}
			pkgHint = pkg
		}

		if pkg, dllPath, found := findPackagedComCLSID(clsid, pkgHint); found {
			if isProtectedWin11PackageName(pkg) {
				return ContextMenuItem{}, fmt.Errorf("refusing to modify protected Windows Explorer handler: %s", pkg)
			}
			verified := ContextMenuItem{
				Name:        formatPackagedMenuLabel(pkg, dllPath),
				Kind:        "win11",
				Hive:        "HKCU",
				RegistryKey: `HKLM\SOFTWARE\Classes\PackagedCom\Package\` + pkg + `\Class\` + clsid,
				CLSID:       clsid,
				BinaryPath:  dllPath,
			}
			if dllPath != "" && filepath.IsAbs(dllPath) && !isUNCPath(dllPath) {
				verified.SignatureSigner = VerifyFileSignature(dllPath).Signer
			}
			classifyContextMenuSafety(&verified)
			if verified.Safety == "protected" {
				return ContextMenuItem{}, fmt.Errorf("refusing to modify protected Windows Explorer handler: %s", verified.Name)
			}
			return verified, nil
		}

		if strings.TrimSpace(item.RegistryKey) != "" {
			return ContextMenuItem{}, fmt.Errorf("Windows 11 context menu handler not found: %s", clsid)
		}

		if binPath := resolveCLSIDInprocBinary(clsid); binPath != "" {
			verified := ContextMenuItem{
				Name:       item.Name,
				Kind:       "win11",
				Hive:       "HKCU",
				CLSID:      clsid,
				BinaryPath: binPath,
			}
			if filepath.IsAbs(binPath) && !isUNCPath(binPath) {
				verified.SignatureSigner = VerifyFileSignature(binPath).Signer
			}
			classifyContextMenuSafety(&verified)
			if verified.Safety == "protected" {
				return ContextMenuItem{}, fmt.Errorf("refusing to modify protected Windows Explorer handler: %s", verified.Name)
			}
		}

		return ContextMenuItem{
			Name:  strings.TrimSpace(item.Name),
			Kind:  "win11",
			Hive:  "HKCU",
			CLSID: clsid,
		}, nil
	}

	hiveName, _, leaf, expectedKind, ok := parseContextMenuScopeTarget(item.RegistryKey)
	if !ok {
		return ContextMenuItem{}, fmt.Errorf("invalid context menu registry key: %s", item.RegistryKey)
	}
	if kind == "shellex" && expectedKind != "shellex" {
		return ContextMenuItem{}, fmt.Errorf("context menu kind mismatch for key: %s", item.RegistryKey)
	}
	if (kind == "shell" || kind == "") && expectedKind != "shell" {
		if expectedKind == "shellex" {
			kind = "shellex"
		} else {
			return ContextMenuItem{}, fmt.Errorf("invalid context menu registry key: %s", item.RegistryKey)
		}
	} else if kind == "" {
		kind = expectedKind
	}

	if kind == "shell" {
		if _, coreVerb := protectedShellVerbNames[leaf]; coreVerb {
			return ContextMenuItem{}, fmt.Errorf("refusing to modify protected Windows Explorer handler: %s", leaf)
		}
	} else if kind == "shellex" {
		if _, coreHandler := protectedShellHandlerNames[leaf]; coreHandler {
			return ContextMenuItem{}, fmt.Errorf("refusing to modify protected Windows Explorer handler: %s", leaf)
		}
	}

	root, _, subKey, err := parseRegistryPath(item.RegistryKey)
	if err != nil {
		return ContextMenuItem{}, err
	}
	vk, err := registry.OpenKey(root, subKey, registry.QUERY_VALUE)
	if err != nil {
		return ContextMenuItem{}, fmt.Errorf("context menu registry key not found: %w", err)
	}
	muiVerb, _, _ := vk.GetStringValue("MUIVerb")
	defVal, _, _ := vk.GetStringValue("")
	_ = vk.Close()

	verified := ContextMenuItem{
		Kind:        kind,
		Hive:        hiveName,
		RegistryKey: item.RegistryKey,
	}
	if kind == "shellex" {
		clsid := msiGUIDRegexp.FindString(defVal)
		if clsid == "" {
			clsid = msiGUIDRegexp.FindString(leaf)
		}
		if clsid == "" {
			return ContextMenuItem{}, fmt.Errorf("context menu handler %s has no valid CLSID", leaf)
		}
		binPath := resolveCLSIDInprocBinary(clsid)
		verified.Name = leaf
		verified.CLSID = clsid
		verified.BinaryPath = binPath
		verified.IsOrphaned = binPath == "" || isLocalBinaryMissing(binPath)
	} else {
		cmdStr := ""
		if ck, cmdErr := registry.OpenKey(root, subKey+`\command`, registry.QUERY_VALUE); cmdErr == nil {
			cmdStr, _, _ = ck.GetStringValue("")
			_ = ck.Close()
		}
		binPath := extractContextMenuBinary(cmdStr)
		verified.Name = cleanShellVerbDisplayName(leaf, muiVerb, defVal)
		verified.Command = strings.TrimSpace(cmdStr)
		verified.BinaryPath = binPath
		verified.IsOrphaned = isLocalBinaryMissing(binPath)
	}

	if verified.BinaryPath != "" && !verified.IsOrphaned && filepath.IsAbs(verified.BinaryPath) && !isUNCPath(verified.BinaryPath) {
		verified.SignatureSigner = VerifyFileSignature(verified.BinaryPath).Signer
	}
	classifyContextMenuSafety(&verified)
	if verified.Safety == "protected" {
		return ContextMenuItem{}, fmt.Errorf("refusing to modify protected Windows Explorer handler: %s", verified.Name)
	}
	return verified, nil
}

// SetContextMenuItemEnabled enables or disables an Explorer shell verb, COM handler, or Win11 PackagedCom handler.
func SetContextMenuItemEnabled(item ContextMenuItem, enabled bool) error {
	verified, err := resolveAuthoritativeContextMenuTarget(item)
	if err != nil {
		return err
	}

	if verified.Kind == "shellex" || verified.Kind == "win11" {
		clsid := msiGUIDRegexp.FindString(verified.CLSID)
		if clsid == "" {
			return fmt.Errorf("context menu handler %s has no valid CLSID to block", verified.Name)
		}
		targetHive := registry.CURRENT_USER
		if verified.Kind == "shellex" {
			if parsedRoot, _, _, err := parseRegistryPath(verified.RegistryKey); err == nil {
				targetHive = parsedRoot
			}
		}
		const blockedPath = `Software\Microsoft\Windows\CurrentVersion\Shell Extensions\Blocked`
		if enabled {
			for _, hive := range []registry.Key{targetHive, registry.CURRENT_USER, registry.LOCAL_MACHINE} {
				k, openErr := registry.OpenKey(hive, blockedPath, registry.SET_VALUE)
				if openErr == nil {
					_ = k.DeleteValue(clsid)
					_ = k.Close()
				}
			}
			return nil
		}
		k, _, createErr := registry.CreateKey(targetHive, blockedPath, registry.SET_VALUE)
		if createErr != nil {
			return fmt.Errorf("open Shell Extensions Blocked key: %w", createErr)
		}
		defer k.Close()
		return k.SetStringValue(clsid, "Disabled by Saken Uninstaller")
	}

	root, _, subKey, err := parseRegistryPath(verified.RegistryKey)
	if err != nil {
		return err
	}

	k, err := registry.OpenKey(root, subKey, registry.SET_VALUE|registry.QUERY_VALUE)
	if err != nil {
		return fmt.Errorf("open shell verb key: %w", err)
	}
	defer k.Close()

	if enabled {
		if delErr := k.DeleteValue("LegacyDisable"); delErr != nil && delErr != registry.ErrNotExist {
			return delErr
		}
		return nil
	}
	return k.SetStringValue("LegacyDisable", "")
}

// RemoveContextMenuItem exports a .reg backup and deletes the target shell verb or ContextMenuHandler subkey.
func RemoveContextMenuItem(item ContextMenuItem, backupDir string) (string, error) {
	if strings.EqualFold(strings.TrimSpace(item.Kind), "win11") {
		return "", fmt.Errorf("Windows 11 PackagedCom entries can only be disabled/enabled via the switch")
	}
	verified, err := resolveAuthoritativeContextMenuTarget(item)
	if err != nil {
		return "", err
	}
	if verified.Kind == "win11" {
		return "", fmt.Errorf("Windows 11 PackagedCom entries can only be disabled/enabled via the switch")
	}

	var backupPath string
	if strings.TrimSpace(backupDir) != "" {
		var bErr error
		backupPath, bErr = exportRegistryBackup("ctxmenu_"+verified.Name, []string{verified.RegistryKey}, backupDir)
		if bErr != nil {
			return "", fmt.Errorf("backup context menu key before delete: %w", bErr)
		}
	}

	root, _, subKey, parseErr := parseRegistryPath(verified.RegistryKey)
	if parseErr != nil {
		return backupPath, parseErr
	}
	if err := deleteRegSubKey(root, subKey); err != nil {
		return backupPath, err
	}
	return backupPath, nil
}
