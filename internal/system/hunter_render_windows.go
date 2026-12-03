//go:build windows

package system

import (
	"fmt"
	"math"
	"runtime"
	"strings"
	"syscall"
	"unsafe"
)

func packWinPoint(pt winPoint) uintptr {
	return uintptr(uint32(pt.X)) | (uintptr(uint32(pt.Y)) << 32)
}

func rgbColor(r, g, b uint8) uint32 {
	return uint32(r) | (uint32(g) << 8) | (uint32(b) << 16)
}

func clampTooltipPosition(cursor winPoint, tipW, tipH int32, work winRect) winPoint {
	const offset int32 = 22
	x := cursor.X + offset
	y := cursor.Y + offset
	if x+tipW > work.Right-8 {
		x = cursor.X - tipW - offset
	}
	if y+tipH > work.Bottom-8 {
		y = cursor.Y - tipH - offset
	}
	if x < work.Left+8 {
		x = work.Left + 8
	}
	if y < work.Top+8 {
		y = work.Top + 8
	}
	return winPoint{X: x, Y: y}
}

func (s *hunterSession) showOrUpdateTooltip(target *hunterTarget, pt winPoint) {
	tipHwnd := s.getTooltipHwnd()
	if tipHwnd == 0 {
		return
	}
	s.tipLock.Lock()
	copyTarget := *target
	s.tipTarget = &copyTarget
	s.tipVisible = true
	s.tipLock.Unlock()

	s.positionTooltipNear(pt)
	_, _, _ = procInvalidateRect.Call(tipHwnd, 0, 0)
}

func (s *hunterSession) positionTooltipNear(pt winPoint) {
	tipHwnd := s.getTooltipHwnd()
	if tipHwnd == 0 {
		return
	}
	work := winRect{Left: 0, Top: 0, Right: 1920, Bottom: 1080}
	if w, _, _ := procGetSystemMetrics.Call(smCxScreen); w > 0 {
		work.Right = int32(w)
	}
	if h, _, _ := procGetSystemMetrics.Call(smCyScreen); h > 0 {
		work.Bottom = int32(h)
	}
	if hMon, _, _ := procMonitorFromPoint.Call(packWinPoint(pt), monitorDefault); hMon != 0 {
		var mi monitorInfo
		mi.CbSize = uint32(unsafe.Sizeof(mi))
		if ok, _, _ := procGetMonitorInfoW.Call(hMon, uintptr(unsafe.Pointer(&mi))); ok != 0 {
			work = mi.RcWork
		}
	}

	pos := clampTooltipPosition(pt, hunterTooltipW, hunterTooltipH, work)
	_, _, _ = procSetWindowPos.Call(
		tipHwnd,
		hwndTopMost,
		uintptr(pos.X),
		uintptr(pos.Y),
		hunterTooltipW,
		hunterTooltipH,
		swpNoActivate|swpShowWindow,
	)
}

func (s *hunterSession) hideTooltip() {
	s.tipLock.Lock()
	wasVisible := s.tipVisible
	s.tipTarget = nil
	s.tipVisible = false
	s.tipLock.Unlock()

	tipHwnd := s.getTooltipHwnd()
	if wasVisible && tipHwnd != 0 {
		_, _, _ = procShowWindow.Call(tipHwnd, swHide)
	}
}

