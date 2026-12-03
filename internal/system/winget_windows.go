//go:build windows

package system

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
)

var (
	ansiEscapeRegexp     = regexp.MustCompile(`\x1b\[[0-9;?]*[A-Za-z]`)
	wingetTransferRegexp = regexp.MustCompile(`(?i)(\d+(?:[.,]\d+)?)\s*(B|KB|MB|GB)\s*/\s*(\d+(?:[.,]\d+)?)\s*(B|KB|MB|GB)`)
	wingetPercentRegexp  = regexp.MustCompile(`\b(100|[1-9]?\d)\s*%`)

	ErrUpgradeCancelled = errors.New("upgrade cancelled by user")

	defaultWingetUpgrades = newWingetUpgradeRegistry()
)

type wingetUpgradeRegistry struct {
	mu      sync.Mutex
	cancels map[string]context.CancelFunc
}

func newWingetUpgradeRegistry() *wingetUpgradeRegistry {
	return &wingetUpgradeRegistry{
		cancels: make(map[string]context.CancelFunc),
	}
}

func (r *wingetUpgradeRegistry) register(key string, cancel context.CancelFunc) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.cancels[key]; exists {
		return fmt.Errorf("upgrade for %s is already in progress", key)
	}
	r.cancels[key] = cancel
	return nil
}

func (r *wingetUpgradeRegistry) unregister(key string) {
	r.mu.Lock()
	delete(r.cancels, key)
	r.mu.Unlock()
}

func (r *wingetUpgradeRegistry) cancel(packageID string) error {
	trimmed := strings.ToLower(strings.TrimSpace(packageID))
	r.mu.Lock()
	defer r.mu.Unlock()

	if trimmed != "" {
		cancel, ok := r.cancels[trimmed]
		if !ok {
			return fmt.Errorf("no active upgrade found for %s", packageID)
		}
		cancel()
		return nil
	}

	if len(r.cancels) == 0 {
		return errors.New("no active upgrades in progress")
	}
	for _, cancel := range r.cancels {
		cancel()
	}
	return nil
}

func findWingetExe() (string, error) {
	if localAppData := os.Getenv("LocalAppData"); localAppData != "" {
		preferred := filepath.Join(localAppData, "Microsoft", "WindowsApps", "winget.exe")
		if info, err := os.Lstat(preferred); err == nil && !info.IsDir() {
			return preferred, nil
		}
	}
	for _, candidate := range []string{"winget.exe", "winget"} {
		if path, err := exec.LookPath(candidate); err == nil && path != "" {
			return path, nil
		}
	}
	return "", errors.New("winget is not installed")
}

func isValidWingetID(id string) bool {
	if len(id) < 2 || len(id) > 128 {
		return false
	}
	first := id[0]
	isAlphaNum := (first >= 'A' && first <= 'Z') || (first >= 'a' && first <= 'z') || (first >= '0' && first <= '9')
	if !isAlphaNum {
		return false
	}
	for i := 0; i < len(id); i++ {
		c := id[i]
		valid := (c >= 'A' && c <= 'Z') ||
			(c >= 'a' && c <= 'z') ||
			(c >= '0' && c <= '9') ||
			c == '.' || c == '_' || c == '-' || c == '+'
		if !valid {
			return false
		}
	}
	return true
}

func checkAppUpdates(ctx context.Context, installedApps []InstalledApp) (UpdateCheckResult, error) {
	wingetExe, err := findWingetExe()
	if err != nil {
		return UpdateCheckResult{WingetAvailable: false, Items: []AppUpdateItem{}}, nil
	}

	version := readWingetVersion(ctx, wingetExe)

	items, out, cmdErr := runWingetUpgradeScan(ctx, wingetExe)
	// Retry once targeting the winget source when elevated UAC blocks the msstore source.
	if cmdErr != nil && len(items) == 0 && !looksLikeNoUpdatesOutput(out) && ctx.Err() == nil && !errors.Is(cmdErr, context.DeadlineExceeded) {
		retryItems, retryOut, retryErr := runWingetUpgradeScan(ctx, wingetExe, "--source", "winget")
		if retryErr == nil || len(retryItems) > 0 || looksLikeNoUpdatesOutput(retryOut) {
			items = retryItems
			out = retryOut
			cmdErr = nil
		}
	}

	if cmdErr != nil && len(items) == 0 && !looksLikeNoUpdatesOutput(out) {
		detail := strings.TrimSpace(lastNonEmptyLine(out))
		if errors.Is(cmdErr, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
			detail = "winget timed out while refreshing package sources"
		}
		if detail != "" {
			return UpdateCheckResult{
				WingetAvailable: true,
				WingetVersion:   version,
				Items:           []AppUpdateItem{},
			}, fmt.Errorf("winget upgrade scan failed: %s (%w)", detail, cmdErr)
		}
		return UpdateCheckResult{
			WingetAvailable: true,
			WingetVersion:   version,
			Items:           []AppUpdateItem{},
		}, fmt.Errorf("winget upgrade scan failed: %w", cmdErr)
	}

	attachUpdateIcons(items, installedApps)
	markRunningUpdateItems(items)

	return UpdateCheckResult{
		WingetAvailable: true,
		WingetVersion:   version,
		Items:           items,
	}, nil
}

