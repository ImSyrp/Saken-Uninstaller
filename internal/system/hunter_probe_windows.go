//go:build windows

package system

import (
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

type hunterChildSearch struct {
	parentPID uint32
	ownPID    uint32
	foundPID  uint32
	foundExe  string
}

var (
	hunterChildMu    sync.Mutex
	hunterChildState *hunterChildSearch
)

func (s *hunterSession) beginDrag(hwnd uintptr) {
	var pt winPoint
	_, _, _ = procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))

	s.dragging = true
	s.dragMoved = false
	s.downPt = pt
	s.dragStartX = s.posX
	s.dragStartY = s.posY
	s.dragLockedRing = false
	s.currentTarget = nil
	s.desktopSnap = nil
	s.lastProbeAt = time.Time{}

	_, _, _ = procSetCapture.Call(hwnd)
	_, _, _ = procSetWindowLongPtrW.Call(hwnd, gwlExStyle, s.currentExStyle(true))
	crossCur, _, _ := procLoadCursorW.Call(0, idcCross)
	if crossCur != 0 {
		_, _, _ = procSetCursor.Call(crossCur)
	}
}

func (s *hunterSession) endDragVisuals(restoreStart bool) {
	wasDragging := s.dragging
	s.dragging = false
	if wasDragging {
		_, _, _ = procReleaseCapture.Call()
	}
	s.hideHighlight()
	s.hideTooltip()

	if s.reticleHwnd != 0 {
		_, _, _ = procSetWindowLongPtrW.Call(s.reticleHwnd, gwlExStyle, s.currentExStyle(false))
		if s.dragLockedRing {
			s.dragLockedRing = false
			s.updateReticleSurface(false)
		}
		if restoreStart {
			s.posX = s.dragStartX
			s.posY = s.dragStartY
		}
		_, _, _ = procSetWindowPos.Call(
			s.reticleHwnd,
			s.currentZOrder(),
			uintptr(s.posX),
			uintptr(s.posY),
			0,
			0,
			swpNoSize|swpNoActivate,
		)
	}
}

func (s *hunterSession) cancelDrag() {
	s.currentTarget = nil
	s.desktopSnap = nil
	s.dragMoved = false
	s.endDragVisuals(true)
}

func (s *hunterSession) handleDragMove() {
	var pt winPoint
	_, _, _ = procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))

	if !s.dragMoved {
		dx0 := pt.X - s.downPt.X
		dy0 := pt.Y - s.downPt.Y
		if dx0*dx0+dy0*dy0 < 16 {
			return
		}
		s.dragMoved = true
	}

	if s.reticleHwnd != 0 {
		x := pt.X - hunterReticleSize/2
		y := pt.Y - hunterReticleSize/2
		_, _, _ = procSetWindowPos.Call(s.reticleHwnd, s.currentZOrder(), uintptr(x), uintptr(y), 0, 0, swpNoSize|swpNoActivate)
	}

	showTooltip := s.getSettings().HunterShowTooltip
	now := time.Now()
	dx := pt.X - s.lastProbePt.X
	dy := pt.Y - s.lastProbePt.Y
	if !s.lastProbeAt.IsZero() && dx*dx+dy*dy < 4 && now.Sub(s.lastProbeAt) < 25*time.Millisecond {
		if s.tipVisible {
			if showTooltip {
				s.positionTooltipNear(pt)
			} else {
				s.hideTooltip()
			}
		}
		return
	}
	s.lastProbeAt = now
	s.lastProbePt = pt

	target := s.probeTargetAtPoint(pt)
	s.currentTarget = target

	locked := target != nil
	if locked != s.dragLockedRing {
		s.dragLockedRing = locked
		s.updateReticleSurface(locked)
	}

	if target != nil && !target.IsDesktop && target.WindowHwnd != 0 {
		s.showHighlightForWindow(target.WindowHwnd, pt)
	} else {
		s.hideHighlight()
	}

	if target != nil && showTooltip {
		s.showOrUpdateTooltip(target, pt)
	} else {
		s.hideTooltip()
	}
}

