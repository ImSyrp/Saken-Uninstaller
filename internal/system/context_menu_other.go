//go:build !windows

package system

import "context"

// ListContextMenuItems returns ErrUnsupportedPlatform on non-Windows hosts.
func ListContextMenuItems(_ context.Context) ([]ContextMenuItem, error) {
	return nil, ErrUnsupportedPlatform
}

// SetContextMenuItemEnabled returns ErrUnsupportedPlatform on non-Windows hosts.
func SetContextMenuItemEnabled(_ ContextMenuItem, _ bool) error {
	return ErrUnsupportedPlatform
}

// RemoveContextMenuItem returns ErrUnsupportedPlatform on non-Windows hosts.
func RemoveContextMenuItem(_ ContextMenuItem, _ string) (string, error) {
	return "", ErrUnsupportedPlatform
}
