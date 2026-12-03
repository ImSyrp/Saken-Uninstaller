//go:build !windows

package system

import "context"

// SyncAutoPilotScheduledTask is unsupported outside Windows.
func SyncAutoPilotScheduledTask(_ context.Context, _ string, _ AutoPilotConfig) error {
	return ErrUnsupportedPlatform
}

// DeleteAutoPilotTask is unsupported outside Windows.
func DeleteAutoPilotTask(_ context.Context) error {
	return ErrUnsupportedPlatform
}

// SetAutoPilotTaskPaused is unsupported outside Windows.
func SetAutoPilotTaskPaused(_ context.Context, _ bool) error {
	return ErrUnsupportedPlatform
}

// StopAutoPilotTask is unsupported outside Windows.
func StopAutoPilotTask(_ context.Context) error {
	return ErrUnsupportedPlatform
}

// QueryAutoPilotTaskStatus returns empty task metadata outside Windows.
func QueryAutoPilotTaskStatus(_ context.Context, _ string) (bool, bool, bool) {
	return false, false, false
}
