//go:build windows

package system

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
)

const webKitToUnixOffsetSeconds int64 = 11644473600

var trustedNotificationSuffixes = []string{
	"google.com", "youtube.com", "gmail.com", "gstatic.com",
	"microsoft.com", "live.com", "outlook.com", "office.com", "teams.microsoft.com",
	"github.com", "gitlab.com", "bitbucket.org",
	"whatsapp.com", "discord.com", "slack.com", "telegram.org",
	"notion.so", "figma.com", "linear.app", "atlassian.net", "atlassian.com", "trello.com",
	"zoom.us", "spotify.com", "twitch.tv", "reddit.com", "x.com", "twitter.com",
	"linkedin.com", "facebook.com", "instagram.com", "messenger.com",
	"apple.com", "icloud.com", "proton.me", "protonmail.com",
	"vercel.com", "netlify.com", "cloudflare.com", "stripe.com", "paypal.com", "amazon.com",
}

var suspiciousNotificationTLDs = map[string]struct{}{
	".xyz": {}, ".top": {}, ".click": {}, ".buzz": {}, ".icu": {}, ".pw": {},
	".tk": {}, ".ml": {}, ".ga": {}, ".cf": {}, ".gq": {}, ".work": {},
	".monster": {}, ".cyou": {}, ".cfd": {}, ".sbs": {}, ".rest": {},
	".quest": {}, ".fun": {}, ".uno": {},
}

var suspiciousNotificationKeywords = []string{
	"captcha", "verify", "robot", "human", "allow-", "push", "notif", "alert",
	"promo", "prize", "winner", "bonus", "claim", "reward", "free-",
	"update-now", "adserv", "popads", "propeller",
}

func listBrowserNotifications(ctx context.Context) ([]BrowserNotificationSite, error) {
	return listBrowserNotificationsForCatalog(ctx, hostBrowserCatalog(), runningProcessNames())
}

func listBrowserNotificationsForCatalog(ctx context.Context, browsers []browserDef, running map[string]bool) ([]BrowserNotificationSite, error) {
	collected := make([]BrowserNotificationSite, 0)

	for _, b := range browsers {
		if ctx != nil && ctx.Err() != nil {
			return nil, ctx.Err()
		}
		userDir := strings.TrimSpace(b.userDataDir)
		if !dirExists(userDir) {
			continue
		}
		isRunning := b.exeName != "" && running[strings.ToLower(b.exeName)]
		browserIcon := resolveBrowserIconURI(b)

		switch b.engine {
		case engineChromium:
			for _, profileDir := range resolveChromiumProfileDirs(userDir, b.singleProfile) {
				if ctx != nil && ctx.Err() != nil {
					return nil, ctx.Err()
				}
				collected = append(collected, scanChromiumNotificationProfile(b, browserIcon, isRunning, profileDir)...)
			}
		case engineGecko:
			for _, profileDir := range listMatchingSubdirs(userDir, func(string) bool { return true }) {
				if ctx != nil && ctx.Err() != nil {
					return nil, ctx.Err()
				}
				collected = append(collected, scanGeckoNotificationProfile(ctx, b, browserIcon, isRunning, profileDir)...)
			}
		}
	}

	sortBrowserNotificationSites(collected)
	return collected, nil
}

func sortBrowserNotificationSites(sites []BrowserNotificationSite) {
	riskRank := func(level string) int {
		switch level {
		case "suspicious":
			return 0
		case "normal":
			return 1
		case "trusted":
			return 2
		default:
			return 3
		}
	}
	permRank := func(perm string) int {
		if perm == "allow" {
			return 0
		}
		return 1
	}

	sort.Slice(sites, func(i, j int) bool {
		ri, rj := riskRank(sites[i].RiskLevel), riskRank(sites[j].RiskLevel)
		if ri != rj {
			return ri < rj
		}
		pi, pj := permRank(sites[i].Permission), permRank(sites[j].Permission)
		if pi != pj {
			return pi < pj
		}
		if sites[i].BrowserName != sites[j].BrowserName {
			return sites[i].BrowserName < sites[j].BrowserName
		}
		hi := strings.ToLower(sites[i].Host)
		hj := strings.ToLower(sites[j].Host)
		if hi != hj {
			return hi < hj
		}
		return sites[i].ID < sites[j].ID
	})
}

