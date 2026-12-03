package main

import (
	"fmt"
	"strings"
)

const webView2DownloadURL = "https://go.microsoft.com/fwlink/p/?LinkId=2124703"

func isWebView2StartupError(err error) bool {
	if err == nil {
		return false
	}
	low := strings.ToLower(err.Error())
	for _, token := range []string{"webview2", "webview", "msedgewebview", "wv2", "edge"} {
		if strings.Contains(low, token) {
			return true
		}
	}
	return false
}

func formatStartupErrorDialog(err error) (title string, message string, offerWebView2Download bool) {
	detail := "Unknown error"
	if err != nil {
		if trimmed := strings.TrimSpace(err.Error()); trimmed != "" {
			detail = trimmed
		}
	}

	if isWebView2StartupError(err) {
		title = "Saken Uninstaller — WebView2 Runtime Required"
		message = fmt.Sprintf(
			"Saken Uninstaller could not initialize its desktop interface because Microsoft Edge WebView2 Runtime is missing, disabled, or damaged.\n\n"+
				"Details:\n%s\n\n"+
				"Click Yes to open the official Microsoft WebView2 Runtime download page.",
			detail,
		)
		return title, message, true
	}

	title = "Saken Uninstaller — Failed to Start"
	message = fmt.Sprintf(
		"Saken Uninstaller encountered a fatal error during startup and cannot open.\n\n"+
			"Details:\n%s\n\n"+
			"Tip: Verify WebView2 Runtime availability, folder write permissions, or whether security software blocked startup.",
		detail,
	)
	return title, message, false
}
