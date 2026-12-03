package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"saken/internal/system"
)

const maxAutoPilotRuns = 15

type autoPilotDiskStore struct {
	Config             system.AutoPilotConfig      `json:"config"`
	RecentRuns         []system.AutoPilotRunRecord `json:"recentRuns"`
	TotalLifetimeFreed int64                       `json:"totalLifetimeFreed"`
}

func (a *App) autoPilotFilePath() string {
	if strings.TrimSpace(a.autoPilotPathOverride) != "" {
		return a.autoPilotPathOverride
	}
	return filepath.Join(resolvePortableDataDir(), "saken.autopilot.json")
}

func (a *App) loadAutoPilotStoreLocked() (autoPilotDiskStore, error) {
	store := autoPilotDiskStore{
		Config:     system.DefaultAutoPilotConfig(),
		RecentRuns: []system.AutoPilotRunRecord{},
	}
	raw, err := os.ReadFile(a.autoPilotFilePath())
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return store, nil
		}
		return store, err
	}
	if len(strings.TrimSpace(string(raw))) == 0 {
		return store, nil
	}
	if err := json.Unmarshal(raw, &store); err != nil {
		return autoPilotDiskStore{
			Config:     system.DefaultAutoPilotConfig(),
			RecentRuns: []system.AutoPilotRunRecord{},
		}, nil
	}
	store.Config = system.NormalizeAutoPilotConfig(store.Config)
	if store.RecentRuns == nil {
		store.RecentRuns = []system.AutoPilotRunRecord{}
	}
	return store, nil
}

func (a *App) saveAutoPilotStoreLocked(store autoPilotDiskStore) error {
	store.Config = system.NormalizeAutoPilotConfig(store.Config)
	if store.RecentRuns == nil {
		store.RecentRuns = []system.AutoPilotRunRecord{}
	}
	if len(store.RecentRuns) > maxAutoPilotRuns {
		store.RecentRuns = store.RecentRuns[:maxAutoPilotRuns]
	}
	raw, err := json.MarshalIndent(store, "", "  ")
	if err != nil {
		return err
	}
	return system.WriteFileAtomic(a.autoPilotFilePath(), raw, 0o600)
}

func resolveCurrentExePath() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	return filepath.Clean(exe)
}

func (a *App) isAutoPilotRunning() bool {
	a.opMu.Lock()
	defer a.opMu.Unlock()
	for _, op := range a.activeOps {
		if op.key == "autopilot" {
			return true
		}
	}
	return false
}

func (a *App) buildAutoPilotState(store autoPilotDiskStore) system.AutoPilotState {
	exePath := resolveCurrentExePath()
	installed, enabled, mismatch := system.QueryAutoPilotTaskStatus(a.contextOrBackground(), exePath)
	drift := system.DetectAutoPilotDrift(store.Config, installed, enabled)

	nextRunStr := ""
	if store.Config.Enabled && !store.Config.Paused && installed && enabled {
		next := system.ComputeNextAutoPilotRun(store.Config, time.Now())
		if !next.IsZero() {
			nextRunStr = next.Format(time.RFC3339)
		}
	}

	var lastRun *system.AutoPilotRunRecord
	if len(store.RecentRuns) > 0 {
		copyRec := store.RecentRuns[0]
		lastRun = &copyRec
	}

	return system.AutoPilotState{
		Config:             store.Config,
		TaskInstalled:      installed,
		TaskEnabled:        enabled,
		TaskRunning:        a.isAutoPilotRunning(),
		TaskName:           system.AutoPilotTaskName,
		TaskDrift:          drift,
		NextRunTime:        nextRunStr,
		ExePath:            exePath,
		ExePathMismatch:    mismatch,
		LastRun:            lastRun,
		RecentRuns:         store.RecentRuns,
		TotalLifetimeFreed: store.TotalLifetimeFreed,
	}
}

// GetAutoPilotState returns saved Auto-Pilot configuration, Windows Task Scheduler sync status, and history.
func (a *App) GetAutoPilotState() (system.AutoPilotState, error) {
	a.autoPilotMu.Lock()
	store, err := a.loadAutoPilotStoreLocked()
	a.autoPilotMu.Unlock()
	if err != nil {
		return system.AutoPilotState{}, err
	}
	return a.buildAutoPilotState(store), nil
}

