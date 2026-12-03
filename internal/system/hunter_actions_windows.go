//go:build windows

package system

import (
	"fmt"
	"net/url"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"unsafe"
)

func (s *hunterSession) showIdleContextMenu() {
	hMenu, _, _ := procCreatePopupMenu.Call()
	if hMenu == 0 {
		return
	}
	defer procDestroyMenu.Call(hMenu)

	hOpacitySub, _, _ := procCreatePopupMenu.Call()
	if hOpacitySub != 0 {
		for _, opt := range []struct {
			id    uintptr
			pct   int
			label string
		}{
			{hunterCmdOpacity100, 100, "100%"},
			{hunterCmdOpacity75, 75, "75%"},
			{hunterCmdOpacity50, 50, "50%"},
		} {
			flags := mfString
			if s.opacityPct == opt.pct {
				flags |= mfChecked
			}
			appendMenuItem(hOpacitySub, flags, opt.id, opt.label)
		}
	}

	strs := s.getStrings()
	topFlags := mfString
	if s.alwaysOnTop {
		topFlags |= mfChecked
	}
	appendMenuItem(hMenu, topFlags, hunterCmdAlwaysOnTop, strs.AlwaysOnTop)
	if hOpacitySub != 0 {
		if !appendMenuItem(hMenu, mfPopup|mfString, hOpacitySub, strs.ReticleOpacity) {
			_, _, _ = procDestroyMenu.Call(hOpacitySub)
		}
	}
	appendMenuItem(hMenu, mfString, hunterCmdHelp, strs.HunterGuide)
	appendMenuItem(hMenu, mfSeparator, 0, "")
	appendMenuItem(hMenu, mfString, hunterCmdExit, strs.ExitHunterMode)

	var pt winPoint
	_, _, _ = procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	_, _, _ = procSetForegroundWindow.Call(s.reticleHwnd)
	cmd, _, _ := procTrackPopupMenu.Call(
		hMenu,
		tpmReturn|tpmRightBtn|tpmNoNotify,
		uintptr(pt.X),
		uintptr(pt.Y),
		0,
		s.reticleHwnd,
		0,
	)
	_, _, _ = procPostMessageW.Call(s.reticleHwnd, uintptr(wmNull), 0, 0)

	switch cmd {
	case hunterCmdAlwaysOnTop:
		s.alwaysOnTop = !s.alwaysOnTop
		_, _, _ = procSetWindowPos.Call(s.reticleHwnd, s.currentZOrder(), 0, 0, 0, 0, swpNoMove|swpNoSize|swpNoActivate)
		s.persistPrefs()
	case hunterCmdOpacity100:
		s.setReticleOpacity(100)
	case hunterCmdOpacity75:
		s.setReticleOpacity(75)
	case hunterCmdOpacity50:
		s.setReticleOpacity(50)
	case hunterCmdHelp:
		s.emitLive(HunterActionEvent{Action: "help"})
	case hunterCmdExit:
		s.closeAndExit()
	}
}

func (s *hunterSession) setReticleOpacity(pct int) {
	s.opacityPct = pct
	s.updateReticleSurface(false)
	s.persistPrefs()
}

func (s *hunterSession) showTargetContextMenu(target *hunterTarget, pt winPoint) {
	hMenu, _, _ := procCreatePopupMenu.Call()
	if hMenu == 0 {
		return
	}
	defer procDestroyMenu.Call(hMenu)

	strs := s.getStrings()
	appendMenuItem(hMenu, mfString, hunterCmdUninstall, strs.UninstallAndTrace)
	appendMenuItem(hMenu, mfString, hunterCmdStartup, strs.StopAutoStarting)
	appendMenuItem(hMenu, mfString, hunterCmdKill, strs.KillProcess)
	appendMenuItem(hMenu, mfString, hunterCmdDelete, strs.KillAndDelete)
	appendMenuItem(hMenu, mfString, hunterCmdFolder, strs.OpenFolder)
	appendMenuItem(hMenu, mfString, hunterCmdGoogle, strs.SearchGoogle)
	appendMenuItem(hMenu, mfString, hunterCmdProps, strs.Properties)
	appendMenuItem(hMenu, mfSeparator, 0, "")
	appendMenuItem(hMenu, mfString, hunterCmdRestore, strs.RestoreSaken)

	_, _, _ = procSetForegroundWindow.Call(s.reticleHwnd)
	cmd, _, _ := procTrackPopupMenu.Call(
		hMenu,
		tpmReturn|tpmRightBtn|tpmNoNotify,
		uintptr(pt.X),
		uintptr(pt.Y),
		0,
		s.reticleHwnd,
		0,
	)
	_, _, _ = procPostMessageW.Call(s.reticleHwnd, uintptr(wmNull), 0, 0)

	if cmd != 0 {
		s.executeMenuCommand(cmd, target)
	}
}

