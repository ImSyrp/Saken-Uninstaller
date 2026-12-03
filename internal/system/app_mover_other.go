//go:build !windows

package system

import "context"

// ListDriveVolumes returns ErrUnsupportedPlatform on non-Windows hosts.
func ListDriveVolumes() ([]DriveVolumeInfo, error) {
	return nil, ErrUnsupportedPlatform
}

// CheckJunctionHealth always returns false on non-Windows hosts.
func CheckJunctionHealth(_, _ string) bool {
	return false
}

// PreviewAppMove reports unsupported OS on non-Windows hosts.
func PreviewAppMove(req AppMoveRequest) AppMovePreview {
	return AppMovePreview{
		AppName:     req.AppName,
		SourcePath:  req.SourcePath,
		CanMove:     false,
		BlockReason: ErrUnsupportedPlatform.Error(),
	}
}

// MoveAppFolder returns ErrUnsupportedPlatform on non-Windows hosts.
func MoveAppFolder(_ context.Context, _ AppMoveRequest, _ func(AppMoveProgressEvent)) (AppMoveResult, error) {
	return AppMoveResult{}, ErrUnsupportedPlatform
}

// RestoreMovedApp returns ErrUnsupportedPlatform on non-Windows hosts.
func RestoreMovedApp(_ context.Context, _ MovedAppRecord, _ bool, _ func(AppMoveProgressEvent)) (AppMoveResult, error) {
	return AppMoveResult{}, ErrUnsupportedPlatform
}
