//go:build windows

package system

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	radarEntryCap       int64 = 300_000
	downloadsEntryCap   int64 = 50_000
	heavyFolderMinBytes int64 = 10 * 1024 * 1024
	oldDownloadMinBytes int64 = 5 * 1024 * 1024
	oldDownloadAgeDays        = 60
	maxHeavyFolders           = 12
	maxLargeFiles             = 60
	maxOldDownloads           = 40
)

func buildDevGamingJunkSpecs() []junkSpec {
	localApp := strings.TrimSpace(os.Getenv("LOCALAPPDATA"))
	roamingApp := strings.TrimSpace(os.Getenv("APPDATA"))
	progData := strings.TrimSpace(os.Getenv("ProgramData"))
	progX86 := strings.TrimSpace(os.Getenv("ProgramFiles(x86)"))
	if progX86 == "" {
		progX86 = `C:\Program Files (x86)`
	}
	home, _ := os.UserHomeDir()

	type candidate struct {
		id    string
		name  string
		desc  string
		group string
		risk  RiskLevel
		dirs  []string
	}

	epicDirs := []string{filepath.Join(localApp, "EpicGamesLauncher", "Saved", "Logs")}
	if localApp != "" {
		if matches, err := filepath.Glob(filepath.Join(localApp, "EpicGamesLauncher", "Saved", "webcache*")); err == nil {
			epicDirs = append(epicDirs, matches...)
		}
	}

	candidates := []candidate{
		{
			id:    "dev_npm",
			name:  "npm Package Cache",
			desc:  "Downloaded Node.js tarballs and HTTP metadata in npm-cache",
			group: "dev",
			risk:  RiskSafe,
			dirs:  []string{filepath.Join(localApp, "npm-cache"), filepath.Join(roamingApp, "npm-cache")},
		},
		{
			id:    "dev_yarn",
			name:  "Yarn Cache",
			desc:  "Cached Yarn package archives in LocalAppData\\Yarn\\Cache",
			group: "dev",
			risk:  RiskSafe,
			dirs:  []string{filepath.Join(localApp, "Yarn", "Cache")},
		},
		{
			id:    "dev_pnpm",
			name:  "pnpm Content Store",
			desc:  "Shared pnpm package store (unused packages re-download if needed)",
			group: "dev",
			risk:  RiskReview,
			dirs:  []string{filepath.Join(localApp, "pnpm", "store")},
		},
		{
			id:    "dev_composer",
			name:  "PHP Composer Cache",
			desc:  "Cached Composer ZIPs and repository metadata in LocalAppData\\Composer",
			group: "dev",
			risk:  RiskSafe,
			dirs:  []string{filepath.Join(localApp, "Composer", "cache"), filepath.Join(localApp, "Composer", "files")},
		},
		{
			id:    "dev_pip",
			name:  "Python pip Cache",
			desc:  "Cached Python wheel and source packages in LocalAppData\\pip\\cache",
			group: "dev",
			risk:  RiskSafe,
			dirs:  []string{filepath.Join(localApp, "pip", "cache")},
		},
		{
			id:    "dev_go_build",
			name:  "Go Build Cache",
			desc:  "Incremental Go compiler cache in LocalAppData\\go-build (rebuilt automatically)",
			group: "dev",
			risk:  RiskSafe,
			dirs:  []string{filepath.Join(localApp, "go-build")},
		},
		{
			id:    "dev_nuget",
			name:  "NuGet Package Cache",
			desc:  "Cached .NET / NuGet packages in v3-cache and ~/.nuget/packages",
			group: "dev",
			risk:  RiskReview,
			dirs:  []string{filepath.Join(localApp, "NuGet", "v3-cache"), filepath.Join(home, ".nuget", "packages")},
		},
		{
			id:    "dev_gradle",
			name:  "Gradle Cache",
			desc:  "Cached Android/JVM dependency artifacts in ~/.gradle/caches",
			group: "dev",
			risk:  RiskReview,
			dirs:  []string{filepath.Join(home, ".gradle", "caches")},
		},
		{
			id:    "dev_cargo",
			name:  "Rust Cargo Registry Cache",
			desc:  "Downloaded crate archives in ~/.cargo/registry/cache",
			group: "dev",
			risk:  RiskReview,
			dirs:  []string{filepath.Join(home, ".cargo", "registry", "cache")},
		},
		{
			id:    "game_steam_cache",
			name:  "Steam Web & HTTP Cache",
			desc:  "Steam client browser cache, HTTP cache, and old diagnostic logs",
			group: "gaming",
			risk:  RiskSafe,
			dirs: []string{
				filepath.Join(localApp, "Steam", "htmlcache"),
				filepath.Join(progX86, "Steam", "appcache", "httpcache"),
				filepath.Join(progX86, "Steam", "logs"),
			},
		},
		{
			id:    "game_epic_cache",
			name:  "Epic Games Launcher Cache",
			desc:  "Epic Launcher webcache folders and client log files",
			group: "gaming",
			risk:  RiskSafe,
			dirs:  epicDirs,
		},
		{
			id:    "game_discord_cache",
			name:  "Discord Media & GPU Cache",
			desc:  "Cached images, scripts, and GPU shaders inside Discord",
			group: "gaming",
			risk:  RiskSafe,
			dirs: []string{
				filepath.Join(roamingApp, "discord", "Cache"),
				filepath.Join(roamingApp, "discord", "Code Cache"),
				filepath.Join(roamingApp, "discord", "GPUCache"),
			},
		},
		{
			id:    "game_riot_logs",
			name:  "Riot Client Logs & Cache",
			desc:  "Riot Games launcher telemetry logs and temporary web cache",
			group: "gaming",
			risk:  RiskSafe,
			dirs: []string{
				filepath.Join(localApp, "Riot Games", "Riot Client", "Logs"),
				filepath.Join(localApp, "Riot Games", "Riot Client", "Cache"),
			},
		},
		{
			id:    "game_battlenet_cache",
			name:  "Battle.net Cache & Setup Logs",
			desc:  "Blizzard Battle.net browser cache and installer staging logs",
			group: "gaming",
			risk:  RiskSafe,
			dirs: []string{
				filepath.Join(localApp, "Battle.net", "Cache"),
				filepath.Join(progData, "Battle.net", "Setup"),
			},
		},
	}

	specs := make([]junkSpec, 0, len(candidates))
	for _, c := range candidates {
		resolved := uniqueExistingDirs(c.dirs...)
		if len(resolved) == 0 {
			continue
		}
		dirsCopy := resolved
		specs = append(specs, junkSpec{
			id:          c.id,
			name:        c.name,
			description: c.desc,
			group:       c.group,
			risk:        c.risk,
			paths: func() []string {
				return dirsCopy
			},
		})
	}
	return specs
}