func appendMenuItem(hMenu uintptr, flags uintptr, id uintptr, label string) bool {
	var textPtr uintptr
	var p *uint16
	if flags&mfSeparator == 0 && label != "" {
		escaped := escapeWin32MenuLabel(label)
		p, _ = syscall.UTF16PtrFromString(escaped)
		textPtr = uintptr(unsafe.Pointer(p))
	}
	ok, _, _ := procAppendMenuW.Call(hMenu, flags, id, textPtr)
	runtime.KeepAlive(p)
	return ok != 0
}

func (s *hunterSession) triggerUninstallAction(target *hunterTarget) {
	if target == nil {
		return
	}
	inspectPath := target.ExePath
	if inspectPath == "" {
		inspectPath = target.ShortcutPath
	}
	cfg := s.getSettings()
	strs := s.getStrings()
	inspection, err := inspectTargetDetails(s.ctx, inspectPath, target.ShortcutPath, target.WindowTitle, target.PID, cfg)
	if err != nil {
		s.showMessageBox(strs.ActionErrorTitle, err.Error(), mbOK|mbIconWarn|mbTopMost)
		return
	}
	if inspection.Safety == "protected" {
		s.showMessageBox(strs.ProtectedTitle, fmt.Sprintf("%s\n%s", strs.ProtectedMsg, inspection.SafetyReason), mbOK|mbIconWarn|mbTopMost)
		return
	}
	if inspection.MatchedApp == nil && !inspection.IsUWPApp && !cfg.HunterAllowPortableCleanup {
		s.showMessageBox(
			strs.PortableDisabledTitle,
			fmt.Sprintf("%s\n\n%s", strs.PortableDisabledMsg, inspection.Name),
			mbOK|mbIconInfo|mbTopMost,
		)
		return
	}
	s.closeWithUninstall(inspection)
}

