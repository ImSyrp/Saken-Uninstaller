//go:build windows

package system

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	maxSigVerifyCacheEntries = 2048

	wtdUINone              = 2
	wtdRevokeNone          = 0
	wtdChoiceFile          = 1
	wtdStateActionVerify   = 1
	wtdStateActionClose    = 2
	wtdRevocationCheckNone = 0x00000010
	wtdCacheOnlyURL        = 0x00001000

	trustENoSignature       uint32 = 0x800B0100
	trustEProviderUnknown   uint32 = 0x800B0003
	trustESubjectFormUnk    uint32 = 0x800B0111
	certQueryObjectFile            = 1
	certQueryPKCS7Embed            = 1 << 10
	certQueryFormatBinary          = 1 << 1
	cmsgSignerInfoParam            = 6
	certFindSubjectCert            = 0x000B0000
	certNameSimpleDisplay          = 4
	x509AndPKCS7Encoding           = windows.X509_ASN_ENCODING | windows.PKCS_7_ASN_ENCODING
)

var (
	wintrustDLL            = windows.NewLazySystemDLL("wintrust.dll")
	procWinVerifyTrust     = wintrustDLL.NewProc("WinVerifyTrust")
	crypt32TrustDLL        = windows.NewLazySystemDLL("crypt32.dll")
	procCryptQueryObject   = crypt32TrustDLL.NewProc("CryptQueryObject")
	procCryptMsgGetParam   = crypt32TrustDLL.NewProc("CryptMsgGetParam")
	procCryptMsgClose      = crypt32TrustDLL.NewProc("CryptMsgClose")
	procCertGetNameStringW = crypt32TrustDLL.NewProc("CertGetNameStringW")

	winTrustActionGenericVerifyV2 = windows.GUID{
		Data1: 0x00AAC56B,
		Data2: 0xCD44,
		Data3: 0x11d0,
		Data4: [8]byte{0x8C, 0xC2, 0x00, 0xC0, 0x4F, 0xC2, 0x95, 0xEE},
	}

	sigVerifyCache      sync.Map
	sigVerifyCacheCount atomic.Int64
)

type winTrustFileInfo struct {
	cbStruct       uint32
	pcwszFilePath  *uint16
	hFile          windows.Handle
	pgKnownSubject *windows.GUID
}

type winTrustData struct {
	cbStruct            uint32
	pPolicyCallbackData uintptr
	pSIPClientData      uintptr
	dwUIChoice          uint32
	fdwRevocationChecks uint32
	dwUnionChoice       uint32
	pFile               uintptr
	dwStateAction       uint32
	hWVTStateData       uintptr
	pwszURLReference    *uint16
	dwProvFlags         uint32
	dwUIContext         uint32
	pSignatureSettings  uintptr
}

type cmsgSignerInfoHeader struct {
	Version      uint32
	Issuer       windows.CertNameBlob
	SerialNumber windows.CryptIntegerBlob
}

// VerifyFileSignature performs fast offline Win32 Authenticode verification and extracts the leaf signer CN.
func VerifyFileSignature(rawPath string) FileSignatureInfo {
	cleaned := strings.TrimSpace(strings.Trim(rawPath, `"`))
	if cleaned == "" || hasUnsafePathChars(cleaned) || isUNCPath(cleaned) {
		return FileSignatureInfo{}
	}
	expanded := strings.TrimSpace(expandWindowsEnv(cleaned))
	if isUNCPath(expanded) || hasUnsafePathChars(expanded) {
		return FileSignatureInfo{}
	}
	cleaned = filepath.Clean(stripExtendedWinPrefix(expanded))
	if isUNCPath(cleaned) {
		return FileSignatureInfo{}
	}
	info, err := os.Stat(cleaned)
	if err != nil || info.IsDir() || !info.Mode().IsRegular() {
		return FileSignatureInfo{}
	}

	cacheKey := fmt.Sprintf("%s|%d|%d", strings.ToLower(cleaned), info.ModTime().UnixNano(), info.Size())
	if cached, ok := sigVerifyCache.Load(cacheKey); ok {
		return cached.(FileSignatureInfo)
	}

	res := verifyFileSignatureUncached(cleaned)
	if sigVerifyCacheCount.Load() < maxSigVerifyCacheEntries {
		if _, loaded := sigVerifyCache.LoadOrStore(cacheKey, res); !loaded {
			sigVerifyCacheCount.Add(1)
		}
	}
	return res
}

