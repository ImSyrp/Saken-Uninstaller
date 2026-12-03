//go:build windows

package system

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestIconAssetMiddlewareServesAndRejectsInvalidTokens(t *testing.T) {
	explorer := filepath.Join(windowsRootDir(), "explorer.exe")
	urlPath := registerIconRef(explorer, 0)
	if !strings.HasPrefix(urlPath, "/saken-icon/") || !strings.HasSuffix(urlPath, ".png") {
		t.Fatalf("unexpected icon URL: %q", urlPath)
	}

	calledNext := false
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calledNext = true
		w.WriteHeader(http.StatusTeapot)
	})
	handler := IconAssetMiddleware()(next)

	// Valid registered icon token serves PNG.
	req := httptest.NewRequest(http.MethodGet, urlPath, nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if calledNext {
		t.Fatal("expected icon middleware to intercept /saken-icon/ request")
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for registered icon, got %d", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "image/png" {
		t.Fatalf("expected Content-Type image/png, got %q", ct)
	}
	if !bytes.HasPrefix(rec.Body.Bytes(), []byte{0x89, 'P', 'N', 'G'}) {
		t.Fatal("expected valid PNG signature in response body")
	}

	// Invalid / traversal / unknown tokens return 404.
	for _, bad := range []string{
		"/saken-icon/../secret.png",
		"/saken-icon/nothextoken12345.png",
		"/saken-icon/0123456789abcdef.png",
	} {
		recBad := httptest.NewRecorder()
		handler.ServeHTTP(recBad, httptest.NewRequest(http.MethodGet, bad, nil))
		if recBad.Code != http.StatusNotFound {
			t.Fatalf("expected 404 for %q, got %d", bad, recBad.Code)
		}
	}

	// Non-icon paths pass through to next handler.
	recPass := httptest.NewRecorder()
	handler.ServeHTTP(recPass, httptest.NewRequest(http.MethodGet, "/assets/app.js", nil))
	if !calledNext || recPass.Code != http.StatusTeapot {
		t.Fatalf("expected non-icon route to delegate to next handler, calledNext=%v code=%d", calledNext, recPass.Code)
	}
}

func TestFlightGroupCoalescesConcurrentCalls(t *testing.T) {
	var fg flightGroup[int]
	var runs atomic.Int32
	gate := make(chan struct{})

	const callers = 8
	var wg sync.WaitGroup
	results := make([]int, callers)

	for i := 0; i < callers; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			val, err := fg.Do(context.Background(), "shared", func(context.Context) (int, error) {
				runs.Add(1)
				<-gate
				return 42, nil
			})
			if err != nil {
				t.Errorf("unexpected error: %v", err)
			}
			results[idx] = val
		}(i)
	}

	time.Sleep(25 * time.Millisecond)
	close(gate)
	wg.Wait()

	if got := runs.Load(); got != 1 {
		t.Fatalf("expected flightGroup to execute loader once, ran %d times", got)
	}
	for i, v := range results {
		if v != 42 {
			t.Fatalf("caller %d got %d, want 42", i, v)
		}
	}
}

func TestSystemCacheTTLAndInvalidation(t *testing.T) {
	c := newSystemCache()
	var loads atomic.Int32

	loader := func(context.Context) ([]StartupItem, error) {
		loads.Add(1)
		return []StartupItem{{ID: "item1", Name: "Example"}}, nil
	}

	first, err := c.getStartupItems(context.Background(), loader)
	if err != nil || len(first) != 1 {
		t.Fatalf("first load failed: %v", err)
	}
	// Mutate caller slice to verify cache returns clones.
	first[0].Name = "Mutated"

	second, err := c.getStartupItems(context.Background(), loader)
	if err != nil || len(second) != 1 {
		t.Fatalf("second load failed: %v", err)
	}
	if second[0].Name != "Example" {
		t.Fatalf("expected cached clone isolation, got %q", second[0].Name)
	}
	if loads.Load() != 1 {
		t.Fatalf("expected 1 loader invocation before invalidation, got %d", loads.Load())
	}

	c.invalidate("startup")
	_, err = c.getStartupItems(context.Background(), loader)
	if err != nil {
		t.Fatalf("reload after invalidate failed: %v", err)
	}
	if loads.Load() != 2 {
		t.Fatalf("expected 2 loader invocations after invalidation, got %d", loads.Load())
	}
}

func TestGetInstalledAppsFastReturnsQuicklyWithLazyIcons(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	provider := NewProvider()
	var patchCount atomic.Int64
	apps, err := provider.GetInstalledAppsFast(ctx, func(batch []AppEnrichPatch) {
		patchCount.Add(int64(len(batch)))
	})
	if err != nil {
		t.Fatalf("GetInstalledAppsFast failed: %v", err)
	}
	if len(apps) == 0 {
		t.Skip("no installed apps found on host")
	}

	foundLazyIcon := false
	for _, app := range apps {
		if strings.HasPrefix(app.IconDataURI, "data:image/") {
			t.Fatalf("expected lazy icon URL instead of inline data URI for %s", app.Name)
		}
		if strings.HasPrefix(app.IconDataURI, "/saken-icon/") {
			foundLazyIcon = true
		}
	}
	if !foundLazyIcon {
		t.Fatal("expected at least one /saken-icon/ lazy icon URL in fast response")
	}
}

func BenchmarkRegisterIconRef(b *testing.B) {
	explorer := filepath.Join(windowsRootDir(), "explorer.exe")
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		_ = registerIconRef(explorer, 0)
	}
}

func BenchmarkIconHTTPHandlerCached(b *testing.B) {
	explorer := filepath.Join(windowsRootDir(), "explorer.exe")
	urlPath := registerIconRef(explorer, 0)
	handler := IconHTTPHandler()
	req := httptest.NewRequest(http.MethodGet, urlPath, nil)

	// Warm memory PNG cache.
	warmRec := httptest.NewRecorder()
	handler.ServeHTTP(warmRec, req)
	if warmRec.Code != http.StatusOK {
		b.Fatalf("warmup expected 200, got %d", warmRec.Code)
	}

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
	}
}

func BenchmarkGetInstalledAppsFast(b *testing.B) {
	ctx := context.Background()
	settings := DefaultSettings()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		if _, _, err := listInstalledAppsFast(ctx, settings); err != nil {
			b.Fatalf("listInstalledAppsFast: %v", err)
		}
	}
}
