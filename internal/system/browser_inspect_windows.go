//go:build windows

package system

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"syscall"

	_ "modernc.org/sqlite"
)

const (
	errSharingViolation = syscall.Errno(32)
	errLockViolation    = syscall.Errno(33)
	maxInspectDomains   = 300
	maxInspectFields    = 200
	excludeAllSentinel  = "__saken_exclude_all__"
)

func findBrowserByCategoryID(browsers []browserDef, categoryID string) (browserDef, string, bool) {
	if !strings.HasPrefix(categoryID, "browser_") {
		return browserDef{}, "", false
	}
	trimmed := strings.TrimPrefix(categoryID, "browser_")
	for _, kind := range []string{"cache", "history", "cookies", "forms", "orphaned"} {
		suffix := "_" + kind
		if strings.HasSuffix(trimmed, suffix) {
			browserID := strings.TrimSuffix(trimmed, suffix)
			for _, b := range browsers {
				if b.id == browserID {
					return b, kind, true
				}
			}
		}
	}
	return browserDef{}, "", false
}

func isFileLockedErr(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, errSharingViolation) || errors.Is(err, errLockViolation) {
		return true
	}
	lower := strings.ToLower(err.Error())
	return strings.Contains(lower, "being used by another process") ||
		strings.Contains(lower, "database is locked") ||
		strings.Contains(lower, "sqlite_busy")
}

func copyFileBestEffort(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	defer out.Close()

	_, err = io.Copy(out, in)
	return err
}

func openSQLiteForInspection(ctx context.Context, srcPath string, browserRunning bool) (*sql.DB, func(), bool, error) {
	if !browserRunning &&
		!fileExists(srcPath+"-wal") &&
		!fileExists(srcPath+"-shm") &&
		!fileExists(srcPath+"-journal") {
		if absPath, err := filepath.Abs(srcPath); err == nil {
			slash := filepath.ToSlash(absPath)
			if len(slash) >= 2 && slash[1] == ':' {
				slash = "/" + slash
			}
			uri := (&url.URL{
				Scheme:   "file",
				Path:     slash,
				RawQuery: "mode=ro&immutable=1",
			}).String()
			if db, err := sql.Open("sqlite", uri); err == nil {
				db.SetMaxOpenConns(1)
				var tableCount int
				if probeErr := db.QueryRowContext(ctx, "SELECT count(*) FROM sqlite_master").Scan(&tableCount); probeErr == nil {
					return db, func() { _ = db.Close() }, false, nil
				}
				_ = db.Close()
			}
		}
	}
	return openSQLiteCopyReadOnly(ctx, srcPath)
}

var activeSQLiteTempDirs sync.Map

func normalizeTempSnapshotKey(dirPath string) string {
	return strings.ToLower(filepath.Clean(strings.TrimSpace(dirPath)))
}

func openSQLiteCopyReadOnly(ctx context.Context, srcPath string) (*sql.DB, func(), bool, error) {
	tmpDir, err := os.MkdirTemp("", "saken-sql-*")
	if err != nil {
		return nil, func() {}, false, err
	}
	snapKey := normalizeTempSnapshotKey(tmpDir)
	activeSQLiteTempDirs.Store(snapKey, struct{}{})
	cleanup := func() {
		activeSQLiteTempDirs.Delete(snapKey)
		_ = removePathNoFollowReparse(tmpDir)
	}

	base := filepath.Base(srcPath)
	dstPath := filepath.Join(tmpDir, base)
	if err := copyFileBestEffort(srcPath, dstPath); err != nil {
		cleanup()
		return nil, func() {}, isFileLockedErr(err), err
	}

	// Copy WAL/journal siblings so recent uncommitted transactions are readable in the snapshot.
	for _, suffix := range []string{"-wal", "-shm", "-journal"} {
		if fileExists(srcPath + suffix) {
			_ = copyFileBestEffort(srcPath+suffix, dstPath+suffix)
		}
	}

	db, err := sql.Open("sqlite", dstPath)
	if err != nil {
		cleanup()
		return nil, func() {}, isFileLockedErr(err), err
	}
	_, _ = db.ExecContext(ctx, "PRAGMA query_only = ON;")
	_, _ = db.ExecContext(ctx, "PRAGMA busy_timeout = 3000;")
	return db, func() {
		_ = db.Close()
		cleanup()
	}, false, nil
}

// CleanupStaleSQLiteTempDirs removes orphaned temporary SQLite snapshot directories left by prior crashes.
func CleanupStaleSQLiteTempDirs() {
	tmpRoot := strings.TrimSpace(os.TempDir())
	if tmpRoot == "" {
		return
	}
	entries, err := os.ReadDir(tmpRoot)
	if err != nil {
		return
	}
	for _, entry := range entries {
		if !entry.IsDir() || isReparseOrSymlinkMode(entry.Type()) {
			continue
		}
		if !strings.HasPrefix(entry.Name(), "saken-sql-") {
			continue
		}
		dirPath := filepath.Join(tmpRoot, entry.Name())
		if _, active := activeSQLiteTempDirs.Load(normalizeTempSnapshotKey(dirPath)); active {
			continue
		}
		info, lstatErr := os.Lstat(toExtendedWinPath(dirPath))
		if lstatErr != nil || !info.IsDir() || isReparseOrSymlinkMode(info.Mode()) || isPathReparsePoint(dirPath) {
			continue
		}
		_ = removePathNoFollowReparse(dirPath)
	}
}

func openSQLiteReadWrite(ctx context.Context, srcPath string) (*sql.DB, error) {
	db, err := sql.Open("sqlite", srcPath)
	if err != nil {
		return nil, err
	}
	// Keep a single connection so transaction locks and busy_timeout stay consistent.
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	if _, err := db.ExecContext(ctx, "PRAGMA busy_timeout = 3000;"); err != nil {
		_ = db.Close()
		return nil, err
	}
	return db, nil
}

type sqliteQuerier interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func sqliteTableExists(ctx context.Context, q sqliteQuerier, tableName string) bool {
	var dummy int
	err := q.QueryRowContext(
		ctx,
		"SELECT 1 FROM sqlite_master WHERE type='table' AND name=? LIMIT 1",
		tableName,
	).Scan(&dummy)
	return err == nil && dummy == 1
}

func isBrowserExtensionStorageDir(name string) bool {
	lower := strings.ToLower(strings.TrimSpace(name))
	return strings.HasPrefix(lower, "moz-extension+++") ||
		strings.HasPrefix(lower, "chrome-extension_") ||
		strings.HasPrefix(lower, "extension_")
}

