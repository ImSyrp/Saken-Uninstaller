package main

import (
	"bytes"
	"context"
	"encoding/json"
	"path/filepath"
	"testing"

	"saken/internal/system"
)

type fakeAutoPilotProvider struct {
	system.Provider
	junkCats     []system.JunkCategory
	installers   []system.ObsoleteInstallerItem
	cleanedIDs   []string
	cleanedPaths []string
}

func (f *fakeAutoPilotProvider) InvalidateCache(string) {}

func (f *fakeAutoPilotProvider) PlatformInfo() system.PlatformInfo {
	return system.PlatformInfo{OS: "windows", Arch: "amd64"}
}

func (f *fakeAutoPilotProvider) ScanSystemJunk(context.Context) ([]system.JunkCategory, error) {
	return f.junkCats, nil
}

func (f *fakeAutoPilotProvider) ScanObsoleteInstallers(context.Context) ([]system.ObsoleteInstallerItem, error) {
	return f.installers, nil
}

func (f *fakeAutoPilotProvider) CleanJunk(_ context.Context, ids []string) (system.CleanResult, error) {
	f.cleanedIDs = append(f.cleanedIDs, ids...)
	return system.CleanResult{RemovedCount: 4, FreedBytes: 120 * 1024 * 1024}, nil
}

func (f *fakeAutoPilotProvider) CleanObsoleteInstallersWithProgress(_ context.Context, req system.ObsoleteInstallerCleanRequest, _ func(system.JunkProgressEvent)) (system.CleanResult, error) {
	f.cleanedPaths = append(f.cleanedPaths, req.Paths...)
	return system.CleanResult{RemovedCount: len(req.Paths), FreedBytes: 80 * 1024 * 1024}, nil
}