func queryWindowHighlightRect(hwnd uintptr) (winRect, bool) {
	if hwnd == 0 {
		return winRect{}, false
	}
	var rc winRect
	hr, _, _ := procDwmGetWindowAttribute.Call(
		hwnd,
		dwmwaExtendedFrameBound,
		uintptr(unsafe.Pointer(&rc)),
		unsafe.Sizeof(rc),
	)
	if hr == 0 && rc.Right > rc.Left && rc.Bottom > rc.Top {
		return rc, true
	}
	ok, _, _ := procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&rc)))
	if ok != 0 && rc.Right > rc.Left && rc.Bottom > rc.Top {
		return rc, true
	}
	return winRect{}, false
}

func (s *hunterSession) showHighlightForWindow(targetHwnd uintptr, cursorPt winPoint) {
	if s.highlightHwnd == 0 {
		return
	}
	rc, ok := queryWindowHighlightRect(targetHwnd)
	if !ok {
		s.hideHighlight()
		return
	}
	w := rc.Right - rc.Left
	h := rc.Bottom - rc.Top
	if w < 16 || h < 16 {
		s.hideHighlight()
		return
	}

	changed := !s.highlightVisible || s.highlightRect != rc
	if changed {
		s.highlightVisible = true
		s.highlightRect = rc
		_, _, _ = procSetWindowPos.Call(
			s.highlightHwnd,
			hwndTopMost,
			uintptr(rc.Left),
			uintptr(rc.Top),
			uintptr(w),
			uintptr(h),
			swpNoActivate|swpShowWindow,
		)
		_, _, _ = procInvalidateRect.Call(s.highlightHwnd, 0, 1)
		// Keep reticle and tooltip stacked above the selection frame.
		if s.reticleHwnd != 0 {
			_, _, _ = procSetWindowPos.Call(s.reticleHwnd, hwndTopMost, uintptr(cursorPt.X-hunterReticleSize/2), uintptr(cursorPt.Y-hunterReticleSize/2), 0, 0, swpNoSize|swpNoActivate)
		}
	}
}

func (s *hunterSession) hideHighlight() {
	if !s.highlightVisible {
		return
	}
	s.highlightVisible = false
	s.highlightRect = winRect{}
	if s.highlightHwnd != 0 {
		_, _, _ = procShowWindow.Call(s.highlightHwnd, swHide)
	}
}

func (s *hunterSession) finishDragAndOpenMenu() {
	var pt winPoint
	_, _, _ = procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))

	wasMoved := s.dragMoved
	target := s.currentTarget
	if wasMoved && target == nil {
		target = s.probeTargetAtPoint(pt)
	}

	if wasMoved {
		dropX, dropY := clampReticlePosition(
			pt.X-hunterReticleSize/2,
			pt.Y-hunterReticleSize/2,
			true,
			primaryScreenWidth(),
			virtualScreenBounds(),
		)
		s.posX = dropX
		s.posY = dropY
		s.hasPos = true
		s.endDragVisuals(false)
		s.persistPrefs()
	} else {
		s.endDragVisuals(true)
		if s.reticleHwnd != 0 {
			_, _, _ = procSetForegroundWindow.Call(s.reticleHwnd)
		}
	}

	s.desktopSnap = nil
	s.currentTarget = nil
	s.dragMoved = false

	if !wasMoved || target == nil {
		return
	}

	if target.ShortcutPath != "" && (target.ExePath == "" || strings.EqualFold(filepath.Ext(target.ExePath), ".lnk")) {
		if resolved := resolveLnkTargetPath(s.ctx, target.ShortcutPath); resolved != "" {
			target.ExePath = resolved
			meta := s.getFileMeta(resolved)
			if meta.ProductName != "" {
				target.Name = meta.ProductName
			} else {
				target.Name = strings.TrimSuffix(filepath.Base(resolved), filepath.Ext(resolved))
			}
			if meta.CompanyName != "" {
				target.Publisher = meta.CompanyName
			}
		}
	}

	if s.getSettings().HunterClickAction == "uninstall" {
		s.triggerUninstallAction(target)
		return
	}

	s.showTargetContextMenu(target, pt)
}