// SaveAutoPilotConfig validates, saves, and synchronizes Auto-Pilot with Windows Task Scheduler.
func (a *App) SaveAutoPilotConfig(cfg system.AutoPilotConfig) (system.AutoPilotState, error) {
	norm := system.NormalizeAutoPilotConfig(cfg)
	exePath := resolveCurrentExePath()
	if err := system.SyncAutoPilotScheduledTask(a.contextOrBackground(), exePath, norm); err != nil {
		return system.AutoPilotState{}, err
	}

	a.autoPilotMu.Lock()
	store, err := a.loadAutoPilotStoreLocked()
	if err != nil {
		a.autoPilotMu.Unlock()
		return system.AutoPilotState{}, err
	}
	store.Config = norm
	saveErr := a.saveAutoPilotStoreLocked(store)
	a.autoPilotMu.Unlock()
	if saveErr != nil {
		return system.AutoPilotState{}, saveErr
	}
	return a.buildAutoPilotState(store), nil
}

// PauseAutoPilotTask pauses or resumes the Windows scheduled task without removing its schedule.
func (a *App) PauseAutoPilotTask(paused bool) (system.AutoPilotState, error) {
	a.autoPilotMu.Lock()
	store, err := a.loadAutoPilotStoreLocked()
	a.autoPilotMu.Unlock()
	if err != nil {
		return system.AutoPilotState{}, err
	}

	store.Config.Enabled = true
	store.Config.Paused = paused
	exePath := resolveCurrentExePath()

	installed, _, _ := system.QueryAutoPilotTaskStatus(a.contextOrBackground(), exePath)
	if installed {
		if pauseErr := system.SetAutoPilotTaskPaused(a.contextOrBackground(), paused); pauseErr != nil {
			return system.AutoPilotState{}, pauseErr
		}
	} else {
		if syncErr := system.SyncAutoPilotScheduledTask(a.contextOrBackground(), exePath, store.Config); syncErr != nil {
			return system.AutoPilotState{}, syncErr
		}
	}

	a.autoPilotMu.Lock()
	saveErr := a.saveAutoPilotStoreLocked(store)
	a.autoPilotMu.Unlock()
	if saveErr != nil {
		return system.AutoPilotState{}, saveErr
	}
	return a.buildAutoPilotState(store), nil
}

// StopAutoPilotRun cancels an active in-app Auto-Pilot pass and ends any running Task Scheduler instance.
func (a *App) StopAutoPilotRun() error {
	_ = a.CancelOperation("autopilot")
	return system.StopAutoPilotTask(a.contextOrBackground())
}

// DeleteAutoPilotTask permanently deletes the SakenAutoPilot scheduled task and marks Auto-Pilot disabled.
func (a *App) DeleteAutoPilotTask() (system.AutoPilotState, error) {
	if err := system.DeleteAutoPilotTask(a.contextOrBackground()); err != nil {
		return system.AutoPilotState{}, err
	}

	a.autoPilotMu.Lock()
	store, err := a.loadAutoPilotStoreLocked()
	if err != nil {
		a.autoPilotMu.Unlock()
		return system.AutoPilotState{}, err
	}
	store.Config.Enabled = false
	store.Config.Paused = false
	saveErr := a.saveAutoPilotStoreLocked(store)
	a.autoPilotMu.Unlock()
	if saveErr != nil {
		return system.AutoPilotState{}, saveErr
	}
	return a.buildAutoPilotState(store), nil
}

// ClearAutoPilotHistory erases recorded Auto-Pilot run logs while keeping schedule settings intact.
func (a *App) ClearAutoPilotHistory() error {
	a.autoPilotMu.Lock()
	defer a.autoPilotMu.Unlock()
	store, err := a.loadAutoPilotStoreLocked()
	if err != nil {
		return err
	}
	store.RecentRuns = []system.AutoPilotRunRecord{}
	return a.saveAutoPilotStoreLocked(store)
}

// RunAutoPilotNow executes an immediate Auto-Pilot scan (or clean when mode=="clean" and !dryRun).
func (a *App) RunAutoPilotNow(dryRun bool) (system.AutoPilotRunRecord, error) {
	opCtx, finish, err := a.beginOp("autopilot", "quickClean", true)
	if err != nil {
		return system.AutoPilotRunRecord{}, err
	}
	defer finish()

	a.autoPilotMu.Lock()
	store, loadErr := a.loadAutoPilotStoreLocked()
	a.autoPilotMu.Unlock()
	if loadErr != nil {
		return system.AutoPilotRunRecord{}, loadErr
	}
	return a.executeAutoPilot(opCtx, store.Config, "manual", dryRun)
}