func verifyFileSignatureUncached(cleanedPath string) FileSignatureInfo {
	res := FileSignatureInfo{Path: cleanedPath}
	if procWinVerifyTrust.Find() != nil {
		return res
	}
	pathPtr, err := windows.UTF16PtrFromString(cleanedPath)
	if err != nil {
		return res
	}

	fileInfo := winTrustFileInfo{
		cbStruct:      uint32(unsafe.Sizeof(winTrustFileInfo{})),
		pcwszFilePath: pathPtr,
	}
	data := winTrustData{
		cbStruct:            uint32(unsafe.Sizeof(winTrustData{})),
		dwUIChoice:          wtdUINone,
		fdwRevocationChecks: wtdRevokeNone,
		dwUnionChoice:       wtdChoiceFile,
		pFile:               uintptr(unsafe.Pointer(&fileInfo)),
		dwStateAction:       wtdStateActionVerify,
		dwProvFlags:         wtdRevocationCheckNone | wtdCacheOnlyURL,
	}

	ret, _, _ := procWinVerifyTrust.Call(
		uintptr(windows.InvalidHWND),
		uintptr(unsafe.Pointer(&winTrustActionGenericVerifyV2)),
		uintptr(unsafe.Pointer(&data)),
	)

	// Always release WinVerifyTrust's state allocation after verification.
	data.dwStateAction = wtdStateActionClose
	_, _, _ = procWinVerifyTrust.Call(
		uintptr(windows.InvalidHWND),
		uintptr(unsafe.Pointer(&winTrustActionGenericVerifyV2)),
		uintptr(unsafe.Pointer(&data)),
	)
	runtime.KeepAlive(pathPtr)
	runtime.KeepAlive(&fileInfo)
	runtime.KeepAlive(&data)

	statusCode := uint32(ret)
	switch statusCode {
	case 0:
		res.Status = "signed"
		res.Verified = true
	case trustENoSignature, trustEProviderUnknown, trustESubjectFormUnk:
		res.Status = "unsigned"
	default:
		res.Status = "invalid"
	}

	if res.Status == "signed" || res.Status == "invalid" {
		res.Signer = extractEmbeddedSignerName(pathPtr)
	}
	return res
}

func extractEmbeddedSignerName(pathPtr *uint16) string {
	if procCryptQueryObject.Find() != nil || procCryptMsgGetParam.Find() != nil || procCertGetNameStringW.Find() != nil {
		return ""
	}

	var encoding, contentType, formatType uint32
	var hStore windows.Handle
	var hMsg uintptr
	ok, _, _ := procCryptQueryObject.Call(
		certQueryObjectFile,
		uintptr(unsafe.Pointer(pathPtr)),
		certQueryPKCS7Embed,
		certQueryFormatBinary,
		0,
		uintptr(unsafe.Pointer(&encoding)),
		uintptr(unsafe.Pointer(&contentType)),
		uintptr(unsafe.Pointer(&formatType)),
		uintptr(unsafe.Pointer(&hStore)),
		uintptr(unsafe.Pointer(&hMsg)),
		0,
	)
	runtime.KeepAlive(pathPtr)
	if ok == 0 || hStore == 0 || hMsg == 0 {
		if hStore != 0 {
			_ = windows.CertCloseStore(hStore, 0)
		}
		if hMsg != 0 && procCryptMsgClose.Find() == nil {
			_, _, _ = procCryptMsgClose.Call(hMsg)
		}
		return ""
	}
	defer func() {
		_ = windows.CertCloseStore(hStore, 0)
		if procCryptMsgClose.Find() == nil {
			_, _, _ = procCryptMsgClose.Call(hMsg)
		}
	}()

	var paramSize uint32
	r1, _, _ := procCryptMsgGetParam.Call(hMsg, cmsgSignerInfoParam, 0, 0, uintptr(unsafe.Pointer(&paramSize)))
	if r1 == 0 || paramSize < uint32(unsafe.Sizeof(cmsgSignerInfoHeader{})) || paramSize > 65536 {
		return ""
	}
	buf := make([]byte, paramSize)
	r1, _, _ = procCryptMsgGetParam.Call(hMsg, cmsgSignerInfoParam, 0, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&paramSize)))
	if r1 == 0 || paramSize < uint32(unsafe.Sizeof(cmsgSignerInfoHeader{})) || int(paramSize) > len(buf) {
		runtime.KeepAlive(buf)
		return ""
	}

	si := (*cmsgSignerInfoHeader)(unsafe.Pointer(&buf[0]))
	certInfo := windows.CertInfo{
		Issuer:       si.Issuer,
		SerialNumber: si.SerialNumber,
	}
	certCtx, findErr := windows.CertFindCertificateInStore(
		hStore,
		x509AndPKCS7Encoding,
		0,
		certFindSubjectCert,
		unsafe.Pointer(&certInfo),
		nil,
	)
	runtime.KeepAlive(buf)
	runtime.KeepAlive(&certInfo)
	if findErr != nil || certCtx == nil {
		return ""
	}
	defer func() {
		_ = windows.CertFreeCertificateContext(certCtx)
	}()

	var nameBuf [256]uint16
	nChars, _, _ := procCertGetNameStringW.Call(
		uintptr(unsafe.Pointer(certCtx)),
		certNameSimpleDisplay,
		0,
		0,
		uintptr(unsafe.Pointer(&nameBuf[0])),
		uintptr(len(nameBuf)),
	)
	if nChars <= 1 || int(nChars) > len(nameBuf) {
		return ""
	}
	return strings.TrimSpace(windows.UTF16ToString(nameBuf[:nChars]))
}

