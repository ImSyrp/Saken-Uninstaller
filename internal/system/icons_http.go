package system

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	iconRoutePrefix        = "/saken-icon/"
	iconRouteSuffix        = ".png"
	iconTokenHexLen        = 16
	maxIconRefEntries      = 8192
	maxIconPNGCacheEntries = 1024
	maxIconPNGFileBytes    = 512 * 1024
	iconDiskCacheMaxAge    = 14 * 24 * time.Hour
)

type iconKind uint8

const (
	iconKindExe iconKind = iota
	iconKindPNGFile
)

type iconRefEntry struct {
	kind  iconKind
	path  string
	index int
}

type iconInflightCall struct {
	done chan struct{}
	data []byte
	ok   bool
}

var (
	iconRefRegistry   sync.Map
	iconRefCount      atomic.Int64
	iconPNGCache      sync.Map
	iconPNGCacheCount atomic.Int64

	iconFlightMu    sync.Mutex
	iconFlightCalls = make(map[string]*iconInflightCall)

	iconDiskDirOnce          sync.Once
	iconDiskDirResolved      string
	iconDiskCacheDirOverride string
	iconDiskWriteSem         = make(chan struct{}, 4)
)

func computeIconToken(canonicalKey string) string {
	sum := sha256.Sum256([]byte(canonicalKey))
	return hex.EncodeToString(sum[:8])
}

func registerIconRef(path string, index int) string {
	trimmed := strings.TrimSpace(path)
	if trimmed == "" || isUNCPath(trimmed) || hasUnsafePathChars(trimmed) {
		return ""
	}
	cleaned := filepath.Clean(trimmed)
	if isUNCPath(cleaned) || hasUnsafePathChars(cleaned) {
		return ""
	}
	canonical := fmt.Sprintf("exe|%s|%d", strings.ToLower(cleaned), index)
	token := computeIconToken(canonical)
	if _, loaded := iconRefRegistry.Load(token); !loaded {
		if iconRefCount.Load() < maxIconRefEntries {
			if _, existed := iconRefRegistry.LoadOrStore(token, iconRefEntry{
				kind:  iconKindExe,
				path:  cleaned,
				index: index,
			}); !existed {
				iconRefCount.Add(1)
			}
		}
	}
	return iconRoutePrefix + token + iconRouteSuffix
}

func registerIconFileRef(pngPath string) string {
	trimmed := strings.TrimSpace(pngPath)
	if trimmed == "" || isUNCPath(trimmed) || hasUnsafePathChars(trimmed) {
		return ""
	}
	cleaned := filepath.Clean(trimmed)
	if isUNCPath(cleaned) || hasUnsafePathChars(cleaned) {
		return ""
	}
	canonical := "png|" + strings.ToLower(cleaned)
	token := computeIconToken(canonical)
	if _, loaded := iconRefRegistry.Load(token); !loaded {
		if iconRefCount.Load() < maxIconRefEntries {
			if _, existed := iconRefRegistry.LoadOrStore(token, iconRefEntry{
				kind: iconKindPNGFile,
				path: cleaned,
			}); !existed {
				iconRefCount.Add(1)
			}
		}
	}
	return iconRoutePrefix + token + iconRouteSuffix
}

func isValidIconToken(token string) bool {
	if len(token) != iconTokenHexLen {
		return false
	}
	for i := 0; i < len(token); i++ {
		c := token[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return false
		}
	}
	return true
}

func iconDiskCacheDir() string {
	if strings.TrimSpace(iconDiskCacheDirOverride) != "" {
		return filepath.Clean(iconDiskCacheDirOverride)
	}
	iconDiskDirOnce.Do(func() {
		baseDir, err := os.UserCacheDir()
		if err != nil || strings.TrimSpace(baseDir) == "" {
			return
		}
		iconDiskDirResolved = filepath.Join(baseDir, "Saken", "icon-cache", "v1")
	})
	return iconDiskDirResolved
}

func iconDiskCacheFilePath(token string) string {
	if !isValidIconToken(token) {
		return ""
	}
	dir := iconDiskCacheDir()
	if dir == "" {
		return ""
	}
	return filepath.Join(dir, token+iconRouteSuffix)
}

func isValidPNGBytes(data []byte) bool {
	return len(data) >= 8 && string(data[:8]) == "\x89PNG\r\n\x1a\n"
}

func readIconDiskCache(token string) ([]byte, bool) {
	filePath := iconDiskCacheFilePath(token)
	if filePath == "" || isUNCPath(filePath) || hasUnsafePathChars(filePath) {
		return nil, false
	}
	info, err := os.Lstat(toExtendedWinPath(filePath))
	if err != nil || !info.Mode().IsRegular() || isReparseOrSymlinkMode(info.Mode()) || isPathReparsePoint(filePath) || info.Size() <= 0 || info.Size() > maxIconPNGFileBytes {
		return nil, false
	}
	if time.Since(info.ModTime()) > iconDiskCacheMaxAge {
		return nil, false
	}
	data, err := os.ReadFile(toExtendedWinPath(filePath))
	if err != nil || !isValidPNGBytes(data) {
		return nil, false
	}
	return data, true
}

