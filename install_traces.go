package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"saken/internal/system"
)

const (
	maxSavedInstallTraces = 50
	maxTraceDiffItems     = 300
)

type activeInstallMonitor struct {
	summary  system.InstallSnapshotSummary
	baseline *system.InstallSnapshot
}

func (a *App) tracesFilePath() string {
	if strings.TrimSpace(a.tracesPathOverride) != "" {
		return a.tracesPathOverride
	}
	return filepath.Join(resolvePortableDataDir(), "saken.traces.json")
}

func (a *App) loadTracesLocked() ([]system.InstallTraceRecord, error) {
	raw, err := os.ReadFile(a.tracesFilePath())
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return []system.InstallTraceRecord{}, nil
		}
		return nil, err
	}
	if len(strings.TrimSpace(string(raw))) == 0 {
		return []system.InstallTraceRecord{}, nil
	}
	var records []system.InstallTraceRecord
	if err := json.Unmarshal(raw, &records); err != nil {
		return []system.InstallTraceRecord{}, nil
	}
	if records == nil {
		records = []system.InstallTraceRecord{}
	}
	return records, nil
}

func (a *App) saveTracesLocked(records []system.InstallTraceRecord) error {
	if records == nil {
		records = []system.InstallTraceRecord{}
	}
	raw, err := json.MarshalIndent(records, "", "  ")
	if err != nil {
		return err
	}
	return system.WriteFileAtomic(a.tracesFilePath(), raw, 0o600)
}

// StartInstallMonitor captures a fast before-install snapshot and optionally launches the chosen installer.
func (a *App) StartInstallMonitor(appName string, installerPath string, launchInstaller bool) (system.InstallSnapshotSummary, error) {
	name := strings.TrimSpace(appName)
	trimmedInstaller := strings.TrimSpace(strings.Trim(installerPath, `"`))
	if name == "" && trimmedInstaller != "" {
		base := filepath.Base(trimmedInstaller)
		name = strings.TrimSuffix(base, filepath.Ext(base))
	}
	if name == "" {
		return system.InstallSnapshotSummary{}, fmt.Errorf("application name is required to start monitoring")
	}

	a.monitorMu.Lock()
	if a.activeMonitor != nil {
		a.monitorMu.Unlock()
		return system.InstallSnapshotSummary{}, fmt.Errorf("an install monitor session is already running for %s", a.activeMonitor.summary.AppName)
	}
	a.monitorMu.Unlock()

	if launchInstaller && trimmedInstaller != "" {
		if err := system.LaunchMonitoredInstaller(trimmedInstaller); err != nil {
			return system.InstallSnapshotSummary{}, err
		}
	}

	baseline, err := system.CaptureInstallSnapshot(a.contextOrBackground())
	if err != nil {
		return system.InstallSnapshotSummary{}, err
	}

	now := time.Now()
	summary := system.InstallSnapshotSummary{
		SessionID:     fmt.Sprintf("trace-%d", now.UnixNano()),
		AppName:       name,
		InstallerPath: trimmedInstaller,
		StartedUnix:   now.Unix(),
		FolderCount:   len(baseline.Folders) + len(baseline.Shortcuts),
		RegistryCount: len(baseline.RegKeys) + len(baseline.RunValues),
	}

	a.monitorMu.Lock()
	if a.activeMonitor != nil {
		a.monitorMu.Unlock()
		return system.InstallSnapshotSummary{}, fmt.Errorf("an install monitor session is already running")
	}
	a.activeMonitor = &activeInstallMonitor{
		summary:  summary,
		baseline: baseline,
	}
	a.monitorMu.Unlock()
	return summary, nil
}

// GetActiveInstallMonitor returns the active monitoring session summary if one is running.
func (a *App) GetActiveInstallMonitor() *system.InstallSnapshotSummary {
	a.monitorMu.Lock()
	defer a.monitorMu.Unlock()
	if a.activeMonitor == nil {
		return nil
	}
	cp := a.activeMonitor.summary
	return &cp
}

