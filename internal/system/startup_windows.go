//go:build windows

package system

import (
	"context"
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const filetimeEpochDiff100ns = 116444736000000000

type startupRegSpec struct {
	root         registry.Key
	runSubKey    string
	displayKey   string
	approvedKey  string
	accessFlag   uint32
	approvedFlag uint32
	source       string
}

var startupRegistrySources = []startupRegSpec{
	{
		root:         registry.CURRENT_USER,
		runSubKey:    `SOFTWARE\Microsoft\Windows\CurrentVersion\Run`,
		displayKey:   `HKCU\SOFTWARE\Microsoft\Windows\CurrentVersion\Run`,
		approvedKey:  `SOFTWARE\Microsoft\Windows\CurrentVersion\Explorer\StartupApproved\Run`,
		accessFlag:   0,
		approvedFlag: 0,
		source:       "HKCU Run",
	},
	{
		root:         registry.LOCAL_MACHINE,
		runSubKey:    `SOFTWARE\Microsoft\Windows\CurrentVersion\Run`,
		displayKey:   `HKLM\SOFTWARE\Microsoft\Windows\CurrentVersion\Run`,
		approvedKey:  `SOFTWARE\Microsoft\Windows\CurrentVersion\Explorer\StartupApproved\Run`,
		accessFlag:   registry.WOW64_64KEY,
		approvedFlag: registry.WOW64_64KEY,
		source:       "HKLM Run",
	},
	{
		root:         registry.LOCAL_MACHINE,
		runSubKey:    `SOFTWARE\Microsoft\Windows\CurrentVersion\Run`,
		displayKey:   `HKLM\SOFTWARE\WOW6432Node\Microsoft\Windows\CurrentVersion\Run`,
		approvedKey:  `SOFTWARE\Microsoft\Windows\CurrentVersion\Explorer\StartupApproved\Run32`,
		accessFlag:   registry.WOW64_32KEY,
		approvedFlag: registry.WOW64_64KEY,
		source:       "HKLM Run (x86)",
	},
}

type startupFolderSpec struct {
	dir          string
	root         registry.Key
	approvedKey  string
	approvedFlag uint32
	source       string
}

func startupFolderSources() []startupFolderSpec {
	var specs []startupFolderSpec
	if appData := strings.TrimSpace(os.Getenv("APPDATA")); appData != "" {
		specs = append(specs, startupFolderSpec{
			dir:          filepath.Join(appData, "Microsoft", "Windows", "Start Menu", "Programs", "Startup"),
			root:         registry.CURRENT_USER,
			approvedKey:  `SOFTWARE\Microsoft\Windows\CurrentVersion\Explorer\StartupApproved\StartupFolder`,
			approvedFlag: 0,
			source:       "User Startup",
		})
	}
	if progData := strings.TrimSpace(os.Getenv("ProgramData")); progData != "" {
		specs = append(specs, startupFolderSpec{
			dir:          filepath.Join(progData, "Microsoft", "Windows", "Start Menu", "Programs", "Startup"),
			root:         registry.LOCAL_MACHINE,
			approvedKey:  `SOFTWARE\Microsoft\Windows\CurrentVersion\Explorer\StartupApproved\StartupFolder`,
			approvedFlag: registry.WOW64_64KEY,
			source:       "All Users Startup",
		})
	}
	return specs
}

func isStartupApprovedEnabled(raw []byte) bool {
	if len(raw) == 0 {
		return true
	}
	// Windows Task Manager treats odd bit 0 (e.g. 0x03, 0x07) as disabled and even (0x02, 0x06) as enabled.
	return (raw[0] & 0x01) == 0
}

func encodeStartupApproved(enabled bool, now time.Time) []byte {
	buf := make([]byte, 12)
	if enabled {
		buf[0] = 0x02
		return buf
	}
	buf[0] = 0x03
	ft := uint64(now.UTC().UnixNano()/100) + filetimeEpochDiff100ns
	binary.LittleEndian.PutUint64(buf[4:12], ft)
	return buf
}

func readStartupApprovedMap(root registry.Key, subKey string, accessFlag uint32) map[string]bool {
	out := make(map[string]bool)
	k, err := registry.OpenKey(root, subKey, registry.QUERY_VALUE|accessFlag)
	if err != nil {
		return out
	}
	defer k.Close()

	names, err := k.ReadValueNames(0)
	if err != nil {
		return out
	}
	for _, name := range names {
		raw, _, binErr := k.GetBinaryValue(name)
		if binErr != nil {
			continue
		}
		out[strings.ToLower(name)] = isStartupApprovedEnabled(raw)
	}
	return out
}

func listStartupItems(ctx context.Context) ([]StartupItem, error) {
	return listStartupItemsWithOptions(ctx, true)
}

func listStartupItemsLight(ctx context.Context) ([]StartupItem, error) {
	return listStartupItemsWithOptions(ctx, false)
}

func listStartupItemsWithOptions(ctx context.Context, includeIcons bool) ([]StartupItem, error) {
	items := make([]StartupItem, 0, 48)
	byPath, byPID := runningProcessMetrics()

	for _, spec := range startupRegistrySources {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		k, err := registry.OpenKey(spec.root, spec.runSubKey, registry.QUERY_VALUE|spec.accessFlag)
		if err != nil {
			continue
		}
		names, readErr := k.ReadValueNames(0)
		if readErr != nil {
			_ = k.Close()
			continue
		}

		approved := readStartupApprovedMap(spec.root, spec.approvedKey, spec.approvedFlag)
		for _, name := range names {
			if strings.TrimSpace(name) == "" {
				continue
			}
			cmd, _, valErr := k.GetStringValue(name)
			if valErr != nil {
				continue
			}
			enabled := true
			if state, ok := approved[strings.ToLower(name)]; ok {
				enabled = state
			}
			cleanCmd := strings.TrimSpace(cmd)
			exe, _ := parseWindowsCommand(expandWindowsEnv(cleanCmd))
			usage, isRunning := byPath[normalizeWinPath(exe)]
			safety, safetyReason := classifyStartupSafety(name, cleanCmd, "", 0)

			items = append(items, StartupItem{
				ID:           spec.source + "|" + name,
				Name:         name,
				Command:      cleanCmd,
				Location:     spec.displayKey + `\` + name,
				Source:       spec.source,
				Kind:         "registry",
				Running:      isRunning,
				Enabled:      enabled,
				MemoryBytes:  usage.MemoryBytes,
				ProcessCount: usage.ProcessCount,
				Safety:       safety,
				SafetyReason: safetyReason,
			})
		}
		_ = k.Close()
	}

	for _, spec := range startupFolderSources() {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		entries, err := os.ReadDir(spec.dir)
		if err != nil {
			continue
		}
		approved := readStartupApprovedMap(spec.root, spec.approvedKey, spec.approvedFlag)
		for _, entry := range entries {
			if entry.IsDir() || strings.EqualFold(entry.Name(), "desktop.ini") {
				continue
			}
			fullPath := filepath.Join(spec.dir, entry.Name())
			enabled := true
			if state, ok := approved[strings.ToLower(entry.Name())]; ok {
				enabled = state
			}
			usage, isRunning := byPath[normalizeWinPath(fullPath)]
			safety, safetyReason := classifyStartupSafety(entry.Name(), fullPath, "", 0)

			items = append(items, StartupItem{
				ID:           spec.source + "|" + entry.Name(),
				Name:         entry.Name(),
				Command:      fullPath,
				Location:     fullPath,
				Source:       spec.source,
				Kind:         "folder",
				Running:      isRunning,
				Enabled:      enabled,
				MemoryBytes:  usage.MemoryBytes,
				ProcessCount: usage.ProcessCount,
				Safety:       safety,
				SafetyReason: safetyReason,
			})
		}
	}

	items = append(items, listThirdPartyServices(ctx, byPath, byPID)...)
	if includeIcons {
		populateStartupIcons(ctx, items)
	}

	sort.Slice(items, func(i, j int) bool {
		li := strings.ToLower(items[i].Name)
		lj := strings.ToLower(items[j].Name)
		if li == lj {
			return items[i].Source < items[j].Source
		}
		return li < lj
	})

	return items, nil
}

func listThirdPartyServices(ctx context.Context, byPath map[string]processUsage, byPID map[uint32]uint64) []StartupItem {
	const servicesRoot = `SYSTEM\CurrentControlSet\Services`
	parent, err := registry.OpenKey(registry.LOCAL_MACHINE, servicesRoot, registry.QUERY_VALUE|registry.ENUMERATE_SUB_KEYS)
	if err != nil {
		return nil
	}
	defer parent.Close()

	names, err := parent.ReadSubKeyNames(0)
	if err != nil {
		return nil
	}

	type rawSvc struct {
		keyName         string
		displayName     string
		command         string
		normExe         string
		enabled         bool
		launchProtected uint64
	}

	candidates := make([]rawSvc, 0, 32)
	svcKeys := make([]string, 0, 32)
	winDir := strings.ToLower(windowsRootDir())

	for _, svcKey := range names {
		if ctx.Err() != nil {
			return nil
		}
		sub, openErr := registry.OpenKey(parent, svcKey, registry.QUERY_VALUE)
		if openErr != nil {
			continue
		}
		svcType, _, typeErr := sub.GetIntegerValue("Type")
		startVal, _, startErr := sub.GetIntegerValue("Start")
		imgPath, _, imgErr := sub.GetStringValue("ImagePath")
		dispName, _, _ := sub.GetStringValue("DisplayName")
		launchProt, _, _ := sub.GetIntegerValue("LaunchProtected")
		_ = sub.Close()

		if typeErr != nil || startErr != nil || imgErr != nil {
			continue
		}
		// Only Win32 user-mode services (own/shared process), excluding kernel/FS drivers.
		if (svcType&0x10) == 0 && (svcType&0x20) == 0 {
			continue
		}
		if startVal < 2 || startVal > 4 {
			continue
		}

		expanded := strings.TrimSpace(expandWindowsEnv(imgPath))
		exe, _ := parseWindowsCommand(expanded)
		normExe := normalizeWinPath(exe)
		if normExe == "" || isCoreWindowsServicePath(normExe, winDir) {
			continue
		}

		label := strings.TrimSpace(dispName)
		if label == "" || strings.HasPrefix(label, "@") {
			label = svcKey
		}

		candidates = append(candidates, rawSvc{
			keyName:         svcKey,
			displayName:     label,
			command:         expanded,
			normExe:         normExe,
			enabled:         startVal != 4,
			launchProtected: launchProt,
		})
		svcKeys = append(svcKeys, svcKey)
	}

	svcRuntime := queryRunningServices(svcKeys)
	out := make([]StartupItem, 0, len(candidates))
	for _, svc := range candidates {
		rt := svcRuntime[svc.keyName]
		usage := byPath[svc.normExe]
		memBytes := usage.MemoryBytes
		procCount := usage.ProcessCount
		if rt.Running && rt.PID > 0 {
			if pidMem := byPID[rt.PID]; pidMem > memBytes {
				memBytes = pidMem
			}
			if procCount == 0 {
				procCount = 1
			}
		}
		safety, safetyReason := classifyStartupSafety(svc.displayName, svc.command, svc.keyName, svc.launchProtected)

		out = append(out, StartupItem{
			ID:           "Services|" + svc.keyName,
			Name:         svc.displayName,
			Command:      svc.command,
			Location:     `HKLM\SYSTEM\CurrentControlSet\Services\` + svc.keyName,
			Source:       "Services",
			Kind:         "service",
			Running:      rt.Running,
			Enabled:      svc.enabled,
			MemoryBytes:  memBytes,
			ProcessCount: procCount,
			Safety:       safety,
			SafetyReason: safetyReason,
		})
	}
	return out
}

func classifyStartupSafety(name, command, svcKey string, launchProtected uint64) (string, string) {
	if launchProtected > 0 {
		return "protected", "Windows Protected Process Light (PPL) security service"
	}

	combined := strings.ToLower(name + " " + command + " " + svcKey)
	for _, token := range []string{
		"windefend", "wdnissvc", "mdcoresvc", "sense", "securityhealth",
		"wscsvc", "mpssvc", "windows defender", "msmpeng.exe", "securityhealthsystray.exe",
	} {
		if strings.Contains(combined, token) {
			return "protected", "Critical Windows security & antivirus component"
		}
	}

	for _, token := range []string{
		"nvidia", "nvcontainer", "nvdisplay", "radeon", "amd ", "igfx",
	} {
		if strings.Contains(combined, token) {
			return "caution", "GPU / display driver service — stopping may affect graphics or display features"
		}
	}

	for _, token := range []string{
		"realtek", "rtkaud", "dts", "dolby", "nahimic",
		`intel\sur`, "queencreek", "esrv_svc", "intel(r)",
	} {
		if strings.Contains(combined, token) {
			return "caution", "Hardware audio, telemetry, or power-management driver service"
		}
	}

	for _, token := range []string{
		"vgc", "vanguard", "easyanticheat", "battleye",
	} {
		if strings.Contains(combined, token) {
			return "caution", "Anti-cheat security driver — games requiring it will fail to launch if stopped"
		}
	}

	if strings.Contains(combined, `\windowsapps\`) {
		return "caution", "Microsoft Store / UWP companion background service"
	}

	return "safe", "Optional third-party application or local server"
}

func isCoreWindowsServicePath(normExe, lowerWinDir string) bool {
	base := strings.ToLower(filepath.Base(normExe))
	if base == "svchost.exe" || base == "services.exe" || base == "lsass.exe" {
		return true
	}
	for _, prefix := range []string{
		lowerWinDir + `\system32\`,
		lowerWinDir + `\syswow64\`,
		lowerWinDir + `\winsxs\`,
		lowerWinDir + `\servicing\`,
		lowerWinDir + `\systemapps\`,
	} {
		if strings.HasPrefix(normExe, prefix) {
			return true
		}
	}
	return false
}

type serviceRuntimeInfo struct {
	Running bool
	PID     uint32
}

func queryRunningServices(svcKeys []string) map[string]serviceRuntimeInfo {
	running := make(map[string]serviceRuntimeInfo, len(svcKeys))
	if len(svcKeys) == 0 {
		return running
	}

	if scm, err := windows.OpenSCManager(nil, nil, windows.SC_MANAGER_ENUMERATE_SERVICE); err == nil {
		defer windows.CloseServiceHandle(scm)
		if byLower, ok := enumWin32ServicesSingleCall(scm); ok {
			for _, key := range svcKeys {
				if rt, found := byLower[strings.ToLower(key)]; found {
					running[key] = rt
				}
			}
			return running
		}
	}

	return queryRunningServicesLegacy(svcKeys)
}

func enumWin32ServicesSingleCall(scm windows.Handle) (map[string]serviceRuntimeInfo, bool) {
	var bytesNeeded, returned, resumeHandle uint32
	_ = windows.EnumServicesStatusEx(
		scm,
		windows.SC_ENUM_PROCESS_INFO,
		windows.SERVICE_WIN32,
		windows.SERVICE_STATE_ALL,
		nil,
		0,
		&bytesNeeded,
		&returned,
		&resumeHandle,
		nil,
	)
	if bytesNeeded == 0 {
		return nil, false
	}

	bufSize := bytesNeeded + 4096
	buf := make([]byte, bufSize)
	resumeHandle = 0
	if err := windows.EnumServicesStatusEx(
		scm,
		windows.SC_ENUM_PROCESS_INFO,
		windows.SERVICE_WIN32,
		windows.SERVICE_STATE_ALL,
		&buf[0],
		bufSize,
		&bytesNeeded,
		&returned,
		&resumeHandle,
		nil,
	); err != nil {
		return nil, false
	}

	out := make(map[string]serviceRuntimeInfo, returned)
	if returned == 0 {
		return out, true
	}

	entries := unsafe.Slice((*windows.ENUM_SERVICE_STATUS_PROCESS)(unsafe.Pointer(&buf[0])), returned)
	for _, entry := range entries {
		if entry.ServiceName == nil {
			continue
		}
		name := strings.ToLower(windows.UTF16PtrToString(entry.ServiceName))
		if name == "" {
			continue
		}
		out[name] = serviceRuntimeInfo{
			Running: entry.ServiceStatusProcess.CurrentState == windows.SERVICE_RUNNING,
			PID:     entry.ServiceStatusProcess.ProcessId,
		}
	}
	return out, true
}

func queryRunningServicesLegacy(svcKeys []string) map[string]serviceRuntimeInfo {
	running := make(map[string]serviceRuntimeInfo, len(svcKeys))
	scm, err := windows.OpenSCManager(nil, nil, windows.SC_MANAGER_CONNECT)
	if err != nil {
		return running
	}
	defer windows.CloseServiceHandle(scm)

	for _, key := range svcKeys {
		namePtr, ptrErr := syscall.UTF16PtrFromString(key)
		if ptrErr != nil {
			continue
		}
		svcHandle, openErr := windows.OpenService(scm, namePtr, windows.SERVICE_QUERY_STATUS)
		if openErr != nil {
			continue
		}
		var ssp windows.SERVICE_STATUS_PROCESS
		var needed uint32
		qErr := windows.QueryServiceStatusEx(
			svcHandle,
			windows.SC_STATUS_PROCESS_INFO,
			(*byte)(unsafe.Pointer(&ssp)),
			uint32(unsafe.Sizeof(ssp)),
			&needed,
		)
		if qErr == nil {
			running[key] = serviceRuntimeInfo{
				Running: ssp.CurrentState == windows.SERVICE_RUNNING,
				PID:     ssp.ProcessId,
			}
		}
		_ = windows.CloseServiceHandle(svcHandle)
	}
	return running
}

func populateStartupItemIcon(item *StartupItem) {
	if item == nil {
		return
	}
	exe, _ := parseWindowsCommand(expandWindowsEnv(item.Command))
	lower := strings.ToLower(exe)
	if !isUNCPath(exe) && !hasUnsafePathChars(exe) && (strings.HasSuffix(lower, ".exe") || strings.HasSuffix(lower, ".ico") || strings.HasSuffix(lower, ".dll")) {
		if fileExists(exe) {
			item.IconDataURI = registerIconRef(exe, 0)
		}
	}
}

func populateStartupIcons(ctx context.Context, items []StartupItem) {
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
				populateStartupItemIcon(&items[idx])
			}
		}()
	}

	for i := range items {
		select {
		case jobs <- i:
		case <-ctx.Done():
			close(jobs)
			wg.Wait()
			return
		}
	}
	close(jobs)
	wg.Wait()
}

func isProtectedWindowsService(svcKey string) bool {
	trimmed := strings.TrimSpace(svcKey)
	if trimmed == "" || !serviceNameRegex.MatchString(trimmed) || !isSafeServiceDeleteTarget(trimmed) {
		return true
	}

	sub, err := registry.OpenKey(registry.LOCAL_MACHINE, `SYSTEM\CurrentControlSet\Services\`+trimmed, registry.QUERY_VALUE)
	if err != nil {
		// Unregistered/deleted service keys or inaccessible protected services should fall back to static check cleanly when absent.
		if err == registry.ErrNotExist {
			safety, _ := classifyStartupSafety(trimmed, "", trimmed, 0)
			return safety == "protected"
		}
		return true
	}
	defer sub.Close()

	svcType, _, typeErr := sub.GetIntegerValue("Type")
	imgPath, _, _ := sub.GetStringValue("ImagePath")
	dispName, _, _ := sub.GetStringValue("DisplayName")
	launchProt, _, _ := sub.GetIntegerValue("LaunchProtected")

	if launchProt > 0 {
		return true
	}
	if typeErr == nil && (svcType&0x10) == 0 && (svcType&0x20) == 0 {
		return true
	}
	expandedImg := strings.TrimSpace(expandWindowsEnv(imgPath))
	normExe := normalizeServiceImagePath(imgPath)
	if normExe != "" && isCoreWindowsServicePath(normExe, strings.ToLower(windowsRootDir())) {
		return true
	}
	safety, _ := classifyStartupSafety(strings.TrimSpace(dispName), expandedImg, trimmed, launchProt)
	return safety == "protected"
}

func resolveAuthoritativeStartupCommand(item StartupItem) (string, bool) {
	trimmedName := strings.TrimSpace(item.Name)
	if trimmedName == "" {
		return "", false
	}
	for _, spec := range startupRegistrySources {
		if spec.source != item.Source {
			continue
		}
		k, err := registry.OpenKey(spec.root, spec.runSubKey, registry.QUERY_VALUE|spec.accessFlag)
		if err != nil {
			return "", false
		}
		val, _, valErr := k.GetStringValue(trimmedName)
		_ = k.Close()
		if valErr != nil {
			return "", false
		}
		return strings.TrimSpace(val), true
	}
	for _, spec := range startupFolderSources() {
		if spec.source != item.Source {
			continue
		}
		if hasUnsafePathChars(trimmedName) || strings.ContainsAny(trimmedName, `/\:`) || trimmedName == "." || trimmedName == ".." {
			return "", false
		}
		fullPath := filepath.Join(spec.dir, trimmedName)
		if !isStrictSubpath(spec.dir, fullPath) {
			return "", false
		}
		info, err := os.Lstat(toExtendedWinPath(fullPath))
		if err != nil || info.IsDir() || isReparseOrSymlinkMode(info.Mode()) || isPathReparsePoint(fullPath) {
			return "", false
		}
		if strings.EqualFold(filepath.Ext(fullPath), ".lnk") {
			if raw, readErr := readBoundedRegularFile(fullPath, 512*1024); readErr == nil {
				if target := strings.TrimSpace(parseLnkLocalBasePath(raw)); target != "" {
					return target, true
				}
			}
		}
		return fullPath, true
	}
	return "", false
}

func isStartupItemProtected(item StartupItem) bool {
	if item.Safety == "protected" {
		return true
	}
	svcKey := strings.TrimPrefix(item.ID, "Services|")
	if item.Kind == "service" || item.Source == "Services" {
		return isProtectedWindowsService(svcKey)
	}
	safety, _ := classifyStartupSafety(item.Name, item.Command, svcKey, 0)
	if safety == "protected" {
		return true
	}
	if authCmd, ok := resolveAuthoritativeStartupCommand(item); ok && authCmd != "" {
		authSafety, _ := classifyStartupSafety(item.Name, authCmd, svcKey, 0)
		return authSafety == "protected"
	}
	return false
}

func setStartupItemEnabled(ctx context.Context, item StartupItem, enabled bool) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if isStartupItemProtected(item) {
		return fmt.Errorf("%s is a protected Windows security component and cannot be modified", item.Name)
	}

	if item.Kind == "service" || item.Source == "Services" {
		svcKey := strings.TrimPrefix(item.ID, "Services|")
		if svcKey == "" || !serviceNameRegex.MatchString(svcKey) {
			return fmt.Errorf("missing or invalid service key for %s", item.Name)
		}
		startMode := "disabled"
		if enabled {
			startMode = "auto"
		}
		scExe := systemExePath(`System32\sc.exe`, "sc.exe")
		out, err := hiddenCmd(ctx, scExe, "config", svcKey, "start=", startMode).CombinedOutput()
		if err != nil {
			return fmt.Errorf("sc config %s failed: %s", svcKey, strings.TrimSpace(string(out)))
		}
		return nil
	}

	for _, spec := range startupRegistrySources {
		if spec.source == item.Source {
			return writeStartupApproved(spec.root, spec.approvedKey, spec.approvedFlag, item.Name, enabled)
		}
	}

	for _, spec := range startupFolderSources() {
		if spec.source == item.Source {
			return writeStartupApproved(spec.root, spec.approvedKey, spec.approvedFlag, item.Name, enabled)
		}
	}

	return fmt.Errorf("unknown startup source: %s", item.Source)
}

func stopStartupItem(ctx context.Context, item StartupItem) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if isStartupItemProtected(item) {
		return fmt.Errorf("%s is a protected Windows security component and cannot be stopped", item.Name)
	}
	if item.Kind == "service" || item.Source == "Services" {
		svcKey := strings.TrimPrefix(item.ID, "Services|")
		if svcKey == "" || !serviceNameRegex.MatchString(svcKey) {
			return fmt.Errorf("missing or invalid service key for %s", item.Name)
		}
		scExe := systemExePath(`System32\sc.exe`, "sc.exe")
		out, err := hiddenCmd(ctx, scExe, "stop", svcKey).CombinedOutput()
		if err != nil {
			return fmt.Errorf("sc stop %s failed: %s", svcKey, strings.TrimSpace(string(out)))
		}
		return nil
	}

	authCmd, ok := resolveAuthoritativeStartupCommand(item)
	if !ok || strings.TrimSpace(authCmd) == "" {
		return fmt.Errorf("startup entry not found for %s (%s)", item.Name, item.Source)
	}
	exe, _ := parseWindowsCommand(expandWindowsEnv(authCmd))
	if exe == "" || isUNCPath(exe) || hasUnsafePathChars(exe) {
		return fmt.Errorf("cannot resolve executable for %s", item.Name)
	}
	if safety, reason := classifyTargetSafety(exe); safety == "protected" {
		return fmt.Errorf("%s", reason)
	}
	return stopProcessesByExePath(exe)
}

func writeStartupApproved(root registry.Key, subKey string, accessFlag uint32, entryName string, enabled bool) error {
	k, _, err := registry.CreateKey(root, subKey, registry.SET_VALUE|accessFlag)
	if err != nil {
		return fmt.Errorf("open StartupApproved key %s: %w", subKey, err)
	}
	defer k.Close()

	payload := encodeStartupApproved(enabled, time.Now())
	if err := k.SetBinaryValue(entryName, payload); err != nil {
		return fmt.Errorf("update StartupApproved value for %s: %w", entryName, err)
	}
	return nil
}
