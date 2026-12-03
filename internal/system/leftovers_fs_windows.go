//go:build windows

package system

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf16"
)

func scanLeftoverFolders(
	ctx context.Context,
	app InstalledApp,
	matchCtx leftoverMatchContext,
	addItem func(LeftoverItem),
) {
	for _, dir := range matchCtx.appRootDirs {
		if info, err := os.Stat(dir); err == nil && info.IsDir() {
			addItem(LeftoverItem{
				Kind:   LeftoverFolder,
				Path:   filepath.Clean(dir),
				Risk:   RiskSafe,
				Reason: "Remaining installation or application data directory",
			})
		}
	}

	roots := make([]string, 0, 7)
	for _, envName := range []string{"APPDATA", "LOCALAPPDATA", "ProgramData", "ProgramFiles", "ProgramFiles(x86)", "ProgramW6432"} {
		if val := strings.TrimSpace(os.Getenv(envName)); val != "" {
			roots = append(roots, filepath.Clean(val))
		}
	}
	if userProf := strings.TrimSpace(os.Getenv("USERPROFILE")); userProf != "" {
		roots = append(roots, filepath.Join(filepath.Clean(userProf), "AppData", "LocalLow"))
	}

	scanLeftoverFoldersInRoots(ctx, roots, matchCtx, addItem)

	if matchCtx.level == "advanced" {
		for _, tempDir := range uniqueExistingDirs(os.Getenv("TEMP"), os.Getenv("TMP")) {
			scanLeftoverTempDir(ctx, tempDir, matchCtx, addItem)
		}
	}
}

func scanLeftoverTempDir(ctx context.Context, tempDir string, matchCtx leftoverMatchContext, addItem func(LeftoverItem)) {
	_ = scanDirFast(tempDir, func(entry fastDirEntry) bool {
		if ctx != nil && ctx.Err() != nil {
			return false
		}
		if !entry.isDir() || entry.isReparse() {
			return true
		}
		if _, exact := matchCtx.exactTargets[strings.ToLower(entry.name)]; exact {
			fullPath := joinFastPath(tempDir, entry.name)
			addItem(LeftoverItem{
				Kind:   LeftoverFolder,
				Path:   fullPath,
				Risk:   RiskReview,
				Reason: "Residual folder in Windows Temp (%TEMP%)",
			})
		}
		return true
	})
}

func scanSecondaryUserFolders(
	ctx context.Context,
	profiles []windowsUserProfile,
	matchCtx leftoverMatchContext,
	addItem func(LeftoverItem),
) {
	for _, prof := range profiles {
		if ctx != nil && ctx.Err() != nil {
			return
		}
		userAdd := withAccountTag(prof.Username, addItem)
		roots := []string{
			filepath.Join(prof.ProfileDir, "AppData", "Roaming"),
			filepath.Join(prof.ProfileDir, "AppData", "Local"),
			filepath.Join(prof.ProfileDir, "AppData", "LocalLow"),
		}
		scanLeftoverFoldersInRoots(ctx, roots, matchCtx, userAdd)

		if matchCtx.level == "advanced" {
			tempDir := filepath.Join(prof.ProfileDir, "AppData", "Local", "Temp")
			if dirExists(tempDir) {
				scanLeftoverTempDir(ctx, tempDir, matchCtx, userAdd)
			}
		}
	}
}

func isUserConfigRoot(root string) bool {
	switch strings.ToLower(filepath.Base(filepath.Clean(root))) {
	case "roaming", "local", "locallow", "programdata":
		return true
	default:
		return false
	}
}

func matchesPublisherFolder(folderName string, publisherHints []string) bool {
	lower := strings.ToLower(strings.TrimSpace(folderName))
	if len(lower) < 4 || len(publisherHints) == 0 {
		return false
	}
	for _, hint := range publisherHints {
		if lower == hint {
			return true
		}
		if len(hint) >= 5 && strings.Contains(lower, hint) {
			return true
		}
	}
	return false
}

