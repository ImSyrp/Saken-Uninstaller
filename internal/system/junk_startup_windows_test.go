//go:build windows

package system

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestStartupApprovedEncoding(t *testing.T) {
	if !isStartupApprovedEnabled(nil) {
		t.Fatal("empty StartupApproved value should default to enabled")
	}

	enabledPayload := encodeStartupApproved(true, time.Now())
	if len(enabledPayload) != 12 {
		t.Fatalf("expected 12-byte payload, got %d", len(enabledPayload))
	}
	if !isStartupApprovedEnabled(enabledPayload) {
		t.Fatal("expected enabled payload to decode as enabled")
	}

	disabledPayload := encodeStartupApproved(false, time.Now())
	if len(disabledPayload) != 12 {
		t.Fatalf("expected 12-byte payload, got %d", len(disabledPayload))
	}
	if isStartupApprovedEnabled(disabledPayload) {
		t.Fatal("expected disabled payload to decode as disabled")
	}

	if isStartupApprovedEnabled([]byte{0x07, 0, 0, 0}) {
		t.Fatal("expected odd flag 0x07 to decode as disabled")
	}
}

func TestBrowserCacheDiscoveryOnlyReturnsCacheDirs(t *testing.T) {
	tmpRoot := t.TempDir()
	cacheDir := filepath.Join(tmpRoot, "Default", "Cache", "Cache_Data")
	gpuDir := filepath.Join(tmpRoot, "Profile 1", "GPUCache")
	cookiesDir := filepath.Join(tmpRoot, "Default", "Cookies")

	for _, dir := range []string{cacheDir, gpuDir, cookiesDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", dir, err)
		}
	}

	art := collectChromiumArtifacts(tmpRoot, tmpRoot, false)
	if len(art.cacheDirs) != 2 {
		t.Fatalf("expected 2 cache dirs, got %d: %v", len(art.cacheDirs), art.cacheDirs)
	}
	if len(art.cookieFiles) != 0 {
		t.Fatalf("expected 0 cookie files (Cookies is a dir here), got %v", art.cookieFiles)
	}

	for _, p := range art.cacheDirs {
		lower := strings.ToLower(p)
		if strings.Contains(lower, "cookies") {
			t.Fatalf("must never include cookies directory: %s", p)
		}
		if filepath.Base(p) == "Default" || filepath.Base(p) == "Profile 1" {
			t.Fatalf("must never include profile root directory: %s", p)
		}
	}
}

func TestScanJunkSmoke(t *testing.T) {
	provider := NewProvider()
	categories, err := provider.ScanJunk(context.Background())
	if err != nil {
		t.Fatalf("ScanJunk returned error: %v", err)
	}
	if len(categories) == 0 {
		t.Fatal("expected non-empty junk categories slice")
	}

	hasRecycle := false
	for _, cat := range categories {
		if cat.ID == "" {
			t.Error("category ID must not be empty")
		}
		if cat.ID == "recycle_bin" {
			hasRecycle = true
		}
	}
	if !hasRecycle {
		t.Error("expected recycle_bin category in ScanJunk results")
	}
}

func TestGetStartupItemsSmoke(t *testing.T) {
	provider := NewProvider()
	items, err := provider.GetStartupItems(context.Background())
	if err != nil {
		t.Fatalf("GetStartupItems returned error: %v", err)
	}
	if items == nil {
		t.Fatal("expected non-nil startup items slice")
	}
}
