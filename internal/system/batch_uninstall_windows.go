//go:build windows

package system

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

const (
	hookExecutionTimeout = 30 * time.Second
	maxBatchConcurrency  = 4
)

// watchdogTickInterval controls how frequently the Hang Guard checks elapsed time (overridden in fast tests).
var watchdogTickInterval = time.Second

type activeUninstallEntry struct {
	cancel     context.CancelFunc
	terminated atomic.Bool
}

var activeUninstallRegistry sync.Map // appID -> *activeUninstallEntry

func registerActiveUninstall(appID string, cancel context.CancelFunc) (entry *activeUninstallEntry, cleanup func()) {
	trimmed := strings.TrimSpace(appID)
	entry = &activeUninstallEntry{cancel: cancel}
	if trimmed == "" {
		return entry, func() {}
	}
	activeUninstallRegistry.Store(trimmed, entry)
	return entry, func() {
		if cur, ok := activeUninstallRegistry.Load(trimmed); ok && cur == entry {
			activeUninstallRegistry.Delete(trimmed)
		}
	}
}

func terminateActiveUninstall(appID string) error {
	trimmed := strings.TrimSpace(appID)
	if trimmed == "" {
		return fmt.Errorf("missing application ID")
	}
	raw, ok := activeUninstallRegistry.Load(trimmed)
	if !ok {
		return fmt.Errorf("no active uninstaller running for %s", trimmed)
	}
	entry := raw.(*activeUninstallEntry)
	entry.terminated.Store(true)
	if entry.cancel != nil {
		entry.cancel()
	}
	return nil
}

func isMSIUninstallCommand(app InstalledApp, quiet bool) bool {
	cmdLine, resolvedExe, _, err := resolveUninstallCommand(app, quiet)
	if err != nil {
		raw := strings.ToLower(strings.TrimSpace(app.UninstallString + " " + app.QuietUninstallString))
		return strings.Contains(raw, "msiexec")
	}
	return strings.Contains(strings.ToLower(cmdLine), "msiexec") ||
		strings.EqualFold(filepath.Base(resolvedExe), "msiexec.exe")
}

func normalizeInstallLockKey(app InstalledApp) string {
	norm := normalizeWinPath(app.InstallLocation)
	if norm == "" {
		return ""
	}
	return norm
}

// validateUninstallHookCommand ensures hooks invoke only an existing safe executable/script without shell operators.
func validateUninstallHookCommand(raw string) (targetPath string, args []string, kind string, err error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", nil, "", nil
	}
	for _, r := range trimmed {
		if r < 0x20 || r == 0x7f {
			return "", nil, "", fmt.Errorf("hook command contains invalid control characters")
		}
	}
	if strings.ContainsAny(trimmed, "&|;><`\r\n") {
		return "", nil, "", fmt.Errorf("hook command cannot contain shell operators (&, |, ;, >, <, `)")
	}

	exe, rest := parseWindowsCommand(trimmed)
	if exe == "" || isUNCPath(exe) {
		return "", nil, "", fmt.Errorf("invalid or network hook command path")
	}
	expanded := strings.TrimSpace(expandWindowsEnv(exe))
	if isUNCPath(expanded) || hasUnsafePathChars(expanded) {
		return "", nil, "", fmt.Errorf("hook path cannot reference network or unsafe paths")
	}
	cleaned := filepath.Clean(stripExtendedWinPrefix(expanded))
	if !filepath.IsAbs(cleaned) {
		return "", nil, "", fmt.Errorf("hook path must be absolute: %s", cleaned)
	}
	info, statErr := os.Lstat(toExtendedWinPath(cleaned))
	if statErr != nil || info.IsDir() || !info.Mode().IsRegular() || isReparseOrSymlinkMode(info.Mode()) || isPathReparsePoint(cleaned) {
		return "", nil, "", fmt.Errorf("hook file not found or invalid symlink: %s", cleaned)
	}

	ext := strings.ToLower(filepath.Ext(cleaned))
	switch ext {
	case ".exe", ".ps1", ".bat", ".cmd":
		kind = ext
	default:
		return "", nil, "", fmt.Errorf("unsupported hook extension %q (allowed: .exe, .ps1, .bat, .cmd)", ext)
	}

	if isProcessElevatedFunc() && (!isSystemProtectedBinaryLocation(cleaned) || isBlockedElevatedInterpreter(cleaned)) {
		return "", nil, "", fmt.Errorf("refusing un-protected or interpreter elevated uninstall hook (%s): move non-interpreter hook into Program Files or Windows when running as Administrator", cleaned)
	}

	return cleaned, splitHookArgs(rest), kind, nil
}

