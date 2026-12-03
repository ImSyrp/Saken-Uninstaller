//go:build windows

package system

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user32IconDLL           = windows.NewLazySystemDLL("user32.dll")
	procPrivateExtractIcons = user32IconDLL.NewProc("PrivateExtractIconsW")
	procLoadImageW          = user32IconDLL.NewProc("LoadImageW")
	procGetIconInfo         = user32IconDLL.NewProc("GetIconInfo")
	procDestroyIcon         = user32IconDLL.NewProc("DestroyIcon")

	gdi32DLL               = windows.NewLazySystemDLL("gdi32.dll")
	procCreateCompatibleDC = gdi32DLL.NewProc("CreateCompatibleDC")
	procDeleteDC           = gdi32DLL.NewProc("DeleteDC")
	procDeleteObject       = gdi32DLL.NewProc("DeleteObject")
	procGetObjectW         = gdi32DLL.NewProc("GetObjectW")
	procGetDIBits          = gdi32DLL.NewProc("GetDIBits")
)

var iconDataCache sync.Map

type winIconInfo struct {
	fIcon    int32
	xHotspot uint32
	yHotspot uint32
	hbmMask  uintptr
	hbmColor uintptr
}

type winBitmap struct {
	bmType       int32
	bmWidth      int32
	bmHeight     int32
	bmWidthBytes int32
	bmPlanes     uint16
	bmBitsPixel  uint16
	bmBits       uintptr
}

type winBitmapInfoHeader struct {
	biSize          uint32
	biWidth         int32
	biHeight        int32
	biPlanes        uint16
	biBitCount      uint16
	biCompression   uint32
	biSizeImage     uint32
	biXPelsPerMeter int32
	biYPelsPerMeter int32
	biClrUsed       uint32
	biClrImportant  uint32
}

func parseDisplayIconSpec(raw string) (string, int) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", 0
	}

	if strings.HasPrefix(trimmed, `"`) {
		if end := strings.Index(trimmed[1:], `"`); end >= 0 {
			path := strings.TrimSpace(trimmed[1 : 1+end])
			rest := strings.TrimSpace(trimmed[2+end:])
			idx := 0
			if strings.HasPrefix(rest, ",") {
				if parsed, err := strconv.Atoi(strings.TrimSpace(rest[1:])); err == nil {
					idx = parsed
				}
			}
			return expandWindowsEnv(path), idx
		}
	}

	if comma := strings.LastIndex(trimmed, ","); comma > 0 {
		candidateIdx := strings.TrimSpace(trimmed[comma+1:])
		if parsed, err := strconv.Atoi(candidateIdx); err == nil {
			path := strings.TrimSpace(strings.Trim(trimmed[:comma], `"`))
			return expandWindowsEnv(path), parsed
		}
	}

	return expandWindowsEnv(strings.Trim(trimmed, `"`)), 0
}

func resolveAppIconSpec(app InstalledApp) (string, int) {
	if app.DisplayIcon != "" {
		path, idx := parseDisplayIconSpec(app.DisplayIcon)
		if !isUNCPath(path) {
			if info, err := os.Stat(path); err == nil && !info.IsDir() {
				return path, idx
			}
		}
	}

	if app.UninstallString != "" {
		exe, _ := parseWindowsCommand(app.UninstallString)
		exe = expandWindowsEnv(exe)
		base := strings.ToLower(filepath.Base(exe))
		if !isUNCPath(exe) && base != "msiexec.exe" && base != "msiexec" && base != "rundll32.exe" && base != "cmd.exe" {
			if info, err := os.Stat(exe); err == nil && !info.IsDir() {
				return exe, 0
			}
		}
	}

	if app.InstallLocation != "" && !isUNCPath(app.InstallLocation) && !isProtectedPath(app.InstallLocation) {
		if entries, err := os.ReadDir(app.InstallLocation); err == nil {
			for _, entry := range entries {
				if entry.IsDir() {
					continue
				}
				name := strings.ToLower(entry.Name())
				if !strings.HasSuffix(name, ".exe") {
					continue
				}
				if isHelperExeName(name) {
					continue
				}
				return filepath.Join(app.InstallLocation, entry.Name()), 0
			}
		}
	}

	return "", 0
}

func isHelperExeName(lowerName string) bool {
	for _, skip := range []string{"unins", "uninstall", "setup", "update", "updater", "crash", "vc_redist", "elevate"} {
		if strings.Contains(lowerName, skip) {
			return true
		}
	}
	return false
}

func extractIconDataURI(path string, index int) string {
	if strings.TrimSpace(path) == "" {
		return ""
	}
	cacheKey := strings.ToLower(filepath.Clean(path)) + "|" + strconv.Itoa(index)
	if cached, ok := iconDataCache.Load(cacheKey); ok {
		return cached.(string)
	}

	dataURI := renderIconDataURI(path, index)
	iconDataCache.Store(cacheKey, dataURI)
	return dataURI
}

