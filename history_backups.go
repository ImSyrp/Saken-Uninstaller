package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"saken/internal/system"
	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

const (
	maxHistoryEntries    = 100
	maxHistoryEntryItems = 250
)

var backupTimestampSuffixRe = regexp.MustCompile(`_\d{8}_\d{6}(?:_\d+)?$`)

func (a *App) historyFilePath() string {
	if strings.TrimSpace(a.historyPathOverride) != "" {
		return a.historyPathOverride
	}
	return filepath.Join(resolvePortableDataDir(), "saken.history.json")
}

func (a *App) loadHistoryLocked() ([]system.CleanupHistoryEntry, error) {
	path := a.historyFilePath()
	raw, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return []system.CleanupHistoryEntry{}, nil
		}
		return nil, err
	}
	if len(strings.TrimSpace(string(raw))) == 0 {
		return []system.CleanupHistoryEntry{}, nil
	}
	var entries []system.CleanupHistoryEntry
	if err := json.Unmarshal(raw, &entries); err != nil {
		return []system.CleanupHistoryEntry{}, nil
	}
	if entries == nil {
		entries = []system.CleanupHistoryEntry{}
	}
	return entries, nil
}

func (a *App) saveHistoryLocked(entries []system.CleanupHistoryEntry) error {
	if entries == nil {
		entries = []system.CleanupHistoryEntry{}
	}
	raw, err := json.MarshalIndent(entries, "", "  ")
	if err != nil {
		return err
	}
	path := a.historyFilePath()
	return system.WriteFileAtomic(path, raw, 0o600)
}

func isUninstallHistoryOp(op string) bool {
	switch strings.TrimSpace(op) {
	case "uninstall", "windowsApps", "browserExtensions", "leftovers", "forcedUninstall":
		return true
	default:
		return false
	}
}

func summarizeRemovedItemsSubject(items []system.HistoryRemovedItem) string {
	if len(items) == 0 {
		return ""
	}
	first := strings.TrimSpace(items[0].Label)
	if first == "" {
		first = strings.TrimSpace(items[0].Path)
	}
	if len(items) == 1 || first == "" {
		return first
	}
	return fmt.Sprintf("%s (+%d)", first, len(items)-1)
}

func (a *App) newestRegBackupSince(since time.Time) string {
	dir := a.backupDir()
	dirEntries, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	threshold := since.Add(-2 * time.Second)
	var newestPath string
	var newestMod time.Time
	for _, de := range dirEntries {
		if de.IsDir() || !strings.EqualFold(filepath.Ext(de.Name()), ".reg") {
			continue
		}
		info, infoErr := de.Info()
		if infoErr != nil || !info.Mode().IsRegular() {
			continue
		}
		if info.ModTime().Before(threshold) {
			continue
		}
		if newestPath == "" || info.ModTime().After(newestMod) {
			newestMod = info.ModTime()
			newestPath = filepath.Join(dir, de.Name())
		}
	}
	return newestPath
}

func (a *App) recordDetailedHistory(entry system.CleanupHistoryEntry) {
	if entry.RemovedCount <= 0 && entry.FreedBytes <= 0 && strings.TrimSpace(entry.BackupPath) == "" && len(entry.Items) == 0 {
		return
	}

	a.historyMu.Lock()
	defer a.historyMu.Unlock()

	entries, err := a.loadHistoryLocked()
	if err != nil {
		entries = []system.CleanupHistoryEntry{}
	}

	now := time.Now()
	if strings.TrimSpace(entry.ID) == "" {
		entry.ID = fmt.Sprintf("%s-%d", entry.Operation, now.UnixNano())
	}
	if entry.Timestamp == 0 {
		entry.Timestamp = now.Unix()
	}
	entry.Subject = strings.TrimSpace(entry.Subject)
	entry.Publisher = strings.TrimSpace(entry.Publisher)
	entry.Version = strings.TrimSpace(entry.Version)
	entry.BackupPath = strings.TrimSpace(entry.BackupPath)
	if len(entry.Items) > maxHistoryEntryItems {
		entry.TruncatedItems += len(entry.Items) - maxHistoryEntryItems
		copied := make([]system.HistoryRemovedItem, maxHistoryEntryItems)
		copy(copied, entry.Items[:maxHistoryEntryItems])
		entry.Items = copied
	} else if len(entry.Items) > 0 {
		copied := make([]system.HistoryRemovedItem, len(entry.Items))
		copy(copied, entry.Items)
		entry.Items = copied
	}

	updated := make([]system.CleanupHistoryEntry, 0, len(entries)+1)
	updated = append(updated, entry)
	updated = append(updated, entries...)
	if len(updated) > maxHistoryEntries {
		updated = updated[:maxHistoryEntries]
	}
	_ = a.saveHistoryLocked(updated)
}