func runWingetUpgradeScan(ctx context.Context, wingetExe string, extraArgs ...string) ([]AppUpdateItem, string, error) {
	runCtx, cancel := context.WithTimeout(ctx, 150*time.Second)
	defer cancel()

	args := append([]string{"upgrade", "--accept-source-agreements", "--disable-interactivity"}, extraArgs...)
	cmd := hiddenCmd(runCtx, wingetExe, args...)
	outBytes, cmdErr := cmd.CombinedOutput()
	out := string(outBytes)
	items := parseWingetUpgradeOutput(out)
	if errors.Is(runCtx.Err(), context.DeadlineExceeded) && len(items) == 0 {
		return items, out, context.DeadlineExceeded
	}
	return items, out, cmdErr
}

func stripTrailingVersionForIcon(name string) string {
	trimmed := strings.TrimSpace(name)
	for {
		lower := strings.ToLower(trimmed)
		cut := false
		for _, suffix := range []string{"(x64)", "(x86)", "(64-bit)", "(32-bit)", "(x64 en-us)", "(x86 en-us)"} {
			if strings.HasSuffix(lower, suffix) {
				trimmed = strings.TrimSpace(trimmed[:len(trimmed)-len(suffix)])
				cut = true
				break
			}
		}
		if cut {
			continue
		}
		parts := strings.Fields(trimmed)
		if len(parts) > 1 && isLikelyVersionToken(parts[len(parts)-1]) {
			trimmed = strings.Join(parts[:len(parts)-1], " ")
			continue
		}
		break
	}
	return strings.TrimSuffix(trimmed, " -")
}

func isLikelyVersionToken(tok string) bool {
	hasDigit := false
	for _, r := range tok {
		if r >= '0' && r <= '9' {
			hasDigit = true
		} else if !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || r == '.' || r == '-' || r == '+' || r == '_') {
			return false
		}
	}
	return hasDigit && (strings.ContainsRune(tok, '.') || strings.HasPrefix(strings.ToLower(tok), "v"))
}

type updateAppMatchMeta struct {
	iconDataURI     string
	installLocation string
	exePath         string
}

var updateStopTokens = map[string]struct{}{
	"launcher": {}, "updater": {}, "client": {}, "helper": {}, "installer": {},
	"desktop": {}, "windows": {}, "viewer": {}, "player": {}, "manager": {},
	"studio": {}, "code": {}, "node": {}, "python": {}, "edge": {},
	"webview": {}, "webview2": {}, "msedgewebview2": {}, "service": {}, "services": {},
	"shell": {}, "terminal": {}, "console": {}, "server": {}, "agent": {},
	"bridge": {}, "daemon": {}, "sync": {}, "cloud": {}, "drive": {},
	"browser": {}, "editor": {}, "reader": {}, "writer": {}, "office": {},
	"runtime": {}, "framework": {}, "sdk": {}, "cli": {}, "tool": {},
	"tools": {}, "app": {}, "apps": {}, "setup": {}, "install": {},
	"uninstall": {},
}

func isGenericUpdateMatchToken(tok string) bool {
	if _, skip := updateStopTokens[tok]; skip {
		return true
	}
	_, skipCommon := tokenStopWords[tok]
	return skipCommon
}

