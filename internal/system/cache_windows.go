//go:build windows

package system

import (
	"context"
	"strings"
	"sync"
	"time"
)

const (
	appsCacheTTL             = 5 * time.Minute
	startupCacheTTL          = 2 * time.Minute
	winAppsCacheTTL          = 5 * time.Minute
	devCachesCacheTTL        = 3 * time.Minute
	leftoverIndexCacheTTL    = 2 * time.Minute
	mftSnapshotCacheTTL      = 30 * time.Second
	winFeaturesCacheTTL      = 5 * time.Minute
	winUpdatesCacheTTL       = 5 * time.Minute
	junkCacheTTL             = 2 * time.Minute
	orphansCacheTTL          = 3 * time.Minute
	diagnosticsCacheTTL      = 2 * time.Minute
	targetCandidatesCacheTTL   = 20 * time.Second
	spaceRadarCacheTTL         = 2 * time.Minute
	browserExtsCacheTTL        = 2 * time.Minute
	browserNotifsCacheTTL      = 2 * time.Minute
	obsoleteInstallersCacheTTL = 2 * time.Minute
)

type flightCall[T any] struct {
	done chan struct{}
	val  T
	err  error
}

type flightGroup[T any] struct {
	mu    sync.Mutex
	calls map[string]*flightCall[T]
}

func (g *flightGroup[T]) Do(ctx context.Context, key string, fn func(context.Context) (T, error)) (T, error) {
	g.mu.Lock()
	if g.calls == nil {
		g.calls = make(map[string]*flightCall[T])
	}
	if call, exists := g.calls[key]; exists {
		g.mu.Unlock()
		select {
		case <-call.done:
			return call.val, call.err
		case <-ctx.Done():
			var zero T
			return zero, ctx.Err()
		}
	}

	call := &flightCall[T]{done: make(chan struct{})}
	g.calls[key] = call
	g.mu.Unlock()

	go func() {
		bgCtx := context.WithoutCancel(ctx)
		val, err := fn(bgCtx)
		call.val = val
		call.err = err
		close(call.done)

		g.mu.Lock()
		delete(g.calls, key)
		g.mu.Unlock()
	}()

	select {
	case <-call.done:
		return call.val, call.err
	case <-ctx.Done():
		var zero T
		return zero, ctx.Err()
	}
}

type ttlEntry[T any] struct {
	mu        sync.RWMutex
	value     T
	expiresAt time.Time
	valid     bool
}

func (e *ttlEntry[T]) get() (T, bool) {
	e.mu.RLock()
	defer e.mu.RUnlock()
	if !e.valid || time.Now().After(e.expiresAt) {
		var zero T
		return zero, false
	}
	return e.value, true
}

func (e *ttlEntry[T]) set(v T, ttl time.Duration) {
	e.mu.Lock()
	e.value = v
	e.expiresAt = time.Now().Add(ttl)
	e.valid = true
	e.mu.Unlock()
}

func (e *ttlEntry[T]) invalidate() {
	e.mu.Lock()
	var zero T
	e.value = zero
	e.expiresAt = time.Time{}
	e.valid = false
	e.mu.Unlock()
}

type cachedSlot[T any] struct {
	entry  ttlEntry[T]
	flight flightGroup[T]
}

func getOrLoadCached[T any](
	ctx context.Context,
	slot *cachedSlot[T],
	flightKey string,
	ttl time.Duration,
	clone func(T) T,
	loader func(context.Context) (T, error),
) (T, error) {
	if slot == nil {
		return loader(ctx)
	}
	if cached, ok := slot.entry.get(); ok {
		return clone(cached), nil
	}
	res, err := slot.flight.Do(ctx, flightKey, func(runCtx context.Context) (T, error) {
		if cached, ok := slot.entry.get(); ok {
			return cached, nil
		}
		val, loadErr := loader(runCtx)
		if loadErr == nil {
			slot.entry.set(clone(val), ttl)
		}
		return val, loadErr
	})
	if err != nil {
		var zero T
		return zero, err
	}
	return clone(res), nil
}

type ttlSpaceRadarEntry struct {
	value     SpaceRadarReport
	expiresAt time.Time
}

