//go:build windows

package system

import (
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf16"

	"golang.org/x/sys/windows"
)

const (
	appMoveProgressInterval = 120 * time.Millisecond
	appMoveCopyBufSize      = 256 * 1024
)

// Package var so unit tests can verify small temp-folder moves without requiring huge free-disk headroom.
var appMoveSafetyMarginBytes int64 = 128 * 1024 * 1024

// ListDriveVolumes enumerates fixed and removable Windows volumes with filesystem and junction capabilities.
func ListDriveVolumes() ([]DriveVolumeInfo, error) {
	mask, err := windows.GetLogicalDrives()
	if err != nil {
		return nil, fmt.Errorf("enumerate logical drives: %w", err)
	}

	_, sysDrive := normalizedWinDirAndDrive()
	drives := make([]DriveVolumeInfo, 0, 8)
	for i := 0; i < 26; i++ {
		if mask&(1<<uint(i)) == 0 {
			continue
		}
		letter := fmt.Sprintf("%c:", 'A'+i)
		root := letter + `\`
		rootPtr, ptrErr := windows.UTF16PtrFromString(root)
		if ptrErr != nil {
			continue
		}

		dt := windows.GetDriveType(rootPtr)
		var driveTypeLabel string
		switch dt {
		case windows.DRIVE_FIXED:
			driveTypeLabel = "fixed"
		case windows.DRIVE_REMOVABLE:
			driveTypeLabel = "removable"
		default:
			continue
		}

		var freeCaller, totalBytes, totalFree uint64
		if spaceErr := windows.GetDiskFreeSpaceEx(rootPtr, &freeCaller, &totalBytes, &totalFree); spaceErr != nil {
			continue
		}

		labelBuf := make([]uint16, windows.MAX_PATH+1)
		fsBuf := make([]uint16, 64)
		fsName := ""
		volLabel := ""
		if volErr := windows.GetVolumeInformation(
			rootPtr,
			&labelBuf[0], uint32(len(labelBuf)),
			nil, nil, nil,
			&fsBuf[0], uint32(len(fsBuf)),
		); volErr == nil {
			volLabel = strings.TrimSpace(windows.UTF16ToString(labelBuf))
			fsName = strings.TrimSpace(windows.UTF16ToString(fsBuf))
		}

		drives = append(drives, DriveVolumeInfo{
			Letter:           letter,
			RootPath:         root,
			Label:            volLabel,
			FileSystem:       fsName,
			TotalBytes:       int64(totalBytes),
			FreeBytes:        int64(freeCaller),
			IsSystemDrive:    strings.EqualFold(letter, sysDrive),
			SupportsJunction: strings.EqualFold(fsName, "NTFS") || strings.EqualFold(fsName, "ReFS"),
			DriveType:        driveTypeLabel,
		})
	}
	return drives, nil
}

func volumeDriveLetter(cleanPath string) string {
	vol := filepath.VolumeName(cleanPath)
	if len(vol) == 2 && vol[1] == ':' {
		return strings.ToUpper(vol)
	}
	return ""
}

func volumeFilesystem(rootPath string) string {
	rootPtr, err := windows.UTF16PtrFromString(rootPath)
	if err != nil {
		return ""
	}
	fsBuf := make([]uint16, 64)
	if err := windows.GetVolumeInformation(rootPtr, nil, 0, nil, nil, nil, &fsBuf[0], uint32(len(fsBuf))); err != nil {
		return ""
	}
	return strings.TrimSpace(windows.UTF16ToString(fsBuf))
}

func volumeFreeBytes(pathOrRoot string) (int64, error) {
	vol := volumeDriveLetter(pathOrRoot)
	if vol == "" {
		return 0, fmt.Errorf("missing drive letter for %s", pathOrRoot)
	}
	rootPtr, err := windows.UTF16PtrFromString(vol + `\`)
	if err != nil {
		return 0, err
	}
	var freeCaller, total, totalFree uint64
	if err := windows.GetDiskFreeSpaceEx(rootPtr, &freeCaller, &total, &totalFree); err != nil {
		return 0, err
	}
	return int64(freeCaller), nil
}

func isPathReparsePoint(path string) bool {
	p, err := windows.UTF16PtrFromString(toExtendedWinPath(path))
	if err != nil {
		return false
	}
	attrs, err := windows.GetFileAttributes(p)
	if err != nil {
		return false
	}
	return attrs&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0
}

func encodeJunctionUTF16LEBytes(s string) []byte {
	u16 := utf16.Encode([]rune(s))
	out := make([]byte, len(u16)*2)
	for i, c := range u16 {
		binary.LittleEndian.PutUint16(out[i*2:], c)
	}
	return out
}

func createDirectoryJunction(linkPath, targetPath string) error {
	cleanLink := filepath.Clean(stripExtendedWinPrefix(linkPath))
	cleanTarget := filepath.Clean(stripExtendedWinPrefix(targetPath))
	if !filepath.IsAbs(cleanLink) || !filepath.IsAbs(cleanTarget) {
		return fmt.Errorf("junction paths must be absolute")
	}

	if err := os.Mkdir(cleanLink, 0o755); err != nil {
		return fmt.Errorf("create junction directory %s: %w", cleanLink, err)
	}

	removeOnErr := true
	defer func() {
		if removeOnErr {
			_ = os.Remove(cleanLink)
		}
	}()

	linkPtr, err := windows.UTF16PtrFromString(toExtendedWinPath(cleanLink))
	if err != nil {
		return err
	}
	handle, err := windows.CreateFile(
		linkPtr,
		windows.GENERIC_WRITE,
		0,
		nil,
		windows.OPEN_EXISTING,
		windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OPEN_REPARSE_POINT,
		0,
	)
	if err != nil {
		return fmt.Errorf("open junction directory handle: %w", err)
	}
	defer windows.CloseHandle(handle)

	substitute := `\??\` + cleanTarget
	subBytes := encodeJunctionUTF16LEBytes(substitute)
	printBytes := encodeJunctionUTF16LEBytes(cleanTarget)

	pathBufLen := len(subBytes) + 2 + len(printBytes) + 2
	reparseDataLen := 8 + pathBufLen
	buf := make([]byte, 8+reparseDataLen)

	binary.LittleEndian.PutUint32(buf[0:4], windows.IO_REPARSE_TAG_MOUNT_POINT)
	binary.LittleEndian.PutUint16(buf[4:6], uint16(reparseDataLen))
	binary.LittleEndian.PutUint16(buf[6:8], 0)

	binary.LittleEndian.PutUint16(buf[8:10], 0)
	binary.LittleEndian.PutUint16(buf[10:12], uint16(len(subBytes)))
	binary.LittleEndian.PutUint16(buf[12:14], uint16(len(subBytes)+2))
	binary.LittleEndian.PutUint16(buf[14:16], uint16(len(printBytes)))

	copy(buf[16:], subBytes)
	copy(buf[16+len(subBytes)+2:], printBytes)

	var returned uint32
	if err := windows.DeviceIoControl(
		handle,
		windows.FSCTL_SET_REPARSE_POINT,
		&buf[0],
		uint32(len(buf)),
		nil,
		0,
		&returned,
		nil,
	); err != nil {
		return fmt.Errorf("set NTFS junction reparse point: %w", err)
	}

	removeOnErr = false
	return nil
}

func readJunctionTarget(linkPath string) (string, error) {
	cleanLink := filepath.Clean(stripExtendedWinPrefix(linkPath))
	linkPtr, err := windows.UTF16PtrFromString(toExtendedWinPath(cleanLink))
	if err != nil {
		return "", err
	}
	handle, err := windows.CreateFile(
		linkPtr,
		0,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil,
		windows.OPEN_EXISTING,
		windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OPEN_REPARSE_POINT,
		0,
	)
	if err != nil {
		return "", err
	}
	defer windows.CloseHandle(handle)

	buf := make([]byte, windows.MAXIMUM_REPARSE_DATA_BUFFER_SIZE)
	var returned uint32
	if err := windows.DeviceIoControl(
		handle,
		windows.FSCTL_GET_REPARSE_POINT,
		nil,
		0,
		&buf[0],
		uint32(len(buf)),
		&returned,
		nil,
	); err != nil {
		return "", err
	}
	if returned < 20 {
		return "", fmt.Errorf("reparse buffer too short (%d bytes)", returned)
	}

	tag := binary.LittleEndian.Uint32(buf[0:4])
	if tag != windows.IO_REPARSE_TAG_MOUNT_POINT {
		return "", fmt.Errorf("unexpected reparse tag 0x%08x", tag)
	}

	subOff := int(binary.LittleEndian.Uint16(buf[8:10]))
	subLen := int(binary.LittleEndian.Uint16(buf[10:12]))
	printOff := int(binary.LittleEndian.Uint16(buf[12:14]))
	printLen := int(binary.LittleEndian.Uint16(buf[14:16]))

	decodeSlice := func(off, length int) string {
		start := 16 + off
		end := start + length
		if length <= 0 || start < 16 || end > int(returned) || length%2 != 0 {
			return ""
		}
		u16 := make([]uint16, length/2)
		for i := 0; i < len(u16); i++ {
			u16[i] = binary.LittleEndian.Uint16(buf[start+i*2:])
		}
		return string(utf16.Decode(u16))
	}

	target := decodeSlice(subOff, subLen)
	if strings.HasPrefix(target, `\??\`) {
		target = target[4:]
	}
	if target == "" {
		target = decodeSlice(printOff, printLen)
	}
	if target == "" {
		return "", fmt.Errorf("empty junction target")
	}
	return filepath.Clean(target), nil
}

// CheckJunctionHealth verifies that originalPath is an NTFS directory junction pointing to an existing targetPath.
func CheckJunctionHealth(originalPath, targetPath string) bool {
	cleanOrig := filepath.Clean(stripExtendedWinPrefix(strings.TrimSpace(originalPath)))
	cleanTarget := filepath.Clean(stripExtendedWinPrefix(strings.TrimSpace(targetPath)))
	if cleanOrig == "" || cleanTarget == "" || !isPathReparsePoint(cleanOrig) {
		return false
	}
	actual, err := readJunctionTarget(cleanOrig)
	if err != nil {
		return false
	}
	if !strings.EqualFold(filepath.Clean(actual), cleanTarget) {
		return false
	}
	info, err := os.Stat(toExtendedWinPath(cleanTarget))
	return err == nil && info.IsDir()
}

func resolveMoveTargetPath(sourcePath, rawTargetRoot string) (string, error) {
	trimmed := strings.TrimSpace(strings.Trim(rawTargetRoot, `"`))
	if trimmed == "" {
		volumes, err := ListDriveVolumes()
		if err != nil {
			return "", err
		}
		srcDrive := volumeDriveLetter(sourcePath)
		var best *DriveVolumeInfo
		for i := range volumes {
			v := &volumes[i]
			if !v.SupportsJunction || strings.EqualFold(v.Letter, srcDrive) {
				continue
			}
			if best == nil || v.FreeBytes > best.FreeBytes {
				best = v
			}
		}
		if best == nil {
			return "", fmt.Errorf("no secondary NTFS/ReFS volume found")
		}
		trimmed = filepath.Join(best.RootPath, "SakenMovedApps")
	} else {
		if hasUnsafePathChars(trimmed) {
			return "", fmt.Errorf("target path contains invalid characters")
		}
		trimmed = filepath.Clean(stripExtendedWinPrefix(trimmed))
		if len(trimmed) == 2 && trimmed[1] == ':' {
			trimmed += `\`
		}
		if len(trimmed) == 3 && trimmed[1] == ':' && trimmed[2] == '\\' {
			trimmed = filepath.Join(trimmed, "SakenMovedApps")
		}
	}

	if !filepath.IsAbs(trimmed) || strings.HasPrefix(trimmed, `\\`) {
		return "", fmt.Errorf("target must be a local absolute drive path")
	}

	appFolder := filepath.Base(sourcePath)
	return filepath.Join(trimmed, appFolder), nil
}

func isParentWritable(dir string) bool {
	parent := filepath.Dir(dir)
	for parent != "" && !dirExists(parent) {
		next := filepath.Dir(parent)
		if next == parent {
			break
		}
		parent = next
	}
	if parent == "" || !dirExists(parent) {
		return false
	}
	probe, err := os.CreateTemp(parent, ".saken-perm-*")
	if err != nil {
		return false
	}
	name := probe.Name()
	_ = probe.Close()
	_ = os.Remove(name)
	return true
}

func pathRequiresElevation(src, dst string) bool {
	if windows.GetCurrentProcessToken().IsElevated() {
		return false
	}
	if !isParentWritable(src) || !isParentWritable(dst) {
		return true
	}
	normSrc := normalizeWinPath(src)
	normDst := normalizeWinPath(dst)
	for _, envName := range []string{"ProgramFiles", "ProgramFiles(x86)", "ProgramW6432", "ProgramData", "SystemRoot"} {
		root := normalizeWinPath(os.Getenv(envName))
		if root == "" {
			continue
		}
		if strings.HasPrefix(normSrc, root+`\`) || strings.HasPrefix(normDst, root+`\`) {
			return true
		}
	}
	return false
}

func measureDirectoryTree(root string) (fileCount int, totalBytes int64, err error) {
	clean := filepath.Clean(stripExtendedWinPrefix(strings.TrimSpace(root)))
	if clean == "" || hasUnsafePathChars(clean) || isUNCPath(clean) {
		return 0, 0, fmt.Errorf("invalid folder path: %s", root)
	}
	extRoot := toExtendedWinPath(clean)
	rootInfo, rootErr := os.Lstat(extRoot)
	if rootErr != nil {
		return 0, 0, rootErr
	}
	if !rootInfo.IsDir() || isReparseOrSymlinkMode(rootInfo.Mode()) || isPathReparsePoint(clean) {
		return 0, 0, fmt.Errorf("refusing symlink or NTFS junction root: %s", clean)
	}
	err = filepath.WalkDir(extRoot, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if path != extRoot && (d.Type()&fs.ModeSymlink != 0 || isReparseOrSymlinkMode(d.Type())) {
			return fmt.Errorf("source folder contains nested symlinks or junctions (%s)", d.Name())
		}
		if d.IsDir() {
			return nil
		}
		info, infoErr := d.Info()
		if infoErr != nil {
			return infoErr
		}
		if info.Mode().IsRegular() {
			fileCount++
			totalBytes += info.Size()
		}
		return nil
	})
	return fileCount, totalBytes, err
}

func directoryIsNonEmpty(path string) (exists bool, nonEmpty bool) {
	info, err := os.Lstat(toExtendedWinPath(path))
	if err != nil {
		return false, false
	}
	if !info.IsDir() {
		return true, true
	}
	entries, err := os.ReadDir(toExtendedWinPath(path))
	if err != nil {
		return true, true
	}
	return true, len(entries) > 0
}

func detectMoveWarnings(cleanSrc, targetPath, appName string) []string {
	var warnings []string
	combined := strings.ToLower(cleanSrc + " " + appName)
	for _, kw := range []string{
		"riot games", "valorant", "vanguard", "fortnite", "epic games",
		"easyanticheat", "battleye", "steamapps", "ubisoft", "ea games",
		"origin games", "call of duty", "genshin", "faceit",
	} {
		if strings.Contains(combined, kw) {
			warnings = append(warnings, "anticheat")
			break
		}
	}

	if vol := volumeDriveLetter(targetPath); vol != "" {
		if rootPtr, err := windows.UTF16PtrFromString(vol + `\`); err == nil {
			if windows.GetDriveType(rootPtr) == windows.DRIVE_REMOVABLE {
				warnings = append(warnings, "removable_drive")
			}
		}
	}
	return warnings
}

// removeDirForceReadOnly clears Read-Only attributes and retries removal to avoid silent multi-GB leftovers.
func removeDirForceReadOnly(root string) error {
	clean := filepath.Clean(stripExtendedWinPrefix(strings.TrimSpace(root)))
	if clean == "" || hasUnsafePathChars(clean) || isUNCPath(clean) || isProtectedPath(clean) {
		return fmt.Errorf("refusing unsafe or protected directory cleanup: %s", root)
	}
	ext := toExtendedWinPath(clean)
	rootInfo, statErr := os.Lstat(ext)
	if statErr != nil {
		if isFileGoneErr(statErr) {
			return nil
		}
		return statErr
	}
	if !rootInfo.IsDir() || isReparseOrSymlinkMode(rootInfo.Mode()) || isPathReparsePoint(clean) {
		return fmt.Errorf("refusing symlink or NTFS junction cleanup: %s", clean)
	}
	var lastErr error
	for attempt := 0; attempt < 3; attempt++ {
		if err := removePathNoFollowReparse(clean); err == nil {
			return nil
		} else {
			lastErr = err
		}
		_ = filepath.WalkDir(ext, func(p string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return nil
			}
			if isReparseOrSymlinkMode(d.Type()) {
				if d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			if ptr, err := windows.UTF16PtrFromString(p); err == nil {
				if attrs, aErr := windows.GetFileAttributes(ptr); aErr == nil && attrs&windows.FILE_ATTRIBUTE_READONLY != 0 {
					cleared := attrs &^ windows.FILE_ATTRIBUTE_READONLY
					if cleared == 0 {
						cleared = windows.FILE_ATTRIBUTE_NORMAL
					}
					_ = windows.SetFileAttributes(ptr, cleared)
				}
			}
			return nil
		})
		time.Sleep(time.Duration(150*(attempt+1)) * time.Millisecond)
	}
	return lastErr
}

// PreviewAppMove validates safety, NTFS support, free space, and elevation requirements for moving an app directory.
func PreviewAppMove(req AppMoveRequest) AppMovePreview {
	preview := AppMovePreview{
		AppName: strings.TrimSpace(req.AppName),
	}

	rawSrc := strings.TrimSpace(strings.Trim(req.SourcePath, `"`))
	if rawSrc == "" || hasUnsafePathChars(rawSrc) {
		preview.BlockReason = "Source folder path is empty or invalid"
		return preview
	}
	cleanSrc := filepath.Clean(stripExtendedWinPrefix(rawSrc))
	preview.SourcePath = cleanSrc
	preview.SourceDrive = volumeDriveLetter(cleanSrc)

	if !filepath.IsAbs(cleanSrc) || strings.HasPrefix(cleanSrc, `\\`) || len(cleanSrc) <= 3 {
		preview.BlockReason = "Source must be a local application folder (drive roots and network paths are blocked)"
		return preview
	}
	if isProtectedPath(cleanSrc) {
		preview.BlockReason = "Protected Windows or user-profile root folders cannot be moved"
		return preview
	}
	if exePath, exeErr := os.Executable(); exeErr == nil {
		normExe := normalizeWinPath(exePath)
		normSrc := normalizeWinPath(cleanSrc)
		if normExe == normSrc || strings.HasPrefix(normExe, normSrc+`\`) {
			preview.BlockReason = "Cannot move Saken Uninstaller's own application directory"
			return preview
		}
	}

	srcInfo, statErr := os.Lstat(toExtendedWinPath(cleanSrc))
	if statErr != nil || !srcInfo.IsDir() {
		preview.BlockReason = "Source folder does not exist on disk"
		return preview
	}
	if isPathReparsePoint(cleanSrc) {
		preview.BlockReason = "Folder is already an NTFS junction or reparse point"
		return preview
	}

	targetPath, tgtErr := resolveMoveTargetPath(cleanSrc, req.TargetRoot)
	if tgtErr != nil {
		preview.BlockReason = tgtErr.Error()
		return preview
	}
	if isUNCPath(targetPath) || isProtectedPath(targetPath) || isPathReparsePoint(targetPath) {
		preview.BlockReason = "Target folder path is protected, network-based, or an NTFS reparse point"
		return preview
	}
	preview.TargetPath = targetPath
	preview.TargetDrive = volumeDriveLetter(targetPath)

	normSrc := normalizeWinPath(cleanSrc)
	normDst := normalizeWinPath(targetPath)
	if normSrc == normDst || strings.HasPrefix(normDst, normSrc+`\`) || strings.HasPrefix(normSrc, normDst+`\`) {
		preview.BlockReason = "Target folder cannot be identical to or nested inside source folder"
		return preview
	}

	srcFS := volumeFilesystem(preview.SourceDrive + `\`)
	dstFS := volumeFilesystem(preview.TargetDrive + `\`)
	if !strings.EqualFold(srcFS, "NTFS") && !strings.EqualFold(srcFS, "ReFS") {
		preview.BlockReason = fmt.Sprintf("Source volume (%s) must use NTFS to host a directory junction", srcFS)
		return preview
	}
	if !strings.EqualFold(dstFS, "NTFS") && !strings.EqualFold(dstFS, "ReFS") {
		preview.BlockReason = fmt.Sprintf("Target volume (%s) does not support NTFS directory junctions", dstFS)
		return preview
	}

	if _, nonEmpty := directoryIsNonEmpty(targetPath); nonEmpty {
		preview.BlockReason = fmt.Sprintf("Target folder already exists and is not empty: %s", targetPath)
		return preview
	}

	fileCount, totalBytes, walkErr := measureDirectoryTree(cleanSrc)
	if walkErr != nil {
		preview.BlockReason = walkErr.Error()
		return preview
	}
	preview.FileCount = fileCount
	preview.SourceBytes = totalBytes

	freeBytes, freeErr := volumeFreeBytes(targetPath)
	if freeErr != nil {
		preview.BlockReason = fmt.Sprintf("Unable to query free disk space: %v", freeErr)
		return preview
	}
	preview.TargetFreeBytes = freeBytes
	preview.EnoughSpace = freeBytes >= totalBytes+appMoveSafetyMarginBytes
	preview.NeedsAdmin = pathRequiresElevation(cleanSrc, targetPath)
	preview.Warnings = detectMoveWarnings(cleanSrc, targetPath, preview.AppName)
	if !preview.EnoughSpace {
		preview.BlockReason = "Insufficient free space on target drive (requires app size + 128 MB buffer)"
		return preview
	}

	preview.CanMove = true
	return preview
}

func emitMoveProgress(onProgress func(AppMoveProgressEvent), evt AppMoveProgressEvent) {
	if onProgress == nil {
		return
	}
	if evt.TotalBytes > 0 && evt.Percent == 0 && evt.CopiedBytes > 0 {
		pct := int((evt.CopiedBytes * 100) / evt.TotalBytes)
		if pct > 100 {
			pct = 100
		}
		evt.Percent = pct
	}
	onProgress(evt)
}

func copyFilePreservingTimes(src, dst string, info fs.FileInfo, copyBuf []byte) error {
	in, err := os.Open(toExtendedWinPath(src))
	if err != nil {
		return err
	}
	defer in.Close()

	cleanDst := filepath.Clean(stripExtendedWinPrefix(dst))
	if dstInfo, lerr := os.Lstat(toExtendedWinPath(cleanDst)); lerr == nil {
		if dstInfo.IsDir() || isReparseOrSymlinkMode(dstInfo.Mode()) || isPathReparsePoint(cleanDst) {
			return fmt.Errorf("refusing symlink or directory destination: %s", cleanDst)
		}
		if rmErr := os.Remove(toExtendedWinPath(cleanDst)); rmErr != nil {
			return rmErr
		}
	}

	out, err := os.OpenFile(toExtendedWinPath(cleanDst), os.O_CREATE|os.O_WRONLY|os.O_EXCL, info.Mode().Perm())
	if err != nil {
		return err
	}

	_, copyErr := io.CopyBuffer(out, in, copyBuf)
	closeErr := out.Close()
	if copyErr != nil {
		_ = os.Remove(toExtendedWinPath(dst))
		return copyErr
	}
	if closeErr != nil {
		_ = os.Remove(toExtendedWinPath(dst))
		return closeErr
	}
	_ = os.Chtimes(toExtendedWinPath(dst), time.Now(), info.ModTime())
	return nil
}

func copyDirectoryTree(
	ctx context.Context,
	srcRoot string,
	dstRoot string,
	totalFiles int,
	totalBytes int64,
	onProgress func(AppMoveProgressEvent),
) (copiedFiles int, copiedBytes int64, err error) {
	cleanSrc := filepath.Clean(stripExtendedWinPrefix(strings.TrimSpace(srcRoot)))
	cleanDst := filepath.Clean(stripExtendedWinPrefix(strings.TrimSpace(dstRoot)))
	if cleanSrc == "" || cleanDst == "" || isUNCPath(cleanSrc) || isUNCPath(cleanDst) {
		return 0, 0, fmt.Errorf("invalid source or destination folder")
	}
	extSrc := toExtendedWinPath(cleanSrc)
	srcInfo, srcErr := os.Lstat(extSrc)
	if srcErr != nil {
		return 0, 0, srcErr
	}
	if !srcInfo.IsDir() || isReparseOrSymlinkMode(srcInfo.Mode()) || isPathReparsePoint(cleanSrc) || hasReparseAncestor(cleanSrc) {
		return 0, 0, fmt.Errorf("refusing symlink or NTFS junction source: %s", cleanSrc)
	}
	if hasReparseAncestor(cleanDst) {
		return 0, 0, fmt.Errorf("refusing destination under NTFS junction/reparse ancestor: %s", cleanDst)
	}
	if dstInfo, dstErr := os.Lstat(toExtendedWinPath(cleanDst)); dstErr == nil {
		if !dstInfo.IsDir() || isReparseOrSymlinkMode(dstInfo.Mode()) || isPathReparsePoint(cleanDst) {
			return 0, 0, fmt.Errorf("refusing symlink or non-directory destination: %s", cleanDst)
		}
	}
	if mkErr := os.MkdirAll(toExtendedWinPath(cleanDst), 0o755); mkErr != nil {
		return 0, 0, fmt.Errorf("create destination folder %s: %w", cleanDst, mkErr)
	}

	copyBuf := make([]byte, appMoveCopyBufSize)
	lastEmit := time.Time{}

	walkErr := filepath.WalkDir(extSrc, func(curr string, d fs.DirEntry, inErr error) error {
		if inErr != nil {
			return inErr
		}
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}

		rel, relErr := filepath.Rel(extSrc, curr)
		if relErr != nil {
			return relErr
		}
		if rel == "." {
			return nil
		}
		target := filepath.Join(dstRoot, rel)

		if d.Type()&fs.ModeSymlink != 0 || isReparseOrSymlinkMode(d.Type()) {
			return fmt.Errorf("refusing nested reparse point: %s", curr)
		}
		if d.IsDir() {
			if subInfo, lerr := os.Lstat(toExtendedWinPath(target)); lerr == nil {
				if !subInfo.IsDir() || isReparseOrSymlinkMode(subInfo.Mode()) || isPathReparsePoint(target) {
					return fmt.Errorf("refusing nested destination reparse point: %s", target)
				}
				return nil
			}
			return os.MkdirAll(toExtendedWinPath(target), 0o755)
		}

		info, infoErr := d.Info()
		if infoErr != nil {
			return infoErr
		}
		if !info.Mode().IsRegular() {
			return nil
		}

		if err := copyFilePreservingTimes(curr, target, info, copyBuf); err != nil {
			return fmt.Errorf("copy %s: %w", rel, err)
		}
		copiedFiles++
		copiedBytes += info.Size()

		now := time.Now()
		if lastEmit.IsZero() || now.Sub(lastEmit) >= appMoveProgressInterval || copiedFiles == totalFiles {
			lastEmit = now
			emitMoveProgress(onProgress, AppMoveProgressEvent{
				Stage:       "copying",
				Message:     filepath.Base(target),
				CopiedFiles: copiedFiles,
				TotalFiles:  totalFiles,
				CopiedBytes: copiedBytes,
				TotalBytes:  totalBytes,
			})
		}
		return nil
	})
	if walkErr != nil {
		return copiedFiles, copiedBytes, walkErr
	}
	return copiedFiles, copiedBytes, nil
}

// MoveAppFolder transactionally copies an application folder to another drive and replaces source with an NTFS junction.
func MoveAppFolder(ctx context.Context, req AppMoveRequest, onProgress func(AppMoveProgressEvent)) (AppMoveResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}

	emitMoveProgress(onProgress, AppMoveProgressEvent{Stage: "validating"})
	preview := PreviewAppMove(req)
	if !preview.CanMove {
		return AppMoveResult{}, fmt.Errorf("%s", preview.BlockReason)
	}

	if req.StopProcesses {
		emitMoveProgress(onProgress, AppMoveProgressEvent{
			Stage:      "stopping_processes",
			TotalFiles: preview.FileCount,
			TotalBytes: preview.SourceBytes,
		})
		stopProcessesInDir(preview.SourcePath)
		time.Sleep(250 * time.Millisecond)
	}

	cleanupTarget := func() {
		_ = removeNodeNoFollowReparse(preview.TargetPath)
	}

	copiedFiles, copiedBytes, copyErr := copyDirectoryTree(
		ctx,
		preview.SourcePath,
		preview.TargetPath,
		preview.FileCount,
		preview.SourceBytes,
		onProgress,
	)
	if copyErr != nil {
		cleanupTarget()
		return AppMoveResult{}, copyErr
	}

	emitMoveProgress(onProgress, AppMoveProgressEvent{
		Stage:       "verifying",
		CopiedFiles: copiedFiles,
		TotalFiles:  preview.FileCount,
		CopiedBytes: copiedBytes,
		TotalBytes:  preview.SourceBytes,
		Percent:     95,
	})
	dstFiles, dstBytes, verErr := measureDirectoryTree(preview.TargetPath)
	if verErr != nil {
		cleanupTarget()
		return AppMoveResult{}, fmt.Errorf("verify destination copy: %w", verErr)
	}
	if dstFiles != preview.FileCount || dstBytes != preview.SourceBytes {
		cleanupTarget()
		return AppMoveResult{}, fmt.Errorf(
			"copy verification mismatch (expected %d files / %d bytes, got %d files / %d bytes)",
			preview.FileCount, preview.SourceBytes, dstFiles, dstBytes,
		)
	}

	emitMoveProgress(onProgress, AppMoveProgressEvent{
		Stage:       "linking",
		CopiedFiles: dstFiles,
		TotalFiles:  preview.FileCount,
		CopiedBytes: dstBytes,
		TotalBytes:  preview.SourceBytes,
		Percent:     98,
	})

	stagingBackup := fmt.Sprintf("%s.saken-move-%d", preview.SourcePath, time.Now().UnixNano())
	if err := os.Rename(toExtendedWinPath(preview.SourcePath), toExtendedWinPath(stagingBackup)); err != nil {
		cleanupTarget()
		return AppMoveResult{}, fmt.Errorf("source folder is in use or locked (%w); close the app and retry", err)
	}

	if err := createDirectoryJunction(preview.SourcePath, preview.TargetPath); err != nil {
		_ = os.Rename(toExtendedWinPath(stagingBackup), toExtendedWinPath(preview.SourcePath))
		cleanupTarget()
		return AppMoveResult{}, err
	}
	if !CheckJunctionHealth(preview.SourcePath, preview.TargetPath) {
		_ = os.Remove(toExtendedWinPath(preview.SourcePath))
		_ = os.Rename(toExtendedWinPath(stagingBackup), toExtendedWinPath(preview.SourcePath))
		cleanupTarget()
		return AppMoveResult{}, fmt.Errorf("NTFS junction verification failed after creation")
	}

	emitMoveProgress(onProgress, AppMoveProgressEvent{
		Stage:       "cleaning_old",
		CopiedFiles: dstFiles,
		TotalFiles:  preview.FileCount,
		CopiedBytes: dstBytes,
		TotalBytes:  preview.SourceBytes,
		Percent:     99,
	})
	var warning string
	if cleanErr := removeDirForceReadOnly(stagingBackup); cleanErr != nil {
		warning = fmt.Sprintf("App relocated, but temporary folder could not be deleted automatically (%s): %v", stagingBackup, cleanErr)
	}

	appName := strings.TrimSpace(req.AppName)
	if appName == "" {
		appName = filepath.Base(preview.SourcePath)
	}
	record := MovedAppRecord{
		ID:              fmt.Sprintf("mv-%d", time.Now().UnixNano()),
		AppID:           strings.TrimSpace(req.AppID),
		AppName:         appName,
		Publisher:       strings.TrimSpace(req.Publisher),
		OriginalPath:    preview.SourcePath,
		TargetPath:      preview.TargetPath,
		SizeBytes:       dstBytes,
		MovedAt:         time.Now().UTC().Format(time.RFC3339),
		JunctionHealthy: true,
	}

	emitMoveProgress(onProgress, AppMoveProgressEvent{
		Stage:       "done",
		CopiedFiles: dstFiles,
		TotalFiles:  preview.FileCount,
		CopiedBytes: dstBytes,
		TotalBytes:  preview.SourceBytes,
		Percent:     100,
	})
	return AppMoveResult{
		Record:      record,
		CopiedFiles: dstFiles,
		CopiedBytes: dstBytes,
		Warning:     warning,
	}, nil
}

// RestoreMovedApp copies a moved folder back to its original location, removes the NTFS junction, and cleans targetPath.
func RestoreMovedApp(ctx context.Context, rec MovedAppRecord, stopProcesses bool, onProgress func(AppMoveProgressEvent)) (AppMoveResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}

	rawOrig := strings.TrimSpace(strings.Trim(rec.OriginalPath, `"`))
	rawTarget := strings.TrimSpace(strings.Trim(rec.TargetPath, `"`))
	if hasUnsafePathChars(rawOrig) || hasUnsafePathChars(rawTarget) || isUNCPath(rawOrig) || isUNCPath(rawTarget) {
		return AppMoveResult{}, fmt.Errorf("invalid or network moved app paths")
	}
	orig := filepath.Clean(stripExtendedWinPrefix(rawOrig))
	target := filepath.Clean(stripExtendedWinPrefix(rawTarget))
	if orig == "" || target == "" || !filepath.IsAbs(orig) || !filepath.IsAbs(target) || isProtectedPath(orig) || isProtectedPath(target) {
		return AppMoveResult{}, fmt.Errorf("invalid or protected moved app paths")
	}
	targetInfo, targetErr := os.Lstat(toExtendedWinPath(target))
	if targetErr != nil || !targetInfo.IsDir() || isReparseOrSymlinkMode(targetInfo.Mode()) || isPathReparsePoint(target) {
		return AppMoveResult{}, fmt.Errorf("target folder is missing or is an unsafe reparse point: %s", target)
	}
	_, origErr := os.Lstat(toExtendedWinPath(orig))
	if origErr == nil {
		if !isPathReparsePoint(orig) {
			return AppMoveResult{}, fmt.Errorf("original location is already a normal entry, not a junction")
		}
	} else if !isFileGoneErr(origErr) {
		return AppMoveResult{}, fmt.Errorf("inspect original location %s: %w", orig, origErr)
	} else if pathRequiresElevation(target, orig) {
		return AppMoveResult{}, fmt.Errorf("refusing to restore into privileged directory without an existing NTFS junction: %s", orig)
	}

	emitMoveProgress(onProgress, AppMoveProgressEvent{Stage: "validating"})
	totalFiles, totalBytes, walkErr := measureDirectoryTree(target)
	if walkErr != nil {
		return AppMoveResult{}, fmt.Errorf("scan moved folder: %w", walkErr)
	}
	freeOrig, freeErr := volumeFreeBytes(orig)
	if freeErr != nil {
		return AppMoveResult{}, fmt.Errorf("check original drive space: %w", freeErr)
	}
	if freeOrig < totalBytes+appMoveSafetyMarginBytes {
		return AppMoveResult{}, fmt.Errorf("insufficient free space on original drive to restore (%s needed)", formatBytesSimple(totalBytes))
	}
	if pathRequiresElevation(target, orig) {
		return AppMoveResult{}, fmt.Errorf("administrator privileges are required to restore into %s", orig)
	}

	if stopProcesses {
		emitMoveProgress(onProgress, AppMoveProgressEvent{
			Stage:      "stopping_processes",
			TotalFiles: totalFiles,
			TotalBytes: totalBytes,
		})
		stopProcessesInDir(orig)
		stopProcessesInDir(target)
		time.Sleep(250 * time.Millisecond)
	}

	restoreStaging := fmt.Sprintf("%s.saken-restore-%d", orig, time.Now().UnixNano())
	copiedFiles, copiedBytes, copyErr := copyDirectoryTree(ctx, target, restoreStaging, totalFiles, totalBytes, onProgress)
	if copyErr != nil {
		_ = removeNodeNoFollowReparse(restoreStaging)
		return AppMoveResult{}, copyErr
	}

	emitMoveProgress(onProgress, AppMoveProgressEvent{
		Stage:       "verifying",
		CopiedFiles: copiedFiles,
		TotalFiles:  totalFiles,
		CopiedBytes: copiedBytes,
		TotalBytes:  totalBytes,
		Percent:     95,
	})
	verFiles, verBytes, verErr := measureDirectoryTree(restoreStaging)
	if verErr != nil || verFiles != totalFiles || verBytes != totalBytes {
		_ = removeNodeNoFollowReparse(restoreStaging)
		return AppMoveResult{}, fmt.Errorf("restore verification mismatch")
	}

	emitMoveProgress(onProgress, AppMoveProgressEvent{
		Stage:       "linking",
		CopiedFiles: verFiles,
		TotalFiles:  totalFiles,
		CopiedBytes: verBytes,
		TotalBytes:  totalBytes,
		Percent:     98,
	})

	hadJunction := origErr == nil && isPathReparsePoint(orig)
	if hadJunction {
		// os.Remove deletes only the NTFS junction reparse point without touching files in target.
		if err := os.Remove(toExtendedWinPath(orig)); err != nil {
			_ = removeNodeNoFollowReparse(restoreStaging)
			return AppMoveResult{}, fmt.Errorf("remove NTFS junction %s: %w", orig, err)
		}
	}

	if err := os.Rename(toExtendedWinPath(restoreStaging), toExtendedWinPath(orig)); err != nil {
		if hadJunction {
			_ = createDirectoryJunction(orig, target)
		}
		_ = removeNodeNoFollowReparse(restoreStaging)
		return AppMoveResult{}, fmt.Errorf("restore folder rename failed: %w", err)
	}

	emitMoveProgress(onProgress, AppMoveProgressEvent{
		Stage:       "cleaning_old",
		CopiedFiles: verFiles,
		TotalFiles:  totalFiles,
		CopiedBytes: verBytes,
		TotalBytes:  totalBytes,
		Percent:     99,
	})
	var warning string
	if cleanErr := removeDirForceReadOnly(target); cleanErr != nil {
		warning = fmt.Sprintf("App restored, but previous destination folder remains on disk (%s): %v", target, cleanErr)
	}
	// Best-effort cleanup of empty SakenMovedApps parent directory.
	_ = os.Remove(filepath.Dir(target))

	rec.JunctionHealthy = false
	emitMoveProgress(onProgress, AppMoveProgressEvent{
		Stage:       "done",
		CopiedFiles: verFiles,
		TotalFiles:  totalFiles,
		CopiedBytes: verBytes,
		TotalBytes:  totalBytes,
		Percent:     100,
	})
	return AppMoveResult{
		Record:      rec,
		CopiedFiles: verFiles,
		CopiedBytes: verBytes,
		Restored:    true,
		Warning:     warning,
	}, nil
}

func formatBytesSimple(b int64) string {
	const (
		kb = 1024
		mb = 1024 * kb
		gb = 1024 * mb
	)
	switch {
	case b >= gb:
		return fmt.Sprintf("%.2f GB", float64(b)/float64(gb))
	case b >= mb:
		return fmt.Sprintf("%.1f MB", float64(b)/float64(mb))
	case b >= kb:
		return fmt.Sprintf("%.0f KB", float64(b)/float64(kb))
	default:
		return fmt.Sprintf("%d B", b)
	}
}
