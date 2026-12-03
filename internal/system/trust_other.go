//go:build !windows

package system

// VerifyFileSignature reports executable digital signature status (Windows only).
func VerifyFileSignature(rawPath string) FileSignatureInfo {
	return FileSignatureInfo{Path: rawPath}
}

// ApplyCoInstallBundleHeuristics flags suspicious co-installed apps (Windows only).
func ApplyCoInstallBundleHeuristics(apps []InstalledApp, installTimes map[string]int64) []string {
	return nil
}