type systemCache struct {
	appsFull    ttlEntry[[]InstalledApp]
	appsLight   ttlEntry[[]InstalledApp]
	startup     ttlEntry[[]StartupItem]
	winApps     ttlEntry[[]WindowsApp]
	devCaches   ttlEntry[[]JunkCategory]
	leftoverMod ttlEntry[*leftoverModerateIndex]
	leftoverAdv ttlEntry[*leftoverAdvancedIndex]

	winFeatures      cachedSlot[[]WindowsFeature]
	winUpdates       cachedSlot[[]WindowsUpdateItem]
	systemJunk       cachedSlot[[]JunkCategory]
	browserJunk        cachedSlot[[]JunkCategory]
	browserExts        cachedSlot[[]BrowserExtension]
	browserNotifs      cachedSlot[[]BrowserNotificationSite]
	obsoleteInstallers cachedSlot[[]ObsoleteInstallerItem]
	orphans            cachedSlot[[]OrphanedFolderItem]
	diagnostics      cachedSlot[DiagnosticReport]
	targetCandidates cachedSlot[[]TargetCandidate]

	appsFullFlight    flightGroup[[]InstalledApp]
	appsLightFlight   flightGroup[[]InstalledApp]
	startupFlight     flightGroup[[]StartupItem]
	winAppsFlight     flightGroup[[]WindowsApp]
	devCachesFlight   flightGroup[[]JunkCategory]
	leftoverModFlight flightGroup[*leftoverModerateIndex]
	leftoverAdvFlight flightGroup[*leftoverAdvancedIndex]
	wingetFlight      flightGroup[UpdateCheckResult]

	spaceRadarMu     sync.RWMutex
	spaceRadar       map[string]ttlSpaceRadarEntry
	spaceRadarFlight flightGroup[SpaceRadarReport]

	mftMu      sync.Mutex
	mftVol     string
	mftSnap    *mftVolumeSnapshot
	mftExpires time.Time
	mftTimer   *time.Timer
	mftFlight  flightGroup[*mftVolumeSnapshot]
}

func newSystemCache() *systemCache {
	return &systemCache{}
}

func cloneInstalledApps(src []InstalledApp) []InstalledApp {
	if src == nil {
		return nil
	}
	out := make([]InstalledApp, len(src))
	copy(out, src)
	return out
}

func cloneStartupItems(src []StartupItem) []StartupItem {
	if src == nil {
		return nil
	}
	out := make([]StartupItem, len(src))
	copy(out, src)
	return out
}

func cloneWindowsApps(src []WindowsApp) []WindowsApp {
	if src == nil {
		return nil
	}
	out := make([]WindowsApp, len(src))
	copy(out, src)
	return out
}

func cloneJunkCategories(src []JunkCategory) []JunkCategory {
	if src == nil {
		return nil
	}
	out := make([]JunkCategory, len(src))
	for i, cat := range src {
		if cat.Paths != nil {
			pathsCopy := make([]string, len(cat.Paths))
			copy(pathsCopy, cat.Paths)
			cat.Paths = pathsCopy
		}
		out[i] = cat
	}
	return out
}

func (c *systemCache) getAppsFull(ctx context.Context, loader func(context.Context) ([]InstalledApp, error)) ([]InstalledApp, error) {
	if c == nil {
		return loader(ctx)
	}
	if cached, ok := c.appsFull.get(); ok {
		return cloneInstalledApps(cached), nil
	}
	res, err := c.appsFullFlight.Do(ctx, "appsFull", func(runCtx context.Context) ([]InstalledApp, error) {
		if cached, ok := c.appsFull.get(); ok {
			return cached, nil
		}
		apps, loadErr := loader(runCtx)
		if loadErr == nil {
			snapshot := cloneInstalledApps(apps)
			c.appsFull.set(snapshot, appsCacheTTL)
			c.appsLight.set(snapshot, appsCacheTTL)
		}
		return apps, loadErr
	})
	if err != nil {
		return nil, err
	}
	return cloneInstalledApps(res), nil
}

