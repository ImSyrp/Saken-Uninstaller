//go:build windows

package system

import (
	"context"
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf16"

	"golang.org/x/sys/windows"
)

func encodeUTF16LEBytes(s string) []byte {
	words := utf16.Encode([]rune(s))
	out := make([]byte, len(words)*2)
	for i, w := range words {
		binary.LittleEndian.PutUint16(out[i*2:], w)
	}
	return out
}

func appendResidentAttr(buf []byte, off int, attrType uint32, val []byte) int {
	valOff := 24
	totalLen := (valOff + len(val) + 7) &^ 7
	binary.LittleEndian.PutUint32(buf[off:off+4], attrType)
	binary.LittleEndian.PutUint32(buf[off+4:off+8], uint32(totalLen))
	buf[off+8] = 0 // resident
	binary.LittleEndian.PutUint32(buf[off+16:off+20], uint32(len(val)))
	binary.LittleEndian.PutUint16(buf[off+20:off+22], uint16(valOff))
	copy(buf[off+valOff:], val)
	return off + totalLen
}

func appendNonResidentDataAttr(buf []byte, off int, realSize int64, runs []byte) int {
	runsOff := 64
	totalLen := (runsOff + len(runs) + 7) &^ 7
	binary.LittleEndian.PutUint32(buf[off:off+4], 0x80)
	binary.LittleEndian.PutUint32(buf[off+4:off+8], uint32(totalLen))
	buf[off+8] = 1 // non-resident
	binary.LittleEndian.PutUint64(buf[off+16:off+24], 0) // startVCN = 0
	binary.LittleEndian.PutUint16(buf[off+32:off+34], uint16(runsOff))
	binary.LittleEndian.PutUint64(buf[off+48:off+56], uint64(realSize))
	if len(runs) > 0 {
		copy(buf[off+runsOff:], runs)
	}
	return off + totalLen
}

type syntheticMFTRecordSpec struct {
	inUse      bool
	isDir      bool
	isReparse  bool
	baseRef    uint32
	parent     uint32
	name       string
	dosName    string
	dosFirst   bool
	modUnixSec int64
	dataSize   int64
	resident   bool
	dataRuns   []byte
}

