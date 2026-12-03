//go:build windows

package system

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const (
	fofSilent           = 0x0004
	fofNoConfirmation   = 0x0010
	fofAllowUndo        = 0x0040
	fofNoConfirmMkdir   = 0x0200
	fofNoErrorUI        = 0x0400
	fofWantNukeWarning  = 0x4000
	fofxRecycleOnDelete = 0x00080000
	createNoWindow      = 0x08000000

	coinitApartmentThreadedOLE = 0x2 | 0x4
	clsctxInprocServer         = 0x1
)

var (
	procShellExecuteW               = shell32DLL.NewProc("ShellExecuteW")
	procSHCreateItemFromParsingName = shell32DLL.NewProc("SHCreateItemFromParsingName")
	ole32OpsDLL                     = windows.NewLazySystemDLL("ole32.dll")
	procOpsCoInitializeEx           = ole32OpsDLL.NewProc("CoInitializeEx")
	procOpsCoUninitialize           = ole32OpsDLL.NewProc("CoUninitialize")
	procOpsCoCreateInstance         = ole32OpsDLL.NewProc("CoCreateInstance")
	kernel32MemDLL                  = windows.NewLazySystemDLL("kernel32.dll")
	procK32GetProcessMemoryInfo     = kernel32MemDLL.NewProc("K32GetProcessMemoryInfo")

	clsidFileOperation = windows.GUID{Data1: 0x3AD05575, Data2: 0x8857, Data3: 0x4850, Data4: [8]byte{0x92, 0x77, 0x11, 0xB8, 0x5B, 0xDB, 0x8E, 0x09}}
	iidIFileOperation  = windows.GUID{Data1: 0x947AAB5F, Data2: 0x0A5C, Data3: 0x4C13, Data4: [8]byte{0xB4, 0xD6, 0x4B, 0xF7, 0x83, 0x6F, 0xC9, 0xF8}}
	iidIShellItem      = windows.GUID{Data1: 0x43826D1E, Data2: 0xE718, Data3: 0x42EE, Data4: [8]byte{0xBC, 0x55, 0xA1, 0xE2, 0x61, 0xC3, 0x7B, 0xFE}}
)

type processMemoryCounters struct {
	cb                         uint32
	pageFaultCount             uint32
	peakWorkingSetSize         uintptr
	workingSetSize             uintptr
	quotaPeakPagedPoolUsage    uintptr
	quotaPagedPoolUsage        uintptr
	quotaPeakNonPagedPoolUsage uintptr
	quotaNonPagedPoolUsage     uintptr
	pagefileUsage              uintptr
	peakPagefileUsage          uintptr
}

type processUsage struct {
	MemoryBytes  uint64
	ProcessCount int
}

func comVtableSlot(obj unsafe.Pointer, slot int) uintptr {
	vtbl := *(*unsafe.Pointer)(obj)
	return *(*uintptr)(unsafe.Add(vtbl, uintptr(slot)*unsafe.Sizeof(uintptr(0))))
}

func releaseCOM(obj unsafe.Pointer) {
	if obj != nil {
		_, _, _ = syscall.SyscallN(comVtableSlot(obj, 2), uintptr(obj))
	}
}

func mapRecycleHRESULT(hr uintptr, cleanPath string) error {
	switch uint32(hr) {
	case 0x80070002, 0x80070003:
		return fmt.Errorf("%w: %s", windows.ERROR_FILE_NOT_FOUND, cleanPath)
	case 0x80070020, 0x80270009:
		return fmt.Errorf("%w: %s", windows.ERROR_SHARING_VIOLATION, cleanPath)
	case 0x80070005, 0x80270025:
		return fmt.Errorf("%w: %s", windows.ERROR_ACCESS_DENIED, cleanPath)
	case 0x80270036, 0x80270037, 0x80270035:
		return fmt.Errorf("cannot move %s to Recycle Bin without permanent deletion (HRESULT 0x%08x)", cleanPath, uint32(hr))
	default:
		return fmt.Errorf("IFileOperation failed (HRESULT 0x%08x) for %s", uint32(hr), cleanPath)
	}
}

func deletePathToRecycleBin(path string) error {
	return deletePathToRecycleBinWithPolicy(path, false)
}

