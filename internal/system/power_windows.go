//go:build windows

package system

import "unsafe"

type systemPowerStatus struct {
	ACLineStatus        byte
	BatteryFlag         byte
	BatteryLifePercent  byte
	SystemStatusFlag    byte
	BatteryLifeTime     uint32
	BatteryFullLifeTime uint32
}

var procGetSystemPowerStatus = kernel32MemDLL.NewProc("GetSystemPowerStatus")

// IsOnBatteryPower reports true when the host is running on battery without AC power connected.
func IsOnBatteryPower() bool {
	if procGetSystemPowerStatus.Find() != nil {
		return false
	}
	var st systemPowerStatus
	ret, _, _ := procGetSystemPowerStatus.Call(uintptr(unsafe.Pointer(&st)))
	if ret == 0 {
		return false
	}
	return st.ACLineStatus == 0
}
