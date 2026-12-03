//go:build windows

package system

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func TestWave3JoinInFlightAppsAndWindowsApps(t *testing.T) {
	ctx := context.Background()
	p := NewProvider().(*windowsProvider)

	// Seed appsLight and an active in-flight enrichment state to verify joiners do NOT restart or cancel it.
	seeded := []InstalledApp{
		{ID: "app1", Name: "Test App One"},
		{ID: "app2", Name: "Test App Two"},
	}
	p.enrichMu.Lock()
	p.enrichGen = 7
	p.enrichRunning = true
	p.enrichWorking = cloneInstalledApps(seeded)
	p.enrichMu.Unlock()

	var (
		mu       sync.Mutex
		received []AppEnrichPatch
	)
	joined, err := p.GetInstalledAppsFast(ctx, func(batch []AppEnrichPatch) {
		mu.Lock()
		received = append(received, batch...)
		mu.Unlock()
	})
	if err != nil {
		t.Fatalf("GetInstalledAppsFast join returned err: %v", err)
	}
	if len(joined) != 2 || joined[0].ID != "app1" {
		t.Fatalf("expected immediate joined snapshot, got %+v", joined)
	}

	p.enrichMu.Lock()
	if p.enrichGen != 7 || !p.enrichRunning || len(p.enrichListeners) != 1 {
		gen, running, lCount := p.enrichGen, p.enrichRunning, len(p.enrichListeners)
		p.enrichMu.Unlock()
		t.Fatalf("expected gen=7 running=true listeners=1, got gen=%d running=%v listeners=%d", gen, running, lCount)
	}
	listeners := make([]func([]AppEnrichPatch), len(p.enrichListeners))
	copy(listeners, p.enrichListeners)
	p.enrichRunning = false
	p.enrichWorking = nil
	p.enrichListeners = nil
	p.enrichMu.Unlock()

	for _, fn := range listeners {
		fn([]AppEnrichPatch{{ID: "app1", SizeBytes: 4096}})
	}
	mu.Lock()
	gotCount := len(received)
	mu.Unlock()
	if gotCount != 1 {
		t.Fatalf("expected joined listener to receive patch, got %d", gotCount)
	}

	// Verify the same join-in-flight behavior for GetWindowsAppsFast.
	p.uwpEnrichMu.Lock()
	p.uwpEnrichGen = 11
	p.uwpEnrichRunning = true
	p.uwpEnrichWorking = []WindowsApp{{ID: "uwp1", Name: "StoreApp"}}
	p.uwpEnrichMu.Unlock()

	var uwpReceived []WindowsAppSizePatch
	uwpJoined, err := p.GetWindowsAppsFast(ctx, func(batch []WindowsAppSizePatch) {
		uwpReceived = append(uwpReceived, batch...)
	})
	if err != nil {
		t.Fatalf("GetWindowsAppsFast join returned err: %v", err)
	}
	if len(uwpJoined) != 1 || uwpJoined[0].ID != "uwp1" {
		t.Fatalf("expected joined UWP snapshot, got %+v", uwpJoined)
	}
	p.uwpEnrichMu.Lock()
	if p.uwpEnrichGen != 11 || !p.uwpEnrichRunning || len(p.uwpEnrichListeners) != 1 {
		gen, running, lCount := p.uwpEnrichGen, p.uwpEnrichRunning, len(p.uwpEnrichListeners)
		p.uwpEnrichMu.Unlock()
		t.Fatalf("expected uwp gen=11 running=true listeners=1, got gen=%d running=%v listeners=%d", gen, running, lCount)
	}
	uwpListeners := make([]func([]WindowsAppSizePatch), len(p.uwpEnrichListeners))
	copy(uwpListeners, p.uwpEnrichListeners)
	p.uwpEnrichRunning = false
	p.uwpEnrichWorking = nil
	p.uwpEnrichListeners = nil
	p.uwpEnrichMu.Unlock()

	for _, fn := range uwpListeners {
		fn([]WindowsAppSizePatch{{ID: "uwp1", SizeBytes: 8192}})
	}
	if len(uwpReceived) != 1 || uwpReceived[0].SizeBytes != 8192 {
		t.Fatalf("expected joined UWP patch to arrive, got %+v", uwpReceived)
	}
}