func (s *hunterSession) probeTargetAtPoint(pt winPoint) *hunterTarget {
	packedPt := packWinPoint(pt)
	hwnd, _, _ := procWindowFromPoint.Call(packedPt)

	if hwnd == 0 || hwnd == s.reticleHwnd || hwnd == s.tooltipHwnd || hwnd == s.highlightHwnd || s.isOwnProcessWindow(hwnd) {
		hwnd = s.findTopWindowUnderPoint(pt)
	}
	if hwnd == 0 {
		return nil
	}

	// Case B: Desktop SysListView32 / Progman / WorkerW -> resolve exact icon under cursor.
	if lvHwnd := s.resolveDesktopListViewForHit(hwnd); lvHwnd != 0 {
		return s.probeDesktopIconAtPoint(lvHwnd, pt)
	}

	// Case A: Open application window -> GetAncestor(GA_ROOT) + PID + QueryFullProcessImageNameW.
	rootHwnd := hwnd
	if root, _, _ := procGetAncestor.Call(hwnd, gaRoot); root != 0 {
		rootHwnd = root
	}
	if rootHwnd == s.reticleHwnd || rootHwnd == s.tooltipHwnd || rootHwnd == s.highlightHwnd || s.isOwnProcessWindow(rootHwnd) {
		return nil
	}

	var pid uint32
	_, _, _ = procGetWindowThreadProcessId.Call(rootHwnd, uintptr(unsafe.Pointer(&pid)))
	if pid == 0 || pid == s.ownPID {
		return nil
	}

	exePath, ok := queryProcessPath(pid)
	if !ok || exePath == "" {
		return nil
	}

	base := strings.ToLower(filepath.Base(exePath))
	if base == "applicationframehost.exe" {
		if hostedPID, hostedExe := findHostedUWPProcess(rootHwnd, pid, s.ownPID); hostedExe != "" {
			pid = hostedPID
			exePath = hostedExe
			base = strings.ToLower(filepath.Base(exePath))
		}
	}

	if base == "explorer.exe" || base == "shellexperiencehost.exe" || base == "searchhost.exe" || base == "startmenuexperiencehost.exe" {
		return nil
	}

	meta := s.getTargetMeta(exePath, pid)
	title := readWindowTitle(rootHwnd)
	name := meta.ProductName
	if name == "" {
		name = strings.TrimSuffix(filepath.Base(exePath), filepath.Ext(exePath))
	}
	strs := s.getStrings()
	publisher := meta.CompanyName
	if publisher == "" {
		publisher = strs.UnknownPublisher
	}

	return &hunterTarget{
		Name:        name,
		ExePath:     exePath,
		Publisher:   publisher,
		WindowTitle: title,
		WindowHwnd:  rootHwnd,
		PID:         pid,
		IsDesktop:   false,
	}
}

func (s *hunterSession) isOwnProcessWindow(hwnd uintptr) bool {
	if hwnd == 0 {
		return false
	}
	var pid uint32
	_, _, _ = procGetWindowThreadProcessId.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
	return pid == s.ownPID
}

func (s *hunterSession) findTopWindowUnderPoint(pt winPoint) uintptr {
	hwnd := s.reticleHwnd
	if hwnd == 0 {
		return 0
	}
	for steps := 0; steps < 256; steps++ {
		next, _, _ := procGetWindow.Call(hwnd, gwHwndNext)
		if next == 0 {
			break
		}
		hwnd = next
		if hwnd == s.reticleHwnd || hwnd == s.tooltipHwnd || hwnd == s.highlightHwnd || s.isOwnProcessWindow(hwnd) {
			continue
		}
		vis, _, _ := procIsWindowVisible.Call(hwnd)
		if vis == 0 {
			continue
		}
		var rc winRect
		ok, _, _ := procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&rc)))
		if ok == 0 {
			continue
		}
		if pt.X >= rc.Left && pt.X < rc.Right && pt.Y >= rc.Top && pt.Y < rc.Bottom {
			return hwnd
		}
	}
	return 0
}

func findHostedUWPProcess(parentHwnd uintptr, hostPID, ownPID uint32) (uint32, string) {
	search := &hunterChildSearch{
		parentPID: hostPID,
		ownPID:    ownPID,
	}
	hunterChildMu.Lock()
	hunterChildState = search
	_, _, _ = procEnumChildWindows.Call(parentHwnd, hunterChildEnumCb, 0)
	hunterChildState = nil
	hunterChildMu.Unlock()
	return search.foundPID, search.foundExe
}

func hunterChildEnumProc(hwnd uintptr, _ uintptr) uintptr {
	st := hunterChildState
	if st == nil {
		return 0
	}
	var pid uint32
	_, _, _ = procGetWindowThreadProcessId.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
	if pid != 0 && pid != st.parentPID && pid != st.ownPID {
		if exePath, ok := queryProcessPath(pid); ok && exePath != "" {
			st.foundPID = pid
			st.foundExe = exePath
			return 0
		}
	}
	return 1
}

