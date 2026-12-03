//go:build !windows

package system

import (
	"context"
	"fmt"
)

// InstallRunValue identifies a Run registry entry captured by the install monitor.
type InstallRunValue struct {
	Key   string
	Value string
}

// InstallSnapshot stores filesystem and registry baseline entries.
type InstallSnapshot struct {
	Folders   map[string]string
	Shortcuts map[string]string
	RegKeys   map[string]string
	RunValues map[string]InstallRunValue
}

// CaptureInstallSnapshot captures a baseline snapshot (Windows only).
func CaptureInstallSnapshot(ctx context.Context) (*InstallSnapshot, error) {
	return &InstallSnapshot{}, fmt.Errorf("install monitor is only supported on Windows")
}

// DiffInstallSnapshots computes deterministic additions between two snapshots.
func DiffInstallSnapshots(before, after *InstallSnapshot, maxItems int) ([]InstallTraceItem, int) {
	return nil, 0
}

// ConvertInstallTraceToLeftovers turns trace entries into cleanable LeftoverItems.
func ConvertInstallTraceToLeftovers(ctx context.Context, trace InstallTraceRecord, settings AppSettings) []LeftoverItem {
	return []LeftoverItem{}
}

// LaunchMonitoredInstaller launches a validated installer executable or MSI package.
func LaunchMonitoredInstaller(installerPath string) error {
	return fmt.Errorf("install monitor is only supported on Windows")
}
