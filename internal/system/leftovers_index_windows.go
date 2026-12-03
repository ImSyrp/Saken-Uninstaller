//go:build windows

package system

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	"golang.org/x/sys/windows/registry"
)

type indexedClassEntry struct {
	hiveIdx        int
	name           string
	lowerName      string
	fullPath       string
	commands       []indexedCommand
	hasURLProtocol bool
}

type indexedExtEntry struct {
	fullPath string
	progID   string
}

type indexedClientEntry struct {
	fullPath string
	commands []indexedCommand
}

type indexedFirewallRule struct {
	valName        string
	valData        string
	appNormPaths   []string
	nameSuffixNorm string
	valNameCmd     indexedCommand
}

type indexedServiceEntry struct {
	svcName          string
	lowerSvcName     string
	lowerDisplayName string
	rawExe           string
	normExe          string
	isAbsExe         bool
}

type indexedTaskEntry struct {
	relPath      string
	lowerContent string
}

type indexedShortcutEntry struct {
	path       string
	baseNoExt  string
	target     string
	normTarget string
}

// leftoverModerateIndex caches a parallel in-memory snapshot of system-wide leftover sources.
type leftoverModerateIndex struct {
	classes     []indexedClassEntry
	extByProgID [2]map[string][]indexedExtEntry
	clients     []indexedClientEntry
	firewall    []indexedFirewallRule
	services    []indexedServiceEntry
	tasks       []indexedTaskEntry
	shortcuts   []indexedShortcutEntry
}

type indexedValueTrace struct {
	regPath           string
	valName           string
	valData           string
	reason            string
	candidateNormPath string
	valDataCmd        indexedCommand
}

type indexedAppPathEntry struct {
	fullPath string
	defCmd   indexedCommand
	pathNorm string
}

type indexedTaskCacheNode struct {
	subName  string
	fullPath string
	children []indexedTaskCacheNode
}

type indexedRecentOrRunEntry struct {
	valName   string
	valueData string
	lowerText string
	normPath  string
	cmd       indexedCommand
}

// leftoverAdvancedIndex caches deep Windows trace keys (MuiCache, App Paths, TaskCache, MRUs).
type leftoverAdvancedIndex struct {
	valueTraces []indexedValueTrace
	appPaths    []indexedAppPathEntry
	taskCache   []indexedTaskCacheNode
	runMRU      []indexedRecentOrRunEntry
	recentDocs  []indexedRecentOrRunEntry
}

func leftoverIndexWorkers() int {
	w := runtime.NumCPU()
	if w < 4 {
		w = 4
	}
	if w > 8 {
		w = 8
	}
	return w
}

var handlerRelSubkeys = []string{
	`\shell\open\command`,
	`\shell\edit\command`,
	`\DefaultIcon`,
	`\Application`,
}

func readHandlerCommandsAndURLProtocol(parent registry.Key, subName string) ([]indexedCommand, bool) {
	subKey, err := registry.OpenKey(parent, subName, registry.ENUMERATE_SUB_KEYS|registry.QUERY_VALUE)
	if err != nil {
		return nil, false
	}
	defer subKey.Close()

	if stat, statErr := subKey.Stat(); statErr == nil && stat.SubKeyCount == 0 {
		return nil, false
	}

	childNames, err := subKey.ReadSubKeyNames(0)
	if err != nil || len(childNames) == 0 {
		return nil, false
	}

	var hasShell, hasIcon, hasApp bool
	for _, c := range childNames {
		switch strings.ToLower(c) {
		case "shell":
			hasShell = true
		case "defaulticon":
			hasIcon = true
		case "application":
			hasApp = true
		}
	}
	if !hasShell && !hasIcon && !hasApp {
		return nil, false
	}

	rels := make([]string, 0, 4)
	if hasShell {
		rels = append(rels, `shell\open\command`, `shell\edit\command`)
	}
	if hasIcon {
		rels = append(rels, `DefaultIcon`)
	}
	if hasApp {
		rels = append(rels, `Application`)
	}

	var cmds []indexedCommand
	for _, rel := range rels {
		k, openErr := registry.OpenKey(subKey, rel, registry.QUERY_VALUE)
		if openErr != nil {
			continue
		}
		val, _, valErr := k.GetStringValue("")
		iconVal, _, iconErr := k.GetStringValue("ApplicationIcon")
		_ = k.Close()
		if valErr == nil {
			if cmd := buildIndexedCommand(val); cmd.lowerCmd != "" {
				cmds = append(cmds, cmd)
			}
		}
		if iconErr == nil {
			if cmd := buildIndexedCommand(iconVal); cmd.lowerCmd != "" {
				cmds = append(cmds, cmd)
			}
		}
	}
	if len(cmds) == 0 {
		return nil, false
	}
	_, _, urlErr := subKey.GetValue("URL Protocol", nil)
	return cmds, urlErr == nil || urlErr == registry.ErrShortBuffer
}