func (s *hunterSession) resolveDesktopListViewForHit(hwnd uintptr) uintptr {
	cur := hwnd
	for depth := 0; depth < 6 && cur != 0; depth++ {
		cls := readWindowClassName(cur)
		if strings.EqualFold(cls, "SysListView32") {
			parent, _, _ := procGetParent.Call(cur)
			if strings.EqualFold(readWindowClassName(parent), "SHELLDLL_DefView") {
				return cur
			}
		}
		if strings.EqualFold(cls, "SHELLDLL_DefView") || strings.EqualFold(cls, "Progman") || strings.EqualFold(cls, "WorkerW") {
			if lv := findDesktopListViewWindow(); lv != 0 {
				var lvRc winRect
				if ok, _, _ := procGetWindowRect.Call(lv, uintptr(unsafe.Pointer(&lvRc))); ok != 0 {
					return lv
				}
			}
		}
		cur, _, _ = procGetParent.Call(cur)
	}
	return 0
}

func findDesktopListViewWindow() uintptr {
	progmanPtr, _ := syscall.UTF16PtrFromString("Progman")
	defViewPtr, _ := syscall.UTF16PtrFromString("SHELLDLL_DefView")
	listViewPtr, _ := syscall.UTF16PtrFromString("SysListView32")
	workerPtr, _ := syscall.UTF16PtrFromString("WorkerW")

	if progman, _, _ := procFindWindowExW.Call(0, 0, uintptr(unsafe.Pointer(progmanPtr)), 0); progman != 0 {
		if defView, _, _ := procFindWindowExW.Call(progman, 0, uintptr(unsafe.Pointer(defViewPtr)), 0); defView != 0 {
			if lv, _, _ := procFindWindowExW.Call(defView, 0, uintptr(unsafe.Pointer(listViewPtr)), 0); lv != 0 {
				return lv
			}
		}
	}

	var worker uintptr
	for {
		worker, _, _ = procFindWindowExW.Call(0, worker, uintptr(unsafe.Pointer(workerPtr)), 0)
		if worker == 0 {
			break
		}
		if defView, _, _ := procFindWindowExW.Call(worker, 0, uintptr(unsafe.Pointer(defViewPtr)), 0); defView != 0 {
			if lv, _, _ := procFindWindowExW.Call(defView, 0, uintptr(unsafe.Pointer(listViewPtr)), 0); lv != 0 {
				return lv
			}
		}
	}
	return 0
}

func (s *hunterSession) probeDesktopIconAtPoint(lvHwnd uintptr, screenPt winPoint) *hunterTarget {
	clientPt := screenPt
	if ok, _, _ := procScreenToClient.Call(lvHwnd, uintptr(unsafe.Pointer(&clientPt))); ok == 0 {
		return nil
	}

	snap := s.ensureDesktopSnapshot(lvHwnd)
	if snap == nil || len(snap.Items) == 0 {
		return nil
	}

	hitIdx := int32(-1)
	for _, it := range snap.Items {
		if clientPt.X >= it.Rect.Left && clientPt.X <= it.Rect.Right &&
			clientPt.Y >= it.Rect.Top && clientPt.Y <= it.Rect.Bottom {
			hitIdx = it.Index
			break
		}
	}
	if hitIdx < 0 {
		return nil
	}

	iconLabel, cached := snap.TextCache[hitIdx]
	if !cached {
		iconLabel = readRemoteListViewItemText(lvHwnd, hitIdx)
		snap.TextCache[hitIdx] = iconLabel
	}
	if iconLabel == "" {
		return nil
	}

	shortcutPath, resolvedExe := s.resolveDesktopLabel(iconLabel)
	if shortcutPath == "" && resolvedExe == "" {
		return nil
	}

	displayExe := resolvedExe
	if displayExe == "" {
		displayExe = shortcutPath
	}

	meta := s.getTargetMeta(displayExe, 0)
	name := meta.ProductName
	if name == "" {
		name = strings.TrimSuffix(iconLabel, filepath.Ext(iconLabel))
	}
	strs := s.getStrings()
	publisher := meta.CompanyName
	if publisher == "" {
		if shortcutPath != "" && resolvedExe == "" {
			publisher = strs.DesktopShortcut
		} else {
			publisher = strs.UnknownPublisher
		}
	}

	return &hunterTarget{
		Name:         name,
		ExePath:      displayExe,
		ShortcutPath: shortcutPath,
		Publisher:    publisher,
		PID:          0,
		IsDesktop:    true,
	}
}

