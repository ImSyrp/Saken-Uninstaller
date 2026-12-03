//go:build windows

package system

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	staMaxRecycleBatchSize = 128
	stgmRead               = 0x00000000
)

var (
	clsidShellLink = windows.GUID{Data1: 0x00021401, Data2: 0x0000, Data3: 0x0000, Data4: [8]byte{0xC0, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x46}}
	iidIShellLinkW = windows.GUID{Data1: 0x000214F9, Data2: 0x0000, Data3: 0x0000, Data4: [8]byte{0xC0, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x46}}
	iidIPersistFile = windows.GUID{Data1: 0x0000010B, Data2: 0x0000, Data3: 0x0000, Data4: [8]byte{0xC0, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x46}}
)

type staRequest struct {
	fn   func() error
	done chan error
}

var (
	staStartOnce sync.Once
	staQueue     chan staRequest
	staInitErr   error
)

func ensureSTAActorStarted() error {
	staStartOnce.Do(func() {
		staQueue = make(chan staRequest, 64)
		ready := make(chan error, 1)
		go func() {
			runtime.LockOSThread()
			defer runtime.UnlockOSThread()

			coHr, _, _ := procOpsCoInitializeEx.Call(0, coinitApartmentThreadedOLE)
			if coHr != 0 && coHr != 1 && uint32(coHr) != 0x80010106 {
				ready <- fmt.Errorf("CoInitializeEx failed (HRESULT 0x%08x)", uint32(coHr))
				return
			}
			ready <- nil

			for req := range staQueue {
				req.done <- req.fn()
			}
		}()
		staInitErr = <-ready
	})
	return staInitErr
}