func (c *systemCache) getAppsLight(ctx context.Context, loader func(context.Context) ([]InstalledApp, error)) ([]InstalledApp, error) {
	if c == nil {
		return loader(ctx)
	}
	if cached, ok := c.appsFull.get(); ok {
		return cloneInstalledApps(cached), nil
	}
	if cached, ok := c.appsLight.get(); ok {
		return cloneInstalledApps(cached), nil
	}
	res, err := c.appsLightFlight.Do(ctx, "appsLight", func(runCtx context.Context) ([]InstalledApp, error) {
		if cached, ok := c.appsFull.get(); ok {
			return cached, nil
		}
		if cached, ok := c.appsLight.get(); ok {
			return cached, nil
		}
		apps, loadErr := loader(runCtx)
		if loadErr == nil {
			c.appsLight.set(cloneInstalledApps(apps), appsCacheTTL)
		}
		return apps, loadErr
	})
	if err != nil {
		return nil, err
	}
	return cloneInstalledApps(res), nil
}

func (c *systemCache) getStartupItems(ctx context.Context, loader func(context.Context) ([]StartupItem, error)) ([]StartupItem, error) {
	if c == nil {
		return loader(ctx)
	}
	if cached, ok := c.startup.get(); ok {
		return cloneStartupItems(cached), nil
	}
	res, err := c.startupFlight.Do(ctx, "startup", func(runCtx context.Context) ([]StartupItem, error) {
		if cached, ok := c.startup.get(); ok {
			return cached, nil
		}
		items, loadErr := loader(runCtx)
		if loadErr == nil {
			c.startup.set(cloneStartupItems(items), startupCacheTTL)
		}
		return items, loadErr
	})
	if err != nil {
		return nil, err
	}
	return cloneStartupItems(res), nil
}

func (c *systemCache) getWindowsApps(ctx context.Context, loader func(context.Context) ([]WindowsApp, error)) ([]WindowsApp, error) {
	if c == nil {
		return loader(ctx)
	}
	if cached, ok := c.winApps.get(); ok {
		return cloneWindowsApps(cached), nil
	}
	res, err := c.winAppsFlight.Do(ctx, "winApps", func(runCtx context.Context) ([]WindowsApp, error) {
		if cached, ok := c.winApps.get(); ok {
			return cached, nil
		}
		apps, loadErr := loader(runCtx)
		if loadErr == nil {
			c.winApps.set(cloneWindowsApps(apps), winAppsCacheTTL)
		}
		return apps, loadErr
	})
	if err != nil {
		return nil, err
	}
	return cloneWindowsApps(res), nil
}

func (c *systemCache) getDevGamingCaches(ctx context.Context, loader func(context.Context) ([]JunkCategory, error)) ([]JunkCategory, error) {
	if c == nil {
		return loader(ctx)
	}
	if cached, ok := c.devCaches.get(); ok {
		return cloneJunkCategories(cached), nil
	}
	res, err := c.devCachesFlight.Do(ctx, "devCaches", func(runCtx context.Context) ([]JunkCategory, error) {
		if cached, ok := c.devCaches.get(); ok {
			return cached, nil
		}
		cats, loadErr := loader(runCtx)
		if loadErr == nil {
			c.devCaches.set(cloneJunkCategories(cats), devCachesCacheTTL)
		}
		return cats, loadErr
	})
	if err != nil {
		return nil, err
	}
	return cloneJunkCategories(res), nil
}

func cloneSlice[T any](src []T) []T {
	if src == nil {
		return nil
	}
	out := make([]T, len(src))
	copy(out, src)
	return out
}

func cloneDiagnosticReport(src DiagnosticReport) DiagnosticReport {
	if src.Insights != nil {
		ins := make([]DiagnosticInsight, len(src.Insights))
		copy(ins, src.Insights)
		src.Insights = ins
	}
	if src.CorruptedApps != nil {
		cor := make([]CorruptedAppItem, len(src.CorruptedApps))
		copy(cor, src.CorruptedApps)
		src.CorruptedApps = cor
	}
	return src
}

func (c *systemCache) setAppsFull(apps []InstalledApp) {
	if c == nil {
		return
	}
	snapshot := cloneInstalledApps(apps)
	c.appsFull.set(snapshot, appsCacheTTL)
	c.appsLight.set(snapshot, appsCacheTTL)
}

func (c *systemCache) setWindowsApps(apps []WindowsApp) {
	if c == nil {
		return
	}
	c.winApps.set(cloneWindowsApps(apps), winAppsCacheTTL)
}

func (c *systemCache) getWindowsFeatures(ctx context.Context, loader func(context.Context) ([]WindowsFeature, error)) ([]WindowsFeature, error) {
	if c == nil {
		return loader(ctx)
	}
	return getOrLoadCached(ctx, &c.winFeatures, "winFeatures", winFeaturesCacheTTL, cloneSlice[WindowsFeature], loader)
}