func (s *hunterSession) ensureDesktopSnapshot(lvHwnd uintptr) *desktopIconSnapshot {
	if s.desktopSnap != nil && s.desktopSnap.ListViewHwnd == lvHwnd {
		return s.desktopSnap
	}

	var lvPID uint32
	_, _, _ = procGetWindowThreadProcessId.Call(lvHwnd, uintptr(unsafe.Pointer(&lvPID)))
	if lvPID == 0 {
		return nil
	}

	countRet, okCount := sendMessageTimeout(lvHwnd, lvmGetItemCount, 0, 0, 500)
	count := int(int32(countRet))
	if !okCount || count <= 0 || count > 512 {
		return nil
	}

	access := uint32(windows.PROCESS_VM_OPERATION | windows.PROCESS_VM_READ | windows.PROCESS_VM_WRITE | windows.PROCESS_QUERY_INFORMATION)
	hProc, err := windows.OpenProcess(access, false, lvPID)
	if err != nil {
		return nil
	}
	defer windows.CloseHandle(hProc)

	remoteRect, _, _ := procVirtualAllocEx.Call(
		uintptr(hProc),
		0,
		unsafe.Sizeof(winRect{}),
		windows.MEM_COMMIT|windows.MEM_RESERVE,
		windows.PAGE_READWRITE,
	)
	if remoteRect == 0 {
		return nil
	}
	defer procVirtualFreeEx.Call(uintptr(hProc), remoteRect, 0, windows.MEM_RELEASE)

	items := make([]desktopIconRect, 0, count)
	seed := winRect{Left: lvirBounds}
	for i := 0; i < count; i++ {
		var written uintptr
		okW, _, _ := procWriteProcessMemory.Call(
			uintptr(hProc),
			remoteRect,
			uintptr(unsafe.Pointer(&seed)),
			unsafe.Sizeof(seed),
			uintptr(unsafe.Pointer(&written)),
		)
		if okW == 0 {
			continue
		}
		got, okMsg := sendMessageTimeout(lvHwnd, lvmGetItemRect, uintptr(i), remoteRect, 500)
		if !okMsg || got == 0 {
			continue
		}
		var rc winRect
		var readN uintptr
		okR, _, _ := procReadProcessMemory.Call(
			uintptr(hProc),
			remoteRect,
			uintptr(unsafe.Pointer(&rc)),
			unsafe.Sizeof(rc),
			uintptr(unsafe.Pointer(&readN)),
		)
		if okR != 0 && rc.Right > rc.Left && rc.Bottom > rc.Top {
			items = append(items, desktopIconRect{
				Index: int32(i),
				Rect:  rc,
			})
		}
	}

	s.desktopSnap = &desktopIconSnapshot{
		ListViewHwnd: lvHwnd,
		Items:        items,
		TextCache:    make(map[int32]string),
	}
	return s.desktopSnap
}