func (s *hunterSession) executeMenuCommand(cmd uintptr, target *hunterTarget) {
	strs := s.getStrings()
	switch cmd {
	case hunterCmdUninstall:
		s.triggerUninstallAction(target)

	case hunterCmdStartup:
		items, err := listStartupItems(s.ctx)
		if err != nil {
			s.showMessageBox(strs.ActionErrorTitle, err.Error(), mbOK|mbIconWarn|mbTopMost)
			return
		}
		matched := findMatchingStartupItem(items, target.ExePath)
		if matched == nil {
			s.showMessageBox(strs.StopAutoStarting, strs.StartupNoneMsg, mbOK|mbIconInfo|mbTopMost)
			return
		}
		if !matched.Enabled {
			s.showMessageBox(strs.StopAutoStarting, fmt.Sprintf("%s %s", strs.StartupAlreadyOff, matched.Name), mbOK|mbIconInfo|mbTopMost)
			return
		}
		if err := setStartupItemEnabled(s.ctx, *matched, false); err != nil {
			s.showMessageBox(strs.ActionErrorTitle, err.Error(), mbOK|mbIconWarn|mbTopMost)
			return
		}
		s.showMessageBox(strs.StopAutoStarting, fmt.Sprintf("%s %s", strs.StartupStoppedMsg, matched.Name), mbOK|mbIconInfo|mbTopMost)

	case hunterCmdKill:
		if safety, reason := classifyTargetSafety(target.ExePath); safety == "protected" {
			s.showMessageBox(strs.ProtectedTitle, fmt.Sprintf("%s\n%s", strs.ProtectedMsg, reason), mbOK|mbIconWarn|mbTopMost)
			return
		}
		err := killTargetProcess(target.ExePath)
		if err != nil && target.PID > 4 && target.PID != s.ownPID {
			// Verify live PID still owns target.ExePath before terminating (prevents killing a recycled PID).
			if liveExe, ok := queryProcessPath(target.PID); ok && normalizeWinPath(liveExe) == normalizeWinPath(target.ExePath) {
				if liveSafety, _ := classifyTargetSafety(liveExe); liveSafety != "protected" && terminatePID(target.PID) {
					err = nil
				}
			}
		}
		if err != nil {
			s.showMessageBox(strs.KillErrorTitle, err.Error(), mbOK|mbIconWarn|mbTopMost)
			return
		}
		s.showMessageBox(strs.KillProcess, fmt.Sprintf("%s %s", strs.KillSuccessMsg, filepath.Base(target.ExePath)), mbOK|mbIconInfo|mbTopMost)

	case hunterCmdDelete:
		if safety, reason := classifyTargetSafety(target.ExePath); safety == "protected" {
			s.showMessageBox(strs.ProtectedTitle, fmt.Sprintf("%s\n%s", strs.ProtectedMsg, reason), mbOK|mbIconWarn|mbTopMost)
			return
		}
		if isSharedLauncherExe(target.ExePath) {
			s.showMessageBox(strs.ProtectedTitle, fmt.Sprintf("%s\nRefusing to delete shared launcher executable: %s", strs.ProtectedMsg, filepath.Base(target.ExePath)), mbOK|mbIconWarn|mbTopMost)
			return
		}
		confirmBody := fmt.Sprintf("%s\n\n%s", strs.KillConfirmDelete, target.ExePath)
		if s.showMessageBox(strs.KillConfirmTitle, confirmBody, mbYesNo|mbIconWarn|mbDefButton2|mbTopMost) != idYes {
			return
		}
		res, err := killAndDeleteTarget(target.ExePath, target.ShortcutPath)
		if err != nil {
			s.showMessageBox(strs.KillErrorTitle, err.Error(), mbOK|mbIconWarn|mbTopMost)
			return
		}
		if len(res.Errors) > 0 {
			s.showMessageBox(strs.KillErrorTitle, strings.Join(res.Errors, "\n"), mbOK|mbIconWarn|mbTopMost)
			return
		}
		s.showMessageBox(strs.KillAndDelete, fmt.Sprintf("%s\n%s", strs.DeleteSuccessMsg, target.ExePath), mbOK|mbIconInfo|mbTopMost)

	case hunterCmdFolder:
		openPath := target.ExePath
		if openPath == "" {
			openPath = target.ShortcutPath
		}
		if err := revealFileInExplorer(openPath); err != nil {
			s.showMessageBox(strs.ActionErrorTitle, err.Error(), mbOK|mbIconWarn|mbTopMost)
		}

	case hunterCmdGoogle:
		exeBase := filepath.Base(target.ExePath)
		if exeBase == "" {
			exeBase = target.Name
		}
		searchURL := fmt.Sprintf("https://www.google.com/search?q=%s", url.QueryEscape(exeBase))
		openPtr, _ := syscall.UTF16PtrFromString("open")
		urlPtr, _ := syscall.UTF16PtrFromString(searchURL)
		_, _, _ = procShellExecuteW.Call(0, uintptr(unsafe.Pointer(openPtr)), uintptr(unsafe.Pointer(urlPtr)), 0, 0, swShow)
		runtime.KeepAlive(openPtr)
		runtime.KeepAlive(urlPtr)

	case hunterCmdProps:
		propsPath := target.ExePath
		if propsPath == "" {
			propsPath = target.ShortcutPath
		}
		if err := showNativeFileProperties(s.reticleHwnd, propsPath); err != nil {
			s.showMessageBox(strs.ActionErrorTitle, err.Error(), mbOK|mbIconWarn|mbTopMost)
		}

	case hunterCmdRestore:
		s.closeAndExit()
	}
}

func (s *hunterSession) showMessageBox(title, body string, flags uintptr) uintptr {
	titlePtr, _ := syscall.UTF16PtrFromString(title)
	bodyPtr, _ := syscall.UTF16PtrFromString(body)
	ret, _, _ := procMessageBoxW.Call(s.reticleHwnd, uintptr(unsafe.Pointer(bodyPtr)), uintptr(unsafe.Pointer(titlePtr)), flags)
	runtime.KeepAlive(titlePtr)
	runtime.KeepAlive(bodyPtr)
	return ret
}

func showNativeFileProperties(hwnd uintptr, filePath string) error {
	clean := filepath.Clean(strings.TrimSpace(filePath))
	if clean == "" || clean == "." {
		return fmt.Errorf("missing target file path")
	}
	verbPtr, err := syscall.UTF16PtrFromString("properties")
	if err != nil {
		return err
	}
	filePtr, err := syscall.UTF16PtrFromString(clean)
	if err != nil {
		return err
	}

	sei := shellExecuteInfoW{
		CbSize: uint32(unsafe.Sizeof(shellExecuteInfoW{})),
		FMask:  seeMaskInvokeIDList,
		Hwnd:   hwnd,
		LpVerb: uintptr(unsafe.Pointer(verbPtr)),
		LpFile: uintptr(unsafe.Pointer(filePtr)),
		NShow:  int32(swShow),
	}
	ok, _, callErr := procShellExecuteExW.Call(uintptr(unsafe.Pointer(&sei)))
	runtime.KeepAlive(verbPtr)
	runtime.KeepAlive(filePtr)
	runtime.KeepAlive(&sei)
	if ok == 0 {
		if callErr != nil && callErr != syscall.Errno(0) {
			return fmt.Errorf("ShellExecuteExW properties failed: %w", callErr)
		}
		return fmt.Errorf("failed to open properties for %s", clean)
	}
	return nil
}