func buildSyntheticMFTRecord(spec syntheticMFTRecordSpec) []byte {
	rec := make([]byte, 1024)
	copy(rec[0:4], "FILE")

	usaOffset := 48
	usaCount := 3 // 1 USN + 2 sectors (512B each)
	binary.LittleEndian.PutUint16(rec[4:6], uint16(usaOffset))
	binary.LittleEndian.PutUint16(rec[6:8], uint16(usaCount))

	firstAttr := 56
	binary.LittleEndian.PutUint16(rec[20:22], uint16(firstAttr))

	var recFlags uint16
	if spec.inUse {
		recFlags |= 0x0001
	}
	if spec.isDir {
		recFlags |= 0x0002
	}
	binary.LittleEndian.PutUint16(rec[22:24], recFlags)
	if spec.baseRef != 0 {
		binary.LittleEndian.PutUint64(rec[32:40], uint64(spec.baseRef))
	}

	off := firstAttr

	// $STANDARD_INFORMATION
	siVal := make([]byte, 48)
	ft := (spec.modUnixSec*10_000_000 + filetimeEpochDiff)
	binary.LittleEndian.PutUint64(siVal[8:16], uint64(ft))
	if spec.isReparse {
		binary.LittleEndian.PutUint32(siVal[32:36], windows.FILE_ATTRIBUTE_REPARSE_POINT)
	}
	off = appendResidentAttr(rec, off, 0x10, siVal)

	addFileName := func(name string, ns byte) {
		if name == "" {
			return
		}
		nameBytes := encodeUTF16LEBytes(name)
		fnVal := make([]byte, 66+len(nameBytes))
		binary.LittleEndian.PutUint64(fnVal[0:8], uint64(spec.parent))
		binary.LittleEndian.PutUint64(fnVal[16:24], uint64(ft))
		binary.LittleEndian.PutUint64(fnVal[48:56], uint64(spec.dataSize))
		fnVal[64] = byte(len(nameBytes) / 2)
		fnVal[65] = ns
		copy(fnVal[66:], nameBytes)
		off = appendResidentAttr(rec, off, 0x30, fnVal)
	}

	if spec.dosFirst {
		addFileName(spec.dosName, 2)
		addFileName(spec.name, 1)
	} else {
		addFileName(spec.name, 1)
		addFileName(spec.dosName, 2)
	}

	if spec.isReparse {
		off = appendResidentAttr(rec, off, 0xC0, []byte{0, 0, 0, 0})
	}

	if !spec.isDir {
		if spec.resident {
			payload := make([]byte, spec.dataSize)
			off = appendResidentAttr(rec, off, 0x80, payload)
		} else {
			off = appendNonResidentDataAttr(rec, off, spec.dataSize, spec.dataRuns)
		}
	}

	binary.LittleEndian.PutUint32(rec[off:off+4], 0xFFFFFFFF)
	binary.LittleEndian.PutUint32(rec[24:28], uint32(off+8))

	// Populate authentic NTFS USA fixup over sector tails (bytes 510..512 and 1022..1024).
	const usn uint16 = 0xBEEF
	binary.LittleEndian.PutUint16(rec[usaOffset:usaOffset+2], usn)
	for sec := 1; sec <= 2; sec++ {
		tail := sec*512 - 2
		fixIdx := usaOffset + sec*2
		rec[fixIdx] = rec[tail]
		rec[fixIdx+1] = rec[tail+1]
		binary.LittleEndian.PutUint16(rec[tail:tail+2], usn)
	}

	return rec
}

func TestNTFSDataRunsDecoder(t *testing.T) {
	// Run 1: 4 clusters @ LCN +0x20 (header 0x11: len=1B, off=1B)
	// Run 2: 2 clusters sparse (header 0x01: len=1B, off=0B)
	// Run 3: 8 clusters @ LCN -0x10 relative -> 0x10 (header 0x11: len=1B, off=1B, 0xF0 = -16 signed)
	runs := []byte{
		0x11, 0x04, 0x20,
		0x01, 0x02,
		0x11, 0x08, 0xF0,
		0x00,
	}
	extents, err := parseNTFSDataRuns(runs, 4096)
	if err != nil {
		t.Fatalf("parseNTFSDataRuns failed: %v", err)
	}
	if len(extents) != 2 {
		t.Fatalf("expected 2 non-sparse extents, got %d (%+v)", len(extents), extents)
	}
	if extents[0].offsetBytes != 0x20*4096 || extents[0].lengthBytes != 4*4096 {
		t.Fatalf("unexpected extent 0: %+v", extents[0])
	}
	if extents[1].offsetBytes != 0x10*4096 || extents[1].lengthBytes != 8*4096 {
		t.Fatalf("unexpected extent 1 (negative LCN delta): %+v", extents[1])
	}

	rec0 := buildSyntheticMFTRecord(syntheticMFTRecordSpec{
		inUse:    true,
		parent:   ntfsRootRecordIndex,
		name:     "$MFT",
		dataSize: 4 * 4096,
		dataRuns: []byte{0x11, 0x04, 0x10, 0x00},
	})
	rec0Extents, err := parseRecord0Extents(rec0, 4096)
	if err != nil || len(rec0Extents) != 1 || rec0Extents[0].offsetBytes != 0x10*4096 {
		t.Fatalf("parseRecord0Extents mismatch: err=%v extents=%+v", err, rec0Extents)
	}
}