func resolveAppSignatureTarget(app InstalledApp) string {
	isValidExe := func(raw string) (string, bool) {
		trimmed := strings.TrimSpace(strings.Trim(raw, `"`))
		if trimmed == "" || hasUnsafePathChars(trimmed) {
			return "", false
		}
		cleaned := filepath.Clean(expandWindowsEnv(trimmed))
		if !strings.EqualFold(filepath.Ext(cleaned), ".exe") {
			return "", false
		}
		base := strings.ToLower(filepath.Base(cleaned))
		switch base {
		case "msiexec.exe", "rundll32.exe", "cmd.exe", "powershell.exe", "pwsh.exe", "explorer.exe", "control.exe":
			return "", false
		}
		info, err := os.Stat(cleaned)
		if err != nil || info.IsDir() || !info.Mode().IsRegular() {
			return "", false
		}
		return cleaned, true
	}

	for _, rawCmd := range []string{app.QuietUninstallString, app.UninstallString} {
		if exe, _ := parseWindowsCommand(rawCmd); exe != "" {
			if p, ok := isValidExe(exe); ok {
				return p
			}
		}
	}

	if iconRaw := strings.TrimSpace(app.DisplayIcon); iconRaw != "" {
		iconPath, _ := parseDisplayIconSpec(iconRaw)
		if p, ok := isValidExe(iconPath); ok {
			return p
		}
	}

	loc := strings.TrimSpace(app.InstallLocation)
	if loc != "" && !isProtectedPath(loc) {
		entries, err := os.ReadDir(loc)
		if err == nil {
			var bestPath string
			var bestSize int64
			checked := 0
			for _, e := range entries {
				if e.IsDir() || !strings.EqualFold(filepath.Ext(e.Name()), ".exe") {
					continue
				}
				checked++
				if checked > 16 {
					break
				}
				cand := filepath.Join(loc, e.Name())
				p, ok := isValidExe(cand)
				if !ok {
					continue
				}
				if info, statErr := e.Info(); statErr == nil && info.Size() > bestSize {
					bestSize = info.Size()
					bestPath = p
				} else if bestPath == "" {
					bestPath = p
				}
			}
			if bestPath != "" {
				return bestPath
			}
		}
	}
	return ""
}

