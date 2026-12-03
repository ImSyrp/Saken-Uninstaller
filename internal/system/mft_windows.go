//go:build windows

package system

import (
	"context"
	"encoding/binary"
	"fmt"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	fsctlGetNTFSVolumeData = 0x00090064
	ntfsRootRecordIndex    = uint32(5)
	ntfsFirstUserRecord    = 24
	ntfsUSASectorStride    = 512
	ntfsMaxCachedRecords   = 8_000_000
	ntfsReadChunkBytes     = 4 * 1024 * 1024
	filetimeEpochDiff      = int64(116444736000000000)

	mftFlagInUse   uint8 = 1 << 0
	mftFlagDir     uint8 = 1 << 1
	mftFlagReparse uint8 = 1 << 2
)

type ntfsVolumeDataBuffer struct {
	VolumeSerialNumber           int64
	NumberSectors                int64
	TotalClusters                int64
	FreeClusters                 int64
	TotalReserved                int64
	BytesPerSector               uint32
	BytesPerCluster              uint32
	BytesPerFileRecordSegment    uint32
	ClustersPerFileRecordSegment uint32
	MftValidDataLength           int64
	MftStartLcn                  int64
	Mft2StartLcn                 int64
	MftZoneStart                 int64
	MftZoneEnd                   int64
}

type mftExtent struct {
	offsetBytes int64
	lengthBytes int64
}

type mftNode struct {
	parent      uint32
	name        string
	size        int64
	modTimeNano int64
	flags       uint8
}

type mftExtensionUpdate struct {
	baseRef uint32
	node    mftNode
}

type mftVolumeSnapshot struct {
	driveRoot string
	nodes     []mftNode
}

func filetimeToUnixNano(ft int64) int64 {
	if ft <= filetimeEpochDiff {
		return 0
	}
	return (ft - filetimeEpochDiff) * 100
}

func decodeUTF16LE(raw []byte) string {
	n := len(raw) / 2
	if n == 0 {
		return ""
	}
	words := make([]uint16, n)
	for i := 0; i < n; i++ {
		words[i] = binary.LittleEndian.Uint16(raw[i*2:])
	}
	return string(utf16.Decode(words))
}

// applyUSAFixup restores the 2-byte end-of-sector bytes overwritten by the NTFS Update Sequence Number.
func applyUSAFixup(rec []byte, sectorStride int) bool {
	if len(rec) < 48 || sectorStride <= 2 {
		return false
	}
	usaOffset := int(binary.LittleEndian.Uint16(rec[4:6]))
	usaCount := int(binary.LittleEndian.Uint16(rec[6:8]))
	if usaCount < 2 || usaOffset < 42 || usaOffset+usaCount*2 > len(rec) {
		return false
	}
	if (usaCount-1)*sectorStride > len(rec) {
		return false
	}

	usn0, usn1 := rec[usaOffset], rec[usaOffset+1]
	for sec := 1; sec < usaCount; sec++ {
		tail := sec*sectorStride - 2
		if rec[tail] != usn0 || rec[tail+1] != usn1 {
			return false
		}
		fixIdx := usaOffset + sec*2
		rec[tail] = rec[fixIdx]
		rec[tail+1] = rec[fixIdx+1]
	}
	return true
}

func parseNTFSDataRuns(runs []byte, bytesPerCluster int64) ([]mftExtent, error) {
	if bytesPerCluster <= 0 {
		return nil, fmt.Errorf("invalid bytesPerCluster: %d", bytesPerCluster)
	}
	var extents []mftExtent
	var curLCN int64
	pos := 0

	for pos < len(runs) {
		header := runs[pos]
		pos++
		if header == 0 {
			break
		}
		lenBytes := int(header & 0x0F)
		offBytes := int((header >> 4) & 0x0F)
		if lenBytes == 0 || lenBytes > 8 || offBytes > 8 || pos+lenBytes+offBytes > len(runs) {
			return nil, fmt.Errorf("invalid NTFS data run header 0x%02x", header)
		}

		var clusterCount uint64
		for i := 0; i < lenBytes; i++ {
			clusterCount |= uint64(runs[pos+i]) << (8 * i)
		}
		pos += lenBytes

		if offBytes == 0 {
			// Sparse run without backing disk extent.
			continue
		}

		var rawDelta uint64
		for i := 0; i < offBytes; i++ {
			rawDelta |= uint64(runs[pos+i]) << (8 * i)
		}
		// NTFS LCN offsets are signed relative integers.
		if runs[pos+offBytes-1]&0x80 != 0 && offBytes < 8 {
			rawDelta |= ^uint64(0) << (8 * offBytes)
		}
		pos += offBytes

		curLCN += int64(rawDelta)
		if curLCN < 0 {
			return nil, fmt.Errorf("negative NTFS LCN computed: %d", curLCN)
		}
		if clusterCount > 0 {
			extents = append(extents, mftExtent{
				offsetBytes: curLCN * bytesPerCluster,
				lengthBytes: int64(clusterCount) * bytesPerCluster,
			})
		}
	}

	if len(extents) == 0 {
		return nil, fmt.Errorf("no NTFS data runs found")
	}
	return extents, nil
}