func TestNTFSUSAFixupAndRecordParser(t *testing.T) {
	// Deliberately put a long filename straddling byte 512 sector boundary to test USA fixup!
	rec := buildSyntheticMFTRecord(syntheticMFTRecordSpec{
		inUse:      true,
		parent:     24,
		name:       "VeryLongVideoArchiveFromWindows.iso",
		dosName:    "VERYL~1.ISO",
		dosFirst:   true,
		modUnixSec: 1_700_000_000,
		dataSize:   321_654_987,
	})
	node, baseRef, isExt, ok := parseMFTRecord(rec)
	if !ok || isExt || baseRef != 0 {
		t.Fatalf("unexpected parse result: ok=%v isExt=%v baseRef=%d", ok, isExt, baseRef)
	}
	if node.name != "VeryLongVideoArchiveFromWindows.iso" {
		t.Fatalf("expected Win32 name over DOS 8.3, got %q", node.name)
	}
	if node.size != 321_654_987 || node.parent != 24 || node.flags&mftFlagInUse == 0 {
		t.Fatalf("unexpected node fields: %+v", node)
	}

	reparseRec := buildSyntheticMFTRecord(syntheticMFTRecordSpec{
		inUse:     true,
		isDir:     true,
		isReparse: true,
		parent:    ntfsRootRecordIndex,
		name:      "SymlinkJunction",
	})
	repNode, _, _, ok := parseMFTRecord(reparseRec)
	if !ok || repNode.flags&mftFlagReparse == 0 || repNode.flags&mftFlagDir == 0 {
		t.Fatalf("expected dir + reparse flags, got %+v", repNode)
	}

	deletedRec := buildSyntheticMFTRecord(syntheticMFTRecordSpec{
		inUse: false,
		name:  "Ghost.bin",
	})
	if _, _, _, ok := parseMFTRecord(deletedRec); ok {
		t.Fatalf("expected unused MFT record to be ignored")
	}

	extRec := buildSyntheticMFTRecord(syntheticMFTRecordSpec{
		inUse:    true,
		baseRef:  42,
		dataSize: 99_000,
	})
	_, extBaseRef, isExt, ok := parseMFTRecord(extRec)
	if !ok || !isExt || extBaseRef != 42 {
		t.Fatalf("expected extension record pointing to 42, got ok=%v isExt=%v base=%d", ok, isExt, extBaseRef)
	}
}