func (a *App) recordCleanupHistory(operation string, subject string, res system.CleanResult) {
	a.recordDetailedHistory(system.CleanupHistoryEntry{
		Operation:    operation,
		Subject:      subject,
		FreedBytes:   res.FreedBytes,
		RemovedCount: res.RemovedCount,
		SkippedCount: res.SkippedCount,
		Cancelled:    res.Cancelled,
		BackupPath:   res.BackupPath,
		Items:        res.RemovedItems,
	})
}

// GetCleanupHistory returns persisted cleanup history entries along with lifetime freed metrics.
func (a *App) GetCleanupHistory() (system.CleanupHistorySummary, error) {
	a.historyMu.Lock()
	defer a.historyMu.Unlock()

	entries, err := a.loadHistoryLocked()
	if err != nil {
		return system.CleanupHistorySummary{Entries: []system.CleanupHistoryEntry{}}, err
	}

	var summary system.CleanupHistorySummary
	summary.Entries = entries
	summary.TotalSessions = len(entries)
	for _, entry := range entries {
		summary.TotalFreedBytes += entry.FreedBytes
		summary.TotalRemovedCount += entry.RemovedCount
		if isUninstallHistoryOp(entry.Operation) {
			summary.TotalUninstalls++
		}
	}
	return summary, nil
}

// DeleteCleanupHistoryEntry deletes a single history record by ID while leaving backups intact.
func (a *App) DeleteCleanupHistoryEntry(id string) error {
	targetID := strings.TrimSpace(id)
	if targetID == "" {
		return nil
	}
	a.historyMu.Lock()
	defer a.historyMu.Unlock()

	entries, err := a.loadHistoryLocked()
	if err != nil {
		return err
	}
	filtered := make([]system.CleanupHistoryEntry, 0, len(entries))
	for _, entry := range entries {
		if entry.ID != targetID {
			filtered = append(filtered, entry)
		}
	}
	return a.saveHistoryLocked(filtered)
}

// ClearCleanupHistory clears all persisted cleanup history entries.
func (a *App) ClearCleanupHistory() error {
	a.historyMu.Lock()
	defer a.historyMu.Unlock()
	return a.saveHistoryLocked([]system.CleanupHistoryEntry{})
}

// ExportCleanupHistory prompts for a destination file and exports Saken's audit history as HTML or JSON.
func (a *App) ExportCleanupHistory(format string) (system.HistoryExportResult, error) {
	normFormat := strings.ToLower(strings.TrimSpace(format))
	if normFormat != "json" {
		normFormat = "html"
	}

	dateStamp := time.Now().Format("20060102")
	defaultName := fmt.Sprintf("saken-history-%s.%s", dateStamp, normFormat)
	filter := wailsruntime.FileFilter{DisplayName: a.localizedText("HTML Report (*.html)", "Reporte HTML (*.html)"), Pattern: "*.html"}
	title := a.localizedText("Export Uninstall & Cleanup History (HTML)", "Exportar Historial de Desinstalaciones (HTML)")
	if normFormat == "json" {
		filter = wailsruntime.FileFilter{DisplayName: a.localizedText("JSON File (*.json)", "Archivo JSON (*.json)"), Pattern: "*.json"}
		title = a.localizedText("Export Uninstall & Cleanup History (JSON)", "Exportar Historial de Desinstalaciones (JSON)")
	}

	savePath, err := wailsruntime.SaveFileDialog(a.contextOrBackground(), wailsruntime.SaveDialogOptions{
		Title:           title,
		DefaultFilename: defaultName,
		Filters:         []wailsruntime.FileFilter{filter},
	})
	if err != nil {
		return system.HistoryExportResult{}, err
	}
	if strings.TrimSpace(savePath) == "" {
		return system.HistoryExportResult{Format: normFormat, Cancelled: true}, nil
	}

	summary, err := a.GetCleanupHistory()
	if err != nil {
		return system.HistoryExportResult{}, err
	}
	return exportCleanupHistoryToFile(savePath, normFormat, summary)
}