func scanDevGamingCaches(ctx context.Context, settings AppSettings) ([]JunkCategory, error) {
	specs := buildDevGamingJunkSpecs()
	if len(specs) == 0 {
		return make([]JunkCategory, 0), nil
	}

	type specBucket struct {
		sizeBytes atomic.Int64
		fileCount atomic.Int64
	}
	specPaths := make([][]string, len(specs))
	buckets := make([]specBucket, len(specs))
	seeds := make([]fastWalkSeed, 0, len(specs)*2)

	for idx, spec := range specs {
		dirs := spec.paths()
		specPaths[idx] = dirs
		for _, dir := range dirs {
			if isJunkPathExcluded(dir, settings.JunkExcludedFolders) {
				continue
			}
			if rootInfo, err := os.Lstat(toExtendedWinPath(dir)); err != nil || !rootInfo.IsDir() || isReparseOrSymlinkMode(rootInfo.Mode()) {
				continue
			}
			seeds = append(seeds, fastWalkSeed{
				path:   filepath.Clean(dir),
				depth:  0,
				bucket: idx,
			})
		}
	}

	if len(seeds) > 0 {
		cutoff, useCutoff := junkRecentCutoff(settings)
		cutoffNano := cutoff.UnixNano()
		hasExclusions := len(settings.JunkExcludedFolders) > 0
		workers := optimalDriveWorkers(seeds[0].path)

		fastWalkParallel(ctx, seeds, fastWalkParallelOptions{
			workers: workers,
			shouldEnterDir: func(fullPath, _ string, _ int, _ int) bool {
				return !hasExclusions || !isJunkPathExcluded(fullPath, settings.JunkExcludedFolders)
			},
			onFile: func(_ int, dir string, bucket int, e fastDirEntry) {
				if hasExclusions && isJunkPathExcluded(joinFastPath(dir, e.name), settings.JunkExcludedFolders) {
					return
				}
				if useCutoff && e.modTimeNano > cutoffNano {
					return
				}
				buckets[bucket].sizeBytes.Add(e.size)
				buckets[bucket].fileCount.Add(1)
			},
		})
	}

	if ctx != nil && ctx.Err() != nil {
		return nil, ctx.Err()
	}

	out := make([]JunkCategory, 0, len(specs))
	for idx, spec := range specs {
		out = append(out, JunkCategory{
			ID:          spec.id,
			Name:        spec.name,
			Description: spec.description,
			Group:       spec.group,
			Paths:       specPaths[idx],
			SizeBytes:   buckets[idx].sizeBytes.Load(),
			FileCount:   int(buckets[idx].fileCount.Load()),
			Risk:        spec.risk,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].SizeBytes != out[j].SizeBytes {
			return out[i].SizeBytes > out[j].SizeBytes
		}
		return out[i].Name < out[j].Name
	})
	return out, nil
}

