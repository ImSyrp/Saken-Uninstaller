//go:build windows

package system

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
)

var (
	appDataDirOnce sync.Once
	appDataDirVal  string
)

// ResolveAppDataDir resolves Saken's persistent configuration and data directory.
// Installer/OS-managed locations always store data in %LOCALAPPDATA%\Saken across privilege levels
// to avoid split-brain configuration, while standalone portable folders store side-by-side when writable.
func ResolveAppDataDir() string {
	appDataDirOnce.Do(func() {
		exePath, err := os.Executable()
		if err != nil {
			exePath = ""
		}
		appDataDirVal = resolveAppDataDirFor(
			exePath,
			os.Getenv("LOCALAPPDATA"),
			isManagedInstallLocation(filepath.Dir(exePath), os.Getenv("LOCALAPPDATA")),
			probeWritableDir,
		)
	})
	return appDataDirVal
}

func probeWritableDir(dir string) bool {
	probe, err := os.CreateTemp(dir, ".saken-write-*")
	if err != nil {
		return false
	}
	probeName := probe.Name()
	_ = probe.Close()
	_ = os.Remove(probeName)
	return true
}

func isManagedInstallLocation(exeDir, localAppData string) bool {
	normExe := normalizeWinPath(exeDir)
	if normExe == "" {
		return false
	}
	var managedRoots []string
	for _, envVar := range []string{"ProgramFiles", "ProgramFiles(x86)", "SystemRoot"} {
		if norm := normalizeWinPath(os.Getenv(envVar)); norm != "" {
			managedRoots = append(managedRoots, norm)
		}
	}
	if local := strings.TrimSpace(localAppData); local != "" {
		if norm := normalizeWinPath(filepath.Join(local, "Programs")); norm != "" {
			managedRoots = append(managedRoots, norm)
		}
	}
	for _, root := range managedRoots {
		if normExe == root || strings.HasPrefix(normExe, root+`\`) {
			return true
		}
	}
	return false
}

func resolveAppDataDirFor(exePath, localAppData string, isManagedInstall bool, writableProbe func(string) bool) string {
	localFallback := ""
	if trimmedLocal := strings.TrimSpace(localAppData); trimmedLocal != "" {
		localFallback = filepath.Join(trimmedLocal, "Saken")
	}

	cleanExe := strings.TrimSpace(exePath)
	if cleanExe == "" {
		if localFallback != "" && os.MkdirAll(localFallback, 0o755) == nil {
			return localFallback
		}
		return "."
	}

	exeDir := filepath.Dir(cleanExe)
	if isManagedInstall {
		if localFallback != "" && os.MkdirAll(localFallback, 0o755) == nil {
			return localFallback
		}
	} else if writableProbe != nil && writableProbe(exeDir) {
		return exeDir
	}

	if localFallback != "" && os.MkdirAll(localFallback, 0o755) == nil {
		return localFallback
	}
	return exeDir
}