func (c *systemCache) getWindowsUpdates(ctx context.Context, loader func(context.Context) ([]WindowsUpdateItem, error)) ([]WindowsUpdateItem, error) {
	if c == nil {
		return loader(ctx)
	}
	return getOrLoadCached(ctx, &c.winUpdates, "winUpdates", winUpdatesCacheTTL, cloneSlice[WindowsUpdateItem], loader)
}

func (c *systemCache) getSystemJunk(ctx context.Context, loader func(context.Context) ([]JunkCategory, error)) ([]JunkCategory, error) {
	if c == nil {
		return loader(ctx)
	}
	return getOrLoadCached(ctx, &c.systemJunk, "systemJunk", junkCacheTTL, cloneJunkCategories, loader)
}

func (c *systemCache) getBrowserJunk(ctx context.Context, loader func(context.Context) ([]JunkCategory, error)) ([]JunkCategory, error) {
	if c == nil {
		return loader(ctx)
	}
	return getOrLoadCached(ctx, &c.browserJunk, "browserJunk", junkCacheTTL, cloneJunkCategories, loader)
}

func cloneBrowserExtensions(src []BrowserExtension) []BrowserExtension {
	if src == nil {
		return nil
	}
	out := make([]BrowserExtension, len(src))
	for i, ext := range src {
		if ext.Permissions != nil {
			ext.Permissions = cloneSlice(ext.Permissions)
		}
		out[i] = ext
	}
	return out
}

func (c *systemCache) getBrowserExtensions(ctx context.Context, loader func(context.Context) ([]BrowserExtension, error)) ([]BrowserExtension, error) {
	if c == nil {
		return loader(ctx)
	}
	return getOrLoadCached(ctx, &c.browserExts, "browserExtensions", browserExtsCacheTTL, cloneBrowserExtensions, loader)
}

func (c *systemCache) getBrowserNotifications(ctx context.Context, loader func(context.Context) ([]BrowserNotificationSite, error)) ([]BrowserNotificationSite, error) {
	if c == nil {
		return loader(ctx)
	}
	return getOrLoadCached(ctx, &c.browserNotifs, "browserNotifications", browserNotifsCacheTTL, cloneSlice[BrowserNotificationSite], loader)
}

func (c *systemCache) getObsoleteInstallers(ctx context.Context, loader func(context.Context) ([]ObsoleteInstallerItem, error)) ([]ObsoleteInstallerItem, error) {
	if c == nil {
		return loader(ctx)
	}
	return getOrLoadCached(ctx, &c.obsoleteInstallers, "obsoleteInstallers", obsoleteInstallersCacheTTL, cloneSlice[ObsoleteInstallerItem], loader)
}

func (c *systemCache) getOrphanedFolders(ctx context.Context, loader func(context.Context) ([]OrphanedFolderItem, error)) ([]OrphanedFolderItem, error) {
	if c == nil {
		return loader(ctx)
	}
	return getOrLoadCached(ctx, &c.orphans, "orphans", orphansCacheTTL, cloneSlice[OrphanedFolderItem], loader)
}

func (c *systemCache) getDiagnostics(ctx context.Context, loader func(context.Context) (DiagnosticReport, error)) (DiagnosticReport, error) {
	if c == nil {
		return loader(ctx)
	}
	return getOrLoadCached(ctx, &c.diagnostics, "diagnostics", diagnosticsCacheTTL, cloneDiagnosticReport, loader)
}

func (c *systemCache) getTargetCandidates(ctx context.Context, loader func(context.Context) ([]TargetCandidate, error)) ([]TargetCandidate, error) {
	if c == nil {
		return loader(ctx)
	}
	return getOrLoadCached(ctx, &c.targetCandidates, "targetCandidates", targetCandidatesCacheTTL, cloneSlice[TargetCandidate], loader)
}

func cloneSpaceRadarReport(src SpaceRadarReport) SpaceRadarReport {
	src.DevGamingCaches = cloneJunkCategories(src.DevGamingCaches)
	src.HeavyFolders = cloneSlice(src.HeavyFolders)
	src.LargeFiles = cloneSlice(src.LargeFiles)
	src.OldDownloads = cloneSlice(src.OldDownloads)
	return src
}