func (s *hunterSession) paintTooltip(hdc uintptr) {
	s.tipLock.RLock()
	target := s.tipTarget
	s.tipLock.RUnlock()

	rc := winRect{Left: 0, Top: 0, Right: hunterTooltipW, Bottom: hunterTooltipH}
	bgBrush, _, _ := procCreateSolidBrush.Call(uintptr(rgbColor(18, 18, 21)))
	if bgBrush != 0 {
		_, _, _ = procFillRect.Call(hdc, uintptr(unsafe.Pointer(&rc)), bgBrush)
		_, _, _ = procDeleteObject.Call(bgBrush)
	}
	borderBrush, _, _ := procCreateSolidBrush.Call(uintptr(rgbColor(16, 185, 129)))
	if borderBrush != 0 {
		_, _, _ = procFrameRect.Call(hdc, uintptr(unsafe.Pointer(&rc)), borderBrush)
		_, _, _ = procDeleteObject.Call(borderBrush)
	}

	if target == nil {
		return
	}

	_, _, _ = procSetBkMode.Call(hdc, transparentMode)
	uiFace, _ := syscall.UTF16PtrFromString("Segoe UI")
	monoFace, _ := syscall.UTF16PtrFromString("Consolas")

	fontTitle, _, _ := procCreateFontW.Call(^uintptr(13), 0, 0, 0, fwSemibold, 0, 0, 0, defaultCharset, 0, 0, 0, 0, uintptr(unsafe.Pointer(uiFace)))
	fontMono, _, _ := procCreateFontW.Call(^uintptr(11), 0, 0, 0, fwNormal, 0, 0, 0, defaultCharset, 0, 0, 0, 0, uintptr(unsafe.Pointer(monoFace)))
	fontSub, _, _ := procCreateFontW.Call(^uintptr(11), 0, 0, 0, fwNormal, 0, 0, 0, defaultCharset, 0, 0, 0, 0, uintptr(unsafe.Pointer(uiFace)))
	runtime.KeepAlive(uiFace)
	runtime.KeepAlive(monoFace)

	var oldFont uintptr
	defer func() {
		if oldFont != 0 {
			_, _, _ = procSelectObject.Call(hdc, oldFont)
		}
		if fontTitle != 0 {
			_, _, _ = procDeleteObject.Call(fontTitle)
		}
		if fontMono != 0 {
			_, _, _ = procDeleteObject.Call(fontMono)
		}
		if fontSub != 0 {
			_, _, _ = procDeleteObject.Call(fontSub)
		}
	}()

	drawLine := func(font uintptr, color uint32, text string, top, bottom int32, flags uintptr) {
		if font != 0 {
			prev, _, _ := procSelectObject.Call(hdc, font)
			if oldFont == 0 && prev != 0 {
				oldFont = prev
			}
		}
		_, _, _ = procSetTextColor.Call(hdc, uintptr(color))
		textPtr, _ := syscall.UTF16PtrFromString(text)
		textRc := winRect{Left: 10, Top: top, Right: hunterTooltipW - 10, Bottom: bottom}
		_, _, _ = procDrawTextW.Call(hdc, uintptr(unsafe.Pointer(textPtr)), ^uintptr(0), uintptr(unsafe.Pointer(&textRc)), flags)
		runtime.KeepAlive(textPtr)
	}

	strs := s.getStrings()
	line1 := fmt.Sprintf("%s: %s", strs.TooltipTarget, target.Name)
	drawLine(fontTitle, rgbColor(52, 211, 153), line1, 8, 28, dtLeft|dtSingleLine|dtEndEllipsis|dtNoPrefix)
	drawLine(fontMono, rgbColor(228, 228, 231), target.ExePath, 29, 47, dtLeft|dtSingleLine|dtPathEllipsis|dtNoPrefix)
	drawLine(fontSub, rgbColor(161, 161, 170), formatHunterTooltipSubline(target), 49, 66, dtLeft|dtSingleLine|dtEndEllipsis|dtNoPrefix)
}

func formatHunterTooltipSubline(target *hunterTarget) string {
	if target == nil {
		return ""
	}
	pub := strings.TrimSpace(target.Publisher)
	if target.PID > 0 {
		if pub != "" {
			return fmt.Sprintf("PID %d · %s", target.PID, pub)
		}
		return fmt.Sprintf("PID %d", target.PID)
	}
	return pub
}

// renderReticlePixels renders a premultiplied BGRA circular crosshair icon with transparent corners.
func renderReticlePixels(w, h int, locked bool, opacityPct int) []byte {
	if opacityPct <= 0 || opacityPct > 100 {
		opacityPct = 100
	}
	opacityScale := float64(opacityPct) / 100.0

	buf := make([]byte, w*h*4)
	cx := float64(w)/2.0 - 0.5
	cy := float64(h)/2.0 - 0.5
	outerR := float64(w)/2.0 - 1.5
	ringWidth := 2.4
	innerR := outerR - ringWidth

	ringR, ringG, ringB := 16.0, 185.0, 129.0
	if locked {
		ringR, ringG, ringB = 52.0, 211.0, 153.0
	}

	const samples = 4
	invSamplesSq := 1.0 / float64(samples*samples)

	for py := 0; py < h; py++ {
		for px := 0; px < w; px++ {
			var accR, accG, accB, accA float64
			for sy := 0; sy < samples; sy++ {
				fy := float64(py) + (float64(sy)+0.5)/float64(samples) - 0.5
				dy := fy - cy
				for sx := 0; sx < samples; sx++ {
					fx := float64(px) + (float64(sx)+0.5)/float64(samples) - 0.5
					dx := fx - cx
					dist := math.Hypot(dx, dy)

					var sr, sg, sb, sa float64
					if dist <= outerR+1.0 && dist > outerR {
						// Subtle dark outer halo for contrast on bright backgrounds.
						sa = 0.45 * (1.0 - (dist - outerR))
						sr, sg, sb = 9, 9, 11
					} else if dist <= outerR && dist >= innerR {
						sr, sg, sb, sa = ringR, ringG, ringB, 0.98
					} else if dist < innerR {
						// Translucent dark interior + crosshair ticks + center dot.
						sr, sg, sb, sa = 9, 9, 11, 0.78
						absX := math.Abs(dx)
						absY := math.Abs(dy)
						onVertTick := absX <= 1.0 && absY >= 5.0 && absY <= innerR-2.5
						onHorzTick := absY <= 1.0 && absX >= 5.0 && absX <= innerR-2.5
						onCenterDot := dist <= 2.2
						onInnerHairRing := math.Abs(dist-11.5) <= 0.65 && (absX > 3.0 && absY > 3.0)
						if onVertTick || onHorzTick || onCenterDot {
							sr, sg, sb, sa = ringR, ringG, ringB, 0.96
						} else if onInnerHairRing {
							sr, sg, sb, sa = ringR, ringG, ringB, 0.42
						}
					}

					sa *= opacityScale
					accR += sr * sa
					accG += sg * sa
					accB += sb * sa
					accA += sa
				}
			}

			a := clampByte(accA * invSamplesSq * 255.0)
			// Clamp premultiplied channels to <= alpha.
			r := clampByte(math.Min(accR*invSamplesSq, float64(a)))
			g := clampByte(math.Min(accG*invSamplesSq, float64(a)))
			b := clampByte(math.Min(accB*invSamplesSq, float64(a)))

			off := (py*w + px) * 4
			buf[off+0] = b
			buf[off+1] = g
			buf[off+2] = r
			buf[off+3] = a
		}
	}
	return buf
}