func attachUpdateIcons(items []AppUpdateItem, installedApps []InstalledApp) {
	if len(items) == 0 || len(installedApps) == 0 {
		return
	}

	byExactName := make(map[string]updateAppMatchMeta, len(installedApps))
	byBaseName := make(map[string]updateAppMatchMeta, len(installedApps))
	byFolder := make(map[string]updateAppMatchMeta, len(installedApps))

	for _, app := range installedApps {
		exeSpec, _ := parseDisplayIconSpec(app.DisplayIcon)
		exeSpec = strings.TrimSpace(expandWindowsEnv(exeSpec))
		if !strings.EqualFold(filepath.Ext(exeSpec), ".exe") {
			exeSpec = ""
		}
		loc := strings.TrimSpace(expandWindowsEnv(app.InstallLocation))
		if loc == "" && exeSpec != "" {
			loc = filepath.Dir(exeSpec)
		}
		if app.IconDataURI == "" && loc == "" && exeSpec == "" {
			continue
		}
		meta := updateAppMatchMeta{
			iconDataURI:     app.IconDataURI,
			installLocation: loc,
			exePath:         exeSpec,
		}
		if tok := normalizeMatchToken(app.Name); len(tok) >= 3 {
			if _, exists := byExactName[tok]; !exists {
				byExactName[tok] = meta
			}
		}
		if baseTok := normalizeMatchToken(stripTrailingVersionForIcon(app.Name)); len(baseTok) >= 3 {
			if _, exists := byBaseName[baseTok]; !exists {
				byBaseName[baseTok] = meta
			}
		}
		if loc != "" && !isProtectedPath(loc) {
			if dirTok := normalizeMatchToken(filepath.Base(filepath.Clean(loc))); len(dirTok) >= 4 && !isGenericUpdateMatchToken(dirTok) {
				if _, exists := byFolder[dirTok]; !exists {
					byFolder[dirTok] = meta
				}
			}
		}
	}

	lookupMeta := func(tok string) (updateAppMatchMeta, bool) {
		if len(tok) < 3 {
			return updateAppMatchMeta{}, false
		}
		if m, ok := byExactName[tok]; ok {
			return m, true
		}
		if m, ok := byBaseName[tok]; ok {
			return m, true
		}
		if m, ok := byFolder[tok]; ok {
			return m, true
		}
		return updateAppMatchMeta{}, false
	}

	applyMeta := func(item *AppUpdateItem, m updateAppMatchMeta) {
		if m.iconDataURI != "" && item.IconDataURI == "" {
			item.IconDataURI = m.iconDataURI
		}
		if m.installLocation != "" && item.InstallLocation == "" {
			item.InstallLocation = m.installLocation
		}
		if m.exePath != "" && item.RunningExe == "" {
			item.RunningExe = m.exePath
		}
	}

	for i := range items {
		if m, ok := lookupMeta(normalizeMatchToken(items[i].Name)); ok {
			applyMeta(&items[i], m)
			continue
		}
		if m, ok := lookupMeta(normalizeMatchToken(stripTrailingVersionForIcon(items[i].Name))); ok {
			applyMeta(&items[i], m)
			continue
		}
		parts := strings.Split(items[i].ID, ".")
		if len(parts) >= 2 {
			productTok := normalizeMatchToken(parts[1])
			combinedTok := normalizeMatchToken(parts[0] + parts[1])
			if m, ok := lookupMeta(combinedTok); ok {
				applyMeta(&items[i], m)
				continue
			}
			if len(productTok) >= 4 && !isGenericUpdateMatchToken(productTok) {
				if m, ok := lookupMeta(productTok); ok {
					applyMeta(&items[i], m)
					continue
				}
			}
		}
	}
}

func extractUpdateMatchTokens(item AppUpdateItem) []string {
	seen := make(map[string]struct{})
	addTok := func(raw string) {
		tok := normalizeMatchToken(raw)
		if len(tok) < 5 {
			return
		}
		if _, skip := tokenStopWords[tok]; skip {
			return
		}
		if _, skip := updateStopTokens[tok]; skip {
			return
		}
		seen[tok] = struct{}{}
	}

	parts := strings.Split(strings.TrimSpace(item.ID), ".")
	if len(parts) >= 2 {
		addTok(parts[len(parts)-1])
		addTok(parts[0] + parts[len(parts)-1])
	}
	stripped := stripTrailingVersionForIcon(item.Name)
	addTok(stripped)

	out := make([]string, 0, len(seen))
	for tok := range seen {
		out = append(out, tok)
	}
	return out
}

