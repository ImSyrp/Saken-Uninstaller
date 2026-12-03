//go:build !windows

package system

import "context"

// ListScheduledTasks returns ErrUnsupportedPlatform on non-Windows hosts.
func ListScheduledTasks(_ context.Context) ([]ScheduledTaskItem, error) {
	return nil, ErrUnsupportedPlatform
}

// ListScheduledTasksReport returns ErrUnsupportedPlatform on non-Windows hosts.
func ListScheduledTasksReport(_ context.Context) (ScheduledTaskScanResult, error) {
	return ScheduledTaskScanResult{}, ErrUnsupportedPlatform
}

// SetScheduledTaskEnabled returns ErrUnsupportedPlatform on non-Windows hosts.
func SetScheduledTaskEnabled(_ context.Context, _ string, _ bool) error {
	return ErrUnsupportedPlatform
}

// DeleteScheduledTask returns ErrUnsupportedPlatform on non-Windows hosts.
func DeleteScheduledTask(_ context.Context, _ string, _ string) (string, error) {
	return "", ErrUnsupportedPlatform
}