func cleanDevGamingCaches(ctx context.Context, categoryIDs []string, settings AppSettings) (CleanResult, error) {
	return cleanDevGamingCachesWithProgress(ctx, categoryIDs, settings, nil)
}

func cleanDevGamingCachesWithProgress(ctx context.Context, categoryIDs []string, settings AppSettings, onProgress func(JunkProgressEvent)) (CleanResult, error) {
	result := CleanResult{Errors: make([]string, 0)}
	if len(categoryIDs) == 0 {
		return result, nil
	}

	selected := make(map[string]struct{}, len(categoryIDs))
	for _, id := range categoryIDs {
		selected[id] = struct{}{}
	}

	var targets []junkSpec
	for _, spec := range buildDevGamingJunkSpecs() {
		if _, ok := selected[spec.id]; ok {
			targets = append(targets, spec)
		}
	}
	total := len(targets)
	if total == 0 {
		return result, nil
	}

	emit := func(ev JunkProgressEvent) {
		if onProgress != nil {
			ev.Operation = "devCaches"
			onProgress(ev)
		}
	}

	for idx, spec := range targets {
		if ctx.Err() != nil {
			result.Cancelled = true
			emit(JunkProgressEvent{
				Stage:          "cancelled",
				CategoryID:     spec.id,
				CategoryName:   spec.name,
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
			CategoryID:     spec.id,
			CategoryName:   spec.name,
			Index:          idx,
			Total:          total,
			CompletedCount: idx,
			RemovedCount:   result.RemovedCount,
			SkippedCount:   result.SkippedCount,
			FailedCount:    result.FailedCount,
			FreedBytes:     result.FreedBytes,
		})

		var catRemoved, catSkipped, catFailed int
		var catFreed int64
		for _, dir := range spec.paths() {
			if ctx.Err() != nil {
				break
			}
			if isJunkPathExcluded(dir, settings.JunkExcludedFolders) {
				continue
			}
			r, s, f, fb := cleanDirContentsWithProgress(ctx, dir, settings, func(curRemoved, curSkipped int, curFreed int64) {
				emit(JunkProgressEvent{
					Stage:              "cleaning",
					CategoryID:         spec.id,
					CategoryName:       spec.name,
					Index:              idx,
					Total:              total,
					CompletedCount:     idx,
					RemovedCount:       result.RemovedCount + catRemoved + curRemoved,
					SkippedCount:       result.SkippedCount + catSkipped + curSkipped,
					FailedCount:        result.FailedCount + catFailed,
					FreedBytes:         result.FreedBytes + catFreed + curFreed,
					CategoryRemoved:    catRemoved + curRemoved,
					CategorySkipped:    catSkipped + curSkipped,
					CategoryFreedBytes: catFreed + curFreed,
				})
			})
			catRemoved += r
			catSkipped += s
			catFailed += f
			catFreed += fb
		}

		result.RemovedCount += catRemoved
		result.SkippedCount += catSkipped
		result.FailedCount += catFailed
		result.FreedBytes += catFreed

		if ctx.Err() != nil {
			result.Cancelled = true
			emit(JunkProgressEvent{
				Stage:              "cancelled",
				CategoryID:         spec.id,
				CategoryName:       spec.name,
				Index:              idx,
				Total:              total,
				CompletedCount:     idx,
				RemovedCount:       result.RemovedCount,
				SkippedCount:       result.SkippedCount,
				FailedCount:        result.FailedCount,
				FreedBytes:         result.FreedBytes,
				CategoryRemoved:    catRemoved,
				CategorySkipped:    catSkipped,
				CategoryFailed:     catFailed,
				CategoryFreedBytes: catFreed,
			})
			break
		}

		emit(JunkProgressEvent{
			Stage:              "category_done",
			CategoryID:         spec.id,
			CategoryName:       spec.name,
			Index:              idx,
			Total:              total,
			CompletedCount:     idx + 1,
			RemovedCount:       result.RemovedCount,
			SkippedCount:       result.SkippedCount,
			FailedCount:        result.FailedCount,
			FreedBytes:         result.FreedBytes,
			CategoryRemoved:    catRemoved,
			CategorySkipped:    catSkipped,
			CategoryFailed:     catFailed,
			CategoryFreedBytes: catFreed,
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

func scanSpaceRadar(ctx context.Context, rootPath string, minFileMB int, settings AppSettings) (SpaceRadarReport, error) {
	return scanSpaceRadarWithCache(ctx, rootPath, minFileMB, settings, nil)
}

func scanSpaceRadarWithCache(ctx context.Context, rootPath string, minFileMB int, settings AppSettings, cache *systemCache) (SpaceRadarReport, error) {
	if minFileMB <= 0 {
		minFileMB = 100
	} else if minFileMB < 10 {
		minFileMB = 10
	} else if minFileMB > 4096 {
		minFileMB = 4096
	}

	trimmedRoot := strings.TrimSpace(rootPath)
	if trimmedRoot == "" {
		home, err := os.UserHomeDir()
		if err != nil || strings.TrimSpace(home) == "" {
			return SpaceRadarReport{}, fmt.Errorf("cannot resolve user home folder")
		}
		trimmedRoot = home
	}
	cleanRoot := filepath.Clean(trimmedRoot)
	if !dirExists(cleanRoot) {
		return SpaceRadarReport{}, fmt.Errorf("folder does not exist: %s", cleanRoot)
	}

	cacheKey := strings.ToLower(cleanRoot) + "|" + strconv.Itoa(minFileMB)
	return cache.getSpaceRadar(ctx, cacheKey, func(runCtx context.Context) (SpaceRadarReport, error) {
		return computeSpaceRadarWithCache(runCtx, cleanRoot, minFileMB, settings, cache)
	})
}

func computeSpaceRadarWithCache(ctx context.Context, cleanRoot string, minFileMB int, settings AppSettings, cache *systemCache) (SpaceRadarReport, error) {
	minFileBytes := int64(minFileMB) * 1024 * 1024
	report := SpaceRadarReport{
		RootPath:        cleanRoot,
		MinFileBytes:    minFileBytes,
		DevGamingCaches: make([]JunkCategory, 0),
		HeavyFolders:    make([]HeavyFolderItem, 0),
		LargeFiles:      make([]LargeFileItem, 0),
		OldDownloads:    make([]LargeFileItem, 0),
	}

	home, err := os.UserHomeDir()
	downloadsDir := ""
	if err == nil && strings.TrimSpace(home) != "" {
		cand := filepath.Clean(filepath.Join(home, "Downloads"))
		if dirExists(cand) && !isRadarSkippedDir(cand, "Downloads") {
			downloadsDir = cand
		}
	}
	downloadsInsideRoot := downloadsDir != "" && isSameOrSubpath(cleanRoot, downloadsDir)

	var (
		wg         sync.WaitGroup
		caches     []JunkCategory
		heavy      []HeavyFolderItem
		large      []LargeFileItem
		oldDL      []LargeFileItem
		scanCount  int
		scanEngine = "fastwalk"
	)

	wg.Add(1)
	go func() {
		defer wg.Done()
		if res, err := cache.getDevGamingCaches(ctx, func(c context.Context) ([]JunkCategory, error) {
			return scanDevGamingCaches(c, settings)
		}); err == nil && res != nil {
			caches = res
		}
	}()

	wg.Add(1)
	go func() {
		defer wg.Done()
		if driveVol, ok := shouldTryMFT(cleanRoot, cache); ok {
			if snap, err := cache.getMFTSnapshot(ctx, driveVol); err == nil && snap != nil {
				if rootRecIdx, okIdx := resolveNTFSRecordIndex(cleanRoot); okIdx {
					var dlRecIdx uint32
					if downloadsInsideRoot {
						dlRecIdx, _ = resolveNTFSRecordIndex(downloadsDir)
					}
					heavy, large, oldDL, scanCount = querySpaceRadarFromMFT(ctx, snap, cleanRoot, rootRecIdx, minFileBytes, dlRecIdx)
					scanEngine = "ntfs-mft"
					return
				}
			}
		}

		dlTarget := ""
		if downloadsInsideRoot {
			dlTarget = downloadsDir
		}
		heavy, large, oldDL, scanCount = walkRadarTreeUnified(ctx, cleanRoot, minFileBytes, dlTarget)
	}()

	if !downloadsInsideRoot {
		wg.Add(1)
		go func() {
			defer wg.Done()
			oldDL = scanOldDownloads(ctx)
		}()
	}
	wg.Wait()

	if ctx.Err() != nil {
		return report, ctx.Err()
	}

	if caches != nil {
		report.DevGamingCaches = caches
	}
	if heavy != nil {
		report.HeavyFolders = heavy
	}
	if large != nil {
		report.LargeFiles = large
	}
	if oldDL != nil {
		report.OldDownloads = oldDL
	}
	report.ScannedFiles = scanCount
	report.ScanEngine = scanEngine
	return report, nil
}

func isRadarSkippedDir(fullPath, name string) bool {
	lowerName := strings.ToLower(name)
	switch lowerName {
	case "windows", "program files", "program files (x86)", "programdata",
		"$recycle.bin", "system volume information", "recovery", "perflogs",
		"winsxs":
		return true
	}
	norm := strings.ToLower(filepath.Clean(fullPath))
	if strings.HasSuffix(norm, `\appdata\local\packages`) || strings.Contains(norm, `\appdata\local\packages\`) {
		return true
	}
	return false
}

func isSameOrSubpath(parent, child string) bool {
	normParent := strings.ToLower(filepath.Clean(parent))
	normChild := strings.ToLower(filepath.Clean(child))
	if normChild == normParent {
		return true
	}
	if strings.HasSuffix(normParent, `\`) {
		return strings.HasPrefix(normChild, normParent)
	}
	return strings.HasPrefix(normChild, normParent+`\`)
}

func isStrictSubpath(parent, child string) bool {
	if strings.TrimSpace(parent) == "" || strings.TrimSpace(child) == "" || isUNCPath(parent) || isUNCPath(child) {
		return false
	}
	normParent := strings.ToLower(filepath.Clean(stripExtendedWinPrefix(parent)))
	normChild := strings.ToLower(filepath.Clean(stripExtendedWinPrefix(child)))
	if normParent == "" || normChild == "" || normChild == normParent {
		return false
	}
	if strings.HasSuffix(normParent, `\`) {
		return strings.HasPrefix(normChild, normParent)
	}
	return strings.HasPrefix(normChild, normParent+`\`)
}

func isCleanSubpathFold(dir, target string) bool {
	if target == "" || len(dir) < len(target) {
		return false
	}
	if !strings.EqualFold(dir[:len(target)], target) {
		return false
	}
	return len(dir) == len(target) || dir[len(target)] == '\\' || strings.HasSuffix(target, `\`)
}

func walkRadarTree(ctx context.Context, cleanRoot string, minFileBytes int64) ([]HeavyFolderItem, []LargeFileItem, int) {
	heavy, large, _, scanned := walkRadarTreeUnified(ctx, cleanRoot, minFileBytes, "")
	return heavy, large, scanned
}

func walkRadarTreeUnified(ctx context.Context, cleanRoot string, minFileBytes int64, downloadsDir string) ([]HeavyFolderItem, []LargeFileItem, []LargeFileItem, int) {
	cleanDownloads := ""
	if strings.TrimSpace(downloadsDir) != "" {
		cleanDownloads = filepath.Clean(downloadsDir)
	}
	cutoffNano := time.Now().Add(-time.Duration(oldDownloadAgeDays) * 24 * time.Hour).UnixNano()

	type radarBucket struct {
		path      string
		name      string
		sizeBytes atomic.Int64
		fileCount atomic.Int64
	}

	var (
		buckets      []*radarBucket
		seeds        []fastWalkSeed
		largeFiles   = make([]LargeFileItem, 0, 32)
		oldDownloads = make([]LargeFileItem, 0, 24)
		rootFiles    int64
	)

	inRootDownloads := cleanDownloads != "" && isCleanSubpathFold(cleanRoot, cleanDownloads)
	err := scanDirFast(cleanRoot, func(e fastDirEntry) bool {
		if ctx != nil && ctx.Err() != nil {
			return false
		}
		if e.isReparse() {
			return true
		}
		if e.isDir() {
			subPath := joinFastPath(cleanRoot, e.name)
			if isRadarSkippedDir(subPath, e.name) {
				return true
			}
			idx := len(buckets)
			buckets = append(buckets, &radarBucket{
				path: subPath,
				name: e.name,
			})
			seeds = append(seeds, fastWalkSeed{
				path:   subPath,
				depth:  1,
				bucket: idx,
			})
			return true
		}
		if !e.isRegularFile() {
			return true
		}
		rootFiles++
		if rootFiles > radarEntryCap {
			return false
		}
		if e.size >= minFileBytes {
			full := joinFastPath(cleanRoot, e.name)
			largeFiles = append(largeFiles, LargeFileItem{
				Path:         full,
				Name:         e.name,
				Folder:       cleanRoot,
				Extension:    strings.ToLower(strings.TrimPrefix(filepath.Ext(e.name), ".")),
				SizeBytes:    e.size,
				ModifiedUnix: e.modTimeNano / int64(time.Second),
			})
		}
		if inRootDownloads && e.size >= oldDownloadMinBytes && e.modTimeNano < cutoffNano {
			full := joinFastPath(cleanRoot, e.name)
			oldDownloads = append(oldDownloads, LargeFileItem{
				Path:          full,
				Name:          e.name,
				Folder:        cleanRoot,
				Extension:     strings.ToLower(strings.TrimPrefix(filepath.Ext(e.name), ".")),
				SizeBytes:     e.size,
				ModifiedUnix:  e.modTimeNano / int64(time.Second),
				IsOldDownload: true,
			})
		}
		return true
	})
	if err != nil {
		return make([]HeavyFolderItem, 0), make([]LargeFileItem, 0), make([]LargeFileItem, 0), 0
	}

	remainingCap := radarEntryCap - rootFiles
	var walkedFiles int64
	if remainingCap > 0 && len(seeds) > 0 {
		workers := optimalDriveWorkers(cleanRoot)
		workerLarge := make([][]LargeFileItem, workers)
		workerOldDL := make([][]LargeFileItem, workers)

		walkedFiles = fastWalkParallel(ctx, seeds, fastWalkParallelOptions{
			workers:    workers,
			maxEntries: remainingCap,
			shouldEnterDir: func(fullPath, name string, _ int, _ int) bool {
				return !isRadarSkippedDir(fullPath, name)
			},
			onFile: func(workerID int, dir string, bucket int, e fastDirEntry) {
				b := buckets[bucket]
				b.sizeBytes.Add(e.size)
				b.fileCount.Add(1)

				var full string
				var ext string
				var modUnix int64
				if e.size >= minFileBytes {
					full = joinFastPath(dir, e.name)
					ext = strings.ToLower(strings.TrimPrefix(filepath.Ext(e.name), "."))
					modUnix = e.modTimeNano / int64(time.Second)
					workerLarge[workerID] = append(workerLarge[workerID], LargeFileItem{
						Path:         full,
						Name:         e.name,
						Folder:       dir,
						Extension:    ext,
						SizeBytes:    e.size,
						ModifiedUnix: modUnix,
					})
				}
				if cleanDownloads != "" && e.size >= oldDownloadMinBytes && e.modTimeNano < cutoffNano && isCleanSubpathFold(dir, cleanDownloads) {
					if full == "" {
						full = joinFastPath(dir, e.name)
						ext = strings.ToLower(strings.TrimPrefix(filepath.Ext(e.name), "."))
						modUnix = e.modTimeNano / int64(time.Second)
					}
					workerOldDL[workerID] = append(workerOldDL[workerID], LargeFileItem{
						Path:          full,
						Name:          e.name,
						Folder:        dir,
						Extension:     ext,
						SizeBytes:     e.size,
						ModifiedUnix:  modUnix,
						IsOldDownload: true,
					})
				}
			},
		})

		for _, chunk := range workerLarge {
			if len(chunk) > 0 {
				largeFiles = append(largeFiles, chunk...)
			}
		}
		for _, chunk := range workerOldDL {
			if len(chunk) > 0 {
				oldDownloads = append(oldDownloads, chunk...)
			}
		}
	}

	heavyFolders := make([]HeavyFolderItem, 0, len(buckets))
	for _, b := range buckets {
		sz := b.sizeBytes.Load()
		if sz >= heavyFolderMinBytes {
			heavyFolders = append(heavyFolders, HeavyFolderItem{
				Path:      b.path,
				Name:      b.name,
				SizeBytes: sz,
				FileCount: int(b.fileCount.Load()),
			})
		}
	}

	sort.Slice(heavyFolders, func(i, j int) bool {
		return heavyFolders[i].SizeBytes > heavyFolders[j].SizeBytes
	})
	if len(heavyFolders) > maxHeavyFolders {
		heavyFolders = heavyFolders[:maxHeavyFolders]
	}

	sort.Slice(largeFiles, func(i, j int) bool {
		return largeFiles[i].SizeBytes > largeFiles[j].SizeBytes
	})
	if len(largeFiles) > maxLargeFiles {
		largeFiles = largeFiles[:maxLargeFiles]
	}

	sort.Slice(oldDownloads, func(i, j int) bool {
		return oldDownloads[i].SizeBytes > oldDownloads[j].SizeBytes
	})
	if len(oldDownloads) > maxOldDownloads {
		oldDownloads = oldDownloads[:maxOldDownloads]
	}

	totalScanned := rootFiles + walkedFiles
	if totalScanned > radarEntryCap {
		totalScanned = radarEntryCap
	}
	return heavyFolders, largeFiles, oldDownloads, int(totalScanned)
}

func scanOldDownloads(ctx context.Context) []LargeFileItem {
	home, err := os.UserHomeDir()
	if err != nil || strings.TrimSpace(home) == "" {
		return make([]LargeFileItem, 0)
	}
	downloadsDir := filepath.Join(home, "Downloads")
	if !dirExists(downloadsDir) {
		return make([]LargeFileItem, 0)
	}

	cutoffNano := time.Now().Add(-time.Duration(oldDownloadAgeDays) * 24 * time.Hour).UnixNano()
	out := make([]LargeFileItem, 0, 24)

	fastWalkSingle(ctx, downloadsDir, fastWalkSingleOptions{
		maxEntries: downloadsEntryCap,
		onFile: func(fullPath, name string, e fastDirEntry) bool {
			if e.size >= oldDownloadMinBytes && e.modTimeNano < cutoffNano {
				out = append(out, LargeFileItem{
					Path:          fullPath,
					Name:          name,
					Folder:        filepath.Dir(fullPath),
					Extension:     strings.ToLower(strings.TrimPrefix(filepath.Ext(name), ".")),
					SizeBytes:     e.size,
					ModifiedUnix:  e.modTimeNano / int64(time.Second),
					IsOldDownload: true,
				})
			}
			return true
		},
	})

	sort.Slice(out, func(i, j int) bool {
		return out[i].SizeBytes > out[j].SizeBytes
	})
	if len(out) > maxOldDownloads {
		out = out[:maxOldDownloads]
	}
	return out
}

func isForbiddenTrashTarget(cleanPath string) bool {
	if isProtectedPath(cleanPath) {
		return true
	}
	norm := normalizeWinPath(cleanPath)
	if norm == "" {
		return true
	}
	winDir, _ := normalizedWinDirAndDrive()
	if norm == winDir || strings.HasPrefix(norm, winDir+`\`) {
		return true
	}
	for _, envVar := range []string{"ProgramFiles", "ProgramFiles(x86)", "ProgramW6432"} {
		if val := normalizeWinPath(os.Getenv(envVar)); val != "" {
			if norm == val || strings.HasPrefix(norm, val+`\`) {
				return true
			}
		}
	}
	return false
}

func trashFilesToRecycleBin(paths []string) (CleanResult, error) {
	return trashFilesToRecycleBinWithProgress(context.Background(), paths, nil)
}

func trashFilesToRecycleBinWithProgress(ctx context.Context, paths []string, onProgress func(JunkProgressEvent)) (CleanResult, error) {
	result := CleanResult{Errors: make([]string, 0)}
	total := len(paths)
	if total == 0 {
		return result, nil
	}

	emit := func(ev JunkProgressEvent) {
		if onProgress != nil {
			ev.Operation = "trashFiles"
			onProgress(ev)
		}
	}

	type validatedEntry struct {
		idx         int
		raw         string
		cleanPath   string
		displayName string
		size        int64
	}

	const chunkLimit = 64
	for start := 0; start < total; start += chunkLimit {
		if ctx.Err() != nil {
			result.Cancelled = true
			raw := paths[start]
			displayName := filepath.Base(strings.TrimSpace(raw))
			if displayName == "" || displayName == "." {
				displayName = strings.TrimSpace(raw)
			}
			emit(JunkProgressEvent{
				Stage:          "cancelled",
				CategoryID:     raw,
				CategoryName:   displayName,
				Index:          start,
				Total:          total,
				CompletedCount: start,
				RemovedCount:   result.RemovedCount,
				SkippedCount:   result.SkippedCount,
				FailedCount:    result.FailedCount,
				FreedBytes:     result.FreedBytes,
			})
			break
		}

		end := start + chunkLimit
		if end > total {
			end = total
		}

		var validBatch []validatedEntry
		batchPaths := make([]string, 0, end-start)

		for idx := start; idx < end; idx++ {
			raw := paths[idx]
			trimmed := strings.TrimSpace(raw)
			displayName := filepath.Base(trimmed)
			if displayName == "" || displayName == "." {
				displayName = trimmed
			}

			if trimmed == "" {
				result.FailedCount++
				catErr := "empty file path"
				result.Errors = append(result.Errors, catErr)
				emit(JunkProgressEvent{
					Stage:          "category_done",
					CategoryID:     raw,
					CategoryName:   displayName,
					Index:          idx,
					Total:          total,
					CompletedCount: idx + 1,
					RemovedCount:   result.RemovedCount,
					SkippedCount:   result.SkippedCount,
					FailedCount:    result.FailedCount,
					FreedBytes:     result.FreedBytes,
					CategoryFailed: 1,
					Error:          catErr,
				})
				continue
			}

			cleanPath := filepath.Clean(trimmed)
			if isForbiddenTrashTarget(cleanPath) {
				result.FailedCount++
				catErr := fmt.Sprintf("refused protected path: %s", cleanPath)
				result.Errors = append(result.Errors, catErr)
				emit(JunkProgressEvent{
					Stage:          "category_done",
					CategoryID:     raw,
					CategoryName:   displayName,
					Index:          idx,
					Total:          total,
					CompletedCount: idx + 1,
					RemovedCount:   result.RemovedCount,
					SkippedCount:   result.SkippedCount,
					FailedCount:    result.FailedCount,
					FreedBytes:     result.FreedBytes,
					CategoryFailed: 1,
					Error:          catErr,
				})
				continue
			}

			info, err := os.Lstat(cleanPath)
			if err != nil {
				if !isFileGoneErr(err) {
					result.FailedCount++
					catErr := fmt.Sprintf("%s: %v", cleanPath, err)
					result.Errors = append(result.Errors, catErr)
					emit(JunkProgressEvent{
						Stage:          "category_done",
						CategoryID:     raw,
						CategoryName:   displayName,
						Index:          idx,
						Total:          total,
						CompletedCount: idx + 1,
						RemovedCount:   result.RemovedCount,
						SkippedCount:   result.SkippedCount,
						FailedCount:    result.FailedCount,
						FreedBytes:     result.FreedBytes,
						CategoryFailed: 1,
						Error:          catErr,
					})
					continue
				}
				emit(JunkProgressEvent{
					Stage:          "category_done",
					CategoryID:     raw,
					CategoryName:   displayName,
					Index:          idx,
					Total:          total,
					CompletedCount: idx + 1,
					RemovedCount:   result.RemovedCount,
					SkippedCount:   result.SkippedCount,
					FailedCount:    result.FailedCount,
					FreedBytes:     result.FreedBytes,
				})
				continue
			}

			if isReparseOrSymlinkMode(info.Mode()) || !info.Mode().IsRegular() {
				result.FailedCount++
				catErr := fmt.Sprintf("refused non-regular path: %s", cleanPath)
				result.Errors = append(result.Errors, catErr)
				emit(JunkProgressEvent{
					Stage:          "category_done",
					CategoryID:     raw,
					CategoryName:   displayName,
					Index:          idx,
					Total:          total,
					CompletedCount: idx + 1,
					RemovedCount:   result.RemovedCount,
					SkippedCount:   result.SkippedCount,
					FailedCount:    result.FailedCount,
					FreedBytes:     result.FreedBytes,
					CategoryFailed: 1,
					Error:          catErr,
				})
				continue
			}

			validBatch = append(validBatch, validatedEntry{
				idx:         idx,
				raw:         raw,
				cleanPath:   cleanPath,
				displayName: displayName,
				size:        info.Size(),
			})
			batchPaths = append(batchPaths, cleanPath)
		}

		if len(validBatch) == 0 {
			continue
		}

		emit(JunkProgressEvent{
			Stage:          "cleaning",
			CategoryID:     validBatch[0].raw,
			CategoryName:   validBatch[0].displayName,
			Index:          validBatch[0].idx,
			Total:          total,
			CompletedCount: validBatch[0].idx,
			RemovedCount:   result.RemovedCount,
			SkippedCount:   result.SkippedCount,
			FailedCount:    result.FailedCount,
			FreedBytes:     result.FreedBytes,
		})

		delErrs := deletePathsToRecycleBinBatch(ctx, batchPaths, false)
		for _, entry := range validBatch {
			var catRemoved, catSkipped, catFailed int
			var catFreed int64
			var catErr string

			if delErr := delErrs[entry.cleanPath]; delErr != nil {
				if isFileLockedOrAccessErr(delErr) {
					catSkipped = 1
				} else if !isFileGoneErr(delErr) {
					catFailed = 1
					catErr = fmt.Sprintf("%s: %v", entry.cleanPath, delErr)
					result.Errors = append(result.Errors, catErr)
				}
			} else {
				catRemoved = 1
				catFreed = entry.size
			}

			result.RemovedCount += catRemoved
			result.SkippedCount += catSkipped
			result.FailedCount += catFailed
			result.FreedBytes += catFreed

			emit(JunkProgressEvent{
				Stage:              "category_done",
				CategoryID:         entry.raw,
				CategoryName:       entry.displayName,
				Index:              entry.idx,
				Total:              total,
				CompletedCount:     entry.idx + 1,
				RemovedCount:       result.RemovedCount,
				SkippedCount:       result.SkippedCount,
				FailedCount:        result.FailedCount,
				FreedBytes:         result.FreedBytes,
				CategoryRemoved:    catRemoved,
				CategorySkipped:    catSkipped,
				CategoryFailed:     catFailed,
				CategoryFreedBytes: catFreed,
				Error:              catErr,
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
			FreedBytes:     result.FreedBytes,
		})
	}

	return result, nil
}

func revealFileInExplorer(targetPath string) error {
	trimmed := strings.TrimSpace(targetPath)
	if trimmed == "" || hasUnsafePathChars(trimmed) || isUNCPath(trimmed) {
		return fmt.Errorf("invalid or network path")
	}
	explorerExe := SystemExplorerPath()
	if strings.EqualFold(trimmed, "shell:RecycleBinFolder") {
		return exec.Command(explorerExe, "shell:RecycleBinFolder").Start()
	}
	cleanPath := filepath.Clean(trimmed)
	if isUNCPath(cleanPath) {
		return fmt.Errorf("network paths are not supported")
	}
	info, err := os.Lstat(cleanPath)
	if err != nil {
		return err
	}
	if info.IsDir() {
		return exec.Command(explorerExe, cleanPath).Start()
	}
	return exec.Command(explorerExe, "/select,"+cleanPath).Start()
}