func isIgnorableUpdateProcPath(procPath, normOwnExe string) bool {
	norm := normalizeWinPath(procPath)
	if norm == "" {
		return true
	}
	if normOwnExe != "" && norm == normOwnExe {
		return true
	}
	if strings.EqualFold(filepath.Base(norm), "msedgewebview2.exe") {
		return true
	}
	safety, _ := classifyTargetSafety(norm)
	return safety == "protected"
}

func windowsAppsPackageTokens(fullPkg string) (baseTok string, lastSegTok string) {
	pkgID := strings.TrimSpace(fullPkg)
	if idx := strings.Index(pkgID, "_"); idx > 0 {
		pkgID = pkgID[:idx]
	}
	baseTok = normalizeMatchToken(pkgID)
	if dot := strings.LastIndex(pkgID, "."); dot >= 0 && dot+1 < len(pkgID) {
		lastSegTok = normalizeMatchToken(pkgID[dot+1:])
	}
	return baseTok, lastSegTok
}

func matchRunningProcessForUpdate(item AppUpdateItem, byPath map[string]processUsage) (bool, string) {
	if len(byPath) == 0 {
		return false, ""
	}
	normOwnExe := ""
	if ownExe, err := os.Executable(); err == nil {
		normOwnExe = normalizeWinPath(ownExe)
	}
	if candidate := normalizeWinPath(item.RunningExe); candidate != "" && !isIgnorableUpdateProcPath(candidate, normOwnExe) {
		if usage, ok := byPath[candidate]; ok && usage.ProcessCount > 0 {
			return true, candidate
		}
	}
	if loc := normalizeWinPath(item.InstallLocation); loc != "" && !isProtectedPath(loc) {
		prefix := loc + `\`
		for procPath, usage := range byPath {
			if usage.ProcessCount <= 0 || isIgnorableUpdateProcPath(procPath, normOwnExe) {
				continue
			}
			if procPath == loc || strings.HasPrefix(procPath, prefix) {
				return true, procPath
			}
		}
	}

	tokens := extractUpdateMatchTokens(item)
	if len(tokens) == 0 {
		return false, ""
	}
	for procPath, usage := range byPath {
		if usage.ProcessCount <= 0 || isIgnorableUpdateProcPath(procPath, normOwnExe) {
			continue
		}
		stemTok := normalizeMatchToken(strings.TrimSuffix(filepath.Base(procPath), filepath.Ext(procPath)))
		fullPkg, _ := extractWindowsAppsPackageFullName(procPath)
		pkgBaseTok, pkgSegTok := windowsAppsPackageTokens(fullPkg)
		for _, tok := range tokens {
			if stemTok == tok || (pkgBaseTok != "" && pkgBaseTok == tok) || (pkgSegTok != "" && pkgSegTok == tok) {
				return true, procPath
			}
		}
	}
	return false, ""
}

func markRunningUpdateItems(items []AppUpdateItem) {
	byPath, _ := runningProcessMetrics()
	for i := range items {
		running, exe := matchRunningProcessForUpdate(items[i], byPath)
		items[i].Running = running
		if running && exe != "" {
			items[i].RunningExe = exe
		}
	}
}

func findRunningUpdateItems(items []AppUpdateItem) []AppUpdateItem {
	byPath, _ := runningProcessMetrics()
	runningList := make([]AppUpdateItem, 0, 4)
	for i := range items {
		item := items[i]
		running, exe := matchRunningProcessForUpdate(item, byPath)
		if !running {
			continue
		}
		item.Running = true
		if exe != "" {
			item.RunningExe = exe
		}
		runningList = append(runningList, item)
	}
	return runningList
}

func closeAppForUpdate(item AppUpdateItem) error {
	if trimmedID := strings.TrimSpace(item.ID); trimmedID != "" && !isValidWingetID(trimmedID) {
		return fmt.Errorf("invalid winget package ID: %s", item.ID)
	}
	byPath, _ := runningProcessMetrics()
	running, exe := matchRunningProcessForUpdate(item, byPath)
	if !running {
		return nil
	}
	if exe == "" {
		exe = item.RunningExe
	}
	if exe != "" {
		if isUNCPath(exe) || hasUnsafePathChars(exe) {
			return fmt.Errorf("refusing unsafe or network executable path: %s", exe)
		}
		if safety, reason := classifyTargetSafety(exe); safety == "protected" {
			return fmt.Errorf("%s", reason)
		}
	}

	loc := normalizeWinPath(item.InstallLocation)
	if loc != "" && !isUNCPath(item.InstallLocation) && !isProtectedPath(loc) && !strings.Contains(loc, `\windowsapps\`) {
		stopUpdateProcessesInDir(item.InstallLocation)
	}
	if exe != "" {
		stopProcessesMatchingFile(exe)
	}

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		nextByPath, _ := runningProcessMetrics()
		stillRunning, nextExe := matchRunningProcessForUpdate(item, nextByPath)
		if !stillRunning {
			// Give Inno Setup / Windows handles a short moment to flush and unlock files.
			time.Sleep(250 * time.Millisecond)
			return nil
		}
		if nextExe != "" && !strings.EqualFold(nextExe, exe) {
			if safety, _ := classifyTargetSafety(nextExe); safety != "protected" {
				stopProcessesMatchingFile(nextExe)
			}
		}
		time.Sleep(150 * time.Millisecond)
	}

	finalByPath, _ := runningProcessMetrics()
	if stillRunning, _ := matchRunningProcessForUpdate(item, finalByPath); stillRunning {
		return fmt.Errorf("%s is still running; please close it manually before updating", item.Name)
	}
	return nil
}

func readWingetVersion(ctx context.Context, wingetExe string) string {
	verCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	out, err := hiddenCmd(verCtx, wingetExe, "--version").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func looksLikeNoUpdatesOutput(raw string) bool {
	lower := strings.ToLower(raw)
	return strings.Contains(lower, "no installed package found") ||
		strings.Contains(lower, "no applicable update") ||
		strings.Contains(lower, "0 upgrades available") ||
		strings.Contains(lower, "no se encontró ningún paquete") ||
		strings.Contains(lower, "no hay actualizaciones")
}

func splitCRorLF(data []byte, atEOF bool) (advance int, token []byte, err error) {
	if atEOF && len(data) == 0 {
		return 0, nil, nil
	}
	for i := 0; i < len(data); i++ {
		if data[i] == '\n' {
			return i + 1, data[:i], nil
		}
		if data[i] == '\r' {
			if i+1 < len(data) && data[i+1] == '\n' {
				return i + 2, data[:i], nil
			}
			return i + 1, data[:i], nil
		}
	}
	if atEOF {
		return len(data), data, nil
	}
	return 0, nil, nil
}

func unitBytesMultiplier(unit string) float64 {
	switch strings.ToUpper(unit) {
	case "KB":
		return 1024
	case "MB":
		return 1024 * 1024
	case "GB":
		return 1024 * 1024 * 1024
	default:
		return 1
	}
}

func parseWingetProgressLine(line string, currentStage string) (stage string, percent int, detail string, matched bool) {
	cleaned := ansiEscapeRegexp.ReplaceAllString(line, "")
	cleaned = strings.TrimSpace(strings.Trim(cleaned, "-\\|/█▓▒░ "))
	if cleaned == "" {
		return currentStage, -1, "", false
	}

	if m := wingetTransferRegexp.FindStringSubmatch(cleaned); len(m) == 5 {
		curVal, err1 := strconv.ParseFloat(strings.ReplaceAll(m[1], ",", "."), 64)
		totVal, err2 := strconv.ParseFloat(strings.ReplaceAll(m[3], ",", "."), 64)
		if err1 == nil && err2 == nil && totVal > 0 {
			curBytes := curVal * unitBytesMultiplier(m[2])
			totBytes := totVal * unitBytesMultiplier(m[4])
			pct := 0
			if totBytes > 0 {
				pct = int(math.Round(curBytes * 100 / totBytes))
				if pct < 0 {
					pct = 0
				} else if pct > 100 {
					pct = 100
				}
			}
			transferDetail := fmt.Sprintf("%s %s / %s %s", strings.ReplaceAll(m[1], ",", "."), strings.ToUpper(m[2]), strings.ReplaceAll(m[3], ",", "."), strings.ToUpper(m[4]))
			return "downloading", pct, transferDetail, true
		}
	}

	if m := wingetPercentRegexp.FindStringSubmatch(cleaned); len(m) == 2 {
		if pct, err := strconv.Atoi(m[1]); err == nil && pct >= 0 && pct <= 100 {
			nextStage := currentStage
			if nextStage == "" || nextStage == "preparing" {
				nextStage = "downloading"
			}
			return nextStage, pct, "", true
		}
	}

	lower := strings.ToLower(cleaned)
	switch {
	case strings.Contains(lower, "successfully installed") || strings.Contains(lower, "instalado correctamente"):
		return "done", 100, "", true
	case strings.Contains(lower, "starting package install") ||
		strings.Contains(lower, "iniciando la instalación") ||
		strings.Contains(lower, "iniciando la instalacion") ||
		strings.Contains(lower, "installing") ||
		strings.Contains(lower, "instalando"):
		return "installing", -1, "", true
	case strings.Contains(lower, "verified installer hash") ||
		strings.Contains(lower, "comprobó correctamente el hash") ||
		strings.Contains(lower, "verifying") ||
		strings.Contains(lower, "hash") ||
		strings.Contains(lower, "comprobando") ||
		strings.Contains(lower, "verificado"):
		return "verifying", 100, "", true
	case strings.Contains(lower, "downloading") || strings.Contains(lower, "descargando"):
		return "downloading", -1, "", true
	case strings.HasPrefix(lower, "found ") || strings.HasPrefix(lower, "se encontró ") || strings.HasPrefix(lower, "se encontro "):
		return "preparing", -1, "", true
	default:
		return currentStage, -1, "", false
	}
}

func cancelAppUpgrade(packageID string) error {
	return defaultWingetUpgrades.cancel(packageID)
}

func upgradeAppPackage(ctx context.Context, packageID string, onProgress func(WingetProgressEvent)) error {
	return upgradeAppPackageWithRegistry(ctx, defaultWingetUpgrades, packageID, onProgress)
}

func upgradeAppPackageWithRegistry(
	ctx context.Context,
	registry *wingetUpgradeRegistry,
	packageID string,
	onProgress func(WingetProgressEvent),
) error {
	cleanID := strings.TrimSpace(packageID)
	if !isValidWingetID(cleanID) {
		return fmt.Errorf("invalid winget package id: %q", packageID)
	}
	wingetExe, err := findWingetExe()
	if err != nil {
		return err
	}
	if registry == nil {
		registry = defaultWingetUpgrades
	}

	emit := func(stage string, percent int, detail string) {
		if onProgress != nil {
			onProgress(WingetProgressEvent{
				ID:      cleanID,
				Stage:   stage,
				Percent: percent,
				Detail:  detail,
			})
		}
	}

	runCtx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	regKey := strings.ToLower(cleanID)
	if regErr := registry.register(regKey, cancel); regErr != nil {
		cancel()
		emit("failed", 0, regErr.Error())
		return regErr
	}
	defer func() {
		registry.unregister(regKey)
		cancel()
	}()

	cmd := hiddenCmd(
		runCtx,
		wingetExe,
		"upgrade",
		"--id", cleanID,
		"--exact",
		"--silent",
		"--accept-package-agreements",
		"--accept-source-agreements",
		"--disable-interactivity",
	)
	cmd.WaitDelay = 2 * time.Second

	pr, pw := io.Pipe()
	cmd.Stdout = pw
	cmd.Stderr = pw

	if err := cmd.Start(); err != nil {
		_ = pw.Close()
		_ = pr.Close()
		if errors.Is(runCtx.Err(), context.Canceled) {
			emit("cancelled", 0, "")
			return ErrUpgradeCancelled
		}
		emit("failed", 0, err.Error())
		return err
	}

	emit("preparing", -1, "")

	var lines []string
	scanDone := make(chan struct{})
	go func() {
		defer close(scanDone)
		defer func() {
			// Drain remaining pipe data if scanner stops early (e.g. token > buffer) so child writes never deadlock.
			_, _ = io.Copy(io.Discard, pr)
			_ = pr.Close()
		}()
		scanner := bufio.NewScanner(pr)
		scanner.Buffer(make([]byte, 0, 8*1024), 512*1024)
		scanner.Split(splitCRorLF)

		curStage := "preparing"
		lastEmitAt := time.Now()
		lastEmitStage := "preparing"
		lastEmitPct := -1

		for scanner.Scan() {
			rawLine := cleanSpinnerSegment(scanner.Text())
			if rawLine != "" {
				lines = append(lines, rawLine)
				if len(lines) > 64 {
					lines = lines[len(lines)-64:]
				}
			}
			stage, pct, detail, ok := parseWingetProgressLine(rawLine, curStage)
			if !ok {
				continue
			}
			curStage = stage
			stageChanged := stage != lastEmitStage
			pctChanged := pct >= 0 && pct != lastEmitPct
			if stageChanged || pctChanged || time.Since(lastEmitAt) >= 120*time.Millisecond {
				emit(stage, pct, detail)
				lastEmitAt = time.Now()
				lastEmitStage = stage
				lastEmitPct = pct
			}
		}
	}()

	cmdErr := cmd.Wait()
	_ = pw.Close()
	<-scanDone
	_ = pr.Close()

	if errors.Is(runCtx.Err(), context.Canceled) {
		emit("cancelled", 0, "")
		return ErrUpgradeCancelled
	}

	combinedOut := strings.Join(lines, "\n")
	if cmdErr != nil {
		msg := strings.TrimSpace(lastNonEmptyLine(combinedOut))
		lowerMsg := strings.ToLower(msg)
		if strings.Contains(lowerMsg, "no applicable upgrade") || strings.Contains(lowerMsg, "no available upgrade") {
			emit("done", 100, "")
			return nil
		}
		if msg != "" {
			errMsg := fmt.Sprintf("%s (%v)", msg, cmdErr)
			emit("failed", 0, msg)
			return errors.New(errMsg)
		}
		emit("failed", 0, cmdErr.Error())
		return cmdErr
	}
	emit("done", 100, "")
	return nil
}

func exportWingetApps(ctx context.Context, outputPath string) (WingetExportResult, error) {
	cleanOut := strings.TrimSpace(outputPath)
	if cleanOut == "" {
		return WingetExportResult{}, errors.New("output path is required")
	}
	wingetExe, err := findWingetExe()
	if err != nil {
		return WingetExportResult{}, err
	}

	runCtx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()

	cmd := hiddenCmd(
		runCtx,
		wingetExe,
		"export",
		"-o", cleanOut,
		"--accept-source-agreements",
		"--disable-interactivity",
	)
	out, cmdErr := cmd.CombinedOutput()
	if cmdErr != nil {
		msg := strings.TrimSpace(lastNonEmptyLine(string(out)))
		if msg != "" {
			return WingetExportResult{}, fmt.Errorf("%s (%v)", msg, cmdErr)
		}
		return WingetExportResult{}, cmdErr
	}

	return WingetExportResult{
		Path:         cleanOut,
		PackageCount: countExportedPackages(cleanOut),
	}, nil
}

func countExportedPackages(jsonPath string) int {
	raw, err := os.ReadFile(jsonPath)
	if err != nil {
		return 0
	}
	var payload struct {
		Sources []struct {
			Packages []json.RawMessage `json:"Packages"`
		} `json:"Sources"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return 0
	}
	total := 0
	for _, src := range payload.Sources {
		total += len(src.Packages)
	}
	return total
}