func isDomainProtected(domain string, protected map[string]struct{}) bool {
	if len(protected) == 0 {
		return false
	}
	norm := normalizeDomain(domain)
	if norm == "" {
		return false
	}
	for cur := norm; cur != ""; {
		if _, ok := protected[cur]; ok {
			return true
		}
		dot := strings.IndexByte(cur, '.')
		if dot < 0 {
			break
		}
		cur = cur[dot+1:]
	}
	return false
}

func hasExcludeAllSentinel(ids []string) bool {
	for _, id := range ids {
		if strings.TrimSpace(id) == excludeAllSentinel {
			return true
		}
	}
	return false
}

func cleanSQLiteFileList(
	files []string,
	excludedPaths map[string]struct{},
	cleanSettings AppSettings,
	result *CleanResult,
) {
	type dbGroup struct {
		primary  string
		sidecars []string
	}
	groups := make(map[string]*dbGroup)
	order := make([]string, 0, len(files))

	for _, f := range files {
		if isDBFileOrSidecarExcluded(f, excludedPaths) || isJunkPathExcluded(f, cleanSettings.JunkExcludedFolders) {
			continue
		}
		base := f
		isSidecar := false
		lower := strings.ToLower(f)
		for _, suffix := range []string{"-wal", "-shm", "-journal"} {
			if strings.HasSuffix(lower, suffix) {
				base = f[:len(f)-len(suffix)]
				isSidecar = true
				break
			}
		}
		key := normalizeWinPath(base)
		grp, ok := groups[key]
		if !ok {
			grp = &dbGroup{}
			groups[key] = grp
			order = append(order, key)
		}
		if isSidecar {
			grp.sidecars = append(grp.sidecars, f)
		} else {
			grp.primary = f
		}
	}

	for _, key := range order {
		grp := groups[key]
		primaryCleared := true
		if grp.primary != "" {
			if _, statErr := os.Lstat(grp.primary); statErr == nil {
				r, s, fail, fb := cleanSingleFileWithProgress(grp.primary, cleanSettings)
				result.RemovedCount += r
				result.SkippedCount += s
				result.FailedCount += fail
				result.FreedBytes += fb
				if s > 0 || fail > 0 {
					primaryCleared = false
				}
			}
		}
		if !primaryCleared {
			continue
		}
		for _, sc := range grp.sidecars {
			r, s, fail, fb := cleanSingleFileWithProgress(sc, cleanSettings)
			result.RemovedCount += r
			result.SkippedCount += s
			result.FailedCount += fail
			result.FreedBytes += fb
		}
	}
}

func populateTempKeepSet(ctx context.Context, tx *sql.Tx, keep map[string]struct{}) error {
	if _, err := tx.ExecContext(ctx, "CREATE TEMP TABLE IF NOT EXISTS saken_keep (val TEXT PRIMARY KEY)"); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM saken_keep"); err != nil {
		return err
	}
	stmt, err := tx.PrepareContext(ctx, "INSERT OR IGNORE INTO saken_keep(val) VALUES (?)")
	if err != nil {
		return err
	}
	defer stmt.Close()
	for k := range keep {
		if _, err := stmt.ExecContext(ctx, k); err != nil {
			return err
		}
	}
	return nil
}

func normalizeDomain(host string) string {
	cleaned := strings.TrimSpace(strings.ToLower(host))
	cleaned = strings.TrimPrefix(cleaned, ".")
	cleaned = strings.TrimPrefix(cleaned, "www.")
	return cleaned
}

func normalizeDomainFromURL(rawURL string) string {
	parsed, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return ""
	}
	host := strings.ToLower(parsed.Hostname())
	host = strings.TrimPrefix(host, "www.")
	return host
}

func inspectBrowserCategory(ctx context.Context, categoryID string, settings AppSettings) (BrowserCategoryInspection, error) {
	return inspectBrowserCategoryFromDefs(ctx, hostBrowserCatalog(), runningProcessNames(), categoryID, settings)
}

func inspectBrowserCategoryFromDefs(
	ctx context.Context,
	browsers []browserDef,
	running map[string]bool,
	categoryID string,
	settings AppSettings,
) (BrowserCategoryInspection, error) {
	b, kind, ok := findBrowserByCategoryID(browsers, categoryID)
	if !ok {
		return BrowserCategoryInspection{}, fmt.Errorf("unknown browser category: %s", categoryID)
	}

	art, userDir, cacheRoot, userExists, cacheExists := collectBrowserArtifactsForDef(b)
	inspection := BrowserCategoryInspection{
		CategoryID:  categoryID,
		BrowserName: b.name,
		BrowserExe:  b.exeName,
		BrowserIcon: resolveBrowserIconURI(b),
		Running:     b.exeName != "" && running[strings.ToLower(b.exeName)],
		Kind:        kind,
		Entries:     make([]BrowserInspectEntry, 0),
	}

	scanSettings := settings
	scanSettings.JunkIgnoreRecent24h = false
	scanSettings.JunkIgnoreRecentHours = 0

	switch kind {
	case "cache":
		inspectCacheDirectories(ctx, &inspection, art.cacheDirs, cacheRoot, scanSettings)
	case "orphaned":
		var orphanDirs []string
		if userExists && !isProtectedPath(userDir) {
			orphanDirs = append(orphanDirs, userDir)
		}
		if cacheExists && !strings.EqualFold(cacheRoot, userDir) && !isProtectedPath(cacheRoot) {
			orphanDirs = append(orphanDirs, cacheRoot)
		}
		inspectCacheDirectories(ctx, &inspection, orphanDirs, "", scanSettings)
	case "cookies":
		inspectBrowserCookies(ctx, b, art, &inspection)
	case "history":
		inspectBrowserHistory(ctx, b, art, &inspection)
	case "forms":
		inspectBrowserForms(ctx, b, art, &inspection)
	}

	return inspection, nil
}

func formatCacheEntryLabel(dir, baseRoot string) string {
	if baseRoot != "" {
		if rel, err := filepath.Rel(baseRoot, dir); err == nil && rel != "." && !strings.HasPrefix(rel, "..") {
			parts := strings.Split(filepath.ToSlash(rel), "/")
			if len(parts) >= 3 && strings.EqualFold(parts[1], "Service Worker") {
				return parts[0] + " / Service Worker"
			}
			if len(parts) >= 2 {
				return strings.Join(parts, " / ")
			}
			if len(parts) == 1 && parts[0] != "" {
				return parts[0]
			}
		}
	}

	label := filepath.Base(dir)
	parent := filepath.Base(filepath.Dir(dir))
	if parent != "" && parent != "." && parent != string(filepath.Separator) {
		return parent + " / " + label
	}
	return label
}