func splitHookArgs(raw string) []string {
	var args []string
	var cur strings.Builder
	inQuote := false
	for i := 0; i < len(raw); i++ {
		c := raw[i]
		switch {
		case c == '"':
			inQuote = !inQuote
		case (c == ' ' || c == '\t') && !inQuote:
			if cur.Len() > 0 {
				args = append(args, cur.String())
				cur.Reset()
			}
		default:
			cur.WriteByte(c)
		}
	}
	if cur.Len() > 0 {
		args = append(args, cur.String())
	}
	return args
}

func runUninstallHook(ctx context.Context, phase string, rawCmd string, app InstalledApp) error {
	targetPath, args, kind, err := validateUninstallHookCommand(rawCmd)
	if err != nil {
		return err
	}
	if targetPath == "" {
		return nil
	}

	hookCtx, cancel := context.WithTimeout(ctx, hookExecutionTimeout)
	defer cancel()

	var cmd *exec.Cmd
	switch kind {
	case ".exe":
		cmd = exec.CommandContext(hookCtx, targetPath, args...)
	case ".ps1":
		psArgs := append([]string{"-NoProfile", "-ExecutionPolicy", "Bypass", "-File", targetPath}, args...)
		cmd = exec.CommandContext(hookCtx, systemExePath(`System32\WindowsPowerShell\v1.0\powershell.exe`, "powershell.exe"), psArgs...)
	case ".bat", ".cmd":
		cmdArgs := append([]string{"/C", targetPath}, args...)
		cmd = exec.CommandContext(hookCtx, systemExePath(`System32\cmd.exe`, "cmd.exe"), cmdArgs...)
	default:
		return fmt.Errorf("unsupported hook kind: %s", kind)
	}

	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	cmd.Env = append(
		os.Environ(),
		"SAKEN_HOOK_PHASE="+phase,
		"SAKEN_APP_ID="+app.ID,
		"SAKEN_APP_NAME="+app.Name,
		"SAKEN_APP_VERSION="+app.Version,
		"SAKEN_APP_PATH="+app.InstallLocation,
		"SAKEN_APP_SOURCE="+app.Source,
	)

	out, runErr := cmd.CombinedOutput()
	if runErr != nil {
		msg := strings.TrimSpace(string(out))
		if msg != "" {
			return fmt.Errorf("%s hook failed: %s (%w)", phase, msg, runErr)
		}
		return fmt.Errorf("%s hook failed: %w", phase, runErr)
	}
	return nil
}

type singleUninstallRunner func(ctx context.Context, app InstalledApp, opts UninstallOptions, backupDir string, settings AppSettings) error

func runBatchUninstallWithProgress(
	ctx context.Context,
	req BatchUninstallRequest,
	backupDir string,
	settings AppSettings,
	onProgress func(BatchUninstallProgressEvent),
) (BatchUninstallResult, error) {
	return runBatchUninstallWithRunner(ctx, req, backupDir, settings, onProgress, runUninstall)
}