func buildLeftoverModerateIndex(ctx context.Context) (*leftoverModerateIndex, error) {
	workers := leftoverIndexWorkers()
	idx := &leftoverModerateIndex{
		extByProgID: [2]map[string][]indexedExtEntry{
			make(map[string][]indexedExtEntry, 128),
			make(map[string][]indexedExtEntry, 128),
		},
	}

	var wg sync.WaitGroup
	wg.Add(6)

	go func() {
		defer wg.Done()
		indexClassesAndExtensions(ctx, workers, idx)
	}()
	go func() {
		defer wg.Done()
		idx.clients = indexClients(ctx)
	}()
	go func() {
		defer wg.Done()
		idx.firewall = indexFirewallRules(ctx, workers)
	}()
	go func() {
		defer wg.Done()
		idx.services = indexServices(ctx, workers)
	}()
	go func() {
		defer wg.Done()
		idx.tasks = indexScheduledTasks(ctx, workers)
	}()
	go func() {
		defer wg.Done()
		idx.shortcuts = indexShortcuts(ctx, workers)
	}()

	wg.Wait()
	if ctx != nil && ctx.Err() != nil {
		return nil, ctx.Err()
	}
	return idx, nil
}

func indexClassesAndExtensions(ctx context.Context, workers int, idx *leftoverModerateIndex) {
	hives := []struct {
		root  registry.Key
		label string
		sub   string
	}{
		{registry.CURRENT_USER, "HKCU", `Software\Classes`},
		{registry.LOCAL_MACHINE, "HKLM", `SOFTWARE\Classes`},
	}

	for hiveIdx, hive := range hives {
		if ctx != nil && ctx.Err() != nil {
			return
		}
		parent, err := registry.OpenKey(hive.root, hive.sub, registry.ENUMERATE_SUB_KEYS|registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		names, err := parent.ReadSubKeyNames(0)
		if err != nil {
			_ = parent.Close()
			continue
		}

		classSubs := make([]string, 0, len(names)/2+1)
		extSubs := make([]string, 0, len(names)/4+1)
		for _, subName := range names {
			if strings.HasPrefix(subName, ".") {
				if isProtectedClassRootEntry(subName) {
					continue
				}
				fullExtPath := hive.label + `\` + hive.sub + `\` + subName
				if !isProtectedRegistryKey(fullExtPath) {
					extSubs = append(extSubs, subName)
				}
				continue
			}

			lower := strings.ToLower(subName)
			if isProtectedClassRootEntry(lower) {
				continue
			}
			if strings.HasPrefix(subName, "{") && strings.HasSuffix(subName, "}") {
				continue
			}
			fullPath := hive.label + `\` + hive.sub + `\` + subName
			if !isProtectedRegistryKey(fullPath) {
				classSubs = append(classSubs, subName)
			}
		}

		classResults := runIndexedWorkers(ctx, workers, len(classSubs), func(i int) indexedClassEntry {
			subName := classSubs[i]
			cmds, hasURL := readHandlerCommandsAndURLProtocol(parent, subName)
			if len(cmds) == 0 {
				return indexedClassEntry{}
			}
			return indexedClassEntry{
				hiveIdx:        hiveIdx,
				name:           subName,
				lowerName:      strings.ToLower(subName),
				fullPath:       hive.label + `\` + hive.sub + `\` + subName,
				commands:       cmds,
				hasURLProtocol: hasURL,
			}
		})
		for _, res := range classResults {
			if res.fullPath != "" {
				idx.classes = append(idx.classes, res)
			}
		}

		type extRes struct {
			lowerProgID string
			entry       indexedExtEntry
		}
		extResults := runIndexedWorkers(ctx, workers, len(extSubs), func(i int) extRes {
			subName := extSubs[i]
			extKey, openErr := registry.OpenKey(parent, subName, registry.QUERY_VALUE)
			if openErr != nil {
				return extRes{}
			}
			progID, _, _ := extKey.GetStringValue("")
			_ = extKey.Close()
			trimmed := strings.TrimSpace(progID)
			if trimmed == "" {
				return extRes{}
			}
			return extRes{
				lowerProgID: strings.ToLower(trimmed),
				entry: indexedExtEntry{
					fullPath: hive.label + `\` + hive.sub + `\` + subName,
					progID:   progID,
				},
			}
		})
		for _, res := range extResults {
			if res.lowerProgID != "" {
				idx.extByProgID[hiveIdx][res.lowerProgID] = append(idx.extByProgID[hiveIdx][res.lowerProgID], res.entry)
			}
		}

		_ = parent.Close()
	}
}

func indexClients(ctx context.Context) []indexedClientEntry {
	clientsRoot, err := registry.OpenKey(registry.CURRENT_USER, `Software\Clients`, registry.ENUMERATE_SUB_KEYS)
	if err != nil {
		return nil
	}
	defer clientsRoot.Close()

	cats, err := clientsRoot.ReadSubKeyNames(0)
	if err != nil {
		return nil
	}

	var out []indexedClientEntry
	for _, cat := range cats {
		if ctx != nil && ctx.Err() != nil {
			return out
		}
		catKey, err := registry.OpenKey(clientsRoot, cat, registry.ENUMERATE_SUB_KEYS|registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		clients, _ := catKey.ReadSubKeyNames(0)
		for _, client := range clients {
			if ctx != nil && ctx.Err() != nil {
				_ = catKey.Close()
				return out
			}
			if cmds, _ := readHandlerCommandsAndURLProtocol(catKey, client); len(cmds) > 0 {
				out = append(out, indexedClientEntry{
					fullPath: `HKCU\Software\Clients\` + cat + `\` + client,
					commands: cmds,
				})
			}
		}
		_ = catKey.Close()
	}
	return out
}

func indexFirewallRules(ctx context.Context, workers int) []indexedFirewallRule {
	const subKey = `SYSTEM\CurrentControlSet\Services\SharedAccess\Parameters\FirewallPolicy\FirewallRules`
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, subKey, registry.QUERY_VALUE)
	if err != nil {
		return nil
	}
	defer k.Close()

	valNames, err := k.ReadValueNames(0)
	if err != nil || len(valNames) == 0 {
		return nil
	}

	rawResults := runIndexedWorkers(ctx, workers, len(valNames), func(i int) indexedFirewallRule {
		valName := valNames[i]
		valData, _, valErr := k.GetStringValue(valName)
		if valErr != nil {
			return indexedFirewallRule{}
		}
		var appNormPaths []string
		for _, part := range strings.Split(valData, "|") {
			kv := strings.SplitN(part, "=", 2)
			if len(kv) == 2 && strings.EqualFold(strings.TrimSpace(kv[0]), "App") {
				if norm := normalizeWinPath(expandWindowsEnv(kv[1])); norm != "" && !isProtectedPath(norm) {
					appNormPaths = append(appNormPaths, norm)
				}
			}
		}
		nameSuffixNorm := ""
		if idx := strings.LastIndex(valName, "}"); idx >= 0 && idx+1 < len(valName) {
			if norm := normalizeWinPath(expandWindowsEnv(valName[idx+1:])); norm != "" && !isProtectedPath(norm) {
				nameSuffixNorm = norm
			}
		}
		return indexedFirewallRule{
			valName:        valName,
			valData:        valData,
			appNormPaths:   appNormPaths,
			nameSuffixNorm: nameSuffixNorm,
			valNameCmd:     buildIndexedCommand(valName),
		}
	})

	out := make([]indexedFirewallRule, 0, len(rawResults))
	for _, r := range rawResults {
		if r.valName != "" {
			out = append(out, r)
		}
	}
	return out
}

func indexServices(ctx context.Context, workers int) []indexedServiceEntry {
	const servicesRoot = `SYSTEM\CurrentControlSet\Services`
	parent, err := registry.OpenKey(registry.LOCAL_MACHINE, servicesRoot, registry.QUERY_VALUE|registry.ENUMERATE_SUB_KEYS)
	if err != nil {
		return nil
	}
	defer parent.Close()

	names, err := parent.ReadSubKeyNames(0)
	if err != nil || len(names) == 0 {
		return nil
	}

	rawResults := runIndexedWorkers(ctx, workers, len(names), func(i int) indexedServiceEntry {
		svcName := names[i]
		sub, openErr := registry.OpenKey(parent, svcName, registry.QUERY_VALUE)
		if openErr != nil {
			return indexedServiceEntry{}
		}
		imagePath, _, imgErr := sub.GetStringValue("ImagePath")
		displayName, _, _ := sub.GetStringValue("DisplayName")
		_ = sub.Close()
		if imgErr != nil || strings.TrimSpace(imagePath) == "" {
			return indexedServiceEntry{}
		}
		exe, _ := parseWindowsCommand(expandWindowsEnv(imagePath))
		return indexedServiceEntry{
			svcName:          svcName,
			lowerSvcName:     strings.ToLower(svcName),
			lowerDisplayName: strings.ToLower(strings.TrimSpace(displayName)),
			rawExe:           exe,
			normExe:          normalizeWinPath(exe),
			isAbsExe:         filepath.IsAbs(exe),
		}
	})

	out := make([]indexedServiceEntry, 0, len(rawResults))
	for _, r := range rawResults {
		if r.svcName != "" {
			out = append(out, r)
		}
	}
	return out
}

func indexScheduledTasks(ctx context.Context, workers int) []indexedTaskEntry {
	tasksDir := filepath.Join(windowsRootDir(), "System32", "Tasks")
	if !dirExists(tasksDir) {
		return nil
	}

	var paths []string
	fastWalkSingle(ctx, tasksDir, fastWalkSingleOptions{
		onFile: func(fullPath, _ string, _ fastDirEntry) bool {
			paths = append(paths, fullPath)
			return true
		},
	})
	if len(paths) == 0 || (ctx != nil && ctx.Err() != nil) {
		return nil
	}

	rawResults := runIndexedWorkers(ctx, workers, len(paths), func(i int) indexedTaskEntry {
		path := paths[i]
		info, statErr := os.Lstat(toExtendedWinPath(path))
		if statErr != nil || info.IsDir() || !info.Mode().IsRegular() || isReparseOrSymlinkMode(info.Mode()) || info.Size() <= 0 || info.Size() > 512*1024 {
			return indexedTaskEntry{}
		}
		raw, err := os.ReadFile(toExtendedWinPath(path))
		if err != nil || len(raw) == 0 {
			return indexedTaskEntry{}
		}
		rel, relErr := filepath.Rel(tasksDir, path)
		if relErr != nil {
			return indexedTaskEntry{}
		}
		return indexedTaskEntry{
			relPath:      `\` + rel,
			lowerContent: strings.ToLower(decodeTaskXML(raw)),
		}
	})

	out := make([]indexedTaskEntry, 0, len(rawResults))
	for _, r := range rawResults {
		if r.relPath != "" {
			out = append(out, r)
		}
	}
	return out
}

func indexShortcuts(ctx context.Context, workers int) []indexedShortcutEntry {
	var dirs []string
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		dirs = append(dirs, filepath.Join(home, "Desktop"))
	}
	if pub := strings.TrimSpace(os.Getenv("PUBLIC")); pub != "" {
		dirs = append(dirs, filepath.Join(pub, "Desktop"))
	}
	if appData := strings.TrimSpace(os.Getenv("APPDATA")); appData != "" {
		dirs = append(dirs, filepath.Join(appData, "Microsoft", "Windows", "Start Menu", "Programs"))
	}
	if progData := strings.TrimSpace(os.Getenv("ProgramData")); progData != "" {
		dirs = append(dirs, filepath.Join(progData, "Microsoft", "Windows", "Start Menu", "Programs"))
	}

	var lnkPaths []string
	for _, root := range uniqueExistingDirs(dirs...) {
		fastWalkSingle(ctx, root, fastWalkSingleOptions{
			onFile: func(fullPath, name string, _ fastDirEntry) bool {
				if strings.EqualFold(filepath.Ext(name), ".lnk") {
					lnkPaths = append(lnkPaths, fullPath)
				}
				return true
			},
		})
	}
	if len(lnkPaths) == 0 || (ctx != nil && ctx.Err() != nil) {
		return nil
	}

	rawResults := runIndexedWorkers(ctx, workers, len(lnkPaths), func(i int) indexedShortcutEntry {
		p := lnkPaths[i]
		name := filepath.Base(p)
		baseNoExt := strings.TrimSuffix(name, filepath.Ext(name))
		target := ""
		if info, statErr := os.Lstat(toExtendedWinPath(p)); statErr == nil && !info.IsDir() && info.Mode().IsRegular() && !isReparseOrSymlinkMode(info.Mode()) && info.Size() > 0 && info.Size() <= 512*1024 {
			if raw, err := os.ReadFile(toExtendedWinPath(p)); err == nil {
				target = parseLnkLocalBasePath(raw)
			}
		}
		normTarget := ""
		if target != "" {
			normTarget = normalizeWinPath(expandWindowsEnv(target))
		}
		return indexedShortcutEntry{
			path:       p,
			baseNoExt:  baseNoExt,
			target:     target,
			normTarget: normTarget,
		}
	})
	return rawResults
}

func buildLeftoverAdvancedIndex(ctx context.Context) (*leftoverAdvancedIndex, error) {
	idx := &leftoverAdvancedIndex{}
	var wg sync.WaitGroup
	wg.Add(4)

	go func() {
		defer wg.Done()
		idx.valueTraces = indexValueTraces(ctx)
	}()
	go func() {
		defer wg.Done()
		idx.appPaths = indexAppPaths(ctx)
	}()
	go func() {
		defer wg.Done()
		const taskTreeSub = `SOFTWARE\Microsoft\Windows NT\CurrentVersion\Schedule\TaskCache\Tree`
		if treeRoot, err := registry.OpenKey(registry.LOCAL_MACHINE, taskTreeSub, registry.ENUMERATE_SUB_KEYS); err == nil {
			idx.taskCache = indexTaskCacheSubtree(ctx, treeRoot, `HKLM\`+taskTreeSub, 0)
			_ = treeRoot.Close()
		}
	}()
	go func() {
		defer wg.Done()
		idx.runMRU = indexRunMRUEntries(ctx)
		idx.recentDocs = indexRecentDocsExeEntries(ctx)
	}()

	wg.Wait()
	if ctx != nil && ctx.Err() != nil {
		return nil, ctx.Err()
	}
	return idx, nil
}

func indexValueTraces(ctx context.Context) []indexedValueTrace {
	valueLocations := []struct {
		root   registry.Key
		label  string
		subKey string
		reason string
	}{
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

	out := make([]indexedValueTrace, 0, 128)
	for _, loc := range valueLocations {
		if ctx != nil && ctx.Err() != nil {
			return out
		}
		k, err := registry.OpenKey(loc.root, loc.subKey, registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		valNames, err := k.ReadValueNames(0)
		if err == nil {
			regPath := loc.label + `\` + loc.subKey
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
				candNorm := normalizeWinPath(expandWindowsEnv(candidatePath))
				if isProtectedPath(candNorm) {
					candNorm = ""
				}
				out = append(out, indexedValueTrace{
					regPath:           regPath,
					valName:           valName,
					valData:           valData,
					reason:            loc.reason,
					candidateNormPath: candNorm,
					valDataCmd:        buildIndexedCommand(valData),
				})
			}
		}
		_ = k.Close()
	}
	return out
}

func indexAppPaths(ctx context.Context) []indexedAppPathEntry {
	const appPathsSub = `SOFTWARE\Microsoft\Windows\CurrentVersion\App Paths`
	var out []indexedAppPathEntry
	for _, spec := range []struct {
		root  registry.Key
		label string
	}{
		{registry.LOCAL_MACHINE, "HKLM"},
		{registry.CURRENT_USER, "HKCU"},
	} {
		if ctx != nil && ctx.Err() != nil {
			return out
		}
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
				pathNorm := normalizeWinPath(expandWindowsEnv(pathVal))
				if isProtectedPath(pathNorm) {
					pathNorm = ""
				}
				out = append(out, indexedAppPathEntry{
					fullPath: spec.label + `\` + appPathsSub + `\` + sub,
					defCmd:   buildIndexedCommand(defVal),
					pathNorm: pathNorm,
				})
			}
		}
		_ = parent.Close()
	}
	return out
}

func indexTaskCacheSubtree(ctx context.Context, key registry.Key, fullPath string, depth int) []indexedTaskCacheNode {
	if depth > 2 || (ctx != nil && ctx.Err() != nil) {
		return nil
	}
	subs, err := key.ReadSubKeyNames(0)
	if err != nil || len(subs) == 0 {
		return nil
	}
	nodes := make([]indexedTaskCacheNode, 0, len(subs))
	for _, sub := range subs {
		if ctx != nil && ctx.Err() != nil {
			return nodes
		}
		if depth == 0 && strings.EqualFold(sub, "microsoft") {
			continue
		}
		childPath := fullPath + `\` + sub
		node := indexedTaskCacheNode{
			subName:  sub,
			fullPath: childPath,
		}
		if depth < 2 {
			if child, openErr := registry.OpenKey(key, sub, registry.ENUMERATE_SUB_KEYS); openErr == nil {
				node.children = indexTaskCacheSubtree(ctx, child, childPath, depth+1)
				_ = child.Close()
			}
		}
		nodes = append(nodes, node)
	}
	return nodes
}

func indexRunMRUEntries(ctx context.Context) []indexedRecentOrRunEntry {
	if ctx != nil && ctx.Err() != nil {
		return nil
	}
	const runMRUSub = `Software\Microsoft\Windows\CurrentVersion\Explorer\RunMRU`
	k, err := registry.OpenKey(registry.CURRENT_USER, runMRUSub, registry.QUERY_VALUE)
	if err != nil {
		return nil
	}
	defer k.Close()

	valNames, err := k.ReadValueNames(0)
	if err != nil {
		return nil
	}
	var out []indexedRecentOrRunEntry
	for _, valName := range valNames {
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
		normPath := normalizeWinPath(expandWindowsEnv(cleanCmd))
		if isProtectedPath(normPath) {
			normPath = ""
		}
		out = append(out, indexedRecentOrRunEntry{
			valName:   valName,
			valueData: cleanCmd,
			lowerText: strings.ToLower(strings.ReplaceAll(cleanCmd, "/", `\`)),
			normPath:  normPath,
			cmd:       buildIndexedCommand(cleanCmd),
		})
	}
	return out
}

func indexRecentDocsExeEntries(ctx context.Context) []indexedRecentOrRunEntry {
	if ctx != nil && ctx.Err() != nil {
		return nil
	}
	const recentExeSub = `Software\Microsoft\Windows\CurrentVersion\Explorer\RecentDocs\.exe`
	k, err := registry.OpenKey(registry.CURRENT_USER, recentExeSub, registry.QUERY_VALUE)
	if err != nil {
		return nil
	}
	defer k.Close()

	valNames, err := k.ReadValueNames(0)
	if err != nil {
		return nil
	}
	var out []indexedRecentOrRunEntry
	for _, valName := range valNames {
		if valName == "" || strings.EqualFold(valName, "MRUListEx") {
			continue
		}
		raw, _, valErr := k.GetBinaryValue(valName)
		if valErr != nil || len(raw) < 2 {
			continue
		}
		decoded := strings.TrimSpace(decodeRecentDocsEntry(raw))
		if decoded == "" {
			continue
		}
		normPath := normalizeWinPath(expandWindowsEnv(decoded))
		if isProtectedPath(normPath) {
			normPath = ""
		}
		out = append(out, indexedRecentOrRunEntry{
			valName:   valName,
			valueData: decoded,
			lowerText: strings.ToLower(strings.ReplaceAll(decoded, "/", `\`)),
			normPath:  normPath,
			cmd:       buildIndexedCommand(decoded),
		})
	}
	return out
}

func (idx *leftoverModerateIndex) queryClassesAndProtocols(matchCtx leftoverMatchContext, addItem func(LeftoverItem)) {
	if idx == nil || (len(matchCtx.appRootDirs) == 0 && len(matchCtx.exePaths) == 0) {
		return
	}

	var matchedProgIDs [2]map[string]struct{}
	for _, entry := range idx.classes {
		matched := false
		for _, cmd := range entry.commands {
			if matchCtx.matchesIndexedCommand(cmd) {
				matched = true
				break
			}
		}
		if !matched {
			continue
		}

		if matchedProgIDs[entry.hiveIdx] == nil {
			matchedProgIDs[entry.hiveIdx] = make(map[string]struct{})
		}
		matchedProgIDs[entry.hiveIdx][entry.lowerName] = struct{}{}

		reason := "ProgID / file class handler pointing to uninstalled app"
		if entry.hasURLProtocol {
			reason = fmt.Sprintf("URL Protocol (%s://) pointing to uninstalled app", entry.name)
		}
		addItem(LeftoverItem{
			Kind:   LeftoverRegistry,
			Path:   entry.fullPath,
			Risk:   RiskSafe,
			Reason: reason,
		})
	}

	for hiveIdx := range matchedProgIDs {
		for lowerProgID := range matchedProgIDs[hiveIdx] {
			for _, ext := range idx.extByProgID[hiveIdx][lowerProgID] {
				addItem(LeftoverItem{
					Kind:   LeftoverRegistry,
					Path:   ext.fullPath,
					Risk:   RiskReview,
					Reason: fmt.Sprintf("File extension association referencing %s", ext.progID),
				})
			}
		}
	}
}

func (idx *leftoverModerateIndex) queryClients(matchCtx leftoverMatchContext, addItem func(LeftoverItem)) {
	if idx == nil {
		return
	}
	for _, client := range idx.clients {
		for _, cmd := range client.commands {
			if matchCtx.matchesIndexedCommand(cmd) {
				addItem(LeftoverItem{
					Kind:   LeftoverRegistry,
					Path:   client.fullPath,
					Risk:   RiskSafe,
					Reason: "Application client registration pointing to uninstalled target",
				})
				break
			}
		}
	}
}

func (idx *leftoverModerateIndex) queryFirewallRules(matchCtx leftoverMatchContext, addItem func(LeftoverItem)) {
	if idx == nil || (len(matchCtx.appRootDirs) == 0 && len(matchCtx.exePaths) == 0) {
		return
	}
	for _, rule := range idx.firewall {
		matched := false
		for _, appNorm := range rule.appNormPaths {
			if matchCtx.matchesNormPath(appNorm) {
				matched = true
				break
			}
		}
		if !matched && rule.nameSuffixNorm != "" && matchCtx.matchesNormPath(rule.nameSuffixNorm) {
			matched = true
		}
		if !matched && matchCtx.matchesIndexedCommand(rule.valNameCmd) {
			matched = true
		}
		if !matched {
			continue
		}
		details, summary := parseFirewallRuleDetails(rule.valName, rule.valData)
		addItem(LeftoverItem{
			Kind:      LeftoverFirewall,
			Path:      firewallRulesRegPath,
			ValueName: rule.valName,
			ValueData: rule.valData,
			Risk:      RiskSafe,
			Reason:    summary,
			Details:   details,
		})
	}
}

func (idx *leftoverModerateIndex) queryServices(app InstalledApp, exactTargets map[string]struct{}, addItem func(LeftoverItem)) {
	if idx == nil {
		return
	}
	normInstall := normalizeWinPath(app.InstallLocation)
	hasInstallLoc := normInstall != "" && !isProtectedPath(normInstall)

	for _, svc := range idx.services {
		if hasInstallLoc && svc.normExe != "" && strings.HasPrefix(svc.normExe, normInstall+`\`) {
			addItem(LeftoverItem{
				Kind:   LeftoverService,
				Path:   svc.svcName,
				Risk:   RiskReview,
				Reason: fmt.Sprintf("Service binary points inside %s", app.InstallLocation),
			})
			continue
		}
		if svc.isAbsExe {
			_, svcMatch := exactTargets[svc.lowerSvcName]
			_, dispMatch := exactTargets[svc.lowerDisplayName]
			if svcMatch || dispMatch {
				if _, statErr := os.Stat(svc.rawExe); os.IsNotExist(statErr) {
					addItem(LeftoverItem{
						Kind:   LeftoverService,
						Path:   svc.svcName,
						Risk:   RiskReview,
						Reason: "Orphaned Windows service with missing executable",
					})
				}
			}
		}
	}
}

func (idx *leftoverModerateIndex) queryTasks(app InstalledApp, addItem func(LeftoverItem)) {
	if idx == nil || app.InstallLocation == "" || isProtectedPath(app.InstallLocation) {
		return
	}
	normInstall := strings.ToLower(filepath.Clean(app.InstallLocation))
	for _, task := range idx.tasks {
		if strings.Contains(task.lowerContent, normInstall) {
			addItem(LeftoverItem{
				Kind:   LeftoverTask,
				Path:   task.relPath,
				Risk:   RiskReview,
				Reason: "Scheduled task references application directory",
			})
		}
	}
}

func (idx *leftoverModerateIndex) queryShortcuts(ctx context.Context, matchCtx leftoverMatchContext, addItem func(LeftoverItem)) {
	if idx == nil {
		return
	}
	for _, sc := range idx.shortcuts {
		if ctx != nil && ctx.Err() != nil {
			return
		}
		target := sc.target
		matched := false
		if target != "" {
			matched = matchCtx.matchesNormPath(sc.normTarget)
		} else {
			if _, ok := matchFolderTokens(sc.baseNoExt, matchCtx.tokens, matchCtx.exactTargets); ok {
				target = resolveLnkTargetPath(ctx, sc.path)
				matched = target != "" && matchCtx.matchesPath(target)
			}
		}
		if matched {
			addItem(LeftoverItem{
				Kind:   LeftoverShortcut,
				Path:   sc.path,
				Risk:   RiskSafe,
				Reason: fmt.Sprintf("Shortcut pointing to %s", filepath.Base(target)),
			})
		}
	}
}

func (idx *leftoverAdvancedIndex) queryAdvancedTraces(matchCtx leftoverMatchContext, addItem func(LeftoverItem)) {
	if idx == nil {
		return
	}
	for _, vt := range idx.valueTraces {
		if matchCtx.matchesNormPath(vt.candidateNormPath) || matchCtx.matchesIndexedCommand(vt.valDataCmd) {
			addItem(LeftoverItem{
				Kind:      LeftoverRegistryValue,
				Path:      vt.regPath,
				ValueName: vt.valName,
				ValueData: vt.valData,
				Risk:      RiskReview,
				Reason:    vt.reason,
			})
		}
	}

	for _, ap := range idx.appPaths {
		if matchCtx.matchesIndexedCommand(ap.defCmd) || matchCtx.matchesNormPath(ap.pathNorm) {
			addItem(LeftoverItem{
				Kind:   LeftoverRegistry,
				Path:   ap.fullPath,
				Risk:   RiskReview,
				Reason: "Windows App Paths alias referencing uninstalled binary",
			})
		}
	}

	var walkTaskCache func(nodes []indexedTaskCacheNode)
	walkTaskCache = func(nodes []indexedTaskCacheNode) {
		for _, node := range nodes {
			if _, matched := matchFolderTokens(node.subName, matchCtx.tokens, matchCtx.exactTargets); matched {
				addItem(LeftoverItem{
					Kind:   LeftoverRegistry,
					Path:   node.fullPath,
					Risk:   RiskReview,
					Reason: "Windows TaskCache registry entry matching uninstalled app",
				})
				continue
			}
			if len(node.children) > 0 {
				walkTaskCache(node.children)
			}
		}
	}
	walkTaskCache(idx.taskCache)

	const runMRUPath = `HKCU\Software\Microsoft\Windows\CurrentVersion\Explorer\RunMRU`
	for _, entry := range idx.runMRU {
		if matchCtx.matchesIndexedExeReference(entry.cmd, entry.normPath, entry.lowerText) {
			addItem(LeftoverItem{
				Kind:      LeftoverRegistryValue,
				Path:      runMRUPath,
				ValueName: entry.valName,
				ValueData: entry.valueData,
				Risk:      RiskReview,
				Reason:    "Windows Run (Win+R) RunMRU history trace referencing uninstalled app",
			})
		}
	}

	const recentExePath = `HKCU\Software\Microsoft\Windows\CurrentVersion\Explorer\RecentDocs\.exe`
	for _, entry := range idx.recentDocs {
		if matchCtx.matchesIndexedExeReference(entry.cmd, entry.normPath, entry.lowerText) {
			addItem(LeftoverItem{
				Kind:      LeftoverRegistryValue,
				Path:      recentExePath,
				ValueName: entry.valName,
				ValueData: entry.valueData,
				Risk:      RiskReview,
				Reason:    "Windows RecentDocs\\.exe history trace referencing uninstalled executable",
			})
		}
	}
}