func inspectCacheDirectories(
	ctx context.Context,
	inspection *BrowserCategoryInspection,
	dirs []string,
	baseRoot string,
	settings AppSettings,
) {
	for _, dir := range dirs {
		bytes, files := computeDirStats(ctx, dir, settings)
		label := formatCacheEntryLabel(dir, baseRoot)
		inspection.Entries = append(inspection.Entries, BrowserInspectEntry{
			ID:        dir,
			Label:     label,
			Sublabel:  dir,
			Path:      dir,
			SizeBytes: bytes,
			ItemCount: files,
		})
		inspection.TotalBytes += bytes
		inspection.TotalCount += files
	}

	sort.Slice(inspection.Entries, func(i, j int) bool {
		if inspection.Entries[i].SizeBytes != inspection.Entries[j].SizeBytes {
			return inspection.Entries[i].SizeBytes > inspection.Entries[j].SizeBytes
		}
		return strings.ToLower(inspection.Entries[i].Label) < strings.ToLower(inspection.Entries[j].Label)
	})
}

func fallbackPhysicalDBEntries(dbs []string, baseRoot string) []BrowserInspectEntry {
	entries := make([]BrowserInspectEntry, 0, len(dbs))
	for _, dbPath := range dbs {
		info, err := os.Stat(dbPath)
		if err != nil || info.IsDir() {
			continue
		}
		entries = append(entries, BrowserInspectEntry{
			ID:        dbPath,
			Label:     formatCacheEntryLabel(dbPath, baseRoot),
			Sublabel:  dbPath,
			Path:      dbPath,
			SizeBytes: info.Size(),
			ItemCount: 1,
		})
	}
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].SizeBytes != entries[j].SizeBytes {
			return entries[i].SizeBytes > entries[j].SizeBytes
		}
		return strings.ToLower(entries[i].Label) < strings.ToLower(entries[j].Label)
	})
	return entries
}

func primaryCookieDBs(b browserDef, art browserArtifacts) []string {
	var out []string
	for _, f := range art.cookieFiles {
		lower := strings.ToLower(filepath.Base(f))
		if b.engine == engineChromium && lower == "cookies" {
			out = append(out, f)
		} else if b.engine == engineGecko && lower == "cookies.sqlite" {
			out = append(out, f)
		}
	}
	return out
}

func primaryHistoryDBs(b browserDef, art browserArtifacts) []string {
	var out []string
	for _, f := range art.historyFiles {
		lower := strings.ToLower(filepath.Base(f))
		if b.engine == engineChromium && lower == "history" {
			out = append(out, f)
		} else if b.engine == engineGecko && lower == "places.sqlite" {
			out = append(out, f)
		}
	}
	return out
}

func primaryFormDBs(b browserDef, art browserArtifacts) []string {
	var out []string
	for _, f := range art.formFiles {
		lower := strings.ToLower(filepath.Base(f))
		if b.engine == engineChromium && lower == "web data" {
			out = append(out, f)
		} else if b.engine == engineGecko && lower == "formhistory.sqlite" {
			out = append(out, f)
		}
	}
	return out
}

func inspectBrowserCookies(ctx context.Context, b browserDef, art browserArtifacts, inspection *BrowserCategoryInspection) {
	domainCounts := make(map[string]int)
	var totalBytes int64
	dbs := primaryCookieDBs(b, art)

	for _, dbPath := range dbs {
		if info, err := os.Stat(dbPath); err == nil {
			totalBytes += info.Size()
		}
		db, cleanup, locked, err := openSQLiteForInspection(ctx, dbPath, inspection.Running)
		if err != nil {
			if locked {
				inspection.Locked = true
				inspection.LockMessage = fmt.Sprintf("%s is running and locking its cookie database. Close it to inspect individual domains.", b.name)
			}
			continue
		}

		table := "cookies"
		query := "SELECT host_key, COUNT(*) FROM cookies GROUP BY host_key"
		if b.engine == engineGecko {
			table = "moz_cookies"
			query = "SELECT host, COUNT(*) FROM moz_cookies GROUP BY host"
		}

		if sqliteTableExists(ctx, db, table) {
			rows, qErr := db.QueryContext(ctx, query)
			if qErr == nil {
				for rows.Next() {
					var host string
					var cnt int
					if scanErr := rows.Scan(&host, &cnt); scanErr == nil {
						norm := normalizeDomain(host)
						if norm != "" {
							domainCounts[norm] += cnt
						}
					}
				}
				_ = rows.Close()
			} else if isFileLockedErr(qErr) {
				inspection.Locked = true
				inspection.LockMessage = fmt.Sprintf("%s is running and locking its cookie database.", b.name)
			}
		}
		cleanup()
	}

	entries := make([]BrowserInspectEntry, 0, len(domainCounts))
	totalCookies := 0
	for domain, count := range domainCounts {
		totalCookies += count
		noun := "cookies"
		if count == 1 {
			noun = "cookie"
		}
		entries = append(entries, BrowserInspectEntry{
			ID:        domain,
			Label:     domain,
			Sublabel:  fmt.Sprintf("%d %s", count, noun),
			ItemCount: count,
		})
	}

	sort.Slice(entries, func(i, j int) bool {
		if entries[i].ItemCount != entries[j].ItemCount {
			return entries[i].ItemCount > entries[j].ItemCount
		}
		return entries[i].Label < entries[j].Label
	})
	inspection.TotalUnique = len(entries)
	if len(entries) > maxInspectDomains {
		inspection.Truncated = true
		entries = entries[:maxInspectDomains]
	}
	if len(entries) == 0 && !inspection.Locked && len(dbs) > 0 {
		entries = fallbackPhysicalDBEntries(dbs, b.userDataDir)
		totalCookies = len(entries)
	}

	inspection.TotalBytes = totalBytes
	inspection.TotalCount = totalCookies
	inspection.Entries = entries
}

type historyAgg struct {
	urls   int
	visits int
}

