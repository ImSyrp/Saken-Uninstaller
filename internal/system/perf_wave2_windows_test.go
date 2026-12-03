//go:build windows

package system

import (
	"context"
	"sync"
	"testing"
	"time"
)

func TestScanDevGamingCachesParallelMatchesSpecs(t *testing.T) {
	cats, err := scanDevGamingCaches(context.Background(), DefaultSettings())
	if err != nil {
		t.Fatalf("scanDevGamingCaches failed: %v", err)
	}
	for i := 1; i < len(cats); i++ {
		if cats[i-1].SizeBytes < cats[i].SizeBytes {
			t.Fatalf("expected descending size sort: idx %d (%d) < idx %d (%d)", i-1, cats[i-1].SizeBytes, i, cats[i].SizeBytes)
		}
	}
}

func TestWave2SessionCachesAndInvalidation(t *testing.T) {
	cache := newSystemCache()
	ctx := context.Background()

	featCalls := 0
	for i := 0; i < 2; i++ {
		res, err := cache.getWindowsFeatures(ctx, func(context.Context) ([]WindowsFeature, error) {
			featCalls++
			return []WindowsFeature{{Name: "HyperV"}}, nil
		})
		if err != nil || len(res) != 1 {
			t.Fatalf("getWindowsFeatures: len=%d err=%v", len(res), err)
		}
	}
	if featCalls != 1 {
		t.Fatalf("expected 1 feature loader call, got %d", featCalls)
	}
	cache.invalidate("windowsFeatures")
	_, _ = cache.getWindowsFeatures(ctx, func(context.Context) ([]WindowsFeature, error) {
		featCalls++
		return []WindowsFeature{{Name: "HyperV"}}, nil
	})
	if featCalls != 2 {
		t.Fatalf("expected invalidate(\"windowsFeatures\") to reload, got %d", featCalls)
	}

	updCalls := 0
	_, _ = cache.getWindowsUpdates(ctx, func(context.Context) ([]WindowsUpdateItem, error) {
		updCalls++
		return []WindowsUpdateItem{{HotFixID: "KB5000001"}}, nil
	})
	_, _ = cache.getWindowsUpdates(ctx, func(context.Context) ([]WindowsUpdateItem, error) {
		updCalls++
		return nil, nil
	})
	if updCalls != 1 {
		t.Fatalf("expected 1 update loader call, got %d", updCalls)
	}

	junkCalls := 0
	_, _ = cache.getSystemJunk(ctx, func(context.Context) ([]JunkCategory, error) {
		junkCalls++
		return []JunkCategory{{ID: "temp"}}, nil
	})
	_, _ = cache.getSystemJunk(ctx, func(context.Context) ([]JunkCategory, error) {
		junkCalls++
		return nil, nil
	})
	if junkCalls != 1 {
		t.Fatalf("expected 1 systemJunk loader call, got %d", junkCalls)
	}
	cache.invalidate("junk")
	_, _ = cache.getSystemJunk(ctx, func(context.Context) ([]JunkCategory, error) {
		junkCalls++
		return []JunkCategory{{ID: "temp"}}, nil
	})
	if junkCalls != 2 {
		t.Fatalf("expected invalidate(\"junk\") to reload, got %d", junkCalls)
	}

	orphansCalls := 0
	_, _ = cache.getOrphanedFolders(ctx, func(context.Context) ([]OrphanedFolderItem, error) {
		orphansCalls++
		return []OrphanedFolderItem{{ID: "orph1"}}, nil
	})
	_, _ = cache.getOrphanedFolders(ctx, func(context.Context) ([]OrphanedFolderItem, error) {
		orphansCalls++
		return nil, nil
	})
	if orphansCalls != 1 {
		t.Fatalf("expected 1 orphans loader call, got %d", orphansCalls)
	}

	diagCalls := 0
	_, _ = cache.getDiagnostics(ctx, func(context.Context) (DiagnosticReport, error) {
		diagCalls++
		return DiagnosticReport{Score: 95}, nil
	})
	_, _ = cache.getDiagnostics(ctx, func(context.Context) (DiagnosticReport, error) {
		diagCalls++
		return DiagnosticReport{}, nil
	})
	if diagCalls != 1 {
		t.Fatalf("expected 1 diagnostics loader call, got %d", diagCalls)
	}
	cache.invalidate("diagnostics")
	_, _ = cache.getDiagnostics(ctx, func(context.Context) (DiagnosticReport, error) {
		diagCalls++
		return DiagnosticReport{Score: 96}, nil
	})
	if diagCalls != 2 {
		t.Fatalf("expected invalidate(\"diagnostics\") to reload, got %d", diagCalls)
	}
}

func TestGetWindowsAppsFastStreamsSizes(t *testing.T) {
	prov := NewProvider().(*windowsProvider)
	var mu sync.Mutex
	var patchCount int
	doneCh := make(chan struct{}, 1)

	apps, err := prov.GetWindowsAppsFast(context.Background(), func(batch []WindowsAppSizePatch) {
		mu.Lock()
		patchCount += len(batch)
		mu.Unlock()
		select {
		case doneCh <- struct{}{}:
		default:
		}
	})
	if err != nil {
		t.Fatalf("GetWindowsAppsFast failed: %v", err)
	}
	if len(apps) == 0 {
		t.Fatalf("expected at least 1 Windows Store app")
	}

	needSizing := false
	for _, a := range apps {
		if a.SizeBytes == 0 && a.InstallLocation != "" && !isProtectedPath(a.InstallLocation) {
			needSizing = true
			break
		}
	}
	if needSizing {
		select {
		case <-doneCh:
		case <-time.After(10 * time.Second):
			t.Fatalf("timed out waiting for background UWP size patches")
		}
	}

	// Second call should hit warm cache instantaneously.
	cachedApps, err := prov.GetWindowsApps(context.Background())
	if err != nil || len(cachedApps) != len(apps) {
		t.Fatalf("warm GetWindowsApps mismatch: len=%d want=%d err=%v", len(cachedApps), len(apps), err)
	}
}

func BenchmarkListWindowsFeaturesFastWMI(b *testing.B) {
	ctx := context.Background()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := listWindowsFeatures(ctx); err != nil {
			b.Fatalf("listWindowsFeatures: %v", err)
		}
	}
}