var knownBundlewarePatterns = []struct {
	pattern string
	reason  string
}{
	{"web companion", "Known browser companion / ad-supported software"},
	{"lavasoft", "Known ad-supported companion publisher"},
	{"bytefence", "Known bundled PUP security cleaner"},
	{"segurazo", "Known bundled adware / unwanted security app"},
	{"rav antivirus", "Known bundled endpoint / installer offer"},
	{"rav vpn", "Known bundled VPN offer"},
	{"wave browser", "Known Chromium-based bundled browser"},
	{"onebrowser", "Known bundled browser offer"},
	{"mcafee webadvisor", "Commonly bundled third-party installer offer"},
	{"ask toolbar", "Known bundled browser toolbar"},
	{"mindspark", "Known bundled toolbar / PUP publisher"},
	{"opencandy", "Known adware / bundleware offer"},
	{"installcore", "Known bundleware wrapper framework"},
	{"ccleaner browser", "Commonly co-installed bundled browser"},
	{"avast secure browser", "Commonly co-installed bundled browser"},
	{"avg secure browser", "Commonly co-installed bundled browser"},
	{"driver updater", "Potentially unwanted third-party driver updater"},
	{"driver booster", "Commonly bundled / upsell driver utility"},
	{"registry cleaner", "Potentially unwanted registry optimizer"},
	{"pc optimizer", "Potentially unwanted system optimizer"},
	{"yahoo powered", "Known bundled search hijacker / offer"},
}

func classifyKnownBundlePattern(app InstalledApp) (bool, string) {
	haystack := strings.ToLower(strings.TrimSpace(app.Name + " " + app.Publisher))
	if haystack == "" {
		return false, ""
	}
	for _, rule := range knownBundlewarePatterns {
		if strings.Contains(haystack, rule.pattern) {
			return true, rule.reason
		}
	}
	return false, ""
}

func collectAppInstallTimestamps(apps []InstalledApp) map[string]int64 {
	times := make(map[string]int64, len(apps))
	for _, app := range apps {
		var ts int64
		if loc := strings.TrimSpace(app.InstallLocation); loc != "" && !isProtectedPath(loc) {
			if info, err := os.Stat(loc); err == nil {
				ts = info.ModTime().Unix()
			}
		}
		if ts == 0 {
			if target := resolveAppSignatureTarget(app); target != "" {
				if info, err := os.Stat(target); err == nil {
					ts = info.ModTime().Unix()
				}
			}
		}
		if ts > 0 {
			times[app.ID] = ts
		}
	}
	return times
}

func isTrustedCoInstallCompanion(app InstalledApp) bool {
	if app.IsSystemComponent || app.SignatureStatus == "signed" {
		return true
	}
	switch strings.ToLower(strings.TrimSpace(app.Source)) {
	case "steam", "epic", "gog", "oculus", "chocolatey", "scoop":
		return true
	}
	combined := strings.ToLower(app.Name + " " + app.Publisher)
	return strings.Contains(combined, "microsoft") ||
		strings.Contains(combined, "visual c++") ||
		strings.Contains(combined, ".net ") ||
		strings.Contains(combined, "windows sdk") ||
		strings.Contains(combined, "directx")
}

// ApplyCoInstallBundleHeuristics flags unsigned or unverified apps installed within ±120s of a different-publisher setup.
func ApplyCoInstallBundleHeuristics(apps []InstalledApp, installTimes map[string]int64) []string {
	if len(apps) < 2 || len(installTimes) == 0 {
		return nil
	}

	const coInstallWindowSec int64 = 120
	var newlyFlaggedIDs []string

	for i := range apps {
		app := &apps[i]
		if app.BundleFlag || isTrustedCoInstallCompanion(*app) {
			continue
		}
		t1 := installTimes[app.ID]
		if t1 <= 0 {
			continue
		}
		normPub1 := strings.ToLower(cleanVendorName(app.Publisher))
		var companionName string
		var companionDiff int64
		sameVendorInWindow := false

		for j := range apps {
			if i == j || apps[j].IsSystemComponent {
				continue
			}
			t2 := installTimes[apps[j].ID]
			if t2 <= 0 {
				continue
			}
			diff := t1 - t2
			if diff < 0 {
				diff = -diff
			}
			if diff > coInstallWindowSec {
				continue
			}
			normPub2 := strings.ToLower(cleanVendorName(apps[j].Publisher))
			if normPub1 != "" && normPub2 != "" && normPub1 == normPub2 {
				sameVendorInWindow = true
				break
			}
			if companionName == "" && !apps[j].BundleFlag {
				companionName = apps[j].Name
				companionDiff = diff
			}
		}
		if sameVendorInWindow || companionName == "" {
			continue
		}
		app.BundleFlag = true
		app.BundleReason = fmt.Sprintf("Co-installed alongside %s within %.0f minutes", companionName, math.Max(1, float64(companionDiff)/60.0))
		newlyFlaggedIDs = append(newlyFlaggedIDs, app.ID)
	}
	return newlyFlaggedIDs
}