func validateRecycleTargetPath(path string, allowWinJunkChild bool) (cleanPath string, exists bool, err error) {
	trimmed := strings.TrimSpace(strings.Trim(path, `"`))
	if trimmed == "" || hasUnsafePathChars(trimmed) || isUNCPath(trimmed) {
		return "", false, fmt.Errorf("refusing invalid or empty path: %s", path)
	}
	cleanPath = filepath.Clean(stripExtendedWinPrefix(trimmed))
	if !filepath.IsAbs(cleanPath) || isUNCPath(cleanPath) {
		return "", false, fmt.Errorf("refusing relative or network path: %s", path)
	}
	if isProtectedPath(cleanPath) && !(allowWinJunkChild && isAllowedWindowsJunkChild(cleanPath)) {
		return "", false, fmt.Errorf("refusing to delete protected path: %s", path)
	}
	info, statErr := os.Lstat(toExtendedWinPath(cleanPath))
	if statErr != nil {
		if os.IsNotExist(statErr) {
			return cleanPath, false, nil
		}
		return "", false, statErr
	}
	if isReparseOrSymlinkMode(info.Mode()) || isPathReparsePoint(cleanPath) || hasReparseAncestor(cleanPath) {
		return "", false, fmt.Errorf("refusing symlink or NTFS junction target: %s", cleanPath)
	}
	return cleanPath, true, nil
}

func deletePathToRecycleBinWithPolicy(path string, allowWinJunkChild bool) error {
	cleanPath, exists, err := validateRecycleTargetPath(path, allowWinJunkChild)
	if err != nil || !exists {
		return err
	}
	return runOnSTA(context.Background(), func() error {
		return recyclePathOnSTA(cleanPath)
	})
}

func deletePathsToRecycleBinBatch(ctx context.Context, paths []string, allowWinJunkChild bool) map[string]error {
	results := make(map[string]error, len(paths))
	if len(paths) == 0 {
		return results
	}

	valid := make([]string, 0, len(paths))
	validSet := make(map[string]string, len(paths))
	for _, raw := range paths {
		cleanPath, exists, err := validateRecycleTargetPath(raw, allowWinJunkChild)
		if err != nil {
			results[raw] = err
			continue
		}
		if !exists {
			continue
		}
		valid = append(valid, cleanPath)
		validSet[cleanPath] = raw
	}

	for start := 0; start < len(valid); start += staMaxRecycleBatchSize {
		if ctx != nil && ctx.Err() != nil {
			for _, cp := range valid[start:] {
				results[validSet[cp]] = ctx.Err()
			}
			break
		}
		end := start + staMaxRecycleBatchSize
		if end > len(valid) {
			end = len(valid)
		}
		chunk := valid[start:end]
		var chunkErrs map[string]error
		staErr := runOnSTA(ctx, func() error {
			chunkErrs = recycleBatchOnSTA(chunk)
			return nil
		})
		if staErr != nil {
			for _, cp := range chunk {
				results[validSet[cp]] = staErr
			}
			continue
		}
		for cp, cErr := range chunkErrs {
			results[validSet[cp]] = cErr
		}
	}
	return results
}

func runningProcessMetrics() (map[string]processUsage, map[uint32]uint64) {
	byPath := make(map[string]processUsage)
	byPID := make(map[uint32]uint64)

	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return byPath, byPID
	}
	defer windows.CloseHandle(snap)

	var entry windows.ProcessEntry32
	entry.Size = uint32(unsafe.Sizeof(entry))
	if err := windows.Process32First(snap, &entry); err != nil {
		return byPath, byPID
	}

	for {
		if entry.ProcessID > 4 {
			exePath, memBytes, ok := queryProcessPathAndMemory(entry.ProcessID)
			if ok {
				if memBytes > 0 {
					byPID[entry.ProcessID] = memBytes
				}
				norm := normalizeWinPath(exePath)
				if norm != "" {
					usage := byPath[norm]
					usage.MemoryBytes += memBytes
					usage.ProcessCount++
					byPath[norm] = usage
				}
			}
		}
		if err := windows.Process32Next(snap, &entry); err != nil {
			break
		}
	}
	return byPath, byPID
}

func queryProcessPathAndMemory(pid uint32) (string, uint64, bool) {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return "", 0, false
	}
	defer windows.CloseHandle(h)

	buf := make([]uint16, 1024)
	size := uint32(len(buf))
	if err := windows.QueryFullProcessImageName(h, 0, &buf[0], &size); err != nil {
		return "", 0, false
	}

	var mem uint64
	var counters processMemoryCounters
	counters.cb = uint32(unsafe.Sizeof(counters))
	if r, _, _ := procK32GetProcessMemoryInfo.Call(uintptr(h), uintptr(unsafe.Pointer(&counters)), uintptr(counters.cb)); r != 0 {
		mem = uint64(counters.workingSetSize)
	}

	return syscall.UTF16ToString(buf[:size]), mem, true
}