func readRemoteListViewItemText(lvHwnd uintptr, index int32) string {
	var lvPID uint32
	_, _, _ = procGetWindowThreadProcessId.Call(lvHwnd, uintptr(unsafe.Pointer(&lvPID)))
	if lvPID == 0 {
		return ""
	}

	access := uint32(windows.PROCESS_VM_OPERATION | windows.PROCESS_VM_READ | windows.PROCESS_VM_WRITE | windows.PROCESS_QUERY_INFORMATION)
	hProc, err := windows.OpenProcess(access, false, lvPID)
	if err != nil {
		return ""
	}
	defer windows.CloseHandle(hProc)

	const maxChars = 260
	textBytes := uintptr(maxChars * 2)
	lviSize := unsafe.Sizeof(lvItemW{})
	remoteBuf, _, _ := procVirtualAllocEx.Call(
		uintptr(hProc),
		0,
		lviSize+textBytes,
		windows.MEM_COMMIT|windows.MEM_RESERVE,
		windows.PAGE_READWRITE,
	)
	if remoteBuf == 0 {
		return ""
	}
	defer procVirtualFreeEx.Call(uintptr(hProc), remoteBuf, 0, windows.MEM_RELEASE)

	remoteText := remoteBuf + lviSize
	lvi := lvItemW{
		ISubItem:   0,
		PszText:    remoteText,
		CchTextMax: maxChars,
	}

	var written uintptr
	okW, _, _ := procWriteProcessMemory.Call(
		uintptr(hProc),
		remoteBuf,
		uintptr(unsafe.Pointer(&lvi)),
		lviSize,
		uintptr(unsafe.Pointer(&written)),
	)
	if okW == 0 {
		return ""
	}

	nChars, okMsg := sendMessageTimeout(lvHwnd, lvmGetItemTextW, uintptr(index), remoteBuf, 500)
	readCount := int(int32(nChars))
	if !okMsg || readCount <= 0 {
		return ""
	}
	if readCount > maxChars-1 {
		readCount = maxChars - 1
	}

	utf16Buf := make([]uint16, readCount+1)
	var readN uintptr
	okR, _, _ := procReadProcessMemory.Call(
		uintptr(hProc),
		remoteText,
		uintptr(unsafe.Pointer(&utf16Buf[0])),
		uintptr(readCount*2),
		uintptr(unsafe.Pointer(&readN)),
	)
	if okR == 0 {
		return ""
	}
	return strings.TrimSpace(syscall.UTF16ToString(utf16Buf[:readCount]))
}

func collectDesktopDirectories() []string {
	dirs := make([]string, 0, 3)
	seen := make(map[string]struct{})
	add := func(dir string) {
		clean := filepath.Clean(strings.TrimSpace(dir))
		if clean == "" || clean == "." {
			return
		}
		norm := normalizeWinPath(clean)
		if _, dup := seen[norm]; dup {
			return
		}
		if dirExists(clean) {
			seen[norm] = struct{}{}
			dirs = append(dirs, clean)
		}
	}

	buf := make([]uint16, 260)
	if r, _, _ := procSHGetFolderPathW.Call(0, csidlDesktopDir, 0, 0, uintptr(unsafe.Pointer(&buf[0]))); r == 0 {
		add(syscall.UTF16ToString(buf))
	}
	if r, _, _ := procSHGetFolderPathW.Call(0, csidlCommonDesk, 0, 0, uintptr(unsafe.Pointer(&buf[0]))); r == 0 {
		add(syscall.UTF16ToString(buf))
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		add(filepath.Join(home, "Desktop"))
	}
	if pub := strings.TrimSpace(os.Getenv("PUBLIC")); pub != "" {
		add(filepath.Join(pub, "Desktop"))
	}
	return dirs
}

func (s *hunterSession) resolveDesktopLabel(label string) (shortcutPath string, resolvedExe string) {
	trimmed := strings.TrimSpace(label)
	if trimmed == "" {
		return "", ""
	}

	candidates := []string{trimmed}
	ext := strings.ToLower(filepath.Ext(trimmed))
	if ext != ".lnk" && ext != ".exe" {
		candidates = append(candidates, trimmed+".lnk", trimmed+".exe")
	}

	for _, dir := range s.desktopDirs {
		for _, name := range candidates {
			full := filepath.Join(dir, name)
			if !fileExists(full) {
				continue
			}
			fullExt := strings.ToLower(filepath.Ext(full))
			if fullExt == ".lnk" {
				if cached, ok := s.lnkCache[full]; ok {
					return full, cached
				}
				parsed := ""
				if data, err := os.ReadFile(full); err == nil {
					if p := parseLnkLocalBasePath(data); p != "" && (fileExists(p) || dirExists(p)) {
						parsed = filepath.Clean(p)
					}
				}
				s.lnkCache[full] = parsed
				return full, parsed
			}
			if fullExt == ".exe" {
				return "", full
			}
		}
	}
	return "", ""
}

func (s *hunterSession) getTargetMeta(path string, pid uint32) fileVersionMeta {
	norm := normalizeWinPath(path)
	if norm == "" {
		return fileVersionMeta{}
	}
	if cached, ok := s.metaCache[norm]; ok {
		return cached
	}
	meta := readFileVersionMeta(path)
	if uwpName, uwpPub, _, isUWP := resolveUWPQuickMeta(path, pid); isUWP {
		if uwpName != "" {
			meta.ProductName = uwpName
		}
		if uwpPub != "" {
			meta.CompanyName = uwpPub
		}
	}
	s.metaCache[norm] = meta
	return meta
}