// CancelInstallMonitor discards the active install monitoring session without saving a trace.
func (a *App) CancelInstallMonitor() {
	a.monitorMu.Lock()
	a.activeMonitor = nil
	a.monitorMu.Unlock()
}

// FinishInstallMonitor captures the after-install snapshot, saves the diff as an InstallTraceRecord, and returns it.
func (a *App) FinishInstallMonitor() (system.InstallTraceRecord, error) {
	a.monitorMu.Lock()
	session := a.activeMonitor
	a.monitorMu.Unlock()
	if session == nil {
		return system.InstallTraceRecord{}, fmt.Errorf("no active install monitor session")
	}

	after, err := system.CaptureInstallSnapshot(a.contextOrBackground())
	if err != nil {
		return system.InstallTraceRecord{}, err
	}

	items, truncated := system.DiffInstallSnapshots(session.baseline, after, maxTraceDiffItems)
	if items == nil {
		items = []system.InstallTraceItem{}
	}
	now := time.Now().Unix()
	duration := int(now - session.summary.StartedUnix)
	if duration < 0 {
		duration = 0
	}

	record := system.InstallTraceRecord{
		ID:            session.summary.SessionID,
		Name:          session.summary.AppName,
		InstallerPath: session.summary.InstallerPath,
		StartedUnix:   session.summary.StartedUnix,
		FinishedUnix:  now,
		DurationSec:   duration,
		Items:         items,
		Truncated:     truncated,
	}

	a.tracesMu.Lock()
	existing, loadErr := a.loadTracesLocked()
	if loadErr != nil {
		existing = []system.InstallTraceRecord{}
	}
	updated := make([]system.InstallTraceRecord, 0, len(existing)+1)
	updated = append(updated, record)
	updated = append(updated, existing...)
	if len(updated) > maxSavedInstallTraces {
		updated = updated[:maxSavedInstallTraces]
	}
	saveErr := a.saveTracesLocked(updated)
	a.tracesMu.Unlock()
	if saveErr != nil {
		return system.InstallTraceRecord{}, saveErr
	}

	a.monitorMu.Lock()
	a.activeMonitor = nil
	a.monitorMu.Unlock()
	return record, nil
}

// ListInstallTraces returns saved before/after install trace records newest first.
func (a *App) ListInstallTraces() ([]system.InstallTraceRecord, error) {
	a.tracesMu.Lock()
	defer a.tracesMu.Unlock()
	return a.loadTracesLocked()
}

// DeleteInstallTrace deletes a saved install trace record by ID.
func (a *App) DeleteInstallTrace(id string) error {
	targetID := strings.TrimSpace(id)
	if targetID == "" {
		return nil
	}
	a.tracesMu.Lock()
	defer a.tracesMu.Unlock()
	records, err := a.loadTracesLocked()
	if err != nil {
		return err
	}
	filtered := make([]system.InstallTraceRecord, 0, len(records))
	for _, rec := range records {
		if rec.ID != targetID {
			filtered = append(filtered, rec)
		}
	}
	return a.saveTracesLocked(filtered)
}

// BuildLeftoversFromTrace resolves live existing leftovers from a saved InstallTraceRecord.
func (a *App) BuildLeftoversFromTrace(traceID string) ([]system.LeftoverItem, error) {
	targetID := strings.TrimSpace(traceID)
	if targetID == "" {
		return nil, fmt.Errorf("missing trace ID")
	}
	records, err := a.ListInstallTraces()
	if err != nil {
		return nil, err
	}
	for _, rec := range records {
		if rec.ID == targetID {
			return system.ConvertInstallTraceToLeftovers(a.contextOrBackground(), rec, a.GetSettings()), nil
		}
	}
	return nil, fmt.Errorf("install trace not found: %s", targetID)
}