func (c *systemCache) getSpaceRadar(ctx context.Context, key string, loader func(context.Context) (SpaceRadarReport, error)) (SpaceRadarReport, error) {
	if c == nil {
		return loader(ctx)
	}
	now := time.Now()
	c.spaceRadarMu.RLock()
	if ent, ok := c.spaceRadar[key]; ok && now.Before(ent.expiresAt) {
		val := cloneSpaceRadarReport(ent.value)
		c.spaceRadarMu.RUnlock()
		return val, nil
	}
	c.spaceRadarMu.RUnlock()

	res, err := c.spaceRadarFlight.Do(ctx, key, func(runCtx context.Context) (SpaceRadarReport, error) {
		now := time.Now()
		c.spaceRadarMu.RLock()
		if ent, ok := c.spaceRadar[key]; ok && now.Before(ent.expiresAt) {
			val := ent.value
			c.spaceRadarMu.RUnlock()
			return val, nil
		}
		c.spaceRadarMu.RUnlock()

		val, loadErr := loader(runCtx)
		if loadErr == nil {
			c.spaceRadarMu.Lock()
			if c.spaceRadar == nil {
				c.spaceRadar = make(map[string]ttlSpaceRadarEntry)
			}
			c.spaceRadar[key] = ttlSpaceRadarEntry{
				value:     cloneSpaceRadarReport(val),
				expiresAt: time.Now().Add(spaceRadarCacheTTL),
			}
			c.spaceRadarMu.Unlock()
		}
		return val, loadErr
	})
	if err != nil {
		return SpaceRadarReport{}, err
	}
	return cloneSpaceRadarReport(res), nil
}

func (c *systemCache) invalidateSpaceRadar() {
	if c == nil {
		return
	}
	c.spaceRadarMu.Lock()
	clear(c.spaceRadar)
	c.spaceRadarMu.Unlock()
}

func (c *systemCache) getLeftoverModerateIndex(ctx context.Context) (*leftoverModerateIndex, error) {
	if c == nil {
		return buildLeftoverModerateIndex(ctx)
	}
	if cached, ok := c.leftoverMod.get(); ok && cached != nil {
		return cached, nil
	}
	return c.leftoverModFlight.Do(ctx, "leftoverMod", func(runCtx context.Context) (*leftoverModerateIndex, error) {
		if cached, ok := c.leftoverMod.get(); ok && cached != nil {
			return cached, nil
		}
		idx, err := buildLeftoverModerateIndex(runCtx)
		if err == nil && idx != nil {
			c.leftoverMod.set(idx, leftoverIndexCacheTTL)
		}
		return idx, err
	})
}

func (c *systemCache) getLeftoverAdvancedIndex(ctx context.Context) (*leftoverAdvancedIndex, error) {
	if c == nil {
		return buildLeftoverAdvancedIndex(ctx)
	}
	if cached, ok := c.leftoverAdv.get(); ok && cached != nil {
		return cached, nil
	}
	return c.leftoverAdvFlight.Do(ctx, "leftoverAdv", func(runCtx context.Context) (*leftoverAdvancedIndex, error) {
		if cached, ok := c.leftoverAdv.get(); ok && cached != nil {
			return cached, nil
		}
		idx, err := buildLeftoverAdvancedIndex(runCtx)
		if err == nil && idx != nil {
			c.leftoverAdv.set(idx, leftoverIndexCacheTTL)
		}
		return idx, err
	})
}

func (c *systemCache) hasWarmMFTSnapshot(driveVol string) bool {
	if c == nil || driveVol == "" {
		return false
	}
	c.mftMu.Lock()
	defer c.mftMu.Unlock()
	return c.mftSnap != nil && c.mftVol == driveVol && time.Now().Before(c.mftExpires)
}

func (c *systemCache) setMFTSnapshot(driveVol string, snap *mftVolumeSnapshot) {
	if c == nil || snap == nil || driveVol == "" {
		return
	}
	c.mftMu.Lock()
	defer c.mftMu.Unlock()
	if c.mftTimer != nil {
		c.mftTimer.Stop()
	}
	c.mftVol = driveVol
	c.mftSnap = snap
	c.mftExpires = time.Now().Add(mftSnapshotCacheTTL)
	// Self-expire idle MFT snapshot so RAM is released automatically when leaving Space Radar.
	c.mftTimer = time.AfterFunc(mftSnapshotCacheTTL, func() {
		c.mftMu.Lock()
		if time.Now().After(c.mftExpires) || time.Now().Equal(c.mftExpires) {
			c.mftVol = ""
			c.mftSnap = nil
			c.mftExpires = time.Time{}
			c.mftTimer = nil
		}
		c.mftMu.Unlock()
	})
}