func formatHistoryExportBytes(size int64) string {
	if size <= 0 {
		return "0 B"
	}
	const unit = 1024.0
	f := float64(size)
	switch {
	case f >= unit*unit*unit:
		return fmt.Sprintf("%.2f GB", f/(unit*unit*unit))
	case f >= unit*unit:
		return fmt.Sprintf("%.1f MB", f/(unit*unit))
	case f >= unit:
		return fmt.Sprintf("%.1f KB", f/unit)
	default:
		return fmt.Sprintf("%d B", size)
	}
}

func exportCleanupHistoryToFile(savePath, format string, summary system.CleanupHistorySummary) (system.HistoryExportResult, error) {
	normFormat := strings.ToLower(strings.TrimSpace(format))
	if normFormat != "json" {
		normFormat = "html"
	}

	var data []byte
	var err error
	if normFormat == "json" {
		payload := struct {
			ExportedAt string                       `json:"exportedAt"`
			AppVersion string                       `json:"appVersion"`
			Summary    system.CleanupHistorySummary `json:"summary"`
		}{
			ExportedAt: time.Now().UTC().Format(time.RFC3339),
			AppVersion: appVersion,
			Summary:    summary,
		}
		data, err = json.MarshalIndent(payload, "", "  ")
		if err != nil {
			return system.HistoryExportResult{}, err
		}
	} else {
		data = renderCleanupHistoryHTML(summary)
	}

	if err := system.WriteFileAtomic(savePath, data, 0o600); err != nil {
		return system.HistoryExportResult{}, err
	}
	return system.HistoryExportResult{
		FilePath:   savePath,
		Format:     normFormat,
		EntryCount: len(summary.Entries),
	}, nil
}

