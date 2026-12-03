package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"saken/internal/system"
	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

func (a *App) movedAppsFilePath() string {
	if strings.TrimSpace(a.movedAppsPathOverride) != "" {
		return a.movedAppsPathOverride
	}
	return filepath.Join(resolvePortableDataDir(), "saken.moved.json")
}

func (a *App) loadMovedAppsLocked() ([]system.MovedAppRecord, error) {
	raw, err := os.ReadFile(a.movedAppsFilePath())
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return []system.MovedAppRecord{}, nil
		}
		return nil, err
	}
	if len(strings.TrimSpace(string(raw))) == 0 {
		return []system.MovedAppRecord{}, nil
	}
	var records []system.MovedAppRecord
	if err := json.Unmarshal(raw, &records); err != nil {
		return []system.MovedAppRecord{}, nil
	}
	if records == nil {
		records = []system.MovedAppRecord{}
	}
	return records, nil
}

func (a *App) saveMovedAppsLocked(records []system.MovedAppRecord) error {
	if records == nil {
		records = []system.MovedAppRecord{}
	}
	raw, err := json.MarshalIndent(records, "", "  ")
	if err != nil {
		return err
	}
	return system.WriteFileAtomic(a.movedAppsFilePath(), raw, 0o600)
}

func (a *App) emitAppMoveProgress(evt system.AppMoveProgressEvent) {
	if ctx := a.currentContext(); ctx != nil {
		wailsruntime.EventsEmit(ctx, "appmover:progress", evt)
	}
}

// ListDriveVolumes returns mounted local drives with filesystem and NTFS junction support info.
func (a *App) ListDriveVolumes() ([]system.DriveVolumeInfo, error) {
	return system.ListDriveVolumes()
}

// ListMovedApps returns relocated application folders with live NTFS junction health status.
func (a *App) ListMovedApps() ([]system.MovedAppRecord, error) {
	a.movedAppsMu.Lock()
	defer a.movedAppsMu.Unlock()

	records, err := a.loadMovedAppsLocked()
	if err != nil {
		return nil, err
	}
	for i := range records {
		records[i].JunctionHealthy = system.CheckJunctionHealth(records[i].OriginalPath, records[i].TargetPath)
	}
	return records, nil
}

// PreviewAppMove checks safety rules, free space, target path, and UAC elevation needs before moving an app folder.
func (a *App) PreviewAppMove(req system.AppMoveRequest) system.AppMovePreview {
	return system.PreviewAppMove(req)
}

// MoveAppFolder copies an application directory to another drive, creates an NTFS junction, and records it.
func (a *App) MoveAppFolder(req system.AppMoveRequest) (system.AppMoveResult, error) {
	opCtx, finish, err := a.beginOp("appMover", "appMover", true)
	if err != nil {
		return system.AppMoveResult{}, err
	}
	defer finish()

	res, moveErr := system.MoveAppFolder(opCtx, req, a.emitAppMoveProgress)
	if moveErr != nil {
		a.emitAppMoveProgress(system.AppMoveProgressEvent{Stage: "error", Message: moveErr.Error()})
		return system.AppMoveResult{}, moveErr
	}

	a.movedAppsMu.Lock()
	records, loadErr := a.loadMovedAppsLocked()
	if loadErr == nil {
		filtered := make([]system.MovedAppRecord, 0, len(records)+1)
		filtered = append(filtered, res.Record)
		for _, r := range records {
			if !strings.EqualFold(filepath.Clean(r.OriginalPath), filepath.Clean(res.Record.OriginalPath)) {
				filtered = append(filtered, r)
			}
		}
		_ = a.saveMovedAppsLocked(filtered)
	}
	a.movedAppsMu.Unlock()

	if a.provider != nil {
		a.provider.InvalidateCache("apps")
	}
	return res, nil
}

// RestoreMovedApp copies a relocated app back to its original folder, removes the NTFS junction, and removes target files.
func (a *App) RestoreMovedApp(idOrPath string, stopProcesses bool) (system.AppMoveResult, error) {
	needle := strings.TrimSpace(idOrPath)
	if needle == "" {
		return system.AppMoveResult{}, fmt.Errorf("specify moved app ID or original path")
	}

	a.movedAppsMu.Lock()
	records, err := a.loadMovedAppsLocked()
	a.movedAppsMu.Unlock()
	if err != nil {
		return system.AppMoveResult{}, err
	}

	var found *system.MovedAppRecord
	for i := range records {
		r := &records[i]
		if strings.EqualFold(strings.TrimSpace(r.ID), needle) ||
			strings.EqualFold(filepath.Clean(r.OriginalPath), filepath.Clean(needle)) {
			found = r
			break
		}
	}
	if found == nil {
		return system.AppMoveResult{}, fmt.Errorf("moved app record not found: %s", idOrPath)
	}

	opCtx, finish, err := a.beginOp("appMover", "appMover", true)
	if err != nil {
		return system.AppMoveResult{}, err
	}
	defer finish()

	res, restoreErr := system.RestoreMovedApp(opCtx, *found, stopProcesses, a.emitAppMoveProgress)
	if restoreErr != nil {
		a.emitAppMoveProgress(system.AppMoveProgressEvent{Stage: "error", Message: restoreErr.Error()})
		return system.AppMoveResult{}, restoreErr
	}

	a.movedAppsMu.Lock()
	latest, loadErr := a.loadMovedAppsLocked()
	if loadErr == nil {
		kept := make([]system.MovedAppRecord, 0, len(latest))
		for _, r := range latest {
			if r.ID != found.ID {
				kept = append(kept, r)
			}
		}
		_ = a.saveMovedAppsLocked(kept)
	}
	a.movedAppsMu.Unlock()

	if a.provider != nil {
		a.provider.InvalidateCache("apps")
	}
	return res, nil
}

// CancelAppMove signals cancellation for an active App Mover copy or restore transfer.
func (a *App) CancelAppMove() error {
	return a.CancelOperation("appMover")
}

// RemoveMovedAppRecord removes a stale or externally-uninstalled App Mover tracking record without modifying files.
func (a *App) RemoveMovedAppRecord(idOrPath string) error {
	needle := strings.TrimSpace(idOrPath)
	if needle == "" {
		return fmt.Errorf("specify moved app ID or original path")
	}

	a.movedAppsMu.Lock()
	defer a.movedAppsMu.Unlock()

	records, err := a.loadMovedAppsLocked()
	if err != nil {
		return err
	}
	kept := make([]system.MovedAppRecord, 0, len(records))
	removed := false
	for _, r := range records {
		if strings.EqualFold(strings.TrimSpace(r.ID), needle) ||
			strings.EqualFold(filepath.Clean(r.OriginalPath), filepath.Clean(needle)) {
			removed = true
			continue
		}
		kept = append(kept, r)
	}
	if !removed {
		return fmt.Errorf("moved app record not found: %s", idOrPath)
	}
	return a.saveMovedAppsLocked(kept)
}
