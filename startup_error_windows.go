//go:build windows

package main

import (
	"fmt"
	"os"
	"syscall"
	"unsafe"
)

const (
	mbOK            = 0x00000000
	mbYesNo         = 0x00000004
	mbIconError     = 0x00000010
	mbSetForeground = 0x00010000
	idYes           = 6
	swShowNormal    = 1
)

// Lazy-loaded only on fatal startup errors to preserve zero overhead on normal launches.
func reportStartupError(err error) {
	if err == nil {
		return
	}
	fmt.Fprintf(os.Stderr, "Saken Uninstaller startup error: %v\n", err)

	title, message, offerWebView2Download := formatStartupErrorDialog(err)
	titlePtr, titleErr := syscall.UTF16PtrFromString(title)
	msgPtr, msgErr := syscall.UTF16PtrFromString(message)
	if titleErr != nil || msgErr != nil {
		return
	}

	flags := uintptr(mbOK | mbIconError | mbSetForeground)
	if offerWebView2Download {
		flags = uintptr(mbYesNo | mbIconError | mbSetForeground)
	}

	user32 := syscall.NewLazyDLL("user32.dll")
	msgBox := user32.NewProc("MessageBoxW")
	ret, _, _ := msgBox.Call(
		0,
		uintptr(unsafe.Pointer(msgPtr)),
		uintptr(unsafe.Pointer(titlePtr)),
		flags,
	)

	if offerWebView2Download && ret == idYes {
		openStartupHelpURL(webView2DownloadURL)
	}
}

func openStartupHelpURL(rawURL string) {
	verbPtr, verbErr := syscall.UTF16PtrFromString("open")
	urlPtr, urlErr := syscall.UTF16PtrFromString(rawURL)
	if verbErr != nil || urlErr != nil {
		return
	}
	shell32 := syscall.NewLazyDLL("shell32.dll")
	shellExec := shell32.NewProc("ShellExecuteW")
	_, _, _ = shellExec.Call(
		0,
		uintptr(unsafe.Pointer(verbPtr)),
		uintptr(unsafe.Pointer(urlPtr)),
		0,
		0,
		swShowNormal,
	)
}