func TestAutoPilotDryRunThresholdCleanAndCLI(t *testing.T) {
	tmp := t.TempDir()
	fake := &fakeAutoPilotProvider{
		junkCats: []system.JunkCategory{
			{ID: "win_temp", SizeBytes: 120 * 1024 * 1024, FileCount: 4, Risk: system.RiskSafe},
			{ID: "downloads_review", SizeBytes: 900 * 1024 * 1024, FileCount: 2, Risk: system.RiskReview},
		},
		installers: []system.ObsoleteInstallerItem{
			{ID: "i1", Path: `C:\Users\Test\Downloads\old.exe`, SizeBytes: 80 * 1024 * 1024, Recommended: true},
			{ID: "i2", Path: `C:\Users\Test\Downloads\keep.exe`, SizeBytes: 300 * 1024 * 1024, Recommended: false},
		},
	}

	app := &App{
		provider:              fake,
		settings:              system.AppSettings{JunkDeleteToBin: true},
		autoPilotPathOverride: filepath.Join(tmp, "autopilot.json"),
		historyPathOverride:   filepath.Join(tmp, "history.json"),
	}

	// Disabled SaveAutoPilotConfig persists safely without registering host task.
	saved, err := app.SaveAutoPilotConfig(system.AutoPilotConfig{
		Enabled:                   false,
		Mode:                      "clean",
		Frequency:                 "weekly",
		DayOfWeek:                 0,
		TimeOfDay:                 "10:00",
		IncludeSystemTemp:         true,
		IncludeObsoleteInstallers: true,
		MinReclaimMB:              500,
	})
	if err != nil {
		t.Fatalf("SaveAutoPilotConfig: %v", err)
	}
	if saved.Config.Mode != "clean" || saved.Config.MinReclaimMB != 500 {
		t.Fatalf("unexpected saved config: %+v", saved.Config)
	}

	// Dry run sees only Safe + Recommended (200 MB), never cleans anything.
	dryRec, err := app.RunAutoPilotNow(true)
	if err != nil {
		t.Fatalf("RunAutoPilotNow(dryRun): %v", err)
	}
	if dryRec.Status != "dry_run" || dryRec.ReclaimableBytes != 200*1024*1024 {
		t.Fatalf("unexpected dry run record: %+v", dryRec)
	}
	if len(fake.cleanedIDs) != 0 || len(fake.cleanedPaths) != 0 {
		t.Fatalf("dry run must not mutate: cleanedIDs=%v cleanedPaths=%v", fake.cleanedIDs, fake.cleanedPaths)
	}

	// Clean run below 500 MB threshold must be skipped cleanly.
	threshRec, err := app.RunAutoPilotNow(false)
	if err != nil {
		t.Fatalf("RunAutoPilotNow(threshold): %v", err)
	}
	if threshRec.Status != "skipped_threshold" {
		t.Fatalf("expected skipped_threshold, got %+v", threshRec)
	}

	// Lower threshold and run real safe cleanup: verifies Safe+Recommended filtering, lifetime counter & history.
	if _, err := app.SaveAutoPilotConfig(system.AutoPilotConfig{
		Enabled:                   false,
		Mode:                      "clean",
		IncludeSystemTemp:         true,
		IncludeObsoleteInstallers: true,
		MinReclaimMB:              100,
	}); err != nil {
		t.Fatalf("SaveAutoPilotConfig(100MB): %v", err)
	}
	cleanRec, err := app.RunAutoPilotNow(false)
	if err != nil {
		t.Fatalf("RunAutoPilotNow(clean): %v", err)
	}
	if cleanRec.Status != "cleaned" || cleanRec.FreedBytes != 200*1024*1024 {
		t.Fatalf("unexpected clean record: %+v", cleanRec)
	}
	if len(fake.cleanedIDs) != 1 || fake.cleanedIDs[0] != "win_temp" {
		t.Fatalf("expected only win_temp cleaned, got %v", fake.cleanedIDs)
	}
	if len(fake.cleanedPaths) != 1 || fake.cleanedPaths[0] != `C:\Users\Test\Downloads\old.exe` {
		t.Fatalf("expected only recommended installer cleaned, got %v", fake.cleanedPaths)
	}

	// CLI status & dry-run JSON output.
	var out, errBuf bytes.Buffer
	if code := runCLI([]string{"cli", "autopilot", "status", "--json"}, app, &out, &errBuf); code != 0 {
		t.Fatalf("cli autopilot status failed (%d): %s", code, errBuf.String())
	}
	var st system.AutoPilotState
	if err := json.Unmarshal(out.Bytes(), &st); err != nil || st.TotalLifetimeFreed != 200*1024*1024 {
		t.Fatalf("unexpected CLI state output: err=%v out=%s", err, out.String())
	}

	out.Reset()
	errBuf.Reset()
	if code := runCLI([]string{"cli", "autopilot", "run", "--dry-run", "--no-elevate", "--json"}, app, &out, &errBuf); code != 0 {
		t.Fatalf("cli autopilot run --dry-run failed (%d): %s", code, errBuf.String())
	}
	var cliRec system.AutoPilotRunRecord
	if err := json.Unmarshal(out.Bytes(), &cliRec); err != nil || cliRec.Status != "dry_run" {
		t.Fatalf("unexpected CLI dry-run output: err=%v out=%s", err, out.String())
	}

	if err := app.StopAutoPilotRun(); err != nil {
		t.Fatalf("StopAutoPilotRun while idle: %v", err)
	}
	deletedState, err := app.DeleteAutoPilotTask()
	if err != nil {
		t.Fatalf("DeleteAutoPilotTask: %v", err)
	}
	if deletedState.Config.Enabled || deletedState.Config.Paused {
		t.Fatalf("expected Enabled=false Paused=false after DeleteAutoPilotTask, got %+v", deletedState.Config)
	}

	// Scheduled execution must skip cleanly when disabled or paused.
	disabledCfg := system.AutoPilotConfig{
		Enabled:                   false,
		Paused:                    false,
		Mode:                      "clean",
		IncludeSystemTemp:         true,
		IncludeObsoleteInstallers: true,
	}
	disabledRec, err := app.executeAutoPilot(context.Background(), disabledCfg, "scheduled", false)
	if err != nil || disabledRec.Status != "skipped_disabled" {
		t.Fatalf("expected skipped_disabled on scheduled run, got rec=%+v err=%v", disabledRec, err)
	}
	pausedCfg := disabledCfg
	pausedCfg.Enabled = true
	pausedCfg.Paused = true
	pausedRec, err := app.executeAutoPilot(context.Background(), pausedCfg, "scheduled", false)
	if err != nil || pausedRec.Status != "skipped_paused" {
		t.Fatalf("expected skipped_paused on scheduled run, got rec=%+v err=%v", pausedRec, err)
	}
}