func lastNonEmptyLine(raw string) string {
	lines := strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		line := cleanSpinnerSegment(lines[i])
		if line != "" {
			return line
		}
	}
	return ""
}

func cleanSpinnerSegment(line string) string {
	if idx := strings.LastIndex(line, "\r"); idx >= 0 {
		line = line[idx+1:]
	}
	return strings.TrimSpace(line)
}

func parseWingetUpgradeOutput(raw string) []AppUpdateItem {
	norm := strings.ReplaceAll(raw, "\r\n", "\n")
	rawLines := strings.Split(norm, "\n")

	lines := make([]string, len(rawLines))
	for i, l := range rawLines {
		if idx := strings.LastIndex(l, "\r"); idx >= 0 {
			l = l[idx+1:]
		}
		lines[i] = strings.TrimRightFunc(l, unicode.IsSpace)
	}

	dividerIdx := findWingetDivider(lines)
	if dividerIdx <= 0 {
		return []AppUpdateItem{}
	}

	headerIdx := -1
	for i := dividerIdx - 1; i >= 0; i-- {
		if strings.TrimSpace(lines[i]) != "" {
			headerIdx = i
			break
		}
	}
	if headerIdx < 0 {
		return []AppUpdateItem{}
	}

	colStarts := detectHeaderColumns(lines[headerIdx])
	if len(colStarts) < 4 {
		return []AppUpdateItem{}
	}

	items := make([]AppUpdateItem, 0, 16)
	seen := make(map[string]bool)

	for i := dividerIdx + 1; i < len(lines); i++ {
		trimmed := strings.TrimSpace(lines[i])
		if trimmed == "" {
			break
		}
		item, ok := parseWingetRow([]rune(lines[i]), colStarts, trimmed)
		if !ok || seen[item.ID] {
			continue
		}
		seen[item.ID] = true
		items = append(items, item)
	}

	sort.Slice(items, func(i, j int) bool {
		return strings.ToLower(items[i].Name) < strings.ToLower(items[j].Name)
	})
	return items
}

