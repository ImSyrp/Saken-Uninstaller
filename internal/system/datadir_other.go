//go:build !windows

package system

import (
	"os"
	"path/filepath"
	"strings"
)

// ResolveAppDataDir resolves Saken's persistent configuration and data directory on non-Windows hosts.
func ResolveAppDataDir() string {
	if configDir, err := os.UserConfigDir(); err == nil && strings.TrimSpace(configDir) != "" {
		dir := filepath.Join(configDir, "Saken")
		if os.MkdirAll(dir, 0o755) == nil {
			return dir
		}
	}
	if exePath, err := os.Executable(); err == nil && strings.TrimSpace(exePath) != "" {
		return filepath.Dir(exePath)
	}
	return "."
}