func inspectBrowserHistory(ctx context.Context, b browserDef, art browserArtifacts, inspection *BrowserCategoryInspection) {
	domainStats := make(map[string]*historyAgg)
	var totalBytes int64
	dbs := primaryHistoryDBs(b, art)

	for _, dbPath := range dbs {
		if info, err := os.Stat(dbPath); err == nil {
			totalBytes += info.Size()
		}
		db, cleanup, locked, err := openSQLiteForInspection(ctx, dbPath, inspection.Running)
		if err != nil {
			if locked {
				inspection.Locked = true
				inspection.LockMessage = fmt.Sprintf("%s is running and locking its history database. Close it to inspect visited domains.", b.name)
			}
			continue
		}

		var rows *sql.Rows
		var qErr error
		if b.engine == engineChromium && sqliteTableExists(ctx, db, "urls") {
			rows, qErr = db.QueryContext(ctx, "SELECT url, COALESCE(visit_count, 1) FROM urls WHERE url IS NOT NULL AND url != ''")
		} else if b.engine == engineGecko && sqliteTableExists(ctx, db, "moz_historyvisits") && sqliteTableExists(ctx, db, "moz_places") {
			rows, qErr = db.QueryContext(ctx, "SELECT p.url, COUNT(v.id) FROM moz_historyvisits v JOIN moz_places p ON p.id = v.place_id WHERE p.url IS NOT NULL AND p.url != '' GROUP BY p.id")
		}

		if qErr != nil && isFileLockedErr(qErr) {
			inspection.Locked = true
			inspection.LockMessage = fmt.Sprintf("%s is running and locking its history database.", b.name)
		}
		if rows != nil {
			for rows.Next() {
				var rawURL string
				var visits int
				if scanErr := rows.Scan(&rawURL, &visits); scanErr == nil {
					domain := normalizeDomainFromURL(rawURL)
					if domain == "" {
						continue
					}
					if visits < 1 {
						visits = 1
					}
					agg := domainStats[domain]
					if agg == nil {
						agg = &historyAgg{}
						domainStats[domain] = agg
					}
					agg.urls++
					agg.visits += visits
				}
			}
			_ = rows.Close()
		}
		cleanup()
	}

	entries := make([]BrowserInspectEntry, 0, len(domainStats))
	totalVisits := 0
	for domain, agg := range domainStats {
		totalVisits += agg.visits
		entries = append(entries, BrowserInspectEntry{
			ID:        domain,
			Label:     domain,
			Sublabel:  fmt.Sprintf("%d URLs · %d visits", agg.urls, agg.visits),
			ItemCount: agg.visits,
		})
	}

	sort.Slice(entries, func(i, j int) bool {
		if entries[i].ItemCount != entries[j].ItemCount {
			return entries[i].ItemCount > entries[j].ItemCount
		}
		return entries[i].Label < entries[j].Label
	})
	inspection.TotalUnique = len(entries)
	if len(entries) > maxInspectDomains {
		inspection.Truncated = true
		entries = entries[:maxInspectDomains]
	}
	if len(entries) == 0 && !inspection.Locked && len(dbs) > 0 {
		entries = fallbackPhysicalDBEntries(dbs, b.userDataDir)
		totalVisits = len(entries)
	}

	inspection.TotalBytes = totalBytes
	inspection.TotalCount = totalVisits
	inspection.Entries = entries
}

func inspectBrowserForms(ctx context.Context, b browserDef, art browserArtifacts, inspection *BrowserCategoryInspection) {
	fieldCounts := make(map[string]int)
	var totalBytes int64
	dbs := primaryFormDBs(b, art)

	for _, dbPath := range dbs {
		if info, err := os.Stat(dbPath); err == nil {
			totalBytes += info.Size()
		}
		db, cleanup, locked, err := openSQLiteForInspection(ctx, dbPath, inspection.Running)
		if err != nil {
			if locked {
				inspection.Locked = true
				inspection.LockMessage = fmt.Sprintf("%s is running and locking its form database. Close it to inspect autofill fields.", b.name)
			}
			continue
		}

		var rows *sql.Rows
		var qErr error
		if b.engine == engineChromium && sqliteTableExists(ctx, db, "autofill") {
			rows, qErr = db.QueryContext(ctx, "SELECT name, COUNT(*) FROM autofill GROUP BY name")
		} else if b.engine == engineGecko && sqliteTableExists(ctx, db, "moz_formhistory") {
			rows, qErr = db.QueryContext(ctx, "SELECT fieldname, COUNT(*) FROM moz_formhistory GROUP BY fieldname")
		}

		if qErr != nil && isFileLockedErr(qErr) {
			inspection.Locked = true
			inspection.LockMessage = fmt.Sprintf("%s is running and locking its form database.", b.name)
		}
		if rows != nil {
			for rows.Next() {
				var name string
				var cnt int
				if scanErr := rows.Scan(&name, &cnt); scanErr == nil {
					norm := strings.ToLower(strings.TrimSpace(name))
					if norm != "" {
						fieldCounts[norm] += cnt
					}
				}
			}
			_ = rows.Close()
		}
		cleanup()
	}

	entries := make([]BrowserInspectEntry, 0, len(fieldCounts))
	totalFields := 0
	for field, count := range fieldCounts {
		totalFields += count
		entries = append(entries, BrowserInspectEntry{
			ID:        field,
			Label:     field,
			Sublabel:  fmt.Sprintf("%d saved entries", count),
			ItemCount: count,
		})
	}

	sort.Slice(entries, func(i, j int) bool {
		if entries[i].ItemCount != entries[j].ItemCount {
			return entries[i].ItemCount > entries[j].ItemCount
		}
		return entries[i].Label < entries[j].Label
	})
	inspection.TotalUnique = len(entries)
	if len(entries) > maxInspectFields {
		inspection.Truncated = true
		entries = entries[:maxInspectFields]
	}
	if len(entries) == 0 && !inspection.Locked && len(dbs) > 0 {
		entries = fallbackPhysicalDBEntries(dbs, b.userDataDir)
		totalFields = len(entries)
	}

	inspection.TotalBytes = totalBytes
	inspection.TotalCount = totalFields
	inspection.Entries = entries
}

func cleanBrowserCategories(ctx context.Context, targets []BrowserCleanTarget, settings AppSettings) (CleanResult, error) {
	return cleanBrowserCategoriesFromDefsWithProgress(ctx, hostBrowserCatalog(), runningProcessNames(), targets, settings, nil)
}

func cleanBrowserCategoriesWithProgress(ctx context.Context, targets []BrowserCleanTarget, settings AppSettings, onProgress func(JunkProgressEvent)) (CleanResult, error) {
	return cleanBrowserCategoriesFromDefsWithProgress(ctx, hostBrowserCatalog(), runningProcessNames(), targets, settings, onProgress)
}

func cleanBrowserCategoriesFromDefs(
	ctx context.Context,
	browsers []browserDef,
	targets []BrowserCleanTarget,
	settings AppSettings,
) (CleanResult, error) {
	return cleanBrowserCategoriesFromDefsWithProgress(ctx, browsers, nil, targets, settings, nil)
}