func (c *systemCache) getMFTSnapshot(ctx context.Context, driveVol string) (*mftVolumeSnapshot, error) {
	volUpper := strings.ToUpper(strings.TrimSpace(driveVol))
	if c == nil {
		return readVolumeMFT(ctx, volUpper)
	}
	c.mftMu.Lock()
	if c.mftSnap != nil && c.mftVol == volUpper && time.Now().Before(c.mftExpires) {
		snap := c.mftSnap
		c.mftMu.Unlock()
		return snap, nil
	}
	c.mftMu.Unlock()

	return c.mftFlight.Do(ctx, "mft:"+volUpper, func(runCtx context.Context) (*mftVolumeSnapshot, error) {
		c.mftMu.Lock()
		if c.mftSnap != nil && c.mftVol == volUpper && time.Now().Before(c.mftExpires) {
			snap := c.mftSnap
			c.mftMu.Unlock()
			return snap, nil
		}
		c.mftMu.Unlock()

		snap, err := readVolumeMFT(runCtx, volUpper)
		if err == nil && snap != nil {
			c.setMFTSnapshot(volUpper, snap)
		}
		return snap, err
	})
}

func (c *systemCache) invalidateMFT() {
	if c == nil {
		return
	}
	c.mftMu.Lock()
	if c.mftTimer != nil {
		c.mftTimer.Stop()
		c.mftTimer = nil
	}
	c.mftVol = ""
	c.mftSnap = nil
	c.mftExpires = time.Time{}
	c.mftMu.Unlock()
}

func (c *systemCache) invalidate(scope string) {
	if c == nil {
		return
	}
	switch scope {
	case "apps":
		c.appsFull.invalidate()
		c.appsLight.invalidate()
		c.obsoleteInstallers.entry.invalidate()
	case "startup":
		c.startup.invalidate()
	case "windowsApps":
		c.winApps.invalidate()
	case "windowsFeatures":
		c.winFeatures.entry.invalidate()
	case "windowsUpdates":
		c.winUpdates.entry.invalidate()
	case "devCaches":
		c.devCaches.invalidate()
		c.invalidateSpaceRadar()
	case "junk":
		c.systemJunk.entry.invalidate()
		c.browserJunk.entry.invalidate()
		c.browserExts.entry.invalidate()
		c.browserNotifs.entry.invalidate()
		c.obsoleteInstallers.entry.invalidate()
	case "browserExtensions":
		c.browserExts.entry.invalidate()
	case "browserNotifications":
		c.browserNotifs.entry.invalidate()
	case "obsoleteInstallers":
		c.obsoleteInstallers.entry.invalidate()
	case "orphans":
		c.orphans.entry.invalidate()
	case "diagnostics":
		c.diagnostics.entry.invalidate()
	case "targetCandidates":
		c.targetCandidates.entry.invalidate()
	case "leftovers":
		c.leftoverMod.invalidate()
		c.leftoverAdv.invalidate()
	case "mft", "radar":
		c.invalidateMFT()
		c.invalidateSpaceRadar()
		c.obsoleteInstallers.entry.invalidate()
	case "all", "":
		c.appsFull.invalidate()
		c.appsLight.invalidate()
		c.startup.invalidate()
		c.winApps.invalidate()
		c.winFeatures.entry.invalidate()
		c.winUpdates.entry.invalidate()
		c.devCaches.invalidate()
		c.systemJunk.entry.invalidate()
		c.browserJunk.entry.invalidate()
		c.browserExts.entry.invalidate()
		c.browserNotifs.entry.invalidate()
		c.obsoleteInstallers.entry.invalidate()
		c.orphans.entry.invalidate()
		c.diagnostics.entry.invalidate()
		c.targetCandidates.entry.invalidate()
		c.leftoverMod.invalidate()
		c.leftoverAdv.invalidate()
		c.invalidateMFT()
		c.invalidateSpaceRadar()
	}
}
