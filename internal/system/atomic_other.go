//go:build !windows

package system

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type otherWhitelistFile struct {
	IgnoredFolders        []string `json:"ignoredFolders"`
	WhitelistedStartupIDs []string `json:"whitelistedStartupIds,omitempty"`
}

// WriteFileAtomic writes data to a temporary file in the destination directory and renames it over path.
func WriteFileAtomic(path string, data []byte, perm os.FileMode) error {
	cleanPath := filepath.Clean(strings.TrimSpace(path))
	if cleanPath == "" || cleanPath == "." {
		return errors.New("empty destination file path")
	}

	dir := filepath.Dir(cleanPath)
	if dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	} else {
		dir = "."
	}

	tmpFile, err := os.CreateTemp(dir, ".saken-tmp-*")
	if err != nil {
		return err
	}
	tmpPath := tmpFile.Name()
	cleanupTmp := true
	defer func() {
		if cleanupTmp {
			_ = os.Remove(tmpPath)
		}
	}()

	if perm != 0 {
		_ = tmpFile.Chmod(perm)
	}
	if _, err := tmpFile.Write(data); err != nil {
		_ = tmpFile.Close()
		return err
	}
	if err := tmpFile.Sync(); err != nil {
		_ = tmpFile.Close()
		return err
	}
	if err := tmpFile.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, cleanPath); err != nil {
		return err
	}
	cleanupTmp = false
	return nil
}

// SystemRegeditPath returns the fallback executable name on non-Windows hosts.
func SystemRegeditPath() string {
	return "regedit.exe"
}

// SystemExplorerPath returns the fallback executable name on non-Windows hosts.
func SystemExplorerPath() string {
	return "explorer.exe"
}

// WaitForProcessExit is a no-op stub on non-Windows hosts.
func WaitForProcessExit(pid int, timeout time.Duration) {}

// CleanupStaleSQLiteTempDirs is a no-op stub on non-Windows hosts.
func CleanupStaleSQLiteTempDirs() {}

// FilterSafeIncludedFolders trims and deduplicates folder entries.
func FilterSafeIncludedFolders(paths []string) []string {
	out := make([]string, 0, len(paths))
	seen := make(map[string]struct{}, len(paths))
	for _, raw := range paths {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			continue
		}
		key := strings.ToLower(trimmed)
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, trimmed)
	}
	return out
}

// FilterSafePortableFolders trims and deduplicates custom portable root paths on non-Windows hosts.
func FilterSafePortableFolders(paths []string) []string {
	return FilterSafeIncludedFolders(paths)
}

// ReadWhitelistSnapshot reads ignored folders and whitelisted startup IDs from disk.
func ReadWhitelistSnapshot(filePath string) ([]string, []string) {
	raw, err := os.ReadFile(filePath)
	if err != nil {
		return []string{}, []string{}
	}
	var parsed otherWhitelistFile
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return []string{}, []string{}
	}
	return FilterSafeIncludedFolders(parsed.IgnoredFolders), FilterSafeIncludedFolders(parsed.WhitelistedStartupIDs)
}

// WriteWhitelistSnapshot writes ignored folders and whitelisted startup IDs atomically.
func WriteWhitelistSnapshot(filePath string, ignoredFolders, startupIDs []string) error {
	payload := otherWhitelistFile{
		IgnoredFolders:        FilterSafeIncludedFolders(ignoredFolders),
		WhitelistedStartupIDs: FilterSafeIncludedFolders(startupIDs),
	}
	raw, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return err
	}
	return WriteFileAtomic(filePath, raw, 0o600)
}