func TestWave3SpaceRadarAndTargetCandidatesCache(t *testing.T) {
	cache := newSystemCache()
	ctx := context.Background()

	radarCalls := 0
	for i := 0; i < 2; i++ {
		rep, err := cache.getSpaceRadar(ctx, `c:\users\demo|100`, func(context.Context) (SpaceRadarReport, error) {
			radarCalls++
			return SpaceRadarReport{RootPath: `C:\Users\demo`, ScannedFiles: 42}, nil
		})
		if err != nil || rep.ScannedFiles != 42 {
			t.Fatalf("getSpaceRadar unexpected result: %+v err=%v", rep, err)
		}
	}
	if radarCalls != 1 {
		t.Fatalf("expected 1 SpaceRadar loader call on cache hit, got %d", radarCalls)
	}
	cache.invalidate("radar")
	_, _ = cache.getSpaceRadar(ctx, `c:\users\demo|100`, func(context.Context) (SpaceRadarReport, error) {
		radarCalls++
		return SpaceRadarReport{RootPath: `C:\Users\demo`, ScannedFiles: 43}, nil
	})
	if radarCalls != 2 {
		t.Fatalf("expected invalidate(\"radar\") to force reload, got %d", radarCalls)
	}

	candCalls := 0
	for i := 0; i < 2; i++ {
		cands, err := cache.getTargetCandidates(ctx, func(context.Context) ([]TargetCandidate, error) {
			candCalls++
			return []TargetCandidate{{ID: "c1", Name: "Sample"}}, nil
		})
		if err != nil || len(cands) != 1 {
			t.Fatalf("getTargetCandidates unexpected result: len=%d err=%v", len(cands), err)
		}
	}
	if candCalls != 1 {
		t.Fatalf("expected 1 TargetCandidates loader call, got %d", candCalls)
	}
	cache.invalidate("targetCandidates")
	_, _ = cache.getTargetCandidates(ctx, func(context.Context) ([]TargetCandidate, error) {
		candCalls++
		return []TargetCandidate{{ID: "c2", Name: "Sample2"}}, nil
	})
	if candCalls != 2 {
		t.Fatalf("expected invalidate(\"targetCandidates\") to force reload, got %d", candCalls)
	}
}

func TestWave3DiskIconCacheRoundTrip(t *testing.T) {
	tmpDir := t.TempDir()
	prevOverride := iconDiskCacheDirOverride
	iconDiskCacheDirOverride = tmpDir
	defer func() {
		iconDiskCacheDirOverride = prevOverride
	}()

	missingExe := filepath.Join(tmpDir, "nonexistent-app-wave3.exe")
	route := registerIconRef(missingExe, 0)
	token := route[len(iconRoutePrefix) : len(route)-len(iconRouteSuffix)]
	defer func() {
		iconRefRegistry.Delete(token)
		iconPNGCache.Delete(token)
	}()

	// Pre-populate disk cache and verify serveIconByToken returns it even though missingExe does not exist.
	fakePNG := []byte("\x89PNG\r\n\x1a\nwave3-icon-payload")
	diskPath := filepath.Join(tmpDir, token+".png")
	if err := WriteFileAtomic(diskPath, fakePNG, 0o600); err != nil {
		t.Fatalf("WriteFileAtomic disk icon failed: %v", err)
	}

	got, ok := serveIconByToken(token)
	if !ok || !bytes.Equal(got, fakePNG) {
		t.Fatalf("expected disk-cached icon bytes, got ok=%v len=%d", ok, len(got))
	}

	// Verify async writer persists PNG to disk without blocking.
	token2 := computeIconToken("exe|wave3-async-write-test|0")
	writeIconDiskCacheAsync(token2, fakePNG)
	target2 := filepath.Join(tmpDir, token2+".png")
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if b, err := os.ReadFile(target2); err == nil && bytes.Equal(b, fakePNG) {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("expected writeIconDiskCacheAsync to persist %s within 2s", target2)
}