func cleanBrowserCategoriesFromDefsWithProgress(
	ctx context.Context,
	browsers []browserDef,
	running map[string]bool,
	targets []BrowserCleanTarget,
	settings AppSettings,
	onProgress func(JunkProgressEvent),
) (CleanResult, error) {
	result := CleanResult{
		Errors: make([]string, 0),
	}
	if len(targets) == 0 {
		return result, nil
	}

	type queuedBrowserTarget struct {
		target       BrowserCleanTarget
		browser      browserDef
		kind         string
		categoryName string
	}

	var queue []queuedBrowserTarget
	for _, target := range targets {
		b, kind, ok := findBrowserByCategoryID(browsers, target.CategoryID)
		if !ok {
			continue
		}
		queue = append(queue, queuedBrowserTarget{
			target:       target,
			browser:      b,
			kind:         kind,
			categoryName: fmt.Sprintf("%s · %s", b.name, browserCategoryDisplaySuffix(kind)),
		})
	}
	total := len(queue)
	if total == 0 {
		return result, nil
	}

	emit := func(ev JunkProgressEvent) {
		if onProgress != nil {
			ev.Operation = "browsers"
			onProgress(ev)
		}
	}

	cleanSettings := settings
	cleanSettings.JunkIgnoreRecent24h = false
	cleanSettings.JunkIgnoreRecentHours = 0

	for idx, item := range queue {
		if ctx.Err() != nil {
			result.Cancelled = true
			emit(JunkProgressEvent{
				Stage:          "cancelled",
				CategoryID:     item.target.CategoryID,
				CategoryName:   item.categoryName,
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
			CategoryID:     item.target.CategoryID,
			CategoryName:   item.categoryName,
			Index:          idx,
			Total:          total,
			CompletedCount: idx,
			RemovedCount:   result.RemovedCount,
			SkippedCount:   result.SkippedCount,
			FailedCount:    result.FailedCount,
			FreedBytes:     result.FreedBytes,
		})

		target := item.target
		b := item.browser
		kind := item.kind
		art, userDir, cacheRoot, userExists, cacheExists := collectBrowserArtifactsForDef(b)
		catRes := CleanResult{Errors: make([]string, 0)}
		browserRunning := b.exeName != "" && running[strings.ToLower(b.exeName)]

		if hasExcludeAllSentinel(target.ExcludedIDs) {
			// Skip category completely when all entries (including items beyond inspection cap) are excluded.
		} else if browserRunning && (kind == "cookies" || kind == "history" || kind == "forms" || kind == "orphaned") {
			catRes.SkippedCount++
			catRes.Errors = append(catRes.Errors, fmt.Sprintf("%s is running — close it before cleaning %s", b.name, browserCategoryDisplaySuffix(kind)))
		} else {
			switch kind {
			case "cache":
				excluded := normalizePathSet(target.ExcludedIDs)
				for _, dir := range art.cacheDirs {
					if ctx.Err() != nil {
						break
					}
					if isPathInSet(dir, excluded) || isJunkPathExcluded(dir, cleanSettings.JunkExcludedFolders) {
						continue
					}
					r, s, f, fb := cleanDirContentsWithProgress(ctx, dir, cleanSettings, func(curRemoved, curSkipped int, curFreed int64) {
						emit(JunkProgressEvent{
							Stage:              "cleaning",
							CategoryID:         target.CategoryID,
							CategoryName:       item.categoryName,
							Index:              idx,
							Total:              total,
							CompletedCount:     idx,
							RemovedCount:       result.RemovedCount + catRes.RemovedCount + curRemoved,
							SkippedCount:       result.SkippedCount + catRes.SkippedCount + curSkipped,
							FailedCount:        result.FailedCount + catRes.FailedCount,
							FreedBytes:         result.FreedBytes + catRes.FreedBytes + curFreed,
							CategoryRemoved:    catRes.RemovedCount + curRemoved,
							CategorySkipped:    catRes.SkippedCount + curSkipped,
							CategoryFreedBytes: catRes.FreedBytes + curFreed,
						})
					})
					catRes.RemovedCount += r
					catRes.SkippedCount += s
					catRes.FailedCount += f
					catRes.FreedBytes += fb
				}

			case "orphaned":
				excluded := normalizePathSet(target.ExcludedIDs)
				var orphanDirs []string
				if userExists && !isProtectedPath(userDir) {
					orphanDirs = append(orphanDirs, userDir)
				}
				if cacheExists && !strings.EqualFold(cacheRoot, userDir) && !isProtectedPath(cacheRoot) {
					orphanDirs = append(orphanDirs, cacheRoot)
				}
				for _, dir := range orphanDirs {
					if ctx.Err() != nil {
						break
					}
					if isPathInSet(dir, excluded) || isJunkPathExcluded(dir, cleanSettings.JunkExcludedFolders) {
						continue
					}
					r, s, f, fb := cleanDirContentsWithProgress(ctx, dir, cleanSettings, func(curRemoved, curSkipped int, curFreed int64) {
						emit(JunkProgressEvent{
							Stage:              "cleaning",
							CategoryID:         target.CategoryID,
							CategoryName:       item.categoryName,
							Index:              idx,
							Total:              total,
							CompletedCount:     idx,
							RemovedCount:       result.RemovedCount + catRes.RemovedCount + curRemoved,
							SkippedCount:       result.SkippedCount + catRes.SkippedCount + curSkipped,
							FailedCount:        result.FailedCount + catRes.FailedCount,
							FreedBytes:         result.FreedBytes + catRes.FreedBytes + curFreed,
							CategoryRemoved:    catRes.RemovedCount + curRemoved,
							CategorySkipped:    catRes.SkippedCount + curSkipped,
							CategoryFreedBytes: catRes.FreedBytes + curFreed,
						})
					})
					catRes.RemovedCount += r
					catRes.SkippedCount += s
					catRes.FailedCount += f
					catRes.FreedBytes += fb
				}

			case "cookies":
				excludedPaths, protected := splitExcludedPathsAndTokens(target.ExcludedIDs, normalizeDomain)
				cleanCookiesTarget(ctx, b, art, excludedPaths, protected, cleanSettings, &catRes)

			case "history":
				excludedPaths, protected := splitExcludedPathsAndTokens(target.ExcludedIDs, normalizeDomain)
				cleanHistoryTarget(ctx, b, art, excludedPaths, protected, cleanSettings, &catRes)

			case "forms":
				excludedPaths, protected := splitExcludedPathsAndTokens(target.ExcludedIDs, func(s string) string {
					return strings.ToLower(strings.TrimSpace(s))
				})
				cleanFormsTarget(ctx, b, art, excludedPaths, protected, cleanSettings, &catRes)
			}
		}

		result.RemovedCount += catRes.RemovedCount
		result.SkippedCount += catRes.SkippedCount
		result.FailedCount += catRes.FailedCount
		result.FreedBytes += catRes.FreedBytes
		result.Errors = append(result.Errors, catRes.Errors...)

		if ctx.Err() != nil {
			result.Cancelled = true
			emit(JunkProgressEvent{
				Stage:              "cancelled",
				CategoryID:         target.CategoryID,
				CategoryName:       item.categoryName,
				Index:              idx,
				Total:              total,
				CompletedCount:     idx,
				RemovedCount:       result.RemovedCount,
				SkippedCount:       result.SkippedCount,
				FailedCount:        result.FailedCount,
				FreedBytes:         result.FreedBytes,
				CategoryRemoved:    catRes.RemovedCount,
				CategorySkipped:    catRes.SkippedCount,
				CategoryFailed:     catRes.FailedCount,
				CategoryFreedBytes: catRes.FreedBytes,
			})
			break
		}

		var catErr string
		if len(catRes.Errors) > 0 {
			catErr = strings.Join(catRes.Errors, "; ")
		}
		emit(JunkProgressEvent{
			Stage:              "category_done",
			CategoryID:         target.CategoryID,
			CategoryName:       item.categoryName,
			Index:              idx,
			Total:              total,
			CompletedCount:     idx + 1,
			RemovedCount:       result.RemovedCount,
			SkippedCount:       result.SkippedCount,
			FailedCount:        result.FailedCount,
			FreedBytes:         result.FreedBytes,
			CategoryRemoved:    catRes.RemovedCount,
			CategorySkipped:    catRes.SkippedCount,
			CategoryFailed:     catRes.FailedCount,
			CategoryFreedBytes: catRes.FreedBytes,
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

func browserCategoryDisplaySuffix(kind string) string {
	switch kind {
	case "cache":
		return "Cache"
	case "history":
		return "History"
	case "cookies":
		return "Cookies & Sessions"
	case "forms":
		return "Autofill & Forms"
	case "orphaned":
		return "Orphaned Profile Data"
	default:
		return kind
	}
}

func splitExcludedPathsAndTokens(rawIDs []string, tokenNorm func(string) string) (map[string]struct{}, map[string]struct{}) {
	paths := make(map[string]struct{})
	tokens := make(map[string]struct{})
	for _, raw := range rawIDs {
		if strings.ContainsAny(raw, `\/`) {
			if normPath := normalizeWinPath(raw); normPath != "" {
				paths[normPath] = struct{}{}
			}
			continue
		}
		if normToken := tokenNorm(raw); normToken != "" {
			tokens[normToken] = struct{}{}
		}
	}
	return paths, tokens
}

func isDBFileOrSidecarExcluded(filePath string, excludedPaths map[string]struct{}) bool {
	if len(excludedPaths) == 0 {
		return false
	}
	if isPathInSet(filePath, excludedPaths) {
		return true
	}
	for _, suffix := range []string{"-wal", "-shm", "-journal"} {
		if strings.HasSuffix(strings.ToLower(filePath), suffix) {
			base := filePath[:len(filePath)-len(suffix)]
			if isPathInSet(base, excludedPaths) {
				return true
			}
		}
	}
	return false
}

func normalizePathSet(paths []string) map[string]struct{} {
	set := make(map[string]struct{}, len(paths))
	for _, p := range paths {
		norm := normalizeWinPath(p)
		if norm != "" {
			set[norm] = struct{}{}
		}
	}
	return set
}

func isPathInSet(path string, set map[string]struct{}) bool {
	if len(set) == 0 {
		return false
	}
	_, ok := set[normalizeWinPath(path)]
	return ok
}

func fileSizeOrZero(path string) int64 {
	info, err := os.Stat(path)
	if err != nil {
		return 0
	}
	return info.Size()
}

func cleanCookieStorageDirPreservingExtensions(
	ctx context.Context,
	dir string,
	protected map[string]struct{},
	cleanSettings AppSettings,
	result *CleanResult,
) {
	if isJunkPathExcluded(dir, cleanSettings.JunkExcludedFolders) {
		return
	}
	baseLower := strings.ToLower(filepath.Base(dir))
	if baseLower != "indexeddb" && baseLower != "default" {
		if len(protected) > 0 {
			return
		}
		removed, failed, freed := cleanDirContentsBestEffort(ctx, dir, cleanSettings)
		result.RemovedCount += removed
		result.FailedCount += failed
		result.FreedBytes += freed
		return
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		if ctx.Err() != nil {
			break
		}
		if !entry.IsDir() {
			if len(protected) == 0 {
				fPath := filepath.Join(dir, entry.Name())
				if !isJunkPathExcluded(fPath, cleanSettings.JunkExcludedFolders) {
					r, _, fail, fb := cleanSingleFileWithProgress(fPath, cleanSettings)
					result.RemovedCount += r
					result.FailedCount += fail
					result.FreedBytes += fb
				}
			}
			continue
		}
		// Never delete browser extension storage (wallets, password managers, userscripts, filter lists).
		if isBrowserExtensionStorageDir(entry.Name()) {
			continue
		}
		if len(protected) > 0 {
			nameLower := strings.ToLower(entry.Name())
			keep := false
			for domain := range protected {
				if strings.Contains(nameLower, domain) {
					keep = true
					break
				}
			}
			if keep {
				continue
			}
		}
		subPath := filepath.Join(dir, entry.Name())
		if isJunkPathExcluded(subPath, cleanSettings.JunkExcludedFolders) {
			continue
		}
		removed, failed, freed := cleanDirContentsBestEffort(ctx, subPath, cleanSettings)
		result.RemovedCount += removed
		result.FailedCount += failed
		result.FreedBytes += freed
		if failed == 0 && ctx.Err() == nil {
			removeEmptyDirBestEffort(subPath)
		}
	}
}

func cleanCookiesTarget(
	ctx context.Context,
	b browserDef,
	art browserArtifacts,
	excludedPaths map[string]struct{},
	protected map[string]struct{},
	cleanSettings AppSettings,
	result *CleanResult,
) {
	if len(protected) == 0 {
		cleanSQLiteFileList(art.cookieFiles, excludedPaths, cleanSettings, result)
		for _, dir := range art.cookieDirs {
			if len(excludedPaths) > 0 {
				continue
			}
			cleanCookieStorageDirPreservingExtensions(ctx, dir, nil, cleanSettings, result)
		}
		return
	}

	for _, dbPath := range primaryCookieDBs(b, art) {
		if isDBFileOrSidecarExcluded(dbPath, excludedPaths) || isJunkPathExcluded(dbPath, cleanSettings.JunkExcludedFolders) {
			continue
		}
		beforeSize := fileSizeOrZero(dbPath)
		db, err := openSQLiteReadWrite(ctx, dbPath)
		if err != nil {
			result.FailedCount++
			result.Errors = append(result.Errors, fmt.Sprintf("%s cookies: %v", b.name, err))
			continue
		}

		table := "cookies"
		col := "host_key"
		if b.engine == engineGecko {
			table = "moz_cookies"
			col = "host"
		}

		if sqliteTableExists(ctx, db, table) {
			rows, qErr := db.QueryContext(ctx, fmt.Sprintf("SELECT rowid, %s FROM %s", col, table))
			if qErr != nil {
				_ = db.Close()
				result.FailedCount++
				result.Errors = append(result.Errors, fmt.Sprintf("%s cookies: %v", b.name, qErr))
				continue
			}
			var deleteIDs []int64
			for rows.Next() {
				var rowID int64
				var host string
				if scanErr := rows.Scan(&rowID, &host); scanErr == nil && !isDomainProtected(host, protected) {
					deleteIDs = append(deleteIDs, rowID)
				}
			}
			_ = rows.Close()

			if len(deleteIDs) > 0 {
				tx, txErr := db.BeginTx(ctx, nil)
				if txErr != nil {
					_ = db.Close()
					result.FailedCount++
					result.Errors = append(result.Errors, fmt.Sprintf("%s cookies: %v", b.name, txErr))
					continue
				}
				if _, err := tx.ExecContext(ctx, "CREATE TEMP TABLE IF NOT EXISTS saken_del_ids (id INTEGER PRIMARY KEY)"); err != nil {
					_ = tx.Rollback()
					_ = db.Close()
					result.FailedCount++
					continue
				}
				stmt, prepErr := tx.PrepareContext(ctx, "INSERT OR IGNORE INTO saken_del_ids(id) VALUES (?)")
				if prepErr != nil {
					_ = tx.Rollback()
					_ = db.Close()
					result.FailedCount++
					continue
				}
				for _, id := range deleteIDs {
					_, _ = stmt.ExecContext(ctx, id)
				}
				_ = stmt.Close()

				res, delErr := tx.ExecContext(ctx, fmt.Sprintf("DELETE FROM %s WHERE rowid IN (SELECT id FROM saken_del_ids)", table))
				if delErr != nil {
					_ = tx.Rollback()
					_ = db.Close()
					result.FailedCount++
					result.Errors = append(result.Errors, fmt.Sprintf("%s cookies: %v", b.name, delErr))
					continue
				}
				if commitErr := tx.Commit(); commitErr != nil {
					_ = db.Close()
					result.FailedCount++
					result.Errors = append(result.Errors, fmt.Sprintf("%s cookies: %v", b.name, commitErr))
					continue
				}
				if affected, aErr := res.RowsAffected(); aErr == nil && affected > 0 {
					result.RemovedCount += int(affected)
				}
				_, _ = db.ExecContext(ctx, "VACUUM")
			}
		}
		_ = db.Close()

		afterSize := fileSizeOrZero(dbPath)
		if beforeSize > afterSize {
			result.FreedBytes += beforeSize - afterSize
		}
	}

	// Clean site-scoped IndexedDB / Gecko storage folders whose origin does not match protected domains,
	// leaving shared LevelDB/Session Storage and extension storage intact.
	for _, dir := range art.cookieDirs {
		cleanCookieStorageDirPreservingExtensions(ctx, dir, protected, cleanSettings, result)
	}
}

func cleanHistoryTarget(
	ctx context.Context,
	b browserDef,
	art browserArtifacts,
	excludedPaths map[string]struct{},
	protected map[string]struct{},
	cleanSettings AppSettings,
	result *CleanResult,
) {
	if b.engine == engineChromium && len(protected) == 0 {
		cleanSQLiteFileList(art.historyFiles, excludedPaths, cleanSettings, result)
		return
	}

	// Gecko stores bookmarks in places.sqlite alongside history, so always prune history tables via SQLite.
	for _, dbPath := range primaryHistoryDBs(b, art) {
		if isDBFileOrSidecarExcluded(dbPath, excludedPaths) || isJunkPathExcluded(dbPath, cleanSettings.JunkExcludedFolders) {
			continue
		}
		beforeSize := fileSizeOrZero(dbPath)
		db, err := openSQLiteReadWrite(ctx, dbPath)
		if err != nil {
			result.FailedCount++
			result.Errors = append(result.Errors, fmt.Sprintf("%s history: %v", b.name, err))
			continue
		}

		if b.engine == engineChromium {
			cleanChromiumHistoryDB(ctx, db, protected, result)
		} else {
			cleanGeckoHistoryDB(ctx, db, protected, result)
		}

		_, _ = db.ExecContext(ctx, "VACUUM")
		_ = db.Close()

		afterSize := fileSizeOrZero(dbPath)
		if beforeSize > afterSize {
			result.FreedBytes += beforeSize - afterSize
		}
	}
}

func cleanChromiumHistoryDB(ctx context.Context, db *sql.DB, protected map[string]struct{}, result *CleanResult) {
	if !sqliteTableExists(ctx, db, "urls") {
		return
	}
	rows, err := db.QueryContext(ctx, "SELECT id, url FROM urls")
	if err != nil {
		result.FailedCount++
		return
	}
	var deleteIDs []int64
	for rows.Next() {
		var id int64
		var rawURL string
		if scanErr := rows.Scan(&id, &rawURL); scanErr == nil {
			domain := normalizeDomainFromURL(rawURL)
			if !isDomainProtected(domain, protected) {
				deleteIDs = append(deleteIDs, id)
			}
		}
	}
	_ = rows.Close()
	if len(deleteIDs) == 0 {
		return
	}

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		result.FailedCount++
		return
	}
	if _, err := tx.ExecContext(ctx, "CREATE TEMP TABLE IF NOT EXISTS saken_del_ids (id INTEGER PRIMARY KEY)"); err != nil {
		_ = tx.Rollback()
		result.FailedCount++
		return
	}
	stmt, err := tx.PrepareContext(ctx, "INSERT OR IGNORE INTO saken_del_ids(id) VALUES (?)")
	if err != nil {
		_ = tx.Rollback()
		result.FailedCount++
		return
	}
	for _, id := range deleteIDs {
		_, _ = stmt.ExecContext(ctx, id)
	}
	_ = stmt.Close()

	if sqliteTableExists(ctx, tx, "visits") {
		if _, err := tx.ExecContext(ctx, "DELETE FROM visits WHERE url IN (SELECT id FROM saken_del_ids)"); err != nil {
			_ = tx.Rollback()
			result.FailedCount++
			return
		}
	}
	if sqliteTableExists(ctx, tx, "keyword_search_terms") {
		if _, err := tx.ExecContext(ctx, "DELETE FROM keyword_search_terms WHERE url_id IN (SELECT id FROM saken_del_ids)"); err != nil {
			_ = tx.Rollback()
			result.FailedCount++
			return
		}
	}
	res, err := tx.ExecContext(ctx, "DELETE FROM urls WHERE id IN (SELECT id FROM saken_del_ids)")
	if err != nil {
		_ = tx.Rollback()
		result.FailedCount++
		return
	}
	if err := tx.Commit(); err != nil {
		result.FailedCount++
		return
	}
	if affected, err := res.RowsAffected(); err == nil {
		result.RemovedCount += int(affected)
	}
}

func cleanGeckoHistoryDB(ctx context.Context, db *sql.DB, protected map[string]struct{}, result *CleanResult) {
	if !sqliteTableExists(ctx, db, "moz_places") || !sqliteTableExists(ctx, db, "moz_historyvisits") {
		return
	}
	rows, err := db.QueryContext(ctx, "SELECT id, url FROM moz_places")
	if err != nil {
		result.FailedCount++
		return
	}
	var deleteIDs []int64
	for rows.Next() {
		var id int64
		var rawURL string
		if scanErr := rows.Scan(&id, &rawURL); scanErr == nil {
			domain := normalizeDomainFromURL(rawURL)
			if !isDomainProtected(domain, protected) {
				deleteIDs = append(deleteIDs, id)
			}
		}
	}
	_ = rows.Close()
	if len(deleteIDs) == 0 {
		return
	}

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		result.FailedCount++
		return
	}
	if _, err := tx.ExecContext(ctx, "CREATE TEMP TABLE IF NOT EXISTS saken_del_ids (id INTEGER PRIMARY KEY)"); err != nil {
		_ = tx.Rollback()
		result.FailedCount++
		return
	}
	stmt, err := tx.PrepareContext(ctx, "INSERT OR IGNORE INTO saken_del_ids(id) VALUES (?)")
	if err != nil {
		_ = tx.Rollback()
		result.FailedCount++
		return
	}
	for _, id := range deleteIDs {
		_, _ = stmt.ExecContext(ctx, id)
	}
	_ = stmt.Close()

	res, err := tx.ExecContext(ctx, "DELETE FROM moz_historyvisits WHERE place_id IN (SELECT id FROM saken_del_ids)")
	if err != nil {
		_ = tx.Rollback()
		result.FailedCount++
		return
	}
	updatePlacesSQL := "UPDATE moz_places SET visit_count = 0 WHERE id IN (SELECT id FROM saken_del_ids)"
	if colRows, colErr := tx.QueryContext(ctx, "PRAGMA table_info(moz_places)"); colErr == nil {
		for colRows.Next() {
			var cid int
			var colName, colType string
			var notNull, pk int
			var dflt sql.NullString
			if colRows.Scan(&cid, &colName, &colType, &notNull, &dflt, &pk) == nil && strings.EqualFold(colName, "last_visit_date") {
				updatePlacesSQL = "UPDATE moz_places SET visit_count = 0, last_visit_date = NULL WHERE id IN (SELECT id FROM saken_del_ids)"
				break
			}
		}
		_ = colRows.Close()
	}
	if _, err := tx.ExecContext(ctx, updatePlacesSQL); err != nil {
		_ = tx.Rollback()
		result.FailedCount++
		return
	}
	if sqliteTableExists(ctx, tx, "moz_bookmarks") {
		if _, err := tx.ExecContext(ctx, "DELETE FROM moz_places WHERE id IN (SELECT id FROM saken_del_ids) AND id NOT IN (SELECT fk FROM moz_bookmarks WHERE fk IS NOT NULL) AND COALESCE(foreign_count, 0) = 0"); err != nil {
			_ = tx.Rollback()
			result.FailedCount++
			return
		}
	}
	if len(protected) == 0 && sqliteTableExists(ctx, tx, "moz_inputhistory") {
		if _, err := tx.ExecContext(ctx, "DELETE FROM moz_inputhistory"); err != nil {
			_ = tx.Rollback()
			result.FailedCount++
			return
		}
	}
	if err := tx.Commit(); err != nil {
		result.FailedCount++
		return
	}
	if affected, err := res.RowsAffected(); err == nil {
		result.RemovedCount += int(affected)
	}
}

func cleanFormsTarget(
	ctx context.Context,
	b browserDef,
	art browserArtifacts,
	excludedPaths map[string]struct{},
	protected map[string]struct{},
	cleanSettings AppSettings,
	result *CleanResult,
) {
	if b.engine == engineGecko && len(protected) == 0 {
		cleanSQLiteFileList(art.formFiles, excludedPaths, cleanSettings, result)
		return
	}

	// Chromium Web Data also holds search engines (keywords), so prune only autofill tables via SQLite.
	for _, dbPath := range primaryFormDBs(b, art) {
		if isDBFileOrSidecarExcluded(dbPath, excludedPaths) || isJunkPathExcluded(dbPath, cleanSettings.JunkExcludedFolders) {
			continue
		}
		beforeSize := fileSizeOrZero(dbPath)
		db, err := openSQLiteReadWrite(ctx, dbPath)
		if err != nil {
			result.FailedCount++
			result.Errors = append(result.Errors, fmt.Sprintf("%s forms: %v", b.name, err))
			continue
		}

		table := "autofill"
		col := "name"
		if b.engine == engineGecko {
			table = "moz_formhistory"
			col = "fieldname"
		}

		if sqliteTableExists(ctx, db, table) {
			tx, txErr := db.BeginTx(ctx, nil)
			if txErr != nil {
				_ = db.Close()
				result.FailedCount++
				continue
			}
			var res sql.Result
			var delErr error
			if len(protected) == 0 {
				res, delErr = tx.ExecContext(ctx, fmt.Sprintf("DELETE FROM %s", table))
				if b.engine == engineChromium && delErr == nil {
					for _, extra := range []string{"autofill_profiles", "autofill_profile_names", "autofill_profile_emails", "autofill_profile_phones", "contact_info"} {
						if sqliteTableExists(ctx, tx, extra) {
							_, _ = tx.ExecContext(ctx, fmt.Sprintf("DELETE FROM %s", extra))
						}
					}
				}
			} else {
				if err := populateTempKeepSet(ctx, tx, protected); err != nil {
					_ = tx.Rollback()
					_ = db.Close()
					result.FailedCount++
					continue
				}
				delSQL := fmt.Sprintf("DELETE FROM %s WHERE LOWER(TRIM(%s)) NOT IN (SELECT val FROM saken_keep)", table, col)
				res, delErr = tx.ExecContext(ctx, delSQL)
			}
			if delErr != nil {
				_ = tx.Rollback()
				_ = db.Close()
				result.FailedCount++
				result.Errors = append(result.Errors, fmt.Sprintf("%s forms: %v", b.name, delErr))
				continue
			}
			if err := tx.Commit(); err != nil {
				_ = db.Close()
				result.FailedCount++
				continue
			}
			if affected, err := res.RowsAffected(); err == nil {
				result.RemovedCount += int(affected)
			}
		}

		_, _ = db.ExecContext(ctx, "VACUUM")
		_ = db.Close()

		afterSize := fileSizeOrZero(dbPath)
		if beforeSize > afterSize {
			result.FreedBytes += beforeSize - afterSize
		}
	}
}