func renderCleanupHistoryHTML(summary system.CleanupHistorySummary) []byte {
	var buf bytes.Buffer
	buf.WriteString(`<!DOCTYPE html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>Saken Uninstaller Uninstall &amp; Cleanup Audit History</title><style>`)
	buf.WriteString(`body{font-family:-apple-system,BlinkMacSystemFont,"Segoe UI",Inter,sans-serif;background:#09090b;color:#f4f4f5;margin:0;padding:24px;line-height:1.45}main{max-width:1040px;margin:0 auto}h1{font-size:20px;margin:0 0 6px}.meta{color:#a1a1aa;font-size:12px;margin-bottom:20px}.stats{display:grid;grid-template-columns:repeat(4,minmax(0,1fr));gap:12px;margin-bottom:20px}.card{background:#18181b;border:1px solid #27272a;border-radius:8px;padding:12px 14px}.card-label{font-size:11px;text-transform:uppercase;color:#a1a1aa}.card-val{font-size:20px;font-weight:600;margin-top:4px;font-family:Consolas,monospace;color:#34d399}.entry{background:#18181b;border:1px solid #27272a;border-radius:8px;padding:12px 16px;margin-bottom:10px}.entry-head{display:flex;justify-content:space-between;gap:12px;align-items:center;flex-wrap:wrap}.badge{display:inline-block;padding:2px 8px;border-radius:6px;background:#27272a;border:1px solid #3f3f46;font-size:12px;font-weight:600}.subj{font-weight:600;margin-left:8px}.sub{font-size:12px;color:#a1a1aa;margin-top:4px;font-family:Consolas,monospace}.freed{font-family:Consolas,monospace;font-weight:600;color:#34d399}details{margin-top:10px;border-top:1px solid #27272a;padding-top:8px}summary{cursor:pointer;font-size:12px;color:#d4d4d8}ul{margin:8px 0 0;padding-left:18px;font-size:12px;font-family:Consolas,monospace}li{margin:3px 0;word-break:break-all}.kind{color:#34d399;margin-right:6px}.acct{color:#fbbf24;margin-left:6px}</style></head><body><main>`)
	buf.WriteString(`<h1>Saken Uninstaller — Uninstall &amp; Cleanup Audit History</h1>`)
	buf.WriteString(fmt.Sprintf(`<div class="meta">Generated %s · Saken %s</div>`, html.EscapeString(time.Now().Format("2006-01-02 15:04:05")), html.EscapeString(appVersion)))
	buf.WriteString(`<div class="stats">`)
	buf.WriteString(fmt.Sprintf(`<div class="card"><div class="card-label">Lifetime Freed</div><div class="card-val">%s</div></div>`, html.EscapeString(formatHistoryExportBytes(summary.TotalFreedBytes))))
	buf.WriteString(fmt.Sprintf(`<div class="card"><div class="card-label">Sessions</div><div class="card-val">%d</div></div>`, summary.TotalSessions))
	buf.WriteString(fmt.Sprintf(`<div class="card"><div class="card-label">Uninstalls &amp; Leftovers</div><div class="card-val">%d</div></div>`, summary.TotalUninstalls))
	buf.WriteString(fmt.Sprintf(`<div class="card"><div class="card-label">Items Removed</div><div class="card-val">%d</div></div>`, summary.TotalRemovedCount))
	buf.WriteString(`</div>`)

	for _, entry := range summary.Entries {
		buf.WriteString(`<div class="entry"><div class="entry-head"><div>`)
		buf.WriteString(fmt.Sprintf(`<span class="badge">%s</span>`, html.EscapeString(entry.Operation)))
		if entry.Subject != "" {
			buf.WriteString(fmt.Sprintf(`<span class="subj">%s</span>`, html.EscapeString(entry.Subject)))
		}
		if entry.Version != "" {
			buf.WriteString(fmt.Sprintf(` <span class="sub">v%s</span>`, html.EscapeString(entry.Version)))
		}
		if entry.Publisher != "" {
			buf.WriteString(fmt.Sprintf(` <span class="sub">· %s</span>`, html.EscapeString(entry.Publisher)))
		}
		buf.WriteString(`</div><div class="freed">`)
		buf.WriteString(html.EscapeString(formatHistoryExportBytes(entry.FreedBytes)))
		buf.WriteString(`</div></div>`)
		buf.WriteString(fmt.Sprintf(`<div class="sub">%s · %d removed`, html.EscapeString(time.Unix(entry.Timestamp, 0).Format("2006-01-02 15:04:05")), entry.RemovedCount))
		if entry.BackupPath != "" {
			buf.WriteString(fmt.Sprintf(` · .reg: %s`, html.EscapeString(filepath.Base(entry.BackupPath))))
		}
		buf.WriteString(`</div>`)
		if len(entry.Items) > 0 {
			buf.WriteString(fmt.Sprintf(`<details><summary>Audit items (%d)</summary><ul>`, len(entry.Items)))
			for _, it := range entry.Items {
				buf.WriteString(`<li>`)
				buf.WriteString(fmt.Sprintf(`<span class="kind">[%s]</span>`, html.EscapeString(it.Kind)))
				buf.WriteString(html.EscapeString(it.Path))
				if it.Label != "" && !strings.EqualFold(it.Label, it.Path) {
					buf.WriteString(fmt.Sprintf(` (%s)`, html.EscapeString(it.Label)))
				}
				if it.Account != "" {
					buf.WriteString(fmt.Sprintf(`<span class="acct">@%s</span>`, html.EscapeString(it.Account)))
				}
				if it.SizeBytes > 0 {
					buf.WriteString(fmt.Sprintf(` · %s`, html.EscapeString(formatHistoryExportBytes(it.SizeBytes))))
				}
				buf.WriteString(`</li>`)
			}
			if entry.TruncatedItems > 0 {
				buf.WriteString(fmt.Sprintf(`<li>+%d additional items omitted</li>`, entry.TruncatedItems))
			}
			buf.WriteString(`</ul></details>`)
		}
		buf.WriteString(`</div>`)
	}
	buf.WriteString(`</main></body></html>`)
	return buf.Bytes()
}