func parseRecord0Extents(rec []byte, bytesPerCluster int64) ([]mftExtent, error) {
	if len(rec) < 48 || rec[0] != 'F' || rec[1] != 'I' || rec[2] != 'L' || rec[3] != 'E' {
		return nil, fmt.Errorf("invalid MFT record 0 magic")
	}
	buf := make([]byte, len(rec))
	copy(buf, rec)
	if !applyUSAFixup(buf, ntfsUSASectorStride) {
		return nil, fmt.Errorf("MFT record 0 USA fixup failed")
	}

	limit := len(buf)
	if bytesInUse := int(binary.LittleEndian.Uint32(buf[24:28])); bytesInUse > 48 && bytesInUse < limit {
		limit = bytesInUse
	}
	off := int(binary.LittleEndian.Uint16(buf[20:22]))
	for off >= 24 && off+16 <= limit {
		attrType := binary.LittleEndian.Uint32(buf[off : off+4])
		if attrType == 0xFFFFFFFF {
			break
		}
		attrLen := int(binary.LittleEndian.Uint32(buf[off+4 : off+8]))
		if attrLen < 16 || off+attrLen > limit {
			break
		}
		if attrType == 0x20 {
			return nil, fmt.Errorf("fragmented MFT uses $ATTRIBUTE_LIST")
		}
		nonResident := buf[off+8]
		nameLen := buf[off+9]
		if attrType == 0x80 && nonResident == 1 && nameLen == 0 && off+34 <= off+attrLen {
			runsOff := int(binary.LittleEndian.Uint16(buf[off+32 : off+34]))
			if runsOff >= 34 && off+runsOff < off+attrLen {
				return parseNTFSDataRuns(buf[off+runsOff:off+attrLen], bytesPerCluster)
			}
		}
		off += attrLen
	}
	return nil, fmt.Errorf("$MFT $DATA attribute not found")
}