func makeNotificationSiteID(engine browserEngine, profileDir, rawKey string) string {
	sum := sha256.Sum256([]byte(fmt.Sprintf("%s|%s|%s", engine, strings.ToLower(filepath.Clean(profileDir)), rawKey)))
	return hex.EncodeToString(sum[:10])
}

func normalizeNotificationOrigin(rawKey string) (origin string, host string, ok bool) {
	primary := strings.TrimSpace(rawKey)
	if idx := strings.IndexByte(primary, ','); idx >= 0 {
		primary = strings.TrimSpace(primary[:idx])
	}
	if primary == "" || primary == "*" {
		return "", "", false
	}

	parsed, err := url.Parse(primary)
	if err != nil {
		return "", "", false
	}
	scheme := strings.ToLower(strings.TrimSpace(parsed.Scheme))
	switch scheme {
	case "chrome", "edge", "brave", "opera", "vivaldi", "chrome-extension", "moz-extension", "devtools", "about", "resource", "file", "view-source", "":
		return "", "", false
	}
	hostname := strings.ToLower(strings.TrimSpace(parsed.Hostname()))
	if hostname == "" {
		return "", "", false
	}

	port := parsed.Port()
	if (scheme == "https" && port == "443") || (scheme == "http" && port == "80") {
		port = ""
	}
	hostPart := hostname
	if strings.Contains(hostPart, ":") {
		hostPart = "[" + hostPart + "]"
	}
	if port != "" {
		hostPart = hostPart + ":" + port
	}
	return scheme + "://" + hostPart, hostname, true
}

func parseWebKitMicrosToUnix(raw string) int64 {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return 0
	}
	val, err := strconv.ParseInt(trimmed, 10, 64)
	if err != nil || val <= webKitToUnixOffsetSeconds*1_000_000 {
		return 0
	}
	return val/1_000_000 - webKitToUnixOffsetSeconds
}

func normalizeGeckoTimestamp(val int64) int64 {
	if val <= 0 {
		return 0
	}
	if val >= 1_000_000_000_000 {
		return val / 1000
	}
	return val
}