func findWingetDivider(lines []string) int {
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if len(trimmed) < 20 {
			continue
		}
		allDashes := true
		for _, r := range trimmed {
			if r != '-' {
				allDashes = false
				break
			}
		}
		if allDashes {
			return i
		}
	}
	return -1
}

// detectHeaderColumns locates character start indices for Name, Id, Version, Available, [Source].
func detectHeaderColumns(header string) []int {
	runes := []rune(header)
	starts := make([]int, 0, 5)
	inWord := false
	for i, r := range runes {
		isSpace := unicode.IsSpace(r)
		if !isSpace && !inWord {
			starts = append(starts, i)
			inWord = true
		} else if isSpace {
			inWord = false
		}
	}
	return starts
}

func sliceRuneCol(row []rune, start, end int) string {
	if start >= len(row) {
		return ""
	}
	if end < 0 || end > len(row) {
		end = len(row)
	}
	if start >= end {
		return ""
	}
	return strings.TrimSpace(string(row[start:end]))
}

func parseWingetRow(row []rune, colStarts []int, trimmed string) (AppUpdateItem, bool) {
	if len(row) <= colStarts[3] {
		return AppUpdateItem{}, false
	}

	name := sliceRuneCol(row, colStarts[0], colStarts[1])
	id := sliceRuneCol(row, colStarts[1], colStarts[2])
	ver := sliceRuneCol(row, colStarts[2], colStarts[3])

	availEnd := -1
	source := "winget"
	if len(colStarts) >= 5 {
		availEnd = colStarts[4]
		if parsedSrc := sliceRuneCol(row, colStarts[4], -1); parsedSrc != "" {
			source = parsedSrc
		}
	}
	avail := sliceRuneCol(row, colStarts[3], availEnd)

	// Wide characters in Name can shift column offsets; fall back to right-anchored tokens.
	if !isValidWingetID(id) || avail == "" {
		if fallback, ok := parseWingetRowRightAnchored(trimmed); ok {
			return fallback, true
		}
		return AppUpdateItem{}, false
	}

	if name == "" || strings.EqualFold(ver, avail) {
		return AppUpdateItem{}, false
	}
	return AppUpdateItem{
		Name:             name,
		ID:               id,
		InstalledVersion: ver,
		AvailableVersion: avail,
		Source:           source,
	}, true
}

func parseWingetRowRightAnchored(trimmed string) (AppUpdateItem, bool) {
	fields := strings.Fields(trimmed)
	if len(fields) < 5 {
		return AppUpdateItem{}, false
	}
	src := fields[len(fields)-1]
	if !strings.EqualFold(src, "winget") && !strings.EqualFold(src, "msstore") {
		return AppUpdateItem{}, false
	}
	avail := fields[len(fields)-2]
	ver := fields[len(fields)-3]
	id := fields[len(fields)-4]
	name := strings.Join(fields[:len(fields)-4], " ")
	if name == "" || !isValidWingetID(id) || avail == "" || strings.EqualFold(ver, avail) {
		return AppUpdateItem{}, false
	}
	return AppUpdateItem{
		Name:             name,
		ID:               id,
		InstalledVersion: ver,
		AvailableVersion: avail,
		Source:           src,
	}, true
}