func runOnSTA(ctx context.Context, fn func() error) error {
	if ctx != nil && ctx.Err() != nil {
		return ctx.Err()
	}
	if err := ensureSTAActorStarted(); err != nil {
		return err
	}
	req := staRequest{
		fn:   fn,
		done: make(chan error, 1),
	}
	if ctx != nil {
		select {
		case staQueue <- req:
		case <-ctx.Done():
			return ctx.Err()
		}
		select {
		case err := <-req.done:
			return err
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	staQueue <- req
	return <-req.done
}

func recyclePathOnSTA(cleanPath string) error {
	var fileOp unsafe.Pointer
	hr, _, _ := procOpsCoCreateInstance.Call(
		uintptr(unsafe.Pointer(&clsidFileOperation)),
		0,
		clsctxInprocServer,
		uintptr(unsafe.Pointer(&iidIFileOperation)),
		uintptr(unsafe.Pointer(&fileOp)),
	)
	if int32(hr) < 0 || fileOp == nil {
		return mapRecycleHRESULT(hr, cleanPath)
	}
	defer releaseCOM(fileOp)

	flags := uint32(fofAllowUndo | fofSilent | fofNoConfirmation | fofNoErrorUI | fofNoConfirmMkdir | fofWantNukeWarning | fofxRecycleOnDelete)
	hr, _, _ = syscall.SyscallN(comVtableSlot(fileOp, 5), uintptr(fileOp), uintptr(flags))
	if int32(hr) < 0 {
		return mapRecycleHRESULT(hr, cleanPath)
	}

	utf16Path := append(utf16.Encode([]rune(cleanPath)), 0)
	var shellItem unsafe.Pointer
	hr, _, _ = procSHCreateItemFromParsingName.Call(
		uintptr(unsafe.Pointer(&utf16Path[0])),
		0,
		uintptr(unsafe.Pointer(&iidIShellItem)),
		uintptr(unsafe.Pointer(&shellItem)),
	)
	runtime.KeepAlive(utf16Path)
	if int32(hr) < 0 || shellItem == nil {
		return mapRecycleHRESULT(hr, cleanPath)
	}
	defer releaseCOM(shellItem)

	hr, _, _ = syscall.SyscallN(comVtableSlot(fileOp, 18), uintptr(fileOp), uintptr(shellItem), 0)
	if int32(hr) < 0 {
		return mapRecycleHRESULT(hr, cleanPath)
	}

	hr, _, _ = syscall.SyscallN(comVtableSlot(fileOp, 21), uintptr(fileOp))
	if int32(hr) < 0 {
		return mapRecycleHRESULT(hr, cleanPath)
	}

	var aborted int32
	hr, _, _ = syscall.SyscallN(comVtableSlot(fileOp, 22), uintptr(fileOp), uintptr(unsafe.Pointer(&aborted)))
	if int32(hr) == 0 && aborted != 0 {
		return fmt.Errorf("recycle bin operation aborted for %s", cleanPath)
	}
	return nil
}

func recycleBatchOnSTA(cleanPaths []string) map[string]error {
	errs := make(map[string]error)
	if len(cleanPaths) == 0 {
		return errs
	}
	if len(cleanPaths) == 1 {
		if err := recyclePathOnSTA(cleanPaths[0]); err != nil {
			errs[cleanPaths[0]] = err
		}
		return errs
	}

	var fileOp unsafe.Pointer
	hr, _, _ := procOpsCoCreateInstance.Call(
		uintptr(unsafe.Pointer(&clsidFileOperation)),
		0,
		clsctxInprocServer,
		uintptr(unsafe.Pointer(&iidIFileOperation)),
		uintptr(unsafe.Pointer(&fileOp)),
	)
	if int32(hr) < 0 || fileOp == nil {
		for _, p := range cleanPaths {
			errs[p] = mapRecycleHRESULT(hr, p)
		}
		return errs
	}

	flags := uint32(fofAllowUndo | fofSilent | fofNoConfirmation | fofNoErrorUI | fofNoConfirmMkdir | fofWantNukeWarning | fofxRecycleOnDelete)
	hr, _, _ = syscall.SyscallN(comVtableSlot(fileOp, 5), uintptr(fileOp), uintptr(flags))
	if int32(hr) < 0 {
		releaseCOM(fileOp)
		for _, p := range cleanPaths {
			errs[p] = mapRecycleHRESULT(hr, p)
		}
		return errs
	}

	var items []unsafe.Pointer
	var queuedPaths []string
	for _, cleanPath := range cleanPaths {
		utf16Path := append(utf16.Encode([]rune(cleanPath)), 0)
		var shellItem unsafe.Pointer
		hr, _, _ = procSHCreateItemFromParsingName.Call(
			uintptr(unsafe.Pointer(&utf16Path[0])),
			0,
			uintptr(unsafe.Pointer(&iidIShellItem)),
			uintptr(unsafe.Pointer(&shellItem)),
		)
		runtime.KeepAlive(utf16Path)
		if int32(hr) < 0 || shellItem == nil {
			errs[cleanPath] = mapRecycleHRESULT(hr, cleanPath)
			continue
		}
		hr, _, _ = syscall.SyscallN(comVtableSlot(fileOp, 18), uintptr(fileOp), uintptr(shellItem), 0)
		if int32(hr) < 0 {
			releaseCOM(shellItem)
			errs[cleanPath] = mapRecycleHRESULT(hr, cleanPath)
			continue
		}
		items = append(items, shellItem)
		queuedPaths = append(queuedPaths, cleanPath)
	}

	var batchErr error
	if len(queuedPaths) > 0 {
		hr, _, _ = syscall.SyscallN(comVtableSlot(fileOp, 21), uintptr(fileOp))
		if int32(hr) < 0 {
			batchErr = mapRecycleHRESULT(hr, queuedPaths[0])
		} else {
			var aborted int32
			abHr, _, _ := syscall.SyscallN(comVtableSlot(fileOp, 22), uintptr(fileOp), uintptr(unsafe.Pointer(&aborted)))
			if int32(abHr) == 0 && aborted != 0 {
				batchErr = fmt.Errorf("recycle bin batch operation aborted")
			}
		}
	}

	for _, sh := range items {
		releaseCOM(sh)
	}
	releaseCOM(fileOp)

	// If the batch reported a partial failure or abort, retry only items that are still on disk individually.
	if batchErr != nil {
		for _, p := range queuedPaths {
			if _, statErr := os.Lstat(toExtendedWinPath(p)); statErr == nil {
				if singleErr := recyclePathOnSTA(p); singleErr != nil {
					errs[p] = singleErr
				}
			}
		}
	}
	return errs
}

func resolveLnkTargetCOM(ctx context.Context, lnkPath string) (string, error) {
	cleaned := filepath.Clean(strings.TrimSpace(lnkPath))
	if cleaned == "" || cleaned == "." {
		return "", fmt.Errorf("empty shortcut path")
	}

	var resolved string
	err := runOnSTA(ctx, func() error {
		var shellLink unsafe.Pointer
		hr, _, _ := procOpsCoCreateInstance.Call(
			uintptr(unsafe.Pointer(&clsidShellLink)),
			0,
			clsctxInprocServer,
			uintptr(unsafe.Pointer(&iidIShellLinkW)),
			uintptr(unsafe.Pointer(&shellLink)),
		)
		if int32(hr) < 0 || shellLink == nil {
			return fmt.Errorf("CoCreateInstance(ShellLink) failed: 0x%08x", uint32(hr))
		}
		defer releaseCOM(shellLink)

		var persistFile unsafe.Pointer
		hr, _, _ = syscall.SyscallN(
			comVtableSlot(shellLink, 0),
			uintptr(shellLink),
			uintptr(unsafe.Pointer(&iidIPersistFile)),
			uintptr(unsafe.Pointer(&persistFile)),
		)
		if int32(hr) < 0 || persistFile == nil {
			return fmt.Errorf("QueryInterface(IPersistFile) failed: 0x%08x", uint32(hr))
		}
		defer releaseCOM(persistFile)

		utf16Path := append(utf16.Encode([]rune(cleaned)), 0)
		hr, _, _ = syscall.SyscallN(
			comVtableSlot(persistFile, 5),
			uintptr(persistFile),
			uintptr(unsafe.Pointer(&utf16Path[0])),
			uintptr(stgmRead),
		)
		runtime.KeepAlive(utf16Path)
		if int32(hr) < 0 {
			return fmt.Errorf("IPersistFile::Load failed: 0x%08x", uint32(hr))
		}

		buf := make([]uint16, 1024)
		hr, _, _ = syscall.SyscallN(
			comVtableSlot(shellLink, 3),
			uintptr(shellLink),
			uintptr(unsafe.Pointer(&buf[0])),
			uintptr(len(buf)),
			0,
			0,
		)
		if int32(hr) < 0 {
			return fmt.Errorf("IShellLinkW::GetPath failed: 0x%08x", uint32(hr))
		}
		resolved = strings.TrimSpace(syscall.UTF16ToString(buf))
		return nil
	})
	if err != nil {
		return "", err
	}
	if resolved == "" {
		return "", nil
	}
	return filepath.Clean(resolved), nil
}
