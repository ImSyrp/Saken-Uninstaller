//go:build !windows

package system

// IsOnBatteryPower returns false on non-Windows targets.
func IsOnBatteryPower() bool {
	return false
}
