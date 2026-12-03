//go:build windows

package system

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/sys/windows"
)

// WriteFileAtomic writes data to a temporary file in the destination directory and replaces target atomically.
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
		return fmt.Errorf("create temp file: %w", err)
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

	fromPtr, err := windows.UTF16PtrFromString(tmpPath)
	if err != nil {
		return err
	}
	toPtr, err := windows.UTF16PtrFromString(cleanPath)
	if err != nil {
		return err
	}

	const flags = windows.MOVEFILE_REPLACE_EXISTING | windows.MOVEFILE_WRITE_THROUGH
	var moveErr error
	for attempt := 0; attempt < 3; attempt++ {
		moveErr = windows.MoveFileEx(fromPtr, toPtr, flags)
		if moveErr == nil {
			cleanupTmp = false
			return nil
		}
		if !errors.Is(moveErr, windows.ERROR_SHARING_VIOLATION) && !errors.Is(moveErr, windows.ERROR_ACCESS_DENIED) {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	return moveErr
}

// SystemRegeditPath resolves regedit.exe inside the Windows root directory.
func SystemRegeditPath() string {
	return systemExePath("regedit.exe", "regedit.exe")
}

// SystemExplorerPath resolves explorer.exe inside the Windows root directory.
func SystemExplorerPath() string {
	return systemExePath("explorer.exe", "explorer.exe")
}

// WaitForProcessExit waits up to timeout for pid to exit (used during UAC relaunch handoff).
func WaitForProcessExit(pid int, timeout time.Duration) {
	if pid <= 0 || pid == os.Getpid() || timeout <= 0 {
		return
	}
	h, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(pid))
	if err != nil {
		return
	}
	defer windows.CloseHandle(h)
	_, _ = windows.WaitForSingleObject(h, uint32(timeout.Milliseconds()))
}

// FilterSafeIncludedFolders deduplicates paths and drops relative, unsafe, or OS-protected entries.
func FilterSafeIncludedFolders(paths []string) []string {
	out := make([]string, 0, len(paths))
	seen := make(map[string]struct{}, len(paths))
	for _, raw := range paths {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" || hasUnsafePathChars(trimmed) {
			continue
		}
		clean := filepath.Clean(stripExtendedWinPrefix(trimmed))
		if !filepath.IsAbs(clean) || isProtectedPath(clean) {
			continue
		}
		norm := normalizeWinPath(clean)
		if norm == "" {
			continue
		}
		if _, dup := seen[norm]; dup {
			continue
		}
		seen[norm] = struct{}{}
		out = append(out, clean)
	}
	return out
}

// FilterSafePortableFolders deduplicates custom portable root paths and rejects drive roots or system folders.
func FilterSafePortableFolders(paths []string) []string {
	out := make([]string, 0, len(paths))
	seen := make(map[string]struct{}, len(paths))
	for _, raw := range paths {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" || hasUnsafePathChars(trimmed) {
			continue
		}
		clean := filepath.Clean(stripExtendedWinPrefix(trimmed))
		if !filepath.IsAbs(clean) || filepath.Dir(clean) == clean || isProtectedPath(clean) {
			continue
		}
		vol := filepath.VolumeName(clean)
		rest := strings.TrimPrefix(clean, vol)
		if strings.ContainsAny(rest, `<>:"|?*`) {
			continue
		}
		lower := strings.ToLower(clean)
		winDir := strings.ToLower(windowsRootDir())
		if strings.HasPrefix(lower, winDir+`\`) || lower == winDir {
			continue
		}
		skipOS := false
		for _, envVar := range []string{"ProgramFiles", "ProgramFiles(x86)", "ProgramW6432"} {
			if val := strings.TrimSpace(os.Getenv(envVar)); val != "" {
				if strings.EqualFold(clean, filepath.Clean(val)) || strings.HasPrefix(lower, strings.ToLower(filepath.Clean(val))+`\`) {
					skipOS = true
					break
				}
			}
		}
		if skipOS {
			continue
		}
		norm := normalizeWinPath(clean)
		if norm == "" {
			continue
		}
		if _, dup := seen[norm]; dup {
			continue
		}
		seen[norm] = struct{}{}
		out = append(out, clean)
	}
	return out
}