func (a *App) resolveSafeBackupPath(fileName string) (string, error) {
	trimmed := strings.TrimSpace(fileName)
	if trimmed == "" || strings.ContainsAny(trimmed, `/\`) || trimmed != filepath.Base(trimmed) {
		return "", errors.New("invalid backup filename")
	}
	if !strings.EqualFold(filepath.Ext(trimmed), ".reg") {
		return "", errors.New("only .reg backup files are supported")
	}
	dir := filepath.Clean(a.backupDir())
	target := filepath.Clean(filepath.Join(dir, trimmed))
	if filepath.Dir(target) != dir {
		return "", errors.New("backup path escapes backups directory")
	}
	return target, nil
}

func formatBackupLabel(fileName string) string {
	base := strings.TrimSuffix(fileName, filepath.Ext(fileName))
	base = backupTimestampSuffixRe.ReplaceAllString(base, "")
	base = strings.ReplaceAll(base, "_", " ")
	base = strings.TrimSpace(base)
	if base == "" {
		return fileName
	}
	return base
}

// ListRegistryBackups returns saved .reg backup snapshots sorted newest first.
func (a *App) ListRegistryBackups() ([]system.RegistryBackupItem, error) {
	dir := a.backupDir()
	dirEntries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return []system.RegistryBackupItem{}, nil
		}
		return nil, err
	}

	now := time.Now()
	items := make([]system.RegistryBackupItem, 0, len(dirEntries))
	for _, de := range dirEntries {
		if de.IsDir() || !strings.EqualFold(filepath.Ext(de.Name()), ".reg") {
			continue
		}
		info, infoErr := de.Info()
		if infoErr != nil || !info.Mode().IsRegular() {
			continue
		}
		ageDays := int(now.Sub(info.ModTime()).Hours() / 24)
		if ageDays < 0 {
			ageDays = 0
		}
		items = append(items, system.RegistryBackupItem{
			FileName:     de.Name(),
			Path:         filepath.Join(dir, de.Name()),
			Label:        formatBackupLabel(de.Name()),
			SizeBytes:    info.Size(),
			ModifiedUnix: info.ModTime().Unix(),
			AgeDays:      ageDays,
		})
	}

	sort.Slice(items, func(i, j int) bool {
		if items[i].ModifiedUnix == items[j].ModifiedUnix {
			return items[i].FileName > items[j].FileName
		}
		return items[i].ModifiedUnix > items[j].ModifiedUnix
	})
	return items, nil
}

// RestoreRegistryBackup opens a .reg backup snapshot with Registry Editor for confirmation.
func (a *App) RestoreRegistryBackup(fileName string) error {
	target, err := a.resolveSafeBackupPath(fileName)
	if err != nil {
		return err
	}
	info, err := os.Lstat(target)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return errors.New("backup file must be a regular file")
	}
	return exec.Command(system.SystemRegeditPath(), target).Start()
}

// DeleteRegistryBackup deletes a single .reg backup snapshot from Saken's backups directory.
func (a *App) DeleteRegistryBackup(fileName string) error {
	target, err := a.resolveSafeBackupPath(fileName)
	if err != nil {
		return err
	}
	return os.Remove(target)
}

// PurgeOldRegistryBackups deletes .reg snapshots older than maxAgeDays (defaults to 30).
func (a *App) PurgeOldRegistryBackups(maxAgeDays int) (int, error) {
	if maxAgeDays <= 0 {
		maxAgeDays = 30
	}
	dir := a.backupDir()
	dirEntries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return 0, nil
		}
		return 0, err
	}

	cutoff := time.Now().Add(-time.Duration(maxAgeDays) * 24 * time.Hour)
	removed := 0
	for _, de := range dirEntries {
		if de.IsDir() || !strings.EqualFold(filepath.Ext(de.Name()), ".reg") {
			continue
		}
		info, infoErr := de.Info()
		if infoErr != nil || !info.Mode().IsRegular() {
			continue
		}
		if info.ModTime().Before(cutoff) {
			target, pathErr := a.resolveSafeBackupPath(de.Name())
			if pathErr != nil {
				continue
			}
			if os.Remove(target) == nil {
				removed++
			}
		}
	}
	return removed, nil
}

// RunSmartSweep runs a unified safe sweep across System Junk, Browser Caches, and Dev/Gaming Caches.
func (a *App) RunSmartSweep(req system.SmartSweepRequest) (system.CleanResult, error) {
	opCtx, finish, err := a.beginOp("smartSweep", "smartSweep", true)
	if err != nil {
		return system.CleanResult{}, err
	}
	defer finish()

	grandTotal := len(req.JunkCategoryIDs) + len(req.BrowserTargets) + len(req.DevCacheIDs)
	if grandTotal == 0 {
		return system.CleanResult{}, nil
	}

	closedExes := make(map[string]struct{}, len(req.CloseBrowserExes))
	for _, rawExe := range req.CloseBrowserExes {
		exe := strings.ToLower(strings.TrimSpace(rawExe))
		if exe == "" {
			continue
		}
		if _, seen := closedExes[exe]; seen {
			continue
		}
		closedExes[exe] = struct{}{}
		_ = a.provider.CloseBrowserProcess(opCtx, exe)
	}

	var combined system.CleanResult
	doneOffset := 0
	var accFreed int64
	var accRemoved int
	var accSkipped int
	var accFailed int

	forwardProgress := func(ev system.JunkProgressEvent) {
		ev.Operation = "smartSweep"
		ev.Total = grandTotal
		ev.CompletedCount = doneOffset + ev.CompletedCount
		ev.FreedBytes = accFreed + ev.FreedBytes
		ev.RemovedCount = accRemoved + ev.RemovedCount
		ev.SkippedCount = accSkipped + ev.SkippedCount
		ev.FailedCount = accFailed + ev.FailedCount
		a.emitCleanupProgress(ev)
	}

	mergeResult := func(part system.CleanResult, stepCount int) {
		accFreed += part.FreedBytes
		accRemoved += part.RemovedCount
		accSkipped += part.SkippedCount
		accFailed += part.FailedCount
		doneOffset += stepCount

		combined.FreedBytes += part.FreedBytes
		combined.RemovedCount += part.RemovedCount
		combined.SkippedCount += part.SkippedCount
		combined.FailedCount += part.FailedCount
		combined.Errors = append(combined.Errors, part.Errors...)
		if part.Cancelled {
			combined.Cancelled = true
		}
	}

	if len(req.JunkCategoryIDs) > 0 && opCtx.Err() == nil {
		res, stepErr := a.provider.CleanJunkWithProgress(opCtx, req.JunkCategoryIDs, forwardProgress)
		if stepErr != nil {
			combined.Errors = append(combined.Errors, stepErr.Error())
		}
		mergeResult(res, len(req.JunkCategoryIDs))
	}

	if len(req.BrowserTargets) > 0 && !combined.Cancelled && opCtx.Err() == nil {
		res, stepErr := a.provider.CleanBrowserCategoriesWithProgress(opCtx, req.BrowserTargets, forwardProgress)
		if stepErr != nil {
			combined.Errors = append(combined.Errors, stepErr.Error())
		}
		mergeResult(res, len(req.BrowserTargets))
	}

	if len(req.DevCacheIDs) > 0 && !combined.Cancelled && opCtx.Err() == nil {
		res, stepErr := a.provider.CleanDevGamingCachesWithProgress(opCtx, req.DevCacheIDs, forwardProgress)
		if stepErr != nil {
			combined.Errors = append(combined.Errors, stepErr.Error())
		}
		mergeResult(res, len(req.DevCacheIDs))
	}

	if opCtx.Err() != nil {
		combined.Cancelled = true
	}

	a.recordCleanupHistory("smartSweep", "", combined)
	return combined, nil
}