func runBatchUninstallWithRunner(
	ctx context.Context,
	req BatchUninstallRequest,
	backupDir string,
	settings AppSettings,
	onProgress func(BatchUninstallProgressEvent),
	singleRunner singleUninstallRunner,
) (BatchUninstallResult, error) {
	result := BatchUninstallResult{
		CompletedAppIDs:  make([]string, 0, len(req.Apps)),
		TerminatedAppIDs: make([]string, 0),
		FailedErrors:     make([]string, 0),
	}
	total := len(req.Apps)
	if total == 0 {
		return result, nil
	}
	if singleRunner == nil {
		singleRunner = runUninstall
	}

	workers := req.MaxConcurrency
	if workers <= 0 {
		workers = settings.BatchMaxConcurrency
	}
	if workers < 1 {
		workers = 2
	}
	if workers > maxBatchConcurrency {
		workers = maxBatchConcurrency
	}
	if workers > total {
		workers = total
	}

	timeoutSec := req.TimeoutSeconds
	if timeoutSec < 0 {
		timeoutSec = settings.UninstallTimeoutSec
	}
	if timeoutSec < 0 {
		timeoutSec = 0
	}

	preHook := ""
	postHook := ""
	if req.RunHooks {
		preHook = strings.TrimSpace(settings.PreUninstallHook)
		postHook = strings.TrimSpace(settings.PostUninstallHook)
	}

	isMSIList := make([]bool, total)
	for i, app := range req.Apps {
		isMSIList[i] = isMSIUninstallCommand(app, req.Quiet)
	}

	var completedCount atomic.Int32
	emit := func(ev BatchUninstallProgressEvent) {
		if onProgress == nil {
			return
		}
		ev.CompletedCount = int(completedCount.Load())
		ev.TotalCount = total
		ev.TimeoutSec = timeoutSec
		onProgress(ev)
	}

	for i, app := range req.Apps {
		emit(BatchUninstallProgressEvent{
			AppID:   app.ID,
			AppName: app.Name,
			Stage:   "queued",
			IsMSI:   isMSIList[i],
		})
	}

	queueCh := make(chan int, total)
	for i := range req.Apps {
		queueCh <- i
	}
	close(queueCh)

	var (
		msiMu       sync.Mutex
		dirLocksMu  sync.Mutex
		dirLocksMap = make(map[string]*sync.Mutex)
		resMu       sync.Mutex
		wg          sync.WaitGroup
	)

	getDirLock := func(key string) *sync.Mutex {
		dirLocksMu.Lock()
		defer dirLocksMu.Unlock()
		if mu, ok := dirLocksMap[key]; ok {
			return mu
		}
		mu := &sync.Mutex{}
		dirLocksMap[key] = mu
		return mu
	}

	runOne := func(idx int) {
		app := req.Apps[idx]
		isMSI := isMSIList[idx]

		var folderMu *sync.Mutex
		if lockKey := normalizeInstallLockKey(app); lockKey != "" {
			folderMu = getDirLock(lockKey)
		}

		// Serialize Windows Installer (msiexec) calls cleanly while other .exe uninstallers proceed in parallel.
		if isMSI {
			if !msiMu.TryLock() {
				emit(BatchUninstallProgressEvent{
					AppID:   app.ID,
					AppName: app.Name,
					Stage:   "waiting_msi",
					IsMSI:   true,
				})
				msiMu.Lock()
			}
			defer msiMu.Unlock()
		}
		if folderMu != nil {
			folderMu.Lock()
			defer folderMu.Unlock()
		}

		if ctx.Err() != nil {
			resMu.Lock()
			result.Cancelled = true
			result.SkippedCount++
			resMu.Unlock()
			return
		}

		if preHook != "" {
			if hookErr := runUninstallHook(ctx, "pre", preHook, app); hookErr != nil {
				done := int(completedCount.Add(1))
				errStr := fmt.Sprintf("%s: %v", app.Name, hookErr)
				resMu.Lock()
				result.FailedErrors = append(result.FailedErrors, errStr)
				resMu.Unlock()
				emit(BatchUninstallProgressEvent{
					AppID:          app.ID,
					AppName:        app.Name,
					Stage:          "failed",
					IsMSI:          isMSI,
					Error:          hookErr.Error(),
					CompletedCount: done,
				})
				return
			}
		}

		appCtx, appCancel := context.WithCancel(ctx)
		entry, unregister := registerActiveUninstall(app.ID, appCancel)
		defer func() {
			unregister()
			appCancel()
		}()

		startedAt := time.Now()
		emit(BatchUninstallProgressEvent{
			AppID:      app.ID,
			AppName:    app.Name,
			Stage:      "running",
			IsMSI:      isMSI,
			ElapsedSec: 0,
		})

		watchDone := make(chan struct{})
		go func() {
			tick := watchdogTickInterval
			if tick <= 0 {
				tick = time.Second
			}
			ticker := time.NewTicker(tick)
			defer ticker.Stop()
			for {
				select {
				case <-watchDone:
					return
				case <-ticker.C:
					elapsed := int(time.Since(startedAt).Seconds())
					if elapsed <= 0 {
						elapsed = 1
					}
					stage := "running"
					if timeoutSec > 0 && time.Since(startedAt) >= time.Duration(timeoutSec)*time.Second {
						stage = "hung"
					}
					emit(BatchUninstallProgressEvent{
						AppID:      app.ID,
						AppName:    app.Name,
						Stage:      stage,
						IsMSI:      isMSI,
						ElapsedSec: elapsed,
					})
				}
			}
		}()

		opts := UninstallOptions{
			Quiet:  req.Quiet,
			Backup: req.CreateBackup,
		}
		var runErr error
		if app.UninstallString != "" || app.QuietUninstallString != "" {
			runErr = singleRunner(appCtx, app, opts, backupDir, settings)
		}
		close(watchDone)

		elapsedSec := int(time.Since(startedAt).Seconds())
		wasTerminated := entry.terminated.Load()

		if wasTerminated {
			done := int(completedCount.Add(1))
			resMu.Lock()
			result.TerminatedAppIDs = append(result.TerminatedAppIDs, app.ID)
			resMu.Unlock()
			emit(BatchUninstallProgressEvent{
				AppID:          app.ID,
				AppName:        app.Name,
				Stage:          "terminated",
				IsMSI:          isMSI,
				ElapsedSec:     elapsedSec,
				CompletedCount: done,
			})
			return
		}

		if runErr != nil {
			if ctx.Err() != nil {
				resMu.Lock()
				result.Cancelled = true
				result.SkippedCount++
				resMu.Unlock()
				return
			}
			done := int(completedCount.Add(1))
			errStr := fmt.Sprintf("%s: %v", app.Name, runErr)
			resMu.Lock()
			result.FailedErrors = append(result.FailedErrors, errStr)
			resMu.Unlock()
			emit(BatchUninstallProgressEvent{
				AppID:          app.ID,
				AppName:        app.Name,
				Stage:          "failed",
				IsMSI:          isMSI,
				ElapsedSec:     elapsedSec,
				Error:          runErr.Error(),
				CompletedCount: done,
			})
			return
		}

		var hookWarn string
		if postHook != "" {
			if hookErr := runUninstallHook(ctx, "post", postHook, app); hookErr != nil {
				hookWarn = hookErr.Error()
				resMu.Lock()
				result.FailedErrors = append(result.FailedErrors, fmt.Sprintf("%s (%s)", app.Name, hookWarn))
				resMu.Unlock()
			}
		}

		done := int(completedCount.Add(1))
		resMu.Lock()
		result.CompletedAppIDs = append(result.CompletedAppIDs, app.ID)
		resMu.Unlock()
		emit(BatchUninstallProgressEvent{
			AppID:          app.ID,
			AppName:        app.Name,
			Stage:          "done",
			IsMSI:          isMSI,
			ElapsedSec:     elapsedSec,
			Error:          hookWarn,
			CompletedCount: done,
		})
	}

	wg.Add(workers)
	for w := 0; w < workers; w++ {
		go func() {
			defer wg.Done()
			for idx := range queueCh {
				if ctx.Err() != nil {
					resMu.Lock()
					result.Cancelled = true
					result.SkippedCount++
					resMu.Unlock()
					continue
				}
				runOne(idx)
			}
		}()
	}
	wg.Wait()

	return result, nil
}