func clampByte(v float64) byte {
	if v <= 0 {
		return 0
	}
	if v >= 255 {
		return 255
	}
	return byte(math.Round(v))
}

func (s *hunterSession) updateReticleSurface(locked bool) bool {
	if s.reticleHwnd == 0 {
		return false
	}

	pixels := renderReticlePixels(hunterReticleSize, hunterReticleSize, locked, s.opacityPct)

	var bi bitmapInfo32
	bi.Header = winBitmapInfoHeader{
		biSize:        uint32(unsafe.Sizeof(winBitmapInfoHeader{})),
		biWidth:       hunterReticleSize,
		biHeight:      -hunterReticleSize, // top-down DIB
		biPlanes:      1,
		biBitCount:    32,
		biCompression: 0, // BI_RGB
	}

	hdcScreen, _, _ := procGetDC.Call(0)
	if hdcScreen != 0 {
		defer procReleaseDC.Call(0, hdcScreen)
	}

	hdcMem, _, _ := procCreateCompatibleDC.Call(hdcScreen)
	if hdcMem == 0 {
		return false
	}
	defer procDeleteDC.Call(hdcMem)

	var bitsPtr unsafe.Pointer
	hBmp, _, _ := procCreateDIBSection.Call(
		hdcMem,
		uintptr(unsafe.Pointer(&bi)),
		dibRGBColors,
		uintptr(unsafe.Pointer(&bitsPtr)),
		0,
		0,
	)
	if hBmp == 0 || bitsPtr == nil {
		return false
	}
	defer procDeleteObject.Call(hBmp)

	dst := unsafe.Slice((*byte)(bitsPtr), len(pixels))
	copy(dst, pixels)

	oldBmp, _, _ := procSelectObject.Call(hdcMem, hBmp)
	defer procSelectObject.Call(hdcMem, oldBmp)
	_, _, _ = procGdiFlush.Call()

	dstPt := winPoint{X: s.posX, Y: s.posY}
	var rc winRect
	if gotRc, _, _ := procGetWindowRect.Call(s.reticleHwnd, uintptr(unsafe.Pointer(&rc))); gotRc != 0 {
		dstPt = winPoint{X: rc.Left, Y: rc.Top}
	}

	sz := winSize{CX: hunterReticleSize, CY: hunterReticleSize}
	srcPt := winPoint{X: 0, Y: 0}
	// Opacity is baked directly into premultiplied pixel alpha for consistent DWM composition across Windows builds.
	blend := blendFunction{
		BlendOp:             acSrcOver,
		BlendFlags:          0,
		SourceConstantAlpha: 255,
		AlphaFormat:         acSrcAlpha,
	}

	ok, _, _ := procUpdateLayeredWindow.Call(
		s.reticleHwnd,
		hdcScreen,
		uintptr(unsafe.Pointer(&dstPt)),
		uintptr(unsafe.Pointer(&sz)),
		hdcMem,
		uintptr(unsafe.Pointer(&srcPt)),
		0,
		uintptr(unsafe.Pointer(&blend)),
		ulwAlpha,
	)
	return ok != 0
}
