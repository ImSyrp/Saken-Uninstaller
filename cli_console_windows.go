//go:build windows

package main

import (
	"os"

	"golang.org/x/sys/windows"
)

const attachParentProcessPID = ^uint32(0)

var procAttachConsole = windows.NewLazySystemDLL("kernel32.dll").NewProc("AttachConsole")

// attachParentConsoleIfNeeded attaches GUI-subsystem saken.exe to its parent CMD/PowerShell console
// when stdout is not already redirected to a pipe or file.
func attachParentConsoleIfNeeded() {
	if h, err := windows.GetStdHandle(windows.STD_OUTPUT_HANDLE); err == nil && h != 0 && h != windows.InvalidHandle {
		return
	}
	ret, _, _ := procAttachConsole.Call(uintptr(attachParentProcessPID))
	if ret == 0 {
		return
	}
	if out, err := os.OpenFile("CONOUT$", os.O_WRONLY, 0); err == nil {
		os.Stdout = out
		os.Stderr = out
	}
}