func scanLeftoverFoldersInRoots(
	ctx context.Context,
	roots []string,
	matchCtx leftoverMatchContext,
	addItem func(LeftoverItem),
) {
	seenRoots := make(map[string]struct{})
	for _, root := range roots {
		if ctx.Err() != nil {
			return
		}
		normRoot := strings.ToLower(filepath.Clean(root))
		if _, seen := seenRoots[normRoot]; seen {
			continue
		}
		seenRoots[normRoot] = struct{}{}

		cleanRoot := filepath.Clean(root)
		rootLabel := filepath.Base(cleanRoot)
		userConfigRoot := isUserConfigRoot(cleanRoot)

		_ = scanDirFast(cleanRoot, func(entry fastDirEntry) bool {
			if ctx != nil && ctx.Err() != nil {
				return false
			}
			if !entry.isDir() || entry.isReparse() {
				return true
			}
			fullPath := joinFastPath(cleanRoot, entry.name)
			if isProtectedPath(fullPath) {
				return true
			}

			risk, matched := matchFolderTokens(entry.name, matchCtx.appTokens, matchCtx.exactTargets)
			if matched {
				if matchCtx.level == "safe" && risk != RiskSafe {
					return true
				}
				addItem(LeftoverItem{
					Kind:   LeftoverFolder,
					Path:   fullPath,
					Risk:   risk,
					Reason: fmt.Sprintf("Residual folder under %s", rootLabel),
				})
				return true
			}

			if matchCtx.level == "safe" {
				return true
			}

			// Inspect subfolders inside a matching Publisher folder (e.g. AppData\Local\jurplel\qView)
			// as Review so sibling apps stay safe and saved user configs are surfaced explicitly.
			if matchesPublisherFolder(entry.name, matchCtx.publisherHints) {
				matchedSubdir := false
				hasOtherSubdirs := false
				var matchingFiles []string

				subErr := scanDirFast(fullPath, func(sub fastDirEntry) bool {
					if sub.isReparse() {
						return true
					}
					if sub.isDir() {
						if _, subMatched := matchFolderTokens(sub.name, matchCtx.appTokens, matchCtx.exactTargets); subMatched {
							matchedSubdir = true
							addItem(LeftoverItem{
								Kind:   LeftoverFolder,
								Path:   joinFastPath(fullPath, sub.name),
								Risk:   RiskReview,
								Reason: fmt.Sprintf("Publisher folder (%s) under %s — may contain saved settings", entry.name, rootLabel),
							})
						} else {
							hasOtherSubdirs = true
						}
						return true
					}
					if userConfigRoot && sub.isRegularFile() {
						stem := strings.TrimSuffix(sub.name, filepath.Ext(sub.name))
						if _, fileMatched := matchFolderTokens(stem, matchCtx.appTokens, matchCtx.exactTargets); fileMatched {
							matchingFiles = append(matchingFiles, joinFastPath(fullPath, sub.name))
						}
					}
					return true
				})
				if subErr != nil {
					return true
				}

				if !matchedSubdir && len(matchingFiles) > 0 {
					if !hasOtherSubdirs {
						addItem(LeftoverItem{
							Kind:   LeftoverFolder,
							Path:   fullPath,
							Risk:   RiskReview,
							Reason: fmt.Sprintf("Publisher config folder (%s) under %s — may contain saved settings", entry.name, rootLabel),
						})
					} else {
						for _, mf := range matchingFiles {
							addItem(LeftoverItem{
								Kind:   LeftoverFile,
								Path:   mf,
								Risk:   RiskReview,
								Reason: fmt.Sprintf("Publisher config file under %s\\%s", rootLabel, entry.name),
							})
						}
					}
				}
			}
			return true
		})
	}
}

var genericMultiAppFolderTokens = map[string]struct{}{
	"python": {}, "java": {}, "node": {}, "nodejs": {}, "ruby": {}, "perl": {},
	"php": {}, "dotnet": {}, "rust": {}, "cargo": {}, "studio": {}, "desktop": {},
	"server": {}, "client": {}, "reader": {}, "player": {}, "editor": {}, "viewer": {},
	"manager": {}, "launcher": {}, "browser": {}, "engine": {}, "driver": {},
	"agent": {}, "plugin": {}, "theme": {}, "64-bit": {}, "32-bit": {}, "x64": {}, "x86": {},
}

func matchFolderTokens(folderName string, tokens []string, exactTargets map[string]struct{}) (RiskLevel, bool) {
	lower := strings.ToLower(strings.TrimSpace(folderName))
	if len(lower) < 4 {
		return RiskReview, false
	}
	if _, exact := exactTargets[lower]; exact {
		if _, generic := genericMultiAppFolderTokens[lower]; generic {
			return RiskReview, true
		}
		return RiskSafe, true
	}
	for _, tok := range tokens {
		_, generic := genericMultiAppFolderTokens[tok]
		if lower == tok {
			if generic {
				return RiskReview, true
			}
			return RiskSafe, true
		}
		if !generic && len(tok) >= 5 && strings.Contains(lower, tok) {
			return RiskReview, true
		}
	}
	return RiskReview, false
}