func (a *App) recordAutoPilotRun(rec system.AutoPilotRunRecord) {
	a.autoPilotMu.Lock()
	defer a.autoPilotMu.Unlock()

	store, err := a.loadAutoPilotStoreLocked()
	if err != nil {
		return
	}
	updated := make([]system.AutoPilotRunRecord, 0, min(len(store.RecentRuns)+1, maxAutoPilotRuns))
	updated = append(updated, rec)
	for _, existing := range store.RecentRuns {
		if len(updated) >= maxAutoPilotRuns {
			break
		}
		updated = append(updated, existing)
	}
	store.RecentRuns = updated
	store.TotalLifetimeFreed += rec.FreedBytes
	_ = a.saveAutoPilotStoreLocked(store)
}

func (a *App) executeAutoPilot(ctx context.Context, rawCfg system.AutoPilotConfig, trigger string, dryRun bool) (system.AutoPilotRunRecord, error) {
	cfg := system.NormalizeAutoPilotConfig(rawCfg)
	started := time.Now()

	rec := system.AutoPilotRunRecord{
		ID:        fmt.Sprintf("ap-%d", started.UnixNano()),
		Timestamp: started.UTC().Format(time.RFC3339),
		Mode:      cfg.Mode,
		Trigger:   trigger,
		Status:    "audited",
	}
	if dryRun {
		rec.Mode = "audit"
	}

	if trigger == "scheduled" && !cfg.Enabled {
		rec.Status = "skipped_disabled"
		rec.Summary = "Skipped scheduled run because Auto-Pilot is disabled"
		rec.DurationMs = time.Since(started).Milliseconds()
		a.recordAutoPilotRun(rec)
		return rec, nil
	}
	if trigger == "scheduled" && cfg.Paused {
		rec.Status = "skipped_paused"
		rec.Summary = "Skipped scheduled run because Auto-Pilot is paused"
		rec.DurationMs = time.Since(started).Milliseconds()
		a.recordAutoPilotRun(rec)
		return rec, nil
	}

	if trigger == "scheduled" && cfg.SkipOnBattery && system.IsOnBatteryPower() {
		rec.Status = "skipped_battery"
		rec.Summary = "Skipped scheduled run because device is running on battery power"
		rec.DurationMs = time.Since(started).Milliseconds()
		a.recordAutoPilotRun(rec)
		return rec, nil
	}

	var (
		junkIDs    []string
		junkBytes  int64
		instPaths  []string
		instBytes  int64
		scanErrors []string
	)

	if cfg.IncludeSystemTemp {
		cats, err := a.provider.ScanSystemJunk(ctx)
		if err != nil {
			scanErrors = append(scanErrors, fmt.Sprintf("system junk scan: %v", err))
		} else {
			for _, cat := range cats {
				if cat.Risk == system.RiskSafe && (cat.SizeBytes > 0 || cat.FileCount > 0) {
					junkIDs = append(junkIDs, cat.ID)
					junkBytes += cat.SizeBytes
				}
			}
		}
	}

	if cfg.IncludeObsoleteInstallers {
		items, err := a.provider.ScanObsoleteInstallers(ctx)
		if err != nil {
			scanErrors = append(scanErrors, fmt.Sprintf("obsolete installers scan: %v", err))
		} else {
			for _, item := range items {
				if item.Recommended && item.SizeBytes > 0 && strings.TrimSpace(item.Path) != "" {
					instPaths = append(instPaths, item.Path)
					instBytes += item.SizeBytes
				}
			}
		}
	}

	rec.JunkBytes = junkBytes
	rec.InstallersBytes = instBytes
	rec.InstallersCount = len(instPaths)
	rec.ReclaimableBytes = junkBytes + instBytes

	if ctx != nil && ctx.Err() != nil {
		rec.Status = "stopped"
		rec.Summary = "Stopped by user"
		rec.DurationMs = time.Since(started).Milliseconds()
		a.recordAutoPilotRun(rec)
		return rec, nil
	}

	if len(scanErrors) > 0 && len(junkIDs) == 0 && len(instPaths) == 0 {
		rec.Status = "error"
		rec.Error = strings.Join(scanErrors, "; ")
		rec.DurationMs = time.Since(started).Milliseconds()
		a.recordAutoPilotRun(rec)
		return rec, fmt.Errorf("%s", rec.Error)
	}

	if rec.ReclaimableBytes == 0 && len(junkIDs) == 0 && len(instPaths) == 0 {
		rec.Status = "nothing_to_clean"
		rec.Summary = "No safe temp caches or obsolete installers matched"
		rec.DurationMs = time.Since(started).Milliseconds()
		a.recordAutoPilotRun(rec)
		return rec, nil
	}

	if dryRun {
		rec.Status = "dry_run"
		rec.Summary = fmt.Sprintf("Dry run found %d safe temp group(s) and %d obsolete installer(s)", len(junkIDs), len(instPaths))
		rec.DurationMs = time.Since(started).Milliseconds()
		a.recordAutoPilotRun(rec)
		return rec, nil
	}

	if cfg.Mode == "audit" {
		rec.Status = "audited"
		rec.Summary = fmt.Sprintf("Audit found %d safe temp group(s) and %d obsolete installer(s)", len(junkIDs), len(instPaths))
		rec.DurationMs = time.Since(started).Milliseconds()
		a.recordAutoPilotRun(rec)
		return rec, nil
	}

	thresholdBytes := int64(cfg.MinReclaimMB) * 1024 * 1024
	if thresholdBytes > 0 && rec.ReclaimableBytes < thresholdBytes {
		rec.Status = "skipped_threshold"
		rec.Summary = fmt.Sprintf("Reclaimable space (%d bytes) is below %d MB threshold", rec.ReclaimableBytes, cfg.MinReclaimMB)
		rec.DurationMs = time.Since(started).Milliseconds()
		a.recordAutoPilotRun(rec)
		return rec, nil
	}

	a.settingsMu.Lock()
	permanentDelete := !a.settings.JunkDeleteToBin
	a.settingsMu.Unlock()

	var combined system.CleanResult
	if len(junkIDs) > 0 {
		res, cleanErr := a.provider.CleanJunk(ctx, junkIDs)
		combined.FreedBytes += res.FreedBytes
		combined.RemovedCount += res.RemovedCount
		combined.FailedCount += res.FailedCount
		combined.SkippedCount += res.SkippedCount
		combined.RemovedItems = append(combined.RemovedItems, res.RemovedItems...)
		combined.Errors = append(combined.Errors, res.Errors...)
		if cleanErr != nil {
			scanErrors = append(scanErrors, cleanErr.Error())
		}
	}
	if len(instPaths) > 0 {
		res, cleanErr := a.provider.CleanObsoleteInstallersWithProgress(ctx, system.ObsoleteInstallerCleanRequest{
			Paths:     instPaths,
			Permanent: permanentDelete,
		}, nil)
		combined.FreedBytes += res.FreedBytes
		combined.RemovedCount += res.RemovedCount
		combined.FailedCount += res.FailedCount
		combined.SkippedCount += res.SkippedCount
		combined.RemovedItems = append(combined.RemovedItems, res.RemovedItems...)
		combined.Errors = append(combined.Errors, res.Errors...)
		if cleanErr != nil {
			scanErrors = append(scanErrors, cleanErr.Error())
		}
	}

	rec.FreedBytes = combined.FreedBytes
	rec.RemovedFiles = combined.RemovedCount
	if len(scanErrors) > 0 || len(combined.Errors) > 0 {
		allErrs := append([]string{}, scanErrors...)
		allErrs = append(allErrs, combined.Errors...)
		rec.Error = strings.Join(allErrs, "; ")
		if rec.FreedBytes == 0 && rec.RemovedFiles == 0 {
			rec.Status = "error"
		} else {
			rec.Status = "cleaned"
		}
	} else {
		rec.Status = "cleaned"
	}

	rec.Summary = fmt.Sprintf("Cleaned %d item(s) (%d temp group(s), %d installer(s))", rec.RemovedFiles, len(junkIDs), len(instPaths))
	rec.DurationMs = time.Since(started).Milliseconds()

	if combined.FreedBytes > 0 || combined.RemovedCount > 0 {
		a.recordCleanupHistory("autopilot", rec.Summary, combined)
		a.provider.InvalidateCache("quickClean")
		a.provider.InvalidateCache("obsoleteInstallers")
	}

	a.recordAutoPilotRun(rec)
	if rec.Status == "error" && rec.Error != "" {
		return rec, fmt.Errorf("%s", rec.Error)
	}
	return rec, nil
}