func parseMFTRecord(rec []byte) (node mftNode, baseRef uint32, isExt bool, ok bool) {
	if len(rec) < 48 || rec[0] != 'F' || rec[1] != 'I' || rec[2] != 'L' || rec[3] != 'E' {
		return mftNode{}, 0, false, false
	}
	recFlags := binary.LittleEndian.Uint16(rec[22:24])
	if recFlags&0x0001 == 0 {
		return mftNode{}, 0, false, false
	}
	if !applyUSAFixup(rec, ntfsUSASectorStride) {
		return mftNode{}, 0, false, false
	}

	baseRef64 := binary.LittleEndian.Uint64(rec[32:40]) & 0x0000FFFFFFFFFFFF
	if baseRef64 != 0 {
		baseRef = uint32(baseRef64)
		isExt = true
	}

	flags := mftFlagInUse
	if recFlags&0x0002 != 0 {
		flags |= mftFlagDir
	}

	limit := len(rec)
	if bytesInUse := int(binary.LittleEndian.Uint32(rec[24:28])); bytesInUse > 48 && bytesInUse < limit {
		limit = bytesInUse
	}

	var (
		siModNano   int64
		fnModNano   int64
		fnSize      int64
		dataSize    int64
		hasDataSize bool
		bestName    string
		bestParent  uint32
		bestNS      byte = 255
	)

	off := int(binary.LittleEndian.Uint16(rec[20:22]))
	for off >= 24 && off+16 <= limit {
		attrType := binary.LittleEndian.Uint32(rec[off : off+4])
		if attrType == 0xFFFFFFFF {
			break
		}
		attrLen := int(binary.LittleEndian.Uint32(rec[off+4 : off+8]))
		if attrLen < 16 || off+attrLen > limit {
			break
		}

		nonResident := rec[off+8]
		nameLen := rec[off+9]

		if nonResident == 0 {
			if off+24 > off+attrLen {
				break
			}
			valLen := int(binary.LittleEndian.Uint32(rec[off+16 : off+20]))
			valOff := int(binary.LittleEndian.Uint16(rec[off+20 : off+22]))
			if valOff >= 16 && valLen >= 0 && off+valOff+valLen <= off+attrLen {
				val := rec[off+valOff : off+valOff+valLen]
				switch attrType {
				case 0x10: // $STANDARD_INFORMATION
					if len(val) >= 36 {
						siModNano = filetimeToUnixNano(int64(binary.LittleEndian.Uint64(val[8:16])))
						dosAttrs := binary.LittleEndian.Uint32(val[32:36])
						if dosAttrs&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
							flags |= mftFlagReparse
						}
					}
				case 0x30: // $FILE_NAME
					if len(val) >= 66 {
						fnLen := int(val[64])
						if 66+fnLen*2 <= len(val) {
							ns := val[65]
							// Prefer Win32/POSIX namespaces (0,1,3) over DOS 8.3 (2).
							if bestName == "" || (bestNS == 2 && ns != 2) {
								bestName = decodeUTF16LE(val[66 : 66+fnLen*2])
								bestParent = uint32(binary.LittleEndian.Uint64(val[0:8]) & 0x0000FFFFFFFFFFFF)
								bestNS = ns
								fnModNano = filetimeToUnixNano(int64(binary.LittleEndian.Uint64(val[16:24])))
								fnSize = int64(binary.LittleEndian.Uint64(val[48:56]))
							}
						}
					}
				case 0x80: // $DATA (resident)
					if nameLen == 0 {
						dataSize = int64(uint32(valLen))
						hasDataSize = true
					}
				case 0xC0: // $REPARSE_POINT
					flags |= mftFlagReparse
				}
			}
		} else {
			switch attrType {
			case 0x80: // $DATA (non-resident)
				if nameLen == 0 && off+56 <= off+attrLen {
					startVCN := binary.LittleEndian.Uint64(rec[off+16 : off+24])
					if startVCN == 0 {
						dataSize = int64(binary.LittleEndian.Uint64(rec[off+48 : off+56]))
						hasDataSize = true
					}
				}
			case 0xC0:
				flags |= mftFlagReparse
			}
		}
		off += attrLen
	}

	modNano := siModNano
	if modNano == 0 {
		modNano = fnModNano
	}
	size := dataSize
	if !hasDataSize {
		size = fnSize
	}
	if size < 0 {
		size = 0
	}

	return mftNode{
		parent:      bestParent,
		name:        bestName,
		size:        size,
		modTimeNano: modNano,
		flags:       flags,
	}, baseRef, isExt, true
}