func renderIconDataURI(path string, index int) string {
	pngBytes, ok := renderIconPNG(path, index)
	if !ok || len(pngBytes) == 0 {
		return ""
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(pngBytes)
}

func renderIconPNG(path string, index int) ([]byte, bool) {
	pathPtr, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return nil, false
	}

	var hIcon uintptr
	var iconID uint32
	ret, _, _ := procPrivateExtractIcons.Call(
		uintptr(unsafe.Pointer(pathPtr)),
		uintptr(int32(index)),
		32,
		32,
		uintptr(unsafe.Pointer(&hIcon)),
		uintptr(unsafe.Pointer(&iconID)),
		1,
		0,
	)

	if (ret == 0 || hIcon == 0) && index != 0 {
		ret, _, _ = procPrivateExtractIcons.Call(
			uintptr(unsafe.Pointer(pathPtr)),
			0,
			32,
			32,
			uintptr(unsafe.Pointer(&hIcon)),
			uintptr(unsafe.Pointer(&iconID)),
			1,
			0,
		)
	}

	if (ret == 0 || hIcon == 0) && strings.EqualFold(filepath.Ext(path), ".ico") {
		const (
			imageIcon      = 1
			lrLoadFromFile = 0x0010
		)
		hIcon, _, _ = procLoadImageW.Call(0, uintptr(unsafe.Pointer(pathPtr)), imageIcon, 32, 32, lrLoadFromFile)
	}

	if hIcon == 0 {
		return nil, false
	}
	defer procDestroyIcon.Call(hIcon)

	var ii winIconInfo
	ok, _, _ := procGetIconInfo.Call(hIcon, uintptr(unsafe.Pointer(&ii)))
	if ok == 0 {
		return nil, false
	}
	if ii.hbmMask != 0 {
		defer procDeleteObject.Call(ii.hbmMask)
	}
	if ii.hbmColor != 0 {
		defer procDeleteObject.Call(ii.hbmColor)
	}
	if ii.hbmColor == 0 {
		return nil, false
	}

	var bmp winBitmap
	if r, _, _ := procGetObjectW.Call(ii.hbmColor, unsafe.Sizeof(bmp), uintptr(unsafe.Pointer(&bmp))); r == 0 {
		return nil, false
	}
	w, h := int(bmp.bmWidth), int(bmp.bmHeight)
	if w <= 0 || h <= 0 || w > 256 || h > 256 {
		return nil, false
	}

	hdc, _, _ := procCreateCompatibleDC.Call(0)
	if hdc == 0 {
		return nil, false
	}
	defer procDeleteDC.Call(hdc)

	colorPix := readBitmapBGRA(hdc, ii.hbmColor, w, h)
	if len(colorPix) != w*h*4 {
		return nil, false
	}

	hasAlpha := false
	for i := 3; i < len(colorPix); i += 4 {
		if colorPix[i] != 0 {
			hasAlpha = true
			break
		}
	}

	var maskPix []byte
	if !hasAlpha && ii.hbmMask != 0 {
		maskPix = readBitmapBGRA(hdc, ii.hbmMask, w, h)
	}

	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for i := 0; i < w*h; i++ {
		off := i * 4
		alpha := colorPix[off+3]
		if !hasAlpha {
			if len(maskPix) == len(colorPix) && maskPix[off] != 0 {
				alpha = 0
			} else {
				alpha = 255
			}
		}
		img.Pix[off+0] = colorPix[off+2]
		img.Pix[off+1] = colorPix[off+1]
		img.Pix[off+2] = colorPix[off+0]
		img.Pix[off+3] = alpha
	}

	var encoded bytes.Buffer
	encoder := png.Encoder{CompressionLevel: png.BestSpeed}
	if err := encoder.Encode(&encoded, img); err != nil {
		return nil, false
	}
	return encoded.Bytes(), true
}

func readBitmapBGRA(hdc, hBitmap uintptr, width, height int) []byte {
	var bi winBitmapInfoHeader
	bi.biSize = uint32(unsafe.Sizeof(bi))
	bi.biWidth = int32(width)
	bi.biHeight = -int32(height) // top-down DIB
	bi.biPlanes = 1
	bi.biBitCount = 32
	bi.biCompression = 0 // BI_RGB

	buf := make([]byte, width*height*4)
	lines, _, _ := procGetDIBits.Call(
		hdc,
		hBitmap,
		0,
		uintptr(height),
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(unsafe.Pointer(&bi)),
		0, // DIB_RGB_COLORS
	)
	if lines == 0 {
		return nil
	}
	return buf
}