func systemExePath(rel string, fallback string) string {
	winDir := strings.TrimSpace(windowsRootDir())
	if winDir != "" {
		candidate := filepath.Join(winDir, rel)
		if fileExists(candidate) {
			return candidate
		}
	}
	return fallback
}

func ownProcessFamilyPIDs() map[uint32]struct{} {
	protected := make(map[uint32]struct{})
	selfPID := uint32(os.Getpid())
	if selfPID == 0 {
		return protected
	}
	protected[selfPID] = struct{}{}

	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return protected
	}
	defer windows.CloseHandle(snap)

	var entry windows.ProcessEntry32
	entry.Size = uint32(unsafe.Sizeof(entry))
	if err := windows.Process32First(snap, &entry); err != nil {
		return protected
	}

	parentOf := make(map[uint32]uint32, 128)
	childrenOf := make(map[uint32][]uint32, 64)
	for {
		if entry.ProcessID > 4 {
			parentOf[entry.ProcessID] = entry.ParentProcessID
			childrenOf[entry.ParentProcessID] = append(childrenOf[entry.ParentProcessID], entry.ProcessID)
		}
		if err := windows.Process32Next(snap, &entry); err != nil {
			break
		}
	}

	// Protect ancestor chain (guards against killing a parent shell/browser that launched Saken).
	cur := selfPID
	for depth := 0; depth < 32; depth++ {
		ppid, ok := parentOf[cur]
		if !ok || ppid <= 4 {
			break
		}
		if _, seen := protected[ppid]; seen {
			break
		}
		protected[ppid] = struct{}{}
		cur = ppid
	}

	// Protect all descendant processes (e.g. WebView2 child processes).
	queue := []uint32{selfPID}
	for len(queue) > 0 {
		pid := queue[0]
		queue = queue[1:]
		for _, childPID := range childrenOf[pid] {
			if _, seen := protected[childPID]; seen {
				continue
			}
			protected[childPID] = struct{}{}
			queue = append(queue, childPID)
		}
	}
	return protected
}

func stopProcessesByExePath(exePath string) error {
	if safety, reason := classifyTargetSafety(exePath); safety == "protected" {
		return fmt.Errorf("%s", reason)
	}
	normTarget := normalizeWinPath(exePath)
	if normTarget == "" {
		return fmt.Errorf("cannot terminate protected process path")
	}

	protectedPIDs := ownProcessFamilyPIDs()
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(snap)

	var entry windows.ProcessEntry32
	entry.Size = uint32(unsafe.Sizeof(entry))
	if err := windows.Process32First(snap, &entry); err != nil {
		return err
	}

	terminated := 0
	for {
		pid := entry.ProcessID
		if pid > 4 {
			if _, skip := protectedPIDs[pid]; !skip {
				if p, ok := queryProcessPath(pid); ok {
					if normalizeWinPath(p) == normTarget {
						if s, _ := classifyTargetSafety(p); s != "protected" && terminatePID(pid) {
							terminated++
						}
					}
				}
			}
		}
		if err := windows.Process32Next(snap, &entry); err != nil {
			break
		}
	}

	if terminated == 0 {
		return fmt.Errorf("no running process matched %s", filepath.Base(exePath))
	}
	return nil
}

func stopProcessesInDir(dir string) {
	stopProcessesInDirFiltered(dir, false)
}

func stopUpdateProcessesInDir(dir string) {
	stopProcessesInDirFiltered(dir, true)
}