func scanLeftoverShortcuts(ctx context.Context, matchCtx leftoverMatchContext, addItem func(LeftoverItem)) {
	var dirs []string
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		dirs = append(dirs, filepath.Join(home, "Desktop"))
	}
	if pub := strings.TrimSpace(os.Getenv("PUBLIC")); pub != "" {
		dirs = append(dirs, filepath.Join(pub, "Desktop"))
	}
	if appData := strings.TrimSpace(os.Getenv("APPDATA")); appData != "" {
		dirs = append(dirs, filepath.Join(appData, "Microsoft", "Windows", "Start Menu", "Programs"))
	}
	if progData := strings.TrimSpace(os.Getenv("ProgramData")); progData != "" {
		dirs = append(dirs, filepath.Join(progData, "Microsoft", "Windows", "Start Menu", "Programs"))
	}

	scanLeftoverShortcutsInDirs(ctx, dirs, matchCtx, addItem)
}

func scanSecondaryUserShortcuts(
	ctx context.Context,
	profiles []windowsUserProfile,
	matchCtx leftoverMatchContext,
	addItem func(LeftoverItem),
) {
	for _, prof := range profiles {
		if ctx != nil && ctx.Err() != nil {
			return
		}
		dirs := []string{
			filepath.Join(prof.ProfileDir, "Desktop"),
			filepath.Join(prof.ProfileDir, "AppData", "Roaming", "Microsoft", "Windows", "Start Menu", "Programs"),
		}
		scanLeftoverShortcutsInDirs(ctx, dirs, matchCtx, withAccountTag(prof.Username, addItem))
	}
}

func scanLeftoverShortcutsInDirs(
	ctx context.Context,
	dirs []string,
	matchCtx leftoverMatchContext,
	addItem func(LeftoverItem),
) {
	for _, root := range uniqueExistingDirs(dirs...) {
		fastWalkSingle(ctx, root, fastWalkSingleOptions{
			onFile: func(path, name string, _ fastDirEntry) bool {
				if !strings.EqualFold(filepath.Ext(name), ".lnk") {
					return true
				}

				var target string
				if raw, readErr := os.ReadFile(path); readErr == nil {
					target = parseLnkLocalBasePath(raw)
				}
				if target == "" {
					// Avoid invoking COM on unrelated Start Menu shortcuts; only resolve if filename matches app tokens.
					baseNoExt := strings.TrimSuffix(name, filepath.Ext(name))
					if _, matched := matchFolderTokens(baseNoExt, matchCtx.tokens, matchCtx.exactTargets); matched {
						target = resolveLnkTargetPath(ctx, path)
					}
				}

				if target != "" && matchCtx.matchesPath(target) {
					addItem(LeftoverItem{
						Kind:   LeftoverShortcut,
						Path:   path,
						Risk:   RiskSafe,
						Reason: fmt.Sprintf("Shortcut pointing to %s", filepath.Base(target)),
					})
				}
				return true
			},
		})
	}
}

func scanLeftoverTasks(ctx context.Context, app InstalledApp, addItem func(LeftoverItem)) {
	if app.InstallLocation == "" || isProtectedPath(app.InstallLocation) {
		return
	}
	tasksDir := filepath.Join(windowsRootDir(), "System32", "Tasks")
	normInstall := strings.ToLower(filepath.Clean(app.InstallLocation))

	fastWalkSingle(ctx, tasksDir, fastWalkSingleOptions{
		onFile: func(path, _ string, _ fastDirEntry) bool {
			raw, readErr := os.ReadFile(path)
			if readErr != nil || len(raw) == 0 {
				return true
			}
			content := strings.ToLower(decodeTaskXML(raw))
			if strings.Contains(content, normInstall) {
				rel, relErr := filepath.Rel(tasksDir, path)
				if relErr == nil {
					addItem(LeftoverItem{
						Kind:   LeftoverTask,
						Path:   `\` + rel,
						Risk:   RiskReview,
						Reason: "Scheduled task references application directory",
					})
				}
			}
			return true
		},
	})
}

func decodeTaskXML(raw []byte) string {
	if len(raw) >= 2 && raw[0] == 0xFF && raw[1] == 0xFE {
		words := make([]uint16, (len(raw)-2)/2)
		for i := range words {
			words[i] = binary.LittleEndian.Uint16(raw[2+i*2:])
		}
		return string(utf16.Decode(words))
	}
	if bytes.Contains(raw[:minInt(len(raw), 64)], []byte{0}) && len(raw)%2 == 0 {
		words := make([]uint16, len(raw)/2)
		for i := range words {
			words[i] = binary.LittleEndian.Uint16(raw[i*2:])
		}
		return string(utf16.Decode(words))
	}
	return string(raw)
}
