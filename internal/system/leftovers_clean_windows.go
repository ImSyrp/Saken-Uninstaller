//go:build windows

package system

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"

	"golang.org/x/sys/windows/registry"
)

func deduplicateLeftovers(items []LeftoverItem) []LeftoverItem {
	byID := make(map[string]LeftoverItem, len(items))
	order := make([]string, 0, len(items))

	for _, item := range items {
		normPath := strings.TrimRight(strings.ToLower(strings.TrimSpace(item.Path)), `\`)
		normVal := strings.ToLower(strings.TrimSpace(item.ValueName))
		key := string(item.Kind) + "|" + normPath
		if normVal != "" {
			key += "|" + normVal
		}
		item.ID = key

		if prev, exists := byID[key]; exists {
			if item.Risk == RiskSafe && prev.Risk != RiskSafe {
				byID[key] = item
			}
			continue
		}
		byID[key] = item
		order = append(order, key)
	}

	deduped := make([]LeftoverItem, 0, len(order))
	for _, k := range order {
		deduped = append(deduped, byID[k])
	}

	// Collect kept folders shortest-first so parent folders always prune redundant subfolders/files.
	var folderItems []LeftoverItem
	for _, item := range deduped {
		if item.Kind == LeftoverFolder {
			folderItems = append(folderItems, item)
		}
	}
	sort.Slice(folderItems, func(i, j int) bool {
		return len(normalizeWinPath(folderItems[i].Path)) < len(normalizeWinPath(folderItems[j].Path))
	})

	keptFolders := make([]string, 0, len(folderItems))
	prunedFolders := make(map[string]struct{})
	for _, f := range folderItems {
		norm := normalizeWinPath(f.Path)
		if isStrictDescendantOfAny(norm, keptFolders) {
			prunedFolders[f.ID] = struct{}{}
			continue
		}
		keptFolders = append(keptFolders, norm)
	}

	// Collect kept registry keys shortest-first so parent keys prune redundant descendant subkeys/values.
	var regItems []LeftoverItem
	for _, item := range deduped {
		if item.Kind == LeftoverRegistry {
			regItems = append(regItems, item)
		}
	}
	sort.Slice(regItems, func(i, j int) bool {
		return len(normalizeRegKeyPath(regItems[i].Path)) < len(normalizeRegKeyPath(regItems[j].Path))
	})

	keptRegKeys := make([]string, 0, len(regItems))
	prunedReg := make(map[string]struct{})
	for _, r := range regItems {
		norm := normalizeRegKeyPath(r.Path)
		if isStrictDescendantOfAny(norm, keptRegKeys) {
			prunedReg[r.ID] = struct{}{}
			continue
		}
		keptRegKeys = append(keptRegKeys, norm)
	}

	out := make([]LeftoverItem, 0, len(deduped))
	for _, item := range deduped {
		switch item.Kind {
		case LeftoverFolder:
			if _, dropped := prunedFolders[item.ID]; dropped {
				continue
			}
		case LeftoverFile, LeftoverShortcut:
			if isStrictDescendantOfAny(normalizeWinPath(item.Path), keptFolders) {
				continue
			}
		case LeftoverRegistry:
			if _, dropped := prunedReg[item.ID]; dropped {
				continue
			}
		case LeftoverRegistryValue:
			normKey := normalizeRegKeyPath(item.Path)
			if isEqualOrDescendantOfAny(normKey, keptRegKeys) {
				continue
			}
		}
		out = append(out, item)
	}
	return out
}

func normalizeRegKeyPath(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	slashed := strings.ReplaceAll(trimmed, `/`, `\`)
	for strings.Contains(slashed, `\\`) {
		slashed = strings.ReplaceAll(slashed, `\\`, `\`)
	}
	lower := strings.TrimRight(strings.ToLower(strings.TrimSpace(slashed)), `\`)
	switch {
	case lower == "hkey_local_machine":
		return "hklm"
	case strings.HasPrefix(lower, `hkey_local_machine\`):
		return `hklm\` + lower[len(`hkey_local_machine\`):]
	case lower == "hkey_current_user":
		return "hkcu"
	case strings.HasPrefix(lower, `hkey_current_user\`):
		return `hkcu\` + lower[len(`hkey_current_user\`):]
	case lower == "hkey_classes_root":
		return "hkcr"
	case strings.HasPrefix(lower, `hkey_classes_root\`):
		return `hkcr\` + lower[len(`hkey_classes_root\`):]
	case lower == "hkey_users":
		return "hku"
	case strings.HasPrefix(lower, `hkey_users\`):
		return `hku\` + lower[len(`hkey_users\`):]
	default:
		return lower
	}
}

func isStrictDescendantOfAny(path string, ancestors []string) bool {
	for _, anc := range ancestors {
		if strings.HasPrefix(path, anc+`\`) {
			return true
		}
	}
	return false
}

func isEqualOrDescendantOfAny(path string, ancestors []string) bool {
	for _, anc := range ancestors {
		if path == anc || strings.HasPrefix(path, anc+`\`) {
			return true
		}
	}
	return false
}

func populateLeftoverMetadata(ctx context.Context, items []LeftoverItem) {
	workers := runtime.NumCPU()
	if workers > 4 {
		workers = 4
	}
	if workers < 1 {
		workers = 1
	}

	jobs := make(chan int)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for idx := range jobs {
				if ctx.Err() != nil {
					return
				}
				switch items[idx].Kind {
				case LeftoverFolder:
					sizeBytes, fileCount := computeDirSizeAndCount(ctx, items[idx].Path, 25000)
					items[idx].SizeBytes = sizeBytes
					items[idx].FileCount = fileCount
				case LeftoverFile, LeftoverShortcut:
					if info, err := os.Stat(items[idx].Path); err == nil {
						items[idx].SizeBytes = info.Size()
						items[idx].FileCount = 1
					}
				case LeftoverRegistry:
					subkeys, values := countRegistryKeyStats(ctx, items[idx].Path, 5000)
					items[idx].SubkeyCount = subkeys
					items[idx].ValueCount = values
				}
			}
		}()
	}

	for i := range items {
		switch items[i].Kind {
		case LeftoverFolder, LeftoverFile, LeftoverShortcut, LeftoverRegistry:
			select {
			case jobs <- i:
			case <-ctx.Done():
				close(jobs)
				wg.Wait()
				return
			}
		}
	}
	close(jobs)
	wg.Wait()
}

func computeDirSizeAndCount(ctx context.Context, root string, maxEntries int) (int64, int) {
	if root == "" || isProtectedPath(root) {
		return 0, 0
	}
	if info, err := os.Lstat(toExtendedWinPath(root)); err != nil || !info.IsDir() || isReparseOrSymlinkMode(info.Mode()) {
		return 0, 0
	}
	var total int64
	files := 0
	fastWalkSingle(ctx, root, fastWalkSingleOptions{
		maxEntries:     int64(maxEntries),
		countDirsInCap: true,
		onFile: func(_ string, _ string, e fastDirEntry) bool {
			total += e.size
			files++
			return true
		},
	})
	return total, files
}

func countRegistryKeyStats(ctx context.Context, fullPath string, maxKeys int) (subkeys int, values int) {
	root, _, subKey, err := parseRegistryPath(fullPath)
	if err != nil {
		return 0, 0
	}
	k, err := registry.OpenKey(root, subKey, registry.QUERY_VALUE|registry.ENUMERATE_SUB_KEYS)
	if err != nil {
		return 0, 0
	}
	defer k.Close()

	visited := 0
	var walk func(reg registry.Key)
	walk = func(reg registry.Key) {
		if ctx.Err() != nil || visited >= maxKeys {
			return
		}
		visited++
		if info, err := reg.Stat(); err == nil {
			values += int(info.ValueCount)
		}
		childNames, err := reg.ReadSubKeyNames(0)
		if err != nil {
			return
		}
		subkeys += len(childNames)
		for _, childName := range childNames {
			if ctx.Err() != nil || visited >= maxKeys {
				return
			}
			if child, openErr := registry.OpenKey(reg, childName, registry.QUERY_VALUE|registry.ENUMERATE_SUB_KEYS); openErr == nil {
				walk(child)
				_ = child.Close()
			}
		}
	}
	walk(k)
	return subkeys, values
}

func inspectLeftoverItem(ctx context.Context, item LeftoverItem) ([]LeftoverDetailEntry, error) {
	switch item.Kind {
	case LeftoverFirewall:
		if len(item.Details) > 0 {
			return item.Details, nil
		}
		details, _ := parseFirewallRuleDetails(item.ValueName, item.ValueData)
		return details, nil

	case LeftoverRegistryValue:
		return []LeftoverDetailEntry{
			{Label: "Registry Key", Detail: item.Path, Kind: "registry"},
			{Label: item.ValueName, Detail: item.ValueData, Kind: "value"},
		}, nil

	case LeftoverFolder:
		entries, err := os.ReadDir(item.Path)
		if err != nil {
			return nil, err
		}
		out := make([]LeftoverDetailEntry, 0, minInt(len(entries), 80))
		for i, entry := range entries {
			if ctx.Err() != nil || i >= 80 {
				break
			}
			full := filepath.Join(item.Path, entry.Name())
			if entry.IsDir() {
				sizeBytes, fileCount := computeDirSizeAndCount(ctx, full, 2500)
				out = append(out, LeftoverDetailEntry{
					Label:     entry.Name(),
					Detail:    fmt.Sprintf("%d files", fileCount),
					SizeBytes: sizeBytes,
					Kind:      "folder",
				})
			} else {
				var sz int64
				if info, statErr := entry.Info(); statErr == nil {
					sz = info.Size()
				}
				out = append(out, LeftoverDetailEntry{
					Label:     entry.Name(),
					Detail:    full,
					SizeBytes: sz,
					Kind:      "file",
				})
			}
		}
		sort.Slice(out, func(i, j int) bool {
			if out[i].Kind != out[j].Kind {
				return out[i].Kind == "folder"
			}
			return out[i].SizeBytes > out[j].SizeBytes
		})
		return out, nil

	case LeftoverFile, LeftoverShortcut:
		out := []LeftoverDetailEntry{
			{Label: filepath.Base(item.Path), Detail: item.Path, SizeBytes: item.SizeBytes, Kind: string(item.Kind)},
		}
		if item.Kind == LeftoverShortcut {
			if target := resolveLnkTargetPath(ctx, item.Path); target != "" {
				out = append(out, LeftoverDetailEntry{Label: "Target", Detail: target, Kind: "attr"})
			}
		}
		return out, nil

	case LeftoverRegistry:
		root, _, subKey, err := parseRegistryPath(item.Path)
		if err != nil {
			return nil, err
		}
		k, err := registry.OpenKey(root, subKey, registry.QUERY_VALUE|registry.ENUMERATE_SUB_KEYS)
		if err != nil {
			return nil, err
		}
		defer k.Close()

		var out []LeftoverDetailEntry
		if valNames, err := k.ReadValueNames(0); err == nil {
			sort.Strings(valNames)
			for i, name := range valNames {
				if i >= 50 {
					break
				}
				dispName := name
				if dispName == "" {
					dispName = "(Default)"
				}
				out = append(out, LeftoverDetailEntry{
					Label:  dispName,
					Detail: readRegValuePreview(k, name),
					Kind:   "value",
				})
			}
		}
		if subNames, err := k.ReadSubKeyNames(0); err == nil {
			sort.Strings(subNames)
			for i, sub := range subNames {
				if i >= 50 {
					break
				}
				subStat, valStat := 0, 0
				if sk, openErr := registry.OpenKey(k, sub, registry.QUERY_VALUE|registry.ENUMERATE_SUB_KEYS); openErr == nil {
					if info, stErr := sk.Stat(); stErr == nil {
						subStat = int(info.SubKeyCount)
						valStat = int(info.ValueCount)
					}
					_ = sk.Close()
				}
				out = append(out, LeftoverDetailEntry{
					Label:  sub,
					Detail: fmt.Sprintf("%d subkeys · %d values", subStat, valStat),
					Kind:   "registry",
				})
			}
		}
		return out, nil

	case LeftoverService:
		k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SYSTEM\CurrentControlSet\Services\`+item.Path, registry.QUERY_VALUE)
		if err != nil {
			return nil, err
		}
		defer k.Close()
		var out []LeftoverDetailEntry
		for _, field := range []string{"DisplayName", "ImagePath", "Description"} {
			if val, _, valErr := k.GetStringValue(field); valErr == nil && strings.TrimSpace(val) != "" {
				out = append(out, LeftoverDetailEntry{Label: field, Detail: val, Kind: "attr"})
			}
		}
		return out, nil

	case LeftoverTask:
		taskFile, pathErr := resolveSafeTaskXMLFile(item.Path)
		if pathErr != nil {
			return nil, pathErr
		}
		raw, err := os.ReadFile(taskFile)
		if err != nil {
			return nil, err
		}
		xmlText := decodeTaskXML(raw)
		out := []LeftoverDetailEntry{
			{Label: "Task XML", Detail: taskFile, Kind: "file"},
		}
		if cmd := extractXMLTagValue(xmlText, "Command"); cmd != "" {
			out = append(out, LeftoverDetailEntry{Label: "Command", Detail: cmd, Kind: "attr"})
		}
		if args := extractXMLTagValue(xmlText, "Arguments"); args != "" {
			out = append(out, LeftoverDetailEntry{Label: "Arguments", Detail: args, Kind: "attr"})
		}
		return out, nil
	}
	return []LeftoverDetailEntry{}, nil
}

func readRegValuePreview(k registry.Key, name string) string {
	if s, _, err := k.GetStringValue(name); err == nil {
		return s
	}
	if d, _, err := k.GetIntegerValue(name); err == nil {
		return "0x" + strconv.FormatUint(d, 16) + fmt.Sprintf(" (%d)", d)
	}
	if b, _, err := k.GetBinaryValue(name); err == nil {
		return fmt.Sprintf("(%d bytes binary)", len(b))
	}
	if list, _, err := k.GetStringsValue(name); err == nil {
		return strings.Join(list, "; ")
	}
	return "(value)"
}

func extractXMLTagValue(xmlText, tag string) string {
	openTag := "<" + tag + ">"
	closeTag := "</" + tag + ">"
	lower := strings.ToLower(xmlText)
	start := strings.Index(lower, strings.ToLower(openTag))
	if start < 0 {
		return ""
	}
	start += len(openTag)
	end := strings.Index(lower[start:], strings.ToLower(closeTag))
	if end < 0 {
		return ""
	}
	return strings.TrimSpace(xmlText[start : start+end])
}

func leftoverDisplayName(item LeftoverItem) string {
	if item.Kind == LeftoverRegistryValue && strings.TrimSpace(item.ValueName) != "" {
		return item.ValueName
	}
	trimmed := strings.TrimRight(strings.TrimSpace(item.Path), `\/`)
	if base := filepath.Base(trimmed); base != "" && base != "." {
		return base
	}
	return item.Path
}

func removeSelectedLeftovers(ctx context.Context, items []LeftoverItem, backupDir string, createBackup bool, subject string, settings AppSettings) (CleanResult, error) {
	return removeSelectedLeftoversWithProgress(ctx, items, backupDir, createBackup, subject, settings, nil)
}

func removeSelectedLeftoversWithProgress(
	ctx context.Context,
	items []LeftoverItem,
	backupDir string,
	createBackup bool,
	subject string,
	settings AppSettings,
	onProgress func(JunkProgressEvent),
) (CleanResult, error) {
	result := CleanResult{
		Errors: make([]string, 0),
	}
	total := len(items)
	if total == 0 {
		return result, nil
	}

	emit := func(ev JunkProgressEvent) {
		if onProgress != nil {
			ev.Operation = "leftovers"
			onProgress(ev)
		}
	}

	regPathsToBackup := make([]string, 0)
	regValuesToBackup := make([]regValueBackupTarget, 0)
	for _, item := range items {
		switch item.Kind {
		case LeftoverRegistry:
			regPathsToBackup = append(regPathsToBackup, item.Path)
		case LeftoverRegistryValue, LeftoverFirewall:
			if item.ValueName != "" {
				regValuesToBackup = append(regValuesToBackup, regValueBackupTarget{
					KeyPath:   item.Path,
					ValueName: item.ValueName,
				})
			}
		case LeftoverService:
			regPathsToBackup = append(regPathsToBackup, `HKLM\SYSTEM\CurrentControlSet\Services\`+item.Path)
		}
	}

	registryAllowed := true
	if ctx.Err() == nil && createBackup && (len(regPathsToBackup) > 0 || len(regValuesToBackup) > 0) {
		backupPath, err := exportRegistryBackupWithValues(buildLeftoverBackupPrefix(subject), regPathsToBackup, regValuesToBackup, backupDir)
		if err != nil {
			registryAllowed = false
			result.Errors = append(result.Errors, fmt.Sprintf("Registry backup failed (registry edits skipped): %v", err))
		} else {
			result.BackupPath = backupPath
		}
	}

	directFolderSettings := settings
	directFolderSettings.JunkDeleteToBin = false
	directFolderSettings.JunkIgnoreRecentHours = 0
	directFolderSettings.JunkIgnoreRecent24h = false
	if len(settings.ExcludedFolders) > 0 {
		merged := make([]string, 0, len(settings.JunkExcludedFolders)+len(settings.ExcludedFolders))
		merged = append(merged, settings.JunkExcludedFolders...)
		merged = append(merged, settings.ExcludedFolders...)
		directFolderSettings.JunkExcludedFolders = merged
	}

	for idx, item := range items {
		displayName := leftoverDisplayName(item)
		if ctx.Err() != nil {
			result.Cancelled = true
			emit(JunkProgressEvent{
				Stage:          "cancelled",
				CategoryID:     item.ID,
				CategoryName:   displayName,
				Index:          idx,
				Total:          total,
				CompletedCount: idx,
				RemovedCount:   result.RemovedCount,
				SkippedCount:   result.SkippedCount,
				FailedCount:    result.FailedCount,
				FreedBytes:     result.FreedBytes,
			})
			break
		}

		emit(JunkProgressEvent{
			Stage:          "cleaning",
			CategoryID:     item.ID,
			CategoryName:   displayName,
			Index:          idx,
			Total:          total,
			CompletedCount: idx,
			RemovedCount:   result.RemovedCount,
			SkippedCount:   result.SkippedCount,
			FailedCount:    result.FailedCount,
			FreedBytes:     result.FreedBytes,
		})

		var catRemoved, catSkipped, catFailed int
		var catFreed int64
		var catErr string

		if isLeftoverExcluded(item, settings) {
			catSkipped++
			result.SkippedCount++
			emit(JunkProgressEvent{
				Stage:          "category_done",
				CategoryID:     item.ID,
				CategoryName:   displayName,
				Index:          idx,
				Total:          total,
				CompletedCount: idx + 1,
				RemovedCount:   result.RemovedCount,
				SkippedCount:   result.SkippedCount,
				FailedCount:    result.FailedCount,
				FreedBytes:     result.FreedBytes,
			})
			continue
		}

		switch item.Kind {
		case LeftoverFile, LeftoverFolder, LeftoverShortcut:
			if hasUnsafePathChars(item.Path) || isUNCPath(item.Path) || isProtectedPath(item.Path) {
				catFailed++
				catErr = fmt.Sprintf("Blocked protected path: %s", item.Path)
				result.Errors = append(result.Errors, catErr)
				break
			}
			lstatInfo, lstatErr := os.Lstat(toExtendedWinPath(item.Path))
			if lstatErr == nil && (isReparseOrSymlinkMode(lstatInfo.Mode()) || isPathReparsePoint(item.Path)) {
				catFailed++
				catErr = fmt.Sprintf("Blocked symlink or NTFS junction: %s", item.Path)
				result.Errors = append(result.Errors, catErr)
				break
			}
			if settings.StopRunningProcesses {
				if item.Kind == LeftoverFolder {
					stopProcessesInDir(item.Path)
				} else if item.Kind == LeftoverFile {
					stopProcessesMatchingFile(item.Path)
				}
			}
			sizeBefore := item.SizeBytes
			if sizeBefore == 0 && lstatErr == nil && !isReparseOrSymlinkMode(lstatInfo.Mode()) {
				if lstatInfo.IsDir() {
					sizeBefore = computeDirSize(ctx, item.Path, 25000)
				} else if lstatInfo.Mode().IsRegular() {
					sizeBefore = lstatInfo.Size()
				}
			}

			if settings.DeleteLeftoversToBin {
				rmErr := deletePathToRecycleBin(item.Path)
				if rmErr != nil {
					if isFileLockedOrAccessErr(rmErr) {
						catSkipped++
					} else if !isFileGoneErr(rmErr) {
						catFailed++
						catErr = fmt.Sprintf("Failed to remove %s: %v", item.Path, rmErr)
						result.Errors = append(result.Errors, catErr)
					}
				} else {
					catRemoved++
					catFreed += sizeBefore
				}
			} else if item.Kind == LeftoverFolder {
				r, s, f, fb := cleanDirContentsWithProgress(ctx, item.Path, directFolderSettings, func(curRemoved, curSkipped int, curFreed int64) {
					emit(JunkProgressEvent{
						Stage:              "cleaning",
						CategoryID:         item.ID,
						CategoryName:       displayName,
						Index:              idx,
						Total:              total,
						CompletedCount:     idx,
						RemovedCount:       result.RemovedCount + curRemoved,
						SkippedCount:       result.SkippedCount + curSkipped,
						FailedCount:        result.FailedCount,
						FreedBytes:         result.FreedBytes + curFreed,
						CategoryRemoved:    curRemoved,
						CategorySkipped:    curSkipped,
						CategoryFreedBytes: curFreed,
					})
				})
				if ctx.Err() == nil && s == 0 && f == 0 {
					removeEmptyDirBestEffort(item.Path)
				}
				catRemoved, catSkipped, catFailed, catFreed = r, s, f, fb
				if catRemoved == 0 && catSkipped == 0 && catFailed == 0 {
					if _, statErr := os.Lstat(toExtendedWinPath(item.Path)); os.IsNotExist(statErr) {
						catRemoved = 1
					}
				}
			} else {
				switch removeFileBestEffort(item.Path, false) {
				case removeDeleted:
					catRemoved++
					catFreed += sizeBefore
				case removeSkipped:
					catSkipped++
				case removeFailed:
					catFailed++
					catErr = fmt.Sprintf("Failed to remove %s", item.Path)
					result.Errors = append(result.Errors, catErr)
				}
			}

		case LeftoverRegistry:
			if !registryAllowed {
				catFailed++
			} else if err := deleteRegistryPathRecursive(item.Path); err != nil {
				catFailed++
				catErr = fmt.Sprintf("Failed to delete registry key %s: %v", item.Path, err)
				result.Errors = append(result.Errors, catErr)
			} else {
				catRemoved++
			}

		case LeftoverRegistryValue:
			if !registryAllowed {
				catFailed++
			} else if err := deleteRegistryValue(item.Path, item.ValueName); err != nil {
				catFailed++
				catErr = fmt.Sprintf("Failed to delete registry value %s [%s]: %v", item.Path, item.ValueName, err)
				result.Errors = append(result.Errors, catErr)
			} else {
				catRemoved++
			}

		case LeftoverFirewall:
			if !registryAllowed {
				catFailed++
			} else if normalizeRegKeyPath(item.Path) != strings.ToLower(firewallRulesRegPath) {
				catFailed++
				catErr = fmt.Sprintf("Blocked non-firewall registry path: %s", item.Path)
				result.Errors = append(result.Errors, catErr)
			} else if err := deleteRegistryValue(item.Path, item.ValueName); err != nil {
				catFailed++
				catErr = fmt.Sprintf("Failed to delete firewall rule [%s]: %v", item.ValueName, err)
				result.Errors = append(result.Errors, catErr)
			} else {
				catRemoved++
			}

		case LeftoverService:
			if !registryAllowed {
				catFailed++
			} else if !isSafeServiceDeleteTarget(item.Path) {
				catFailed++
				catErr = fmt.Sprintf("Blocked protected service: %s", item.Path)
				result.Errors = append(result.Errors, catErr)
			} else {
				scExe := systemExePath(`System32\sc.exe`, "sc.exe")
				_ = hiddenCmd(ctx, scExe, "stop", item.Path).Run()
				if out, err := hiddenCmd(ctx, scExe, "delete", item.Path).CombinedOutput(); err != nil {
					catFailed++
					catErr = fmt.Sprintf("Failed to delete service %s: %s", item.Path, strings.TrimSpace(string(out)))
					result.Errors = append(result.Errors, catErr)
				} else {
					catRemoved++
				}
			}

		case LeftoverTask:
			if !isSafeScheduledTaskDeleteTarget(item.Path) {
				catFailed++
				catErr = fmt.Sprintf("Blocked protected scheduled task: %s", item.Path)
				result.Errors = append(result.Errors, catErr)
			} else if out, err := hiddenCmd(ctx, systemExePath(`System32\schtasks.exe`, "schtasks.exe"), "/Delete", "/TN", item.Path, "/F").CombinedOutput(); err != nil {
				catFailed++
				catErr = fmt.Sprintf("Failed to delete scheduled task %s: %s", item.Path, strings.TrimSpace(string(out)))
				result.Errors = append(result.Errors, catErr)
			} else {
				catRemoved++
			}
		}

		result.RemovedCount += catRemoved
		result.SkippedCount += catSkipped
		result.FailedCount += catFailed
		result.FreedBytes += catFreed
		if catRemoved > 0 {
			result.RemovedItems = append(result.RemovedItems, HistoryRemovedItem{
				Kind:      string(item.Kind),
				Path:      item.Path,
				Label:     strings.TrimSpace(item.ValueName),
				Account:   item.Account,
				SizeBytes: catFreed,
			})
		}

		if ctx.Err() != nil {
			result.Cancelled = true
			emit(JunkProgressEvent{
				Stage:              "cancelled",
				CategoryID:         item.ID,
				CategoryName:       displayName,
				Index:              idx,
				Total:              total,
				CompletedCount:     idx,
				RemovedCount:       result.RemovedCount,
				SkippedCount:       result.SkippedCount,
				FailedCount:        result.FailedCount,
				FreedBytes:         result.FreedBytes,
				CategoryRemoved:    catRemoved,
				CategorySkipped:    catSkipped,
				CategoryFailed:     catFailed,
				CategoryFreedBytes: catFreed,
			})
			break
		}

		emit(JunkProgressEvent{
			Stage:              "category_done",
			CategoryID:         item.ID,
			CategoryName:       displayName,
			Index:              idx,
			Total:              total,
			CompletedCount:     idx + 1,
			RemovedCount:       result.RemovedCount,
			SkippedCount:       result.SkippedCount,
			FailedCount:        result.FailedCount,
			FreedBytes:         result.FreedBytes,
			CategoryRemoved:    catRemoved,
			CategorySkipped:    catSkipped,
			CategoryFailed:     catFailed,
			CategoryFreedBytes: catFreed,
			Error:              catErr,
		})
	}

	if !result.Cancelled {
		emit(JunkProgressEvent{
			Stage:          "done",
			Total:          total,
			CompletedCount: total,
			RemovedCount:   result.RemovedCount,
			SkippedCount:   result.SkippedCount,
			FailedCount:    result.FailedCount,
			FreedBytes:     result.FreedBytes,
		})
	}

	return result, nil
}

func deleteRegistryValue(keyPath, valueName string) error {
	if strings.TrimSpace(valueName) == "" {
		return fmt.Errorf("missing registry value name")
	}
	if isProtectedRegistryValueKey(keyPath) {
		return fmt.Errorf("refusing to delete value under protected registry key: %s", keyPath)
	}
	root, _, subKey, err := parseRegistryPath(keyPath)
	if err != nil {
		return err
	}
	if strings.TrimSpace(subKey) == "" {
		return fmt.Errorf("refusing empty registry subkey: %s", keyPath)
	}
	k, err := registry.OpenKey(root, subKey, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		if err == registry.ErrNotExist {
			return nil
		}
		return err
	}
	defer k.Close()

	if err := k.DeleteValue(valueName); err != nil && err != registry.ErrNotExist {
		return err
	}
	if strings.EqualFold(subKey, `Software\Microsoft\Windows\CurrentVersion\Explorer\RunMRU`) && len(valueName) == 1 {
		if mruList, _, listErr := k.GetStringValue("MRUList"); listErr == nil {
			updated := filterRunMRUList(mruList, valueName)
			if updated != mruList {
				_ = k.SetStringValue("MRUList", updated)
			}
		}
	}
	return nil
}

func deleteRegistryPathRecursive(fullPath string) error {
	if isProtectedRegistryKey(fullPath) {
		return fmt.Errorf("refusing to delete protected registry key: %s", fullPath)
	}
	root, _, subKey, err := parseRegistryPath(fullPath)
	if err != nil {
		return err
	}
	return deleteRegSubKey(root, subKey)
}

func deleteRegSubKey(parent registry.Key, subKey string) error {
	k, err := registry.OpenKey(parent, subKey, registry.ENUMERATE_SUB_KEYS|registry.QUERY_VALUE)
	if err != nil {
		if err == registry.ErrNotExist {
			return nil
		}
		return err
	}

	children, readErr := k.ReadSubKeyNames(0)
	_ = k.Close()
	if readErr == nil {
		for _, child := range children {
			if err := deleteRegSubKey(parent, subKey+`\`+child); err != nil {
				return err
			}
		}
	}

	return registry.DeleteKey(parent, subKey)
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