func stopProcessesInDirFiltered(dir string, skipIgnorableUpdate bool) {
	normDir := normalizeWinPath(dir)
	if normDir == "" || isUNCPath(dir) || isProtectedPath(normDir) {
		return
	}

	normOwnExe := ""
	if ownExe, err := os.Executable(); err == nil {
		normOwnExe = normalizeWinPath(ownExe)
	}

	protectedPIDs := ownProcessFamilyPIDs()
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return
	}
	defer windows.CloseHandle(snap)

	var entry windows.ProcessEntry32
	entry.Size = uint32(unsafe.Sizeof(entry))
	if err := windows.Process32First(snap, &entry); err != nil {
		return
	}

	for {
		pid := entry.ProcessID
		if pid > 4 {
			if _, skip := protectedPIDs[pid]; !skip {
				if exePath, ok := queryProcessPath(pid); ok {
					normExe := normalizeWinPath(exePath)
					if strings.HasPrefix(normExe, normDir+`\`) {
						if skipIgnorableUpdate && isIgnorableUpdateProcPath(normExe, normOwnExe) {
							goto nextProc
						}
						if safety, _ := classifyTargetSafety(exePath); safety != "protected" {
							terminatePIDAndWait(pid)
						}
					}
				}
			}
		}
	nextProc:
		if err := windows.Process32Next(snap, &entry); err != nil {
			break
		}
	}
}

func stopProcessesMatchingFile(filePath string) {
	if safety, _ := classifyTargetSafety(filePath); safety == "protected" {
		return
	}
	normTarget := normalizeWinPath(filePath)
	if normTarget == "" || isProtectedPath(filepath.Dir(normTarget)) {
		return
	}

	protectedPIDs := ownProcessFamilyPIDs()
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return
	}
	defer windows.CloseHandle(snap)

	var entry windows.ProcessEntry32
	entry.Size = uint32(unsafe.Sizeof(entry))
	if err := windows.Process32First(snap, &entry); err != nil {
		return
	}

	for {
		pid := entry.ProcessID
		if pid > 4 {
			if _, skip := protectedPIDs[pid]; !skip {
				if exePath, ok := queryProcessPath(pid); ok {
					if normalizeWinPath(exePath) == normTarget {
						if safety, _ := classifyTargetSafety(exePath); safety != "protected" {
							terminatePIDAndWait(pid)
						}
					}
				}
			}
		}
		if err := windows.Process32Next(snap, &entry); err != nil {
			break
		}
	}
}

func queryProcessPath(pid uint32) (string, bool) {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return "", false
	}
	defer windows.CloseHandle(h)

	buf := make([]uint16, 1024)
	size := uint32(len(buf))
	if err := windows.QueryFullProcessImageName(h, 0, &buf[0], &size); err != nil {
		return "", false
	}
	return syscall.UTF16ToString(buf[:size]), true
}

func terminatePID(pid uint32) bool {
	h, err := windows.OpenProcess(windows.PROCESS_TERMINATE, false, pid)
	if err != nil {
		return false
	}
	defer windows.CloseHandle(h)
	return windows.TerminateProcess(h, 1) == nil
}

func terminatePIDAndWait(pid uint32) bool {
	h, err := windows.OpenProcess(windows.PROCESS_TERMINATE|windows.SYNCHRONIZE, false, pid)
	if err != nil {
		return terminatePID(pid)
	}
	defer windows.CloseHandle(h)
	if windows.TerminateProcess(h, 1) != nil {
		return false
	}
	_, _ = windows.WaitForSingleObject(h, 1500)
	return true
}

func hiddenCmd(ctx context.Context, name string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: createNoWindow,
	}
	return cmd
}

func relaunchElevated(args string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	verbPtr, err := syscall.UTF16PtrFromString("runas")
	if err != nil {
		return err
	}
	exePtr, err := syscall.UTF16PtrFromString(exe)
	if err != nil {
		return err
	}
	var argsPtr *uint16
	if strings.TrimSpace(args) != "" {
		argsPtr, err = syscall.UTF16PtrFromString(args)
		if err != nil {
			return err
		}
	}
	safeWorkDir := filepath.Join(windowsRootDir(), "System32")
	dirPtr, err := syscall.UTF16PtrFromString(safeWorkDir)
	if err != nil {
		return err
	}
	ret, _, callErr := procShellExecuteW.Call(
		0,
		uintptr(unsafe.Pointer(verbPtr)),
		uintptr(unsafe.Pointer(exePtr)),
		uintptr(unsafe.Pointer(argsPtr)),
		uintptr(unsafe.Pointer(dirPtr)),
		1,
	)
	runtime.KeepAlive(verbPtr)
	runtime.KeepAlive(exePtr)
	runtime.KeepAlive(argsPtr)
	runtime.KeepAlive(dirPtr)
	if ret <= 32 {
		if callErr != nil && callErr != syscall.Errno(0) {
			return fmt.Errorf("elevation failed or cancelled: %w", callErr)
		}
		return fmt.Errorf("elevation cancelled or failed (code %d)", ret)
	}
	return nil
}

func stripControlChars(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

func encodePowerShellUTF16LE(script string) string {
	u16 := utf16.Encode([]rune(script))
	raw := make([]byte, len(u16)*2)
	for i, code := range u16 {
		binary.LittleEndian.PutUint16(raw[i*2:], code)
	}
	return base64.StdEncoding.EncodeToString(raw)
}

func createSystemRestorePoint(ctx context.Context, description string) error {
	cleanDesc := strings.TrimSpace(stripControlChars(description))
	if cleanDesc == "" {
		cleanDesc = "Saken Uninstaller Restore Point"
	}
	// Pass description out-of-band via env var to prevent PowerShell Unicode smart-quote breakout.
	const psScript = `$wmi = [wmiclass]'\\.\root\default:SystemRestore'; $res = $wmi.CreateRestorePoint($env:SAKEN_RESTORE_DESC, 1, 100); if ($res.ReturnValue -ne 0) { Write-Output ('RESTORE_CODE=' + $res.ReturnValue); exit 1 }`
	psExe := systemExePath(`System32\WindowsPowerShell\v1.0\powershell.exe`, "powershell.exe")
	cmd := hiddenCmd(ctx, psExe, "-NoProfile", "-NonInteractive", "-EncodedCommand", encodePowerShellUTF16LE(psScript))
	cmd.Env = append(os.Environ(), "SAKEN_RESTORE_DESC="+cleanDesc)
	out, err := cmd.CombinedOutput()
	if err == nil {
		return nil
	}
	raw := strings.TrimSpace(string(out))
	lower := strings.ToLower(raw)
	switch {
	case strings.Contains(raw, "RESTORE_CODE=1058") || strings.Contains(lower, "1058") || strings.Contains(lower, "disabled"):
		return fmt.Errorf("Windows System Protection is disabled on the system drive (code 1058)")
	case strings.Contains(raw, "RESTORE_CODE=5") || strings.Contains(lower, "access denied"):
		return fmt.Errorf("Administrator privileges are required to create a System Restore Point")
	default:
		if raw == "" {
			return fmt.Errorf("failed to create System Restore Point: %w", err)
		}
		return fmt.Errorf("failed to create System Restore Point: %s", raw)
	}
}

func openAppInstallLocation(app InstalledApp) error {
	dir := strings.TrimSpace(app.OpenLocation)
	if isUNCPath(dir) || dir == "" || !dirExists(dir) {
		dir = resolveAppOpenLocation(app)
	}
	if dir == "" || isUNCPath(dir) || !dirExists(dir) {
		return fmt.Errorf("install location not found on disk")
	}
	return exec.Command(SystemExplorerPath(), dir).Start()
}

func openRegistryKeyInRegedit(rawPath string) error {
	_, rootName, subKey, err := parseRegistryPath(rawPath)
	if err != nil {
		return err
	}

	k, _, err := registry.CreateKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Applets\Regedit`, registry.SET_VALUE)
	if err != nil {
		return fmt.Errorf("open Regedit state key: %w", err)
	}
	lastKey := `Computer\` + rootName
	if subKey != "" {
		lastKey += `\` + subKey
	}
	if setErr := k.SetStringValue("LastKey", lastKey); setErr != nil {
		_ = k.Close()
		return fmt.Errorf("write Regedit LastKey: %w", setErr)
	}
	_ = k.Close()

	verbPtr, err := syscall.UTF16PtrFromString("open")
	if err != nil {
		return err
	}
	filePtr, err := syscall.UTF16PtrFromString(SystemRegeditPath())
	if err != nil {
		return err
	}
	paramsPtr, err := syscall.UTF16PtrFromString("-m")
	if err != nil {
		return err
	}
	ret, _, callErr := procShellExecuteW.Call(
		0,
		uintptr(unsafe.Pointer(verbPtr)),
		uintptr(unsafe.Pointer(filePtr)),
		uintptr(unsafe.Pointer(paramsPtr)),
		0,
		1,
	)
	runtime.KeepAlive(verbPtr)
	runtime.KeepAlive(filePtr)
	runtime.KeepAlive(paramsPtr)
	if ret <= 32 {
		if callErr != nil && callErr != syscall.Errno(0) {
			return fmt.Errorf("launch regedit.exe: %w", callErr)
		}
		return fmt.Errorf("launch regedit.exe failed (code %d)", ret)
	}
	return nil
}