func isNTFSVolume(driveVol string) bool {
	if len(driveVol) != 2 || driveVol[1] != ':' {
		return false
	}
	rootPtr, err := windows.UTF16PtrFromString(strings.ToUpper(driveVol) + `\`)
	if err != nil {
		return false
	}
	var fsName [32]uint16
	err = windows.GetVolumeInformation(
		rootPtr,
		nil,
		0,
		nil,
		nil,
		nil,
		&fsName[0],
		uint32(len(fsName)),
	)
	if err != nil {
		return false
	}
	return strings.EqualFold(windows.UTF16ToString(fsName[:]), "NTFS")
}

func resolveNTFSRecordIndex(path string) (uint32, bool) {
	p16, err := windows.UTF16PtrFromString(toExtendedWinPath(path))
	if err != nil {
		return 0, false
	}
	h, err := windows.CreateFile(
		p16,
		0,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil,
		windows.OPEN_EXISTING,
		windows.FILE_FLAG_BACKUP_SEMANTICS,
		0,
	)
	if err != nil {
		return 0, false
	}
	defer windows.CloseHandle(h)

	var info windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(h, &info); err != nil {
		return 0, false
	}
	idx := (uint64(info.FileIndexHigh) << 32) | uint64(info.FileIndexLow)
	return uint32(idx & 0x0000FFFFFFFFFFFF), true
}

func pathDepthFromDriveRoot(cleanPath string) int {
	trimmed := filepath.Clean(strings.TrimSpace(cleanPath))
	vol := filepath.VolumeName(trimmed)
	rest := strings.TrimPrefix(trimmed, vol)
	rest = strings.Trim(rest, `\/`)
	if rest == "" {
		return 0
	}
	return strings.Count(rest, `\`) + 1
}

func shouldTryMFT(cleanRoot string, cache *systemCache) (string, bool) {
	if !windows.GetCurrentProcessToken().IsElevated() {
		return "", false
	}
	vol := strings.ToUpper(filepath.VolumeName(filepath.Clean(cleanRoot)))
	if len(vol) != 2 || vol[1] != ':' || !isNTFSVolume(vol) {
		return "", false
	}
	if cache.hasWarmMFTSnapshot(vol) {
		return vol, true
	}
	return vol, pathDepthFromDriveRoot(cleanRoot) <= 2
}

func seekAndReadRaw(h windows.Handle, offset int64, buf []byte) (int, error) {
	if _, err := windows.Seek(h, offset, 0); err != nil {
		return 0, err
	}
	var readTotal int
	for readTotal < len(buf) {
		var n uint32
		if err := windows.ReadFile(h, buf[readTotal:], &n, nil); err != nil {
			if readTotal > 0 {
				return readTotal, nil
			}
			return 0, err
		}
		if n == 0 {
			break
		}
		readTotal += int(n)
	}
	return readTotal, nil
}

func readVolumeMFT(ctx context.Context, driveVol string) (*mftVolumeSnapshot, error) {
	if !windows.GetCurrentProcessToken().IsElevated() {
		return nil, fmt.Errorf("administrator privileges required")
	}
	volUpper := strings.ToUpper(strings.TrimSpace(driveVol))
	if !isNTFSVolume(volUpper) {
		return nil, fmt.Errorf("volume %s is not NTFS", volUpper)
	}

	volPtr, err := windows.UTF16PtrFromString(`\\.\` + volUpper)
	if err != nil {
		return nil, err
	}
	h, err := windows.CreateFile(
		volPtr,
		windows.GENERIC_READ,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil,
		windows.OPEN_EXISTING,
		windows.FILE_FLAG_SEQUENTIAL_SCAN,
		0,
	)
	if err != nil {
		return nil, err
	}
	defer windows.CloseHandle(h)

	var volData ntfsVolumeDataBuffer
	var bytesReturned uint32
	err = windows.DeviceIoControl(
		h,
		fsctlGetNTFSVolumeData,
		nil,
		0,
		(*byte)(unsafe.Pointer(&volData)),
		uint32(unsafe.Sizeof(volData)),
		&bytesReturned,
		nil,
	)
	if err != nil {
		return nil, err
	}

	recordSize := int(volData.BytesPerFileRecordSegment)
	sectorSize := int(volData.BytesPerSector)
	clusterSize := int64(volData.BytesPerCluster)
	if recordSize < 512 || recordSize > 4096 || sectorSize < 512 || clusterSize < int64(sectorSize) || volData.MftValidDataLength <= 0 {
		return nil, fmt.Errorf("unsupported NTFS geometry on %s", volUpper)
	}

	totalRecords64 := volData.MftValidDataLength / int64(recordSize)
	if totalRecords64 <= 0 || totalRecords64 > ntfsMaxCachedRecords {
		return nil, fmt.Errorf("MFT record count out of bounds: %d", totalRecords64)
	}
	totalRecords := int(totalRecords64)

	// Read Record 0 (at MftStartLcn) aligned to cluster/record size to obtain full $MFT extents.
	rec0ReadSize := int(clusterSize)
	if rec0ReadSize < recordSize {
		rec0ReadSize = recordSize
	}
	if rem := rec0ReadSize % sectorSize; rem != 0 {
		rec0ReadSize += sectorSize - rem
	}
	rec0Buf := make([]byte, rec0ReadSize)
	n, err := seekAndReadRaw(h, volData.MftStartLcn*clusterSize, rec0Buf)
	if err != nil || n < recordSize {
		return nil, fmt.Errorf("failed reading $MFT record 0: %w", err)
	}
	extents, err := parseRecord0Extents(rec0Buf[:recordSize], clusterSize)
	if err != nil {
		return nil, err
	}

	nodes := make([]mftNode, totalRecords)
	parseWorkers := runtime.NumCPU()
	if parseWorkers < 4 {
		parseWorkers = 4
	}
	if parseWorkers > 8 {
		parseWorkers = 8
	}

	chunkCap := ntfsReadChunkBytes
	if rem := chunkCap % recordSize; rem != 0 {
		chunkCap -= rem
	}
	if chunkCap < recordSize {
		chunkCap = recordSize
	}
	// Extra sector headroom avoids reallocation when rounding final extent chunks to BytesPerSector.
	chunkBuf := make([]byte, chunkCap+sectorSize)

	var extensions []mftExtensionUpdate
	mftRemainingBytes := int64(totalRecords) * int64(recordSize)
	globalRecIdx := 0

	for _, ext := range extents {
		if ctx != nil && ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if mftRemainingBytes <= 0 || globalRecIdx >= totalRecords {
			break
		}

		extOffset := ext.offsetBytes
		extRem := ext.lengthBytes
		if extRem > mftRemainingBytes {
			extRem = mftRemainingBytes
		}

		for extRem > 0 && globalRecIdx < totalRecords {
			if ctx != nil && ctx.Err() != nil {
				return nil, ctx.Err()
			}

			validWant := int64(chunkCap)
			if extRem < validWant {
				validWant = extRem
			}
			recCount := int(validWant / int64(recordSize))
			if recCount <= 0 {
				break
			}
			validBytes := recCount * recordSize
			if globalRecIdx+recCount > totalRecords {
				recCount = totalRecords - globalRecIdx
				validBytes = recCount * recordSize
			}

			readBytes := validBytes
			if rem := readBytes % sectorSize; rem != 0 {
				readBytes += sectorSize - rem
			}

			nRead, readErr := seekAndReadRaw(h, extOffset, chunkBuf[:readBytes])
			if readErr != nil || nRead < recordSize {
				break
			}
			availRecords := nRead / recordSize
			if availRecords > recCount {
				availRecords = recCount
			}

			baseIdx := globalRecIdx
			extChunks := runIndexedWorkers(ctx, parseWorkers, availRecords, func(i int) mftExtensionUpdate {
				recOff := i * recordSize
				node, baseRef, isExt, ok := parseMFTRecord(chunkBuf[recOff : recOff+recordSize])
				if !ok {
					return mftExtensionUpdate{}
				}
				if isExt {
					return mftExtensionUpdate{baseRef: baseRef, node: node}
				}
				nodes[baseIdx+i] = node
				return mftExtensionUpdate{}
			})
			for _, u := range extChunks {
				if u.baseRef != 0 {
					extensions = append(extensions, u)
				}
			}

			consumed := int64(availRecords) * int64(recordSize)
			globalRecIdx += availRecords
			extOffset += consumed
			extRem -= consumed
			mftRemainingBytes -= consumed
		}
	}

	for _, u := range extensions {
		if int(u.baseRef) >= len(nodes) {
			continue
		}
		base := &nodes[u.baseRef]
		if u.node.flags&mftFlagReparse != 0 {
			base.flags |= mftFlagReparse
		}
		if base.size == 0 && u.node.size > 0 {
			base.size = u.node.size
		}
		if base.name == "" && u.node.name != "" {
			base.name = u.node.name
			base.parent = u.node.parent
		}
		if base.modTimeNano == 0 && u.node.modTimeNano != 0 {
			base.modTimeNano = u.node.modTimeNano
		}
	}

	return &mftVolumeSnapshot{
		driveRoot: volUpper + `\`,
		nodes:     nodes,
	}, nil
}

func (s *mftVolumeSnapshot) buildDirPath(dirRec uint32) string {
	if s == nil || int(dirRec) >= len(s.nodes) {
		return ""
	}
	if dirRec == ntfsRootRecordIndex {
		return strings.TrimRight(s.driveRoot, `\`)
	}

	var segs [64]string
	segCount := 0
	cur := dirRec
	for steps := 0; steps < len(segs); steps++ {
		if cur == ntfsRootRecordIndex {
			break
		}
		if int(cur) >= len(s.nodes) {
			return ""
		}
		n := s.nodes[cur]
		if n.name == "" {
			return ""
		}
		segs[segCount] = n.name
		segCount++
		if n.parent == cur {
			return ""
		}
		cur = n.parent
	}
	if cur != ntfsRootRecordIndex {
		return ""
	}

	totalLen := len(s.driveRoot) + segCount
	for i := 0; i < segCount; i++ {
		totalLen += len(segs[i])
	}
	var b strings.Builder
	b.Grow(totalLen)
	b.WriteString(s.driveRoot)
	for i := segCount - 1; i >= 0; i-- {
		b.WriteString(segs[i])
		if i > 0 {
			b.WriteByte('\\')
		}
	}
	return b.String()
}

func isRadarSkippedMFTDir(nodes []mftNode, recIdx uint32) bool {
	name := nodes[recIdx].name
	if name == "" {
		return true
	}
	if recIdx < ntfsFirstUserRecord && recIdx != ntfsRootRecordIndex {
		return true
	}
	lowerName := strings.ToLower(name)
	switch lowerName {
	case "$extend", "windows", "program files", "program files (x86)", "programdata",
		"$recycle.bin", "system volume information", "recovery", "perflogs",
		"winsxs":
		return true
	}
	if lowerName == "packages" {
		pIdx := nodes[recIdx].parent
		if int(pIdx) < len(nodes) && strings.EqualFold(nodes[pIdx].name, "local") {
			gpIdx := nodes[pIdx].parent
			if int(gpIdx) < len(nodes) && strings.EqualFold(nodes[gpIdx].name, "appdata") {
				return true
			}
		}
	}
	return false
}

func querySpaceRadarFromMFT(
	ctx context.Context,
	snap *mftVolumeSnapshot,
	cleanRoot string,
	rootRecIdx uint32,
	minFileBytes int64,
	dlRecIdx uint32,
) ([]HeavyFolderItem, []LargeFileItem, []LargeFileItem, int) {
	if snap == nil || len(snap.nodes) == 0 || int(rootRecIdx) >= len(snap.nodes) {
		return nil, nil, nil, 0
	}

	nodes := snap.nodes
	cutoffNano := time.Now().Add(-time.Duration(oldDownloadAgeDays) * 24 * time.Hour).UnixNano()

	type mftRadarBucket struct {
		recIdx    uint32
		path      string
		name      string
		sizeBytes int64
		fileCount int
	}

	var (
		buckets      []mftRadarBucket
		dirToBucket  = make(map[uint32]int32, 64)
		largeFiles   = make([]LargeFileItem, 0, 32)
		oldDownloads = make([]LargeFileItem, 0, 24)
		scanned      int
	)

	// Pass 1: discover direct child buckets & files directly inside cleanRoot.
	rootAtDownloads := dlRecIdx != 0 && rootRecIdx == dlRecIdx
	for i := range nodes {
		if ctx != nil && ctx.Err() != nil {
			return nil, nil, nil, scanned
		}
		recIdx := uint32(i)
		if recIdx == rootRecIdx || (recIdx < ntfsFirstUserRecord && recIdx != ntfsRootRecordIndex) {
			continue
		}
		n := &nodes[i]
		if n.flags&mftFlagInUse == 0 || n.flags&mftFlagReparse != 0 || n.parent != rootRecIdx || n.name == "" {
			continue
		}
		if n.flags&mftFlagDir != 0 {
			if isRadarSkippedMFTDir(nodes, recIdx) {
				continue
			}
			bIdx := int32(len(buckets))
			buckets = append(buckets, mftRadarBucket{
				recIdx: recIdx,
				path:   joinFastPath(cleanRoot, n.name),
				name:   n.name,
			})
			dirToBucket[recIdx] = bIdx
			continue
		}

		scanned++
		if n.size >= minFileBytes {
			largeFiles = append(largeFiles, LargeFileItem{
				Path:         joinFastPath(cleanRoot, n.name),
				Name:         n.name,
				Folder:       cleanRoot,
				Extension:    strings.ToLower(strings.TrimPrefix(filepath.Ext(n.name), ".")),
				SizeBytes:    n.size,
				ModifiedUnix: n.modTimeNano / int64(time.Second),
			})
		}
		if rootAtDownloads && n.size >= oldDownloadMinBytes && n.modTimeNano < cutoffNano {
			oldDownloads = append(oldDownloads, LargeFileItem{
				Path:          joinFastPath(cleanRoot, n.name),
				Name:          n.name,
				Folder:        cleanRoot,
				Extension:     strings.ToLower(strings.TrimPrefix(filepath.Ext(n.name), ".")),
				SizeBytes:     n.size,
				ModifiedUnix:  n.modTimeNano / int64(time.Second),
				IsOldDownload: true,
			})
		}
	}

	dirState := make([]int8, len(nodes)) // 0=unknown, 1=outside/skipped, 2=inside
	dirBucket := make([]int32, len(nodes))
	dirUnderDL := make([]bool, len(nodes))
	dirState[rootRecIdx] = 2
	dirBucket[rootRecIdx] = -1
	if dlRecIdx != 0 {
		dirUnderDL[rootRecIdx] = rootRecIdx == dlRecIdx
	}

	var resolveDir func(rec uint32, depth int) (int8, int32, bool)
	resolveDir = func(rec uint32, depth int) (int8, int32, bool) {
		if depth > 128 || int(rec) >= len(nodes) {
			return 1, -1, false
		}
		if st := dirState[rec]; st != 0 {
			return st, dirBucket[rec], dirUnderDL[rec]
		}
		n := &nodes[rec]
		if n.flags&mftFlagInUse == 0 || n.flags&mftFlagDir == 0 || n.flags&mftFlagReparse != 0 {
			dirState[rec] = 1
			dirBucket[rec] = -1
			return 1, -1, false
		}
		if isRadarSkippedMFTDir(nodes, rec) || n.parent == rec {
			dirState[rec] = 1
			dirBucket[rec] = -1
			return 1, -1, false
		}

		pState, pBucket, pUnderDL := resolveDir(n.parent, depth+1)
		if pState != 2 {
			dirState[rec] = 1
			dirBucket[rec] = -1
			return 1, -1, false
		}

		bucketIdx := pBucket
		if bucketIdx < 0 {
			if b, ok := dirToBucket[rec]; ok {
				bucketIdx = b
			}
		}
		underDL := pUnderDL || (dlRecIdx != 0 && rec == dlRecIdx)
		dirState[rec] = 2
		dirBucket[rec] = bucketIdx
		dirUnderDL[rec] = underDL
		return 2, bucketIdx, underDL
	}

	// Pass 2: aggregate all regular files cleanly without allocating paths unless threshold matched.
	for i := range nodes {
		if ctx != nil && ctx.Err() != nil {
			break
		}
		recIdx := uint32(i)
		if recIdx < ntfsFirstUserRecord && recIdx != ntfsRootRecordIndex {
			continue
		}
		n := &nodes[i]
		if n.flags&mftFlagInUse == 0 || n.flags&mftFlagDir != 0 || n.flags&mftFlagReparse != 0 || n.name == "" {
			continue
		}
		if n.parent == rootRecIdx {
			continue
		}

		st, bucketIdx, underDL := resolveDir(n.parent, 0)
		if st != 2 {
			continue
		}
		scanned++
		if bucketIdx >= 0 && int(bucketIdx) < len(buckets) {
			buckets[bucketIdx].sizeBytes += n.size
			buckets[bucketIdx].fileCount++
		}

		needLarge := n.size >= minFileBytes
		needOldDL := underDL && n.size >= oldDownloadMinBytes && n.modTimeNano < cutoffNano
		if !needLarge && !needOldDL {
			continue
		}

		dirPath := snap.buildDirPath(n.parent)
		if dirPath == "" {
			continue
		}
		full := joinFastPath(dirPath, n.name)
		ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(n.name), "."))
		modUnix := n.modTimeNano / int64(time.Second)

		if needLarge {
			largeFiles = append(largeFiles, LargeFileItem{
				Path:         full,
				Name:         n.name,
				Folder:       dirPath,
				Extension:    ext,
				SizeBytes:    n.size,
				ModifiedUnix: modUnix,
			})
		}
		if needOldDL {
			oldDownloads = append(oldDownloads, LargeFileItem{
				Path:          full,
				Name:          n.name,
				Folder:        dirPath,
				Extension:     ext,
				SizeBytes:     n.size,
				ModifiedUnix:  modUnix,
				IsOldDownload: true,
			})
		}
	}

	heavyFolders := make([]HeavyFolderItem, 0, len(buckets))
	for _, b := range buckets {
		if b.sizeBytes >= heavyFolderMinBytes {
			heavyFolders = append(heavyFolders, HeavyFolderItem{
				Path:      b.path,
				Name:      b.name,
				SizeBytes: b.sizeBytes,
				FileCount: b.fileCount,
			})
		}
	}

	sort.Slice(heavyFolders, func(i, j int) bool {
		return heavyFolders[i].SizeBytes > heavyFolders[j].SizeBytes
	})
	if len(heavyFolders) > maxHeavyFolders {
		heavyFolders = heavyFolders[:maxHeavyFolders]
	}

	sort.Slice(largeFiles, func(i, j int) bool {
		return largeFiles[i].SizeBytes > largeFiles[j].SizeBytes
	})
	if len(largeFiles) > maxLargeFiles {
		largeFiles = largeFiles[:maxLargeFiles]
	}

	sort.Slice(oldDownloads, func(i, j int) bool {
		return oldDownloads[i].SizeBytes > oldDownloads[j].SizeBytes
	})
	if len(oldDownloads) > maxOldDownloads {
		oldDownloads = oldDownloads[:maxOldDownloads]
	}

	return heavyFolders, largeFiles, oldDownloads, scanned
}

func queryDuplicateCandidatesFromMFT(
	ctx context.Context,
	snap *mftVolumeSnapshot,
	rootRecIdx uint32,
	minBytes int64,
) (map[int64][]DuplicateFileItem, int) {
	if snap == nil || len(snap.nodes) == 0 || int(rootRecIdx) >= len(snap.nodes) {
		return nil, 0
	}

	nodes := snap.nodes
	dirState := make([]int8, len(nodes)) // 0=unknown, 1=outside/skipped, 2=inside
	dirState[rootRecIdx] = 2

	var resolveDupDir func(rec uint32, depth int) int8
	resolveDupDir = func(rec uint32, depth int) int8 {
		if depth > 128 || int(rec) >= len(nodes) {
			return 1
		}
		if st := dirState[rec]; st != 0 {
			return st
		}
		if rec < ntfsFirstUserRecord && rec != ntfsRootRecordIndex {
			dirState[rec] = 1
			return 1
		}
		n := &nodes[rec]
		if n.flags&mftFlagInUse == 0 || n.flags&mftFlagDir == 0 || n.flags&mftFlagReparse != 0 || n.name == "" {
			dirState[rec] = 1
			return 1
		}
		if _, skip := duplicateSkipDirNames[strings.ToLower(n.name)]; skip || strings.EqualFold(n.name, "$Extend") {
			dirState[rec] = 1
			return 1
		}
		if n.parent == rec {
			dirState[rec] = 1
			return 1
		}
		st := resolveDupDir(n.parent, depth+1)
		dirState[rec] = st
		return st
	}

	indicesBySize := make(map[int64][]uint32, 1024)
	scanned := 0

	for i := range nodes {
		if ctx != nil && ctx.Err() != nil {
			return nil, scanned
		}
		recIdx := uint32(i)
		if recIdx < ntfsFirstUserRecord && recIdx != ntfsRootRecordIndex {
			continue
		}
		n := &nodes[i]
		if n.flags&mftFlagInUse == 0 || n.flags&mftFlagDir != 0 || n.flags&mftFlagReparse != 0 || n.name == "" {
			continue
		}
		if resolveDupDir(n.parent, 0) != 2 {
			continue
		}
		scanned++
		if scanned >= duplicateEntryCap {
			break
		}
		if n.size < minBytes {
			continue
		}
		indicesBySize[n.size] = append(indicesBySize[n.size], recIdx)
	}

	bySize := make(map[int64][]DuplicateFileItem)
	for size, recIndices := range indicesBySize {
		if len(recIndices) < 2 {
			continue
		}
		items := make([]DuplicateFileItem, 0, len(recIndices))
		for _, recIdx := range recIndices {
			n := &nodes[recIdx]
			dirPath := snap.buildDirPath(n.parent)
			if dirPath == "" {
				continue
			}
			ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(n.name)), ".")
			items = append(items, DuplicateFileItem{
				Path:         joinFastPath(dirPath, n.name),
				Name:         n.name,
				Folder:       dirPath,
				Extension:    ext,
				SizeBytes:    size,
				ModifiedUnix: n.modTimeNano / int64(time.Second),
			})
		}
		if len(items) >= 2 {
			bySize[size] = items
		}
	}
	return bySize, scanned
}