func scanChromiumNotificationProfile(b browserDef, browserIcon string, isRunning bool, profileDir string) []BrowserNotificationSite {
	prefPath := filepath.Join(profileDir, "Preferences")
	raw, err := os.ReadFile(prefPath)
	if err != nil {
		return nil
	}

	var parsed struct {
		Profile struct {
			ContentSettings struct {
				Exceptions struct {
					Notifications map[string]struct {
						Setting      int    `json:"setting"`
						LastModified string `json:"last_modified"`
					} `json:"notifications"`
				} `json:"exceptions"`
			} `json:"content_settings"`
		} `json:"profile"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil
	}

	notifs := parsed.Profile.ContentSettings.Exceptions.Notifications
	if len(notifs) == 0 {
		return nil
	}

	profileName := filepath.Base(profileDir)
	out := make([]BrowserNotificationSite, 0, len(notifs))
	for rawKey, entry := range notifs {
		perm := ""
		switch entry.Setting {
		case 1:
			perm = "allow"
		case 2:
			perm = "block"
		default:
			continue
		}

		origin, host, ok := normalizeNotificationOrigin(rawKey)
		if !ok {
			continue
		}
		riskLevel, riskReason := classifyNotificationOrigin(origin, host)
		out = append(out, BrowserNotificationSite{
			ID:             makeNotificationSiteID(b.engine, profileDir, rawKey),
			Origin:         origin,
			RawKey:         rawKey,
			Host:           host,
			BrowserID:      b.id,
			BrowserName:    b.name,
			BrowserExe:     b.exeName,
			BrowserIcon:    browserIcon,
			BrowserRunning: isRunning,
			Engine:         string(b.engine),
			ProfileName:    profileName,
			ProfilePath:    profileDir,
			Permission:     perm,
			RiskLevel:      riskLevel,
			RiskReason:     riskReason,
			LastModified:   parseWebKitMicrosToUnix(entry.LastModified),
		})
	}
	return out
}

func scanGeckoNotificationProfile(ctx context.Context, b browserDef, browserIcon string, isRunning bool, profileDir string) []BrowserNotificationSite {
	dbPath := filepath.Join(profileDir, "permissions.sqlite")
	if !fileExists(dbPath) {
		return nil
	}

	db, cleanup, _, err := openSQLiteForInspection(ctx, dbPath, isRunning)
	if err != nil {
		return nil
	}
	defer cleanup()

	hasModTime := sqliteTableHasColumn(ctx, db, "moz_perms", "modificationTime")
	query := "SELECT origin, permission, 0 FROM moz_perms WHERE type = 'desktop-notification' AND permission IN (1, 2)"
	if hasModTime {
		query = "SELECT origin, permission, COALESCE(modificationTime, 0) FROM moz_perms WHERE type = 'desktop-notification' AND permission IN (1, 2)"
	}

	rows, err := db.QueryContext(ctx, query)
	if err != nil {
		return nil
	}
	defer rows.Close()

	profileName := filepath.Base(profileDir)
	var out []BrowserNotificationSite
	for rows.Next() {
		var rawKey string
		var permCode int
		var modTime int64
		if scanErr := rows.Scan(&rawKey, &permCode, &modTime); scanErr != nil {
			continue
		}
		perm := "block"
		if permCode == 1 {
			perm = "allow"
		}
		origin, host, ok := normalizeNotificationOrigin(rawKey)
		if !ok {
			continue
		}
		riskLevel, riskReason := classifyNotificationOrigin(origin, host)
		out = append(out, BrowserNotificationSite{
			ID:             makeNotificationSiteID(b.engine, profileDir, rawKey),
			Origin:         origin,
			RawKey:         rawKey,
			Host:           host,
			BrowserID:      b.id,
			BrowserName:    b.name,
			BrowserExe:     b.exeName,
			BrowserIcon:    browserIcon,
			BrowserRunning: isRunning,
			Engine:         string(b.engine),
			ProfileName:    profileName,
			ProfilePath:    profileDir,
			Permission:     perm,
			RiskLevel:      riskLevel,
			RiskReason:     riskReason,
			LastModified:   normalizeGeckoTimestamp(modTime),
		})
	}
	return out
}

func sqliteTableHasColumn(ctx context.Context, db *sql.DB, tableName, colName string) bool {
	rows, err := db.QueryContext(ctx, fmt.Sprintf("PRAGMA table_info(%s)", tableName))
	if err != nil {
		return false
	}
	defer rows.Close()

	for rows.Next() {
		var cid int
		var name, ctype string
		var notNull, pk int
		var dflt sql.NullString
		if rows.Scan(&cid, &name, &ctype, &notNull, &dflt, &pk) == nil {
			if strings.EqualFold(strings.TrimSpace(name), colName) {
				return true
			}
		}
	}
	return false
}

// classifyNotificationOrigin flags adware/push-spam notification origins without network calls.
func classifyNotificationOrigin(origin, host string) (riskLevel, riskReason string) {
	lowerHost := strings.ToLower(strings.TrimSpace(host))
	lowerOrigin := strings.ToLower(strings.TrimSpace(origin))
	if lowerHost == "" {
		return "normal", ""
	}

	if isTrustedNotificationHost(lowerHost) && !strings.HasPrefix(lowerOrigin, "http://") {
		return "trusted", ""
	}

	if strings.HasPrefix(lowerOrigin, "http://") && lowerHost != "localhost" && lowerHost != "127.0.0.1" && lowerHost != "::1" {
		return "suspicious", "Unencrypted HTTP notification permission"
	}

	if ip := net.ParseIP(lowerHost); ip != nil && !ip.IsLoopback() {
		return "suspicious", "Raw IP address push origin"
	}

	if strings.Contains(lowerHost, "xn--") {
		return "suspicious", "Punycode lookalike domain"
	}

	if dot := strings.LastIndexByte(lowerHost, '.'); dot >= 0 {
		tld := lowerHost[dot:]
		if _, abusive := suspiciousNotificationTLDs[tld]; abusive {
			return "suspicious", fmt.Sprintf("High-abuse TLD (%s)", tld)
		}
	}

	for _, kw := range suspiciousNotificationKeywords {
		if strings.Contains(lowerHost, kw) {
			return "suspicious", fmt.Sprintf("Push-spam keyword pattern (%s)", strings.TrimSuffix(kw, "-"))
		}
	}

	if hasRandomizedSubdomain(lowerHost) {
		return "suspicious", "Randomized or tracking-heavy subdomain"
	}

	return "normal", ""
}

func isTrustedNotificationHost(host string) bool {
	for _, suffix := range trustedNotificationSuffixes {
		if host == suffix || strings.HasSuffix(host, "."+suffix) {
			return true
		}
	}
	return false
}

func hasRandomizedSubdomain(host string) bool {
	labels := strings.Split(host, ".")
	if len(labels) < 3 {
		return false
	}
	sub := labels[:len(labels)-2]
	if len(sub) >= 3 {
		return true
	}
	for _, label := range sub {
		if len(label) >= 10 {
			digits := 0
			for _, r := range label {
				if unicode.IsDigit(r) {
					digits++
				}
			}
			if digits >= 4 {
				return true
			}
		}
	}
	return false
}

func revokeBrowserNotificationsWithProgress(
	ctx context.Context,
	req BrowserNotificationRevokeRequest,
	backupDir string,
	onProgress func(JunkProgressEvent),
) (CleanResult, error) {
	return revokeBrowserNotificationsForCatalog(ctx, req, hostBrowserCatalog(), backupDir, onProgress)
}

func revokeBrowserNotificationsForCatalog(
	ctx context.Context,
	req BrowserNotificationRevokeRequest,
	browsers []browserDef,
	backupDir string,
	onProgress func(JunkProgressEvent),
) (CleanResult, error) {
	result := CleanResult{Errors: make([]string, 0)}
	if len(req.SiteIDs) == 0 {
		return result, nil
	}

	mode := strings.ToLower(strings.TrimSpace(req.Mode))
	if mode != "block" && mode != "allow" {
		mode = "remove"
	}

	inventory, err := listBrowserNotificationsForCatalog(ctx, browsers, runningProcessNames())
	if err != nil {
		return result, err
	}
	byID := make(map[string]BrowserNotificationSite, len(inventory))
	for _, site := range inventory {
		byID[site.ID] = site
	}

	var targets []BrowserNotificationSite
	seen := make(map[string]struct{}, len(req.SiteIDs))
	for _, id := range req.SiteIDs {
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		if site, ok := byID[id]; ok {
			targets = append(targets, site)
		}
	}
	if len(targets) == 0 {
		return result, nil
	}

	for _, exe := range req.CloseBrowserExes {
		if ctx.Err() != nil {
			break
		}
		if strings.TrimSpace(exe) != "" {
			_ = closeBrowserProcess(ctx, exe)
		}
	}

	emit := func(ev JunkProgressEvent) {
		if onProgress != nil {
			ev.Operation = "browserNotifications"
			onProgress(ev)
		}
	}

	type profileGroupKey struct {
		engine      string
		profilePath string
	}
	groups := make(map[profileGroupKey][]BrowserNotificationSite)
	groupOrder := make([]profileGroupKey, 0)
	for _, site := range targets {
		k := profileGroupKey{engine: site.Engine, profilePath: site.ProfilePath}
		if _, exists := groups[k]; !exists {
			groupOrder = append(groupOrder, k)
		}
		groups[k] = append(groups[k], site)
	}

	total := len(targets)
	completed := 0

	for _, gKey := range groupOrder {
		groupSites := groups[gKey]
		if ctx.Err() != nil {
			result.Cancelled = true
			emit(JunkProgressEvent{
				Stage:          "cancelled",
				CategoryID:     groupSites[0].ID,
				CategoryName:   groupSites[0].Host,
				Index:          completed,
				Total:          total,
				CompletedCount: completed,
				RemovedCount:   result.RemovedCount,
				SkippedCount:   result.SkippedCount,
				FailedCount:    result.FailedCount,
			})
			break
		}

		emit(JunkProgressEvent{
			Stage:          "cleaning",
			CategoryID:     groupSites[0].ID,
			CategoryName:   groupSites[0].Host,
			Index:          completed,
			Total:          total,
			CompletedCount: completed,
			RemovedCount:   result.RemovedCount,
			SkippedCount:   result.SkippedCount,
			FailedCount:    result.FailedCount,
		})

		var applyErr error
		var locked bool
		var updatedKeys map[string]bool
		if gKey.engine == string(engineChromium) {
			updatedKeys, applyErr = applyChromiumNotificationsUpdate(gKey.profilePath, groupSites, mode, backupDir)
		} else {
			updatedKeys, locked, applyErr = applyGeckoNotificationsUpdate(ctx, gKey.profilePath, groupSites, mode, backupDir)
		}

		for _, site := range groupSites {
			var catRemoved, catSkipped, catFailed int
			var catErr string
			if applyErr != nil {
				if locked || isFileLockedErr(applyErr) {
					catSkipped = 1
					catErr = fmt.Sprintf("%s (%s): profile database is locked — close browser first", site.Host, site.BrowserName)
				} else {
					catFailed = 1
					catErr = fmt.Sprintf("%s (%s): %v", site.Host, site.BrowserName, applyErr)
				}
				result.Errors = append(result.Errors, catErr)
			} else if updatedKeys[site.RawKey] {
				catRemoved = 1
				result.RemovedItems = append(result.RemovedItems, HistoryRemovedItem{
					Kind:  "notification",
					Path:  site.Origin,
					Label: fmt.Sprintf("%s (%s)", site.Host, site.BrowserName),
				})
			} else {
				catSkipped = 1
			}

			result.RemovedCount += catRemoved
			result.SkippedCount += catSkipped
			result.FailedCount += catFailed
			completed++

			emit(JunkProgressEvent{
				Stage:           "category_done",
				CategoryID:      site.ID,
				CategoryName:    site.Host,
				Index:           completed - 1,
				Total:           total,
				CompletedCount:  completed,
				RemovedCount:    result.RemovedCount,
				SkippedCount:    result.SkippedCount,
				FailedCount:     result.FailedCount,
				CategoryRemoved: catRemoved,
				CategorySkipped: catSkipped,
				CategoryFailed:  catFailed,
				Error:           catErr,
			})
		}
	}

	if !result.Cancelled {
		emit(JunkProgressEvent{
			Stage:          "done",
			Total:          total,
			CompletedCount: total,
			RemovedCount:   result.RemovedCount,
			SkippedCount:   result.SkippedCount,
			FailedCount:    result.FailedCount,
		})
	}
	return result, nil
}

func backupBrowserProfileFile(backupDir, prefix, browserID, profileDir, srcPath, ext string) error {
	if strings.TrimSpace(backupDir) == "" {
		return nil
	}
	destDir := filepath.Join(backupDir, "browser-notifications")
	if err := os.MkdirAll(destDir, 0o700); err != nil {
		return err
	}
	stamp := time.Now().Format("20060102_150405")
	safeProfile := sanitizeBackupName(filepath.Base(profileDir))
	safeBrowser := sanitizeBackupName(browserID)
	destPath := filepath.Join(destDir, fmt.Sprintf("%s_%s_%s_%s%s.bak", prefix, safeBrowser, safeProfile, stamp, ext))
	return copyFileBestEffort(srcPath, destPath)
}

func sanitizeBackupName(raw string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(raw)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		} else if r == ' ' {
			b.WriteByte('_')
		}
	}
	if b.Len() == 0 {
		return "profile"
	}
	return b.String()
}

func applyChromiumNotificationsUpdate(
	profileDir string,
	sites []BrowserNotificationSite,
	mode string,
	backupDir string,
) (map[string]bool, error) {
	prefPath := filepath.Join(profileDir, "Preferences")
	raw, err := os.ReadFile(prefPath)
	if err != nil {
		return nil, err
	}

	var root map[string]json.RawMessage
	if err := json.Unmarshal(raw, &root); err != nil {
		return nil, err
	}
	rawProfile, ok := root["profile"]
	if !ok {
		return map[string]bool{}, nil
	}
	var profileMap map[string]json.RawMessage
	if err := json.Unmarshal(rawProfile, &profileMap); err != nil {
		return nil, err
	}
	rawCS, ok := profileMap["content_settings"]
	if !ok {
		return map[string]bool{}, nil
	}
	var csMap map[string]json.RawMessage
	if err := json.Unmarshal(rawCS, &csMap); err != nil {
		return nil, err
	}
	rawExc, ok := csMap["exceptions"]
	if !ok {
		return map[string]bool{}, nil
	}
	var excMap map[string]json.RawMessage
	if err := json.Unmarshal(rawExc, &excMap); err != nil {
		return nil, err
	}
	rawNotifs, ok := excMap["notifications"]
	if !ok {
		return map[string]bool{}, nil
	}
	var notifsMap map[string]json.RawMessage
	if err := json.Unmarshal(rawNotifs, &notifsMap); err != nil {
		return nil, err
	}

	if err := backupBrowserProfileFile(backupDir, "preferences", sites[0].BrowserID, profileDir, prefPath, ".json"); err != nil {
		return nil, fmt.Errorf("backup Preferences failed: %w", err)
	}

	updated := make(map[string]bool, len(sites))
	changed := false
	for _, site := range sites {
		existingRaw, exists := notifsMap[site.RawKey]
		if !exists {
			continue
		}
		if mode == "block" || mode == "allow" {
			var entry map[string]any
			if json.Unmarshal(existingRaw, &entry) != nil || entry == nil {
				entry = map[string]any{}
			}
			if mode == "block" {
				entry["setting"] = 2
			} else {
				entry["setting"] = 1
			}
			encoded, encErr := json.Marshal(entry)
			if encErr != nil {
				continue
			}
			notifsMap[site.RawKey] = encoded
		} else {
			delete(notifsMap, site.RawKey)
		}
		updated[site.RawKey] = true
		changed = true
	}

	if !changed {
		return updated, nil
	}

	updatedNotifs, err := json.Marshal(notifsMap)
	if err != nil {
		return nil, err
	}
	excMap["notifications"] = updatedNotifs
	updatedExc, err := json.Marshal(excMap)
	if err != nil {
		return nil, err
	}
	csMap["exceptions"] = updatedExc
	updatedCS, err := json.Marshal(csMap)
	if err != nil {
		return nil, err
	}
	profileMap["content_settings"] = updatedCS
	updatedProfile, err := json.Marshal(profileMap)
	if err != nil {
		return nil, err
	}
	root["profile"] = updatedProfile

	outBytes, err := json.Marshal(root)
	if err != nil {
		return nil, err
	}
	if err := WriteFileAtomic(prefPath, outBytes, 0o600); err != nil {
		return nil, err
	}
	return updated, nil
}

func applyGeckoNotificationsUpdate(
	ctx context.Context,
	profileDir string,
	sites []BrowserNotificationSite,
	mode string,
	backupDir string,
) (map[string]bool, bool, error) {
	dbPath := filepath.Join(profileDir, "permissions.sqlite")
	if !fileExists(dbPath) {
		return map[string]bool{}, false, nil
	}

	if err := backupBrowserProfileFile(backupDir, "permissions", sites[0].BrowserID, profileDir, dbPath, ".sqlite"); err != nil {
		return nil, isFileLockedErr(err), fmt.Errorf("backup permissions.sqlite failed: %w", err)
	}

	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, isFileLockedErr(err), err
	}
	defer db.Close()

	if _, err := db.ExecContext(ctx, "PRAGMA busy_timeout = 3000;"); err != nil {
		return nil, isFileLockedErr(err), err
	}

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return nil, isFileLockedErr(err), err
	}
	defer func() {
		_ = tx.Rollback()
	}()

	updated := make(map[string]bool, len(sites))
	for _, site := range sites {
		var res sql.Result
		if mode == "block" {
			res, err = tx.ExecContext(ctx, "UPDATE moz_perms SET permission = 2 WHERE type = 'desktop-notification' AND origin = ?", site.RawKey)
		} else if mode == "allow" {
			res, err = tx.ExecContext(ctx, "UPDATE moz_perms SET permission = 1 WHERE type = 'desktop-notification' AND origin = ?", site.RawKey)
		} else {
			res, err = tx.ExecContext(ctx, "DELETE FROM moz_perms WHERE type = 'desktop-notification' AND origin = ?", site.RawKey)
		}
		if err != nil {
			return nil, isFileLockedErr(err), err
		}
		if rows, rErr := res.RowsAffected(); rErr == nil && rows > 0 {
			updated[site.RawKey] = true
		}
	}

	if err := tx.Commit(); err != nil {
		return nil, isFileLockedErr(err), err
	}
	return updated, false, nil
}