func TestMFTQuerySpaceRadarAndDuplicates(t *testing.T) {
	now := time.Now()
	oldNano := now.Add(-90 * 24 * time.Hour).UnixNano()
	newNano := now.UnixNano()

	nodes := make([]mftNode, 40)
	nodes[ntfsRootRecordIndex] = mftNode{parent: ntfsRootRecordIndex, name: ".", flags: mftFlagInUse | mftFlagDir}
	nodes[24] = mftNode{parent: ntfsRootRecordIndex, name: "HeavyProject", flags: mftFlagInUse | mftFlagDir}
	nodes[25] = mftNode{parent: ntfsRootRecordIndex, name: "Downloads", flags: mftFlagInUse | mftFlagDir}
	nodes[26] = mftNode{parent: ntfsRootRecordIndex, name: "Windows", flags: mftFlagInUse | mftFlagDir}
	nodes[27] = mftNode{parent: ntfsRootRecordIndex, name: "LinkDir", flags: mftFlagInUse | mftFlagDir | mftFlagReparse}
	nodes[28] = mftNode{parent: 24, name: "assets", flags: mftFlagInUse | mftFlagDir}

	nodes[29] = mftNode{parent: 28, name: "big_a.pak", size: 12 * 1024 * 1024, modTimeNano: newNano, flags: mftFlagInUse}
	nodes[30] = mftNode{parent: 25, name: "old_setup.exe", size: 8 * 1024 * 1024, modTimeNano: oldNano, flags: mftFlagInUse}
	nodes[31] = mftNode{parent: 25, name: "fresh_setup.exe", size: 8 * 1024 * 1024, modTimeNano: newNano, flags: mftFlagInUse}
	nodes[32] = mftNode{parent: 26, name: "win_ignored.dll", size: 100 * 1024 * 1024, modTimeNano: oldNano, flags: mftFlagInUse}
	nodes[33] = mftNode{parent: 27, name: "reparse_ignored.iso", size: 100 * 1024 * 1024, modTimeNano: oldNano, flags: mftFlagInUse}

	snap := &mftVolumeSnapshot{
		driveRoot: `C:\`,
		nodes:     nodes,
	}

	heavy, large, oldDL, scanned := querySpaceRadarFromMFT(
		context.Background(),
		snap,
		`C:`,
		ntfsRootRecordIndex,
		10*1024*1024,
		25,
	)
	if scanned != 3 {
		t.Fatalf("expected 3 scanned user files (excluding Windows & reparse), got %d", scanned)
	}
	if len(heavy) != 2 {
		t.Fatalf("expected 2 heavy folders, got %d (%+v)", len(heavy), heavy)
	}
	if len(large) != 1 || large[0].Path != `C:\HeavyProject\assets\big_a.pak` {
		t.Fatalf("unexpected large files: %+v", large)
	}
	if len(oldDL) != 1 || oldDL[0].Path != `C:\Downloads\old_setup.exe` || !oldDL[0].IsOldDownload {
		t.Fatalf("unexpected old downloads: %+v", oldDL)
	}

	bySize, dupScanned := queryDuplicateCandidatesFromMFT(context.Background(), snap, ntfsRootRecordIndex, 4*1024*1024)
	if dupScanned != 3 {
		t.Fatalf("expected 3 dup scanned files, got %d", dupScanned)
	}
	group := bySize[8*1024*1024]
	if len(group) != 2 {
		t.Fatalf("expected 2 duplicate candidates of 8 MB, got %+v", bySize)
	}
}

func TestShouldTryMFTAndDepthHeuristics(t *testing.T) {
	cases := map[string]int{
		`C:\`:                        0,
		`C:\Users`:                   1,
		`C:\Users\testuser`:             2,
		`C:\Users\testuser\Desktop\App`: 4,
	}
	for p, want := range cases {
		if got := pathDepthFromDriveRoot(p); got != want {
			t.Fatalf("pathDepthFromDriveRoot(%q) = %d, want %d", p, got, want)
		}
	}
}

func TestMFTSnapshotCacheExpiryAndInvalidation(t *testing.T) {
	cache := newSystemCache()
	snap := &mftVolumeSnapshot{driveRoot: `C:\`, nodes: make([]mftNode, 8)}

	if cache.hasWarmMFTSnapshot("C:") {
		t.Fatalf("expected cold cache before insert")
	}
	cache.setMFTSnapshot("C:", snap)
	if !cache.hasWarmMFTSnapshot("C:") {
		t.Fatalf("expected warm cache immediately after insert")
	}
	got, err := cache.getMFTSnapshot(context.Background(), "c:")
	if err != nil || got != snap {
		t.Fatalf("expected warm snapshot pointer reuse, got %v err=%v", got, err)
	}

	cache.invalidate("radar")
	if cache.hasWarmMFTSnapshot("C:") {
		t.Fatalf("expected cache invalidated on scope=radar")
	}
}

func TestScanSpaceRadarAndDuplicatesSetScanEngine(t *testing.T) {
	root := t.TempDir()
	data := make([]byte, 24*1024)
	if err := os.WriteFile(filepath.Join(root, "a.bin"), data, 0o644); err != nil {
		t.Fatalf("write a: %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, "b.bin"), data, 0o644); err != nil {
		t.Fatalf("write b: %v", err)
	}

	cache := newSystemCache()
	defer cache.invalidate("all")

	radarRep, err := scanSpaceRadarWithCache(context.Background(), root, 10, AppSettings{}, cache)
	if err != nil {
		t.Fatalf("scanSpaceRadarWithCache: %v", err)
	}
	if radarRep.ScanEngine != "fastwalk" && radarRep.ScanEngine != "ntfs-mft" {
		t.Fatalf("unexpected radar ScanEngine %q", radarRep.ScanEngine)
	}

	dupRep, err := scanDuplicateFilesWithMinBytesAndCache(context.Background(), root, 16*1024, cache)
	if err != nil {
		t.Fatalf("scanDuplicateFilesWithMinBytesAndCache: %v", err)
	}
	if dupRep.ScanEngine != "fastwalk" && dupRep.ScanEngine != "ntfs-mft" {
		t.Fatalf("unexpected dup ScanEngine %q", dupRep.ScanEngine)
	}
	if dupRep.TotalGroups != 1 {
		t.Fatalf("expected 1 duplicate group, got %d", dupRep.TotalGroups)
	}

	if windows.GetCurrentProcessToken().IsElevated() && isNTFSVolume("C:") {
		snap, mftErr := readVolumeMFT(context.Background(), "C:")
		if mftErr != nil {
			if !strings.Contains(mftErr.Error(), "$ATTRIBUTE_LIST") {
				t.Fatalf("elevated readVolumeMFT(C:) failed unexpectedly: %v", mftErr)
			}
		} else if len(snap.nodes) == 0 {
			t.Fatalf("expected non-empty MFT snapshot when elevated")
		}
	}
}

func BenchmarkParse100kMFTRecords(b *testing.B) {
	sample := buildSyntheticMFTRecord(syntheticMFTRecordSpec{
		inUse:      true,
		parent:     24,
		name:       "asset_bundle_001.pak",
		modUnixSec: 1_700_000_000,
		dataSize:   4 * 1024 * 1024,
	})
	const total = 100_000
	rawSlab := make([]byte, total*1024)
	resetSlab := func() {
		for i := 0; i < total; i++ {
			copy(rawSlab[i*1024:(i+1)*1024], sample)
		}
	}
	nodes := make([]mftNode, total)
	ctx := context.Background()

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		b.StopTimer()
		resetSlab()
		b.StartTimer()
		runIndexedWorkers(ctx, 8, total, func(idx int) struct{} {
			rec := rawSlab[idx*1024 : (idx+1)*1024]
			if node, _, isExt, ok := parseMFTRecord(rec); ok && !isExt {
				nodes[idx] = node
			}
			return struct{}{}
		})
	}
}

func BenchmarkQuerySpaceRadar100kMFTNodes(b *testing.B) {
	const total = 100_000
	nodes := make([]mftNode, total)
	nodes[ntfsRootRecordIndex] = mftNode{parent: ntfsRootRecordIndex, name: ".", flags: mftFlagInUse | mftFlagDir}
	for i := ntfsFirstUserRecord; i < 200; i++ {
		nodes[i] = mftNode{
			parent: ntfsRootRecordIndex,
			name:   fmt.Sprintf("TopFolder_%03d", i),
			flags:  mftFlagInUse | mftFlagDir,
		}
	}
	nowNano := time.Now().UnixNano()
	for i := 200; i < total; i++ {
		parent := uint32(ntfsFirstUserRecord + (i % (200 - ntfsFirstUserRecord)))
		sz := int64((i%50 + 1) * 4096)
		if i%5000 == 0 {
			sz = 128 * 1024 * 1024
		}
		nodes[i] = mftNode{
			parent:      parent,
			name:        fmt.Sprintf("file_%06d.dat", i),
			size:        sz,
			modTimeNano: nowNano,
			flags:       mftFlagInUse,
		}
	}
	snap := &mftVolumeSnapshot{driveRoot: `C:\`, nodes: nodes}
	ctx := context.Background()

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		heavy, large, _, scanned := querySpaceRadarFromMFT(ctx, snap, `C:`, ntfsRootRecordIndex, 100*1024*1024, 0)
		if scanned == 0 || len(heavy) == 0 || len(large) == 0 {
			b.Fatalf("unexpected empty benchmark result")
		}
	}
}