func (s *hunterSession) getFileMeta(path string) fileVersionMeta {
	norm := normalizeWinPath(path)
	if norm == "" {
		return fileVersionMeta{}
	}
	if cached, ok := s.metaCache[norm]; ok {
		return cached
	}
	meta := readFileVersionMeta(path)
	s.metaCache[norm] = meta
	return meta
}

func readFileVersionMeta(path string) fileVersionMeta {
	trimmed := strings.TrimSpace(path)
	if trimmed == "" {
		return fileVersionMeta{}
	}
	pathPtr, err := syscall.UTF16PtrFromString(trimmed)
	if err != nil {
		return fileVersionMeta{}
	}

	var dummy uint32
	size, _, _ := procGetFileVersionInfoSizeW.Call(uintptr(unsafe.Pointer(pathPtr)), uintptr(unsafe.Pointer(&dummy)))
	if size == 0 || size > 4*1024*1024 {
		return fileVersionMeta{}
	}

	buf := make([]byte, size)
	ok, _, _ := procGetFileVersionInfoW.Call(uintptr(unsafe.Pointer(pathPtr)), 0, size, uintptr(unsafe.Pointer(&buf[0])))
	if ok == 0 {
		return fileVersionMeta{}
	}

	langCandidates := []string{"040904b0", "040904e4"}
	if transBytes, okT := verQuerySlice(buf, `\VarFileInfo\Translation`, 1); okT && len(transBytes) >= 4 {
		lang := binary.LittleEndian.Uint16(transBytes[0:2])
		cp := binary.LittleEndian.Uint16(transBytes[2:4])
		cpStr := fmt.Sprintf("%04x%04x", lang, cp)
		langCandidates = append([]string{cpStr}, langCandidates...)
	}

	var meta fileVersionMeta
	for _, lc := range langCandidates {
		if meta.ProductName == "" {
			if val := verQueryString(buf, fmt.Sprintf(`\StringFileInfo\%s\ProductName`, lc)); val != "" {
				meta.ProductName = val
			} else if desc := verQueryString(buf, fmt.Sprintf(`\StringFileInfo\%s\FileDescription`, lc)); desc != "" {
				meta.ProductName = desc
			}
		}
		if meta.CompanyName == "" {
			meta.CompanyName = verQueryString(buf, fmt.Sprintf(`\StringFileInfo\%s\CompanyName`, lc))
		}
		if meta.ProductName != "" && meta.CompanyName != "" {
			break
		}
	}
	return meta
}

func verQuerySlice(block []byte, subBlock string, itemSize uintptr) ([]byte, bool) {
	if len(block) == 0 {
		return nil, false
	}
	subPtr, err := syscall.UTF16PtrFromString(subBlock)
	if err != nil {
		return nil, false
	}
	var outPtr uintptr
	var outLen uint32
	baseAddr := uintptr(unsafe.Pointer(&block[0]))
	ok, _, _ := procVerQueryValueW.Call(
		baseAddr,
		uintptr(unsafe.Pointer(subPtr)),
		uintptr(unsafe.Pointer(&outPtr)),
		uintptr(unsafe.Pointer(&outLen)),
	)
	runtime.KeepAlive(block)
	if ok == 0 || outPtr == 0 || outLen == 0 || outPtr < baseAddr {
		return nil, false
	}
	offset := outPtr - baseAddr
	byteLen := uintptr(outLen) * itemSize
	if offset > uintptr(len(block)) || byteLen > uintptr(len(block))-offset {
		return nil, false
	}
	return block[offset : offset+byteLen], true
}

func verQueryString(block []byte, subBlock string) string {
	raw, ok := verQuerySlice(block, subBlock, 2)
	if !ok {
		return ""
	}
	if len(raw) > 512 {
		raw = raw[:512]
	}
	return readUTF16Z(raw)
}

func readWindowClassName(hwnd uintptr) string {
	if hwnd == 0 {
		return ""
	}
	buf := make([]uint16, 128)
	n, _, _ := procGetClassNameW.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if n == 0 {
		return ""
	}
	return syscall.UTF16ToString(buf[:n])
}