func writeIconDiskCacheAsync(token string, pngBytes []byte) {
	if len(pngBytes) == 0 || len(pngBytes) > maxIconPNGFileBytes {
		return
	}
	filePath := iconDiskCacheFilePath(token)
	if filePath == "" {
		return
	}
	payload := make([]byte, len(pngBytes))
	copy(payload, pngBytes)

	select {
	case iconDiskWriteSem <- struct{}{}:
		go func() {
			defer func() { <-iconDiskWriteSem }()
			_ = WriteFileAtomic(filePath, payload, 0o600)
		}()
	default:
		// Skip disk persistence if writer queue is saturated so HTTP serving stays unblocked.
	}
}

func loadIconBytesSingleflight(token string, loader func() ([]byte, bool)) ([]byte, bool) {
	iconFlightMu.Lock()
	if call, exists := iconFlightCalls[token]; exists {
		iconFlightMu.Unlock()
		<-call.done
		return call.data, call.ok
	}
	call := &iconInflightCall{done: make(chan struct{})}
	iconFlightCalls[token] = call
	iconFlightMu.Unlock()

	call.data, call.ok = loader()
	close(call.done)

	iconFlightMu.Lock()
	delete(iconFlightCalls, token)
	iconFlightMu.Unlock()

	return call.data, call.ok
}

func serveIconByToken(token string) ([]byte, bool) {
	if cached, ok := iconPNGCache.Load(token); ok {
		data := cached.([]byte)
		return data, len(data) > 0
	}

	rawEntry, exists := iconRefRegistry.Load(token)
	if !exists {
		return nil, false
	}
	entry := rawEntry.(iconRefEntry)

	return loadIconBytesSingleflight(token, func() ([]byte, bool) {
		if cached, ok := iconPNGCache.Load(token); ok {
			data := cached.([]byte)
			return data, len(data) > 0
		}

		var pngBytes []byte
		var ok bool
		switch entry.kind {
		case iconKindPNGFile:
			if !isUNCPath(entry.path) && !hasUnsafePathChars(entry.path) {
				if info, err := os.Lstat(toExtendedWinPath(entry.path)); err == nil && info.Mode().IsRegular() && !isReparseOrSymlinkMode(info.Mode()) && !isPathReparsePoint(entry.path) && info.Size() > 0 && info.Size() <= maxIconPNGFileBytes {
					if data, readErr := os.ReadFile(toExtendedWinPath(entry.path)); readErr == nil && isValidPNGBytes(data) {
						pngBytes = data
						ok = true
					}
				}
			}
		case iconKindExe:
			if isUNCPath(entry.path) || hasUnsafePathChars(entry.path) {
				break
			}
			if diskData, hit := readIconDiskCache(token); hit {
				pngBytes = diskData
				ok = true
			} else {
				pngBytes, ok = renderIconPNG(entry.path, entry.index)
				if ok && len(pngBytes) > 0 {
					writeIconDiskCacheAsync(token, pngBytes)
				}
			}
		}

		if !ok {
			pngBytes = nil
		}
		if iconPNGCacheCount.Load() < maxIconPNGCacheEntries {
			if _, loaded := iconPNGCache.LoadOrStore(token, pngBytes); !loaded {
				iconPNGCacheCount.Add(1)
			}
		}
		return pngBytes, ok && len(pngBytes) > 0
	})
}

// IconHTTPHandler serves registered PNG icons on /saken-icon/<token>.png.
func IconHTTPHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if !strings.HasPrefix(r.URL.Path, iconRoutePrefix) || !strings.HasSuffix(r.URL.Path, iconRouteSuffix) {
			http.NotFound(w, r)
			return
		}
		token := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, iconRoutePrefix), iconRouteSuffix)
		if !isValidIconToken(token) {
			http.NotFound(w, r)
			return
		}
		pngBytes, ok := serveIconByToken(token)
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "public, max-age=86400, immutable")
		w.WriteHeader(http.StatusOK)
		if r.Method != http.MethodHead {
			_, _ = w.Write(pngBytes)
		}
	})
}

// IconAssetMiddleware intercepts /saken-icon/ requests before static asset lookup.
func IconAssetMiddleware() func(http.Handler) http.Handler {
	iconHandler := IconHTTPHandler()
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if strings.HasPrefix(r.URL.Path, iconRoutePrefix) {
				iconHandler.ServeHTTP(w, r)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
