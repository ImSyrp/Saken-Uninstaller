//go:build windows

package system

import (
	"context"
	"encoding/binary"
	"encoding/hex"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/crypto/blake2b"
	"golang.org/x/sys/windows"
)

const (
	duplicateEntryCap         = 200_000
	duplicateMaxGroups        = 80
	duplicateSampleChunkBytes = 4096
	duplicateSmallFileCutoff  = 16 * 1024
	duplicateFullReadBufBytes = 1024 * 1024
	cloudPlaceholderFileAttrs = windows.FILE_ATTRIBUTE_OFFLINE | windows.FILE_ATTRIBUTE_RECALL_ON_OPEN | windows.FILE_ATTRIBUTE_RECALL_ON_DATA_ACCESS
)

func isCloudPlaceholderAttrs(attrs uint32) bool {
	return attrs&cloudPlaceholderFileAttrs != 0
}

var (
	dupSampleBufPool = sync.Pool{
		New: func() any {
			buf := make([]byte, duplicateSmallFileCutoff)
			return &buf
		},
	}
	dupFullBufPool = sync.Pool{
		New: func() any {
			buf := make([]byte, duplicateFullReadBufBytes)
			return &buf
		},
	}
)

var duplicateSkipDirNames = map[string]struct{}{
	"windows":                   {},
	"program files":             {},
	"program files (x86)":       {},
	"programdata":               {},
	"$recycle.bin":              {},
	"system volume information": {},
	"appdata":                   {},
	"node_modules":              {},
	".git":                      {},
	".venv":                     {},
	"vendor":                    {},
}

func scanDuplicateFiles(ctx context.Context, rootPath string, minFileMB int) (DuplicateScanReport, error) {
	return scanDuplicateFilesWithCache(ctx, rootPath, minFileMB, nil)
}

func scanDuplicateFilesWithCache(ctx context.Context, rootPath string, minFileMB int, cache *systemCache) (DuplicateScanReport, error) {
	if minFileMB <= 0 {
		minFileMB = 1
	}
	return scanDuplicateFilesWithMinBytesAndCache(ctx, rootPath, int64(minFileMB)*1024*1024, cache)
}

func scanDuplicateFilesWithMinBytes(ctx context.Context, rootPath string, minBytes int64) (DuplicateScanReport, error) {
	return scanDuplicateFilesWithMinBytesAndCache(ctx, rootPath, minBytes, nil)
}

func scanDuplicateFilesWithMinBytesAndCache(ctx context.Context, rootPath string, minBytes int64, cache *systemCache) (DuplicateScanReport, error) {
	resolvedRoot := strings.TrimSpace(rootPath)
	if resolvedRoot == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return DuplicateScanReport{}, err
		}
		resolvedRoot = home
	}
	resolvedRoot = filepath.Clean(resolvedRoot)

	if minBytes <= 0 {
		minBytes = 1024 * 1024
	}

	report := DuplicateScanReport{
		RootPath:     resolvedRoot,
		MinFileBytes: minBytes,
		ScanEngine:   "fastwalk",
		Groups:       []DuplicateGroup{},
	}

	workers := optimalDriveWorkers(resolvedRoot)
	var (
		bySize       map[int64][]DuplicateFileItem
		scanned      int64
		stage3Jobs   []DuplicateFileItem
		usedMFTIndex bool
	)

	if driveVol, ok := shouldTryMFT(resolvedRoot, cache); ok {
		if snap, err := cache.getMFTSnapshot(ctx, driveVol); err == nil && snap != nil {
			if rootRecIdx, okIdx := resolveNTFSRecordIndex(resolvedRoot); okIdx {
				mftBySize, mftScanned := queryDuplicateCandidatesFromMFT(ctx, snap, rootRecIdx, minBytes)
				if ctx != nil && ctx.Err() != nil {
					return DuplicateScanReport{}, ctx.Err()
				}
				usedMFTIndex = true
				report.ScanEngine = "ntfs-mft"
				report.ScannedFiles = mftScanned
				for _, items := range mftBySize {
					if len(items) >= 2 {
						stage3Jobs = append(stage3Jobs, items...)
					}
				}
			}
		}
	}

	if !usedMFTIndex {
		// Stage 1: parallel Win32 fastwalk grouped by exact byte size per worker.
		workerBySize := make([]map[int64][]DuplicateFileItem, workers)
		scanned = fastWalkParallel(ctx, []fastWalkSeed{{path: resolvedRoot, depth: 0}}, fastWalkParallelOptions{
			workers:    workers,
			maxEntries: duplicateEntryCap,
			shouldEnterDir: func(_ string, name string, _ int, _ int) bool {
				_, skip := duplicateSkipDirNames[strings.ToLower(name)]
				return !skip
			},
			onFile: func(workerID int, dir string, _ int, e fastDirEntry) {
				if e.size < minBytes || isCloudPlaceholderAttrs(e.attrs) {
					return
				}
				m := workerBySize[workerID]
				if m == nil {
					m = make(map[int64][]DuplicateFileItem, 64)
					workerBySize[workerID] = m
				}
				ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(e.name)), ".")
				m[e.size] = append(m[e.size], DuplicateFileItem{
					Path:         joinFastPath(dir, e.name),
					Name:         e.name,
					Folder:       dir,
					Extension:    ext,
					SizeBytes:    e.size,
					ModifiedUnix: e.modTimeNano / int64(time.Second),
				})
			},
		})

		if ctx != nil && ctx.Err() != nil {
			return DuplicateScanReport{}, ctx.Err()
		}
		report.ScannedFiles = int(scanned)

		bySize = make(map[int64][]DuplicateFileItem)
		for _, m := range workerBySize {
			for size, items := range m {
				bySize[size] = append(bySize[size], items...)
			}
		}

		// Stage 2: O(1) hardlink deduplication for size collisions.
		candidateGroups := make([][]DuplicateFileItem, 0, len(bySize))
		for _, items := range bySize {
			if len(items) >= 2 {
				candidateGroups = append(candidateGroups, items)
			}
		}

		if len(candidateGroups) >= 8 && workers > 1 {
			deduped := runIndexedWorkers(ctx, minInt(workers, len(candidateGroups)), len(candidateGroups), func(idx int) []DuplicateFileItem {
				return dedupeSameFileInodes(candidateGroups[idx])
			})
			for _, group := range deduped {
				if len(group) >= 2 {
					stage3Jobs = append(stage3Jobs, group...)
				}
			}
		} else {
			for _, group := range candidateGroups {
				if ctx != nil && ctx.Err() != nil {
					return DuplicateScanReport{}, ctx.Err()
				}
				kept := dedupeSameFileInodes(group)
				if len(kept) >= 2 {
					stage3Jobs = append(stage3Jobs, kept...)
				}
			}
		}
	}

	if ctx != nil && ctx.Err() != nil {
		return DuplicateScanReport{}, ctx.Err()
	}
	if len(stage3Jobs) == 0 {
		return report, nil
	}

	// Stage 3: parallel tri-point BLAKE2b-256 sampling (or full hash if <= 16 KB).
	type sampleResult struct {
		hash   string
		isFull bool
		ok     bool
	}
	sampleResults := runIndexedWorkers(ctx, minInt(workers, len(stage3Jobs)), len(stage3Jobs), func(idx int) sampleResult {
		item := stage3Jobs[idx]
		h, isFull, err := hashFileTriPoint(item.Path, item.SizeBytes)
		if err != nil {
			return sampleResult{}
		}
		return sampleResult{hash: h, isFull: isFull, ok: true}
	})

	if ctx != nil && ctx.Err() != nil {
		return DuplicateScanReport{}, ctx.Err()
	}

	type sampleBucket struct {
		sampleHash string
		isFull     bool
		items      []DuplicateFileItem
	}
	bySample := make(map[string]*sampleBucket, len(stage3Jobs)/2+1)
	for idx, res := range sampleResults {
		if !res.ok {
			continue
		}
		item := stage3Jobs[idx]
		key := duplicateStage2Key(item.SizeBytes, res.hash)
		b := bySample[key]
		if b == nil {
			b = &sampleBucket{
				sampleHash: res.hash,
				isFull:     res.isFull,
			}
			bySample[key] = b
		}
		b.items = append(b.items, item)
	}

	// Stage 4: parallel full BLAKE2b-256 verification for Stage 3 collisions > 16 KB.
	byFull := make(map[string][]DuplicateFileItem)
	var stage4Jobs []DuplicateFileItem
	for _, b := range bySample {
		if len(b.items) < 2 {
			continue
		}
		if b.isFull {
			byFull[b.sampleHash] = append(byFull[b.sampleHash], b.items...)
			continue
		}
		stage4Jobs = append(stage4Jobs, b.items...)
	}

	if len(stage4Jobs) > 0 {
		type fullResult struct {
			hash string
			ok   bool
		}
		fullResults := runIndexedWorkers(ctx, minInt(workers, len(stage4Jobs)), len(stage4Jobs), func(idx int) fullResult {
			h, err := hashFileFull(ctx, stage4Jobs[idx].Path)
			if err != nil {
				return fullResult{}
			}
			return fullResult{hash: h, ok: true}
		})
		if ctx != nil && ctx.Err() != nil {
			return DuplicateScanReport{}, ctx.Err()
		}
		for idx, res := range fullResults {
			if !res.ok {
				continue
			}
			byFull[res.hash] = append(byFull[res.hash], stage4Jobs[idx])
		}
	}

	groups := make([]DuplicateGroup, 0, len(byFull))
	var totalReclaimable int64
	for hash, files := range byFull {
		if len(files) < 2 {
			continue
		}
		sort.Slice(files, func(i, j int) bool {
			if files[i].ModifiedUnix == files[j].ModifiedUnix {
				return files[i].Path < files[j].Path
			}
			return files[i].ModifiedUnix > files[j].ModifiedUnix
		})
		size := files[0].SizeBytes
		reclaimable := size * int64(len(files)-1)
		totalReclaimable += reclaimable
		groups = append(groups, DuplicateGroup{
			Hash:             hash,
			SizeBytes:        size,
			ReclaimableBytes: reclaimable,
			Files:            files,
		})
	}

	sort.Slice(groups, func(i, j int) bool {
		if groups[i].ReclaimableBytes == groups[j].ReclaimableBytes {
			return groups[i].Hash < groups[j].Hash
		}
		return groups[i].ReclaimableBytes > groups[j].ReclaimableBytes
	})

	report.TotalGroups = len(groups)
	report.ReclaimableBytes = totalReclaimable
	if len(groups) > duplicateMaxGroups {
		groups = groups[:duplicateMaxGroups]
	}
	report.Groups = groups
	return report, nil
}

func runIndexedWorkers[T any](ctx context.Context, workers, total int, fn func(idx int) T) []T {
	results := make([]T, total)
	if total == 0 {
		return results
	}
	if workers < 1 {
		workers = 1
	}
	if workers > total {
		workers = total
	}
	if workers == 1 {
		for i := 0; i < total; i++ {
			if ctx != nil && ctx.Err() != nil {
				break
			}
			results[i] = fn(i)
		}
		return results
	}

	var nextIdx atomic.Int64
	var wg sync.WaitGroup
	wg.Add(workers)
	for w := 0; w < workers; w++ {
		go func() {
			defer wg.Done()
			for {
				if ctx != nil && ctx.Err() != nil {
					return
				}
				idx := int(nextIdx.Add(1) - 1)
				if idx >= total {
					return
				}
				results[idx] = fn(idx)
			}
		}()
	}
	wg.Wait()
	return results
}

func duplicateStage2Key(size int64, headHash string) string {
	return strconv.FormatInt(size, 16) + ":" + headHash
}

type winFileID struct {
	vol  uint32
	high uint32
	low  uint32
}

func queryWinFileID(path string) (winFileID, bool) {
	p16, err := windows.UTF16PtrFromString(toExtendedWinPath(path))
	if err != nil {
		return winFileID{}, false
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
		return winFileID{}, false
	}
	defer windows.CloseHandle(h)

	var info windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(h, &info); err != nil {
		return winFileID{}, false
	}
	return winFileID{
		vol:  info.VolumeSerialNumber,
		high: info.FileIndexHigh,
		low:  info.FileIndexLow,
	}, true
}

func dedupeSameFileInodes(items []DuplicateFileItem) []DuplicateFileItem {
	if len(items) < 2 {
		return items
	}
	kept := make([]DuplicateFileItem, 0, len(items))
	seenIDs := make(map[winFileID]struct{}, len(items))
	var fallbackInfos []fs.FileInfo

	for _, item := range items {
		if id, ok := queryWinFileID(item.Path); ok {
			if _, dup := seenIDs[id]; dup {
				continue
			}
			seenIDs[id] = struct{}{}
			kept = append(kept, item)
			continue
		}

		info, err := os.Stat(item.Path)
		if err != nil {
			continue
		}
		isHardlink := false
		for _, prev := range fallbackInfos {
			if os.SameFile(prev, info) {
				isHardlink = true
				break
			}
		}
		if !isHardlink {
			kept = append(kept, item)
			fallbackInfos = append(fallbackInfos, info)
		}
	}
	return kept
}

// hashFileTriPoint samples head (4 KB), mid (4 KB), and tail (4 KB) for files > 16 KB,
// or hashes the entire file directly in one pass when size <= 16 KB.
func hashFileTriPoint(path string, size int64) (string, bool, error) {
	f, err := os.Open(toExtendedWinPath(path))
	if err != nil {
		return "", false, err
	}
	defer f.Close()

	bufPtr := dupSampleBufPool.Get().(*[]byte)
	buf := *bufPtr
	defer dupSampleBufPool.Put(bufPtr)

	h, err := blake2b.New256(nil)
	if err != nil {
		return "", false, err
	}

	if size <= duplicateSmallFileCutoff {
		n, readErr := io.ReadFull(f, buf[:size])
		if readErr != nil || int64(n) != size {
			return "", false, readErr
		}
		_, _ = h.Write(buf[:n])
		return hex.EncodeToString(h.Sum(nil)), true, nil
	}

	var sizeBuf [8]byte
	binary.LittleEndian.PutUint64(sizeBuf[:], uint64(size))
	_, _ = h.Write(sizeBuf[:])

	offsets := [3]int64{
		0,
		(size / 2) - (duplicateSampleChunkBytes / 2),
		size - duplicateSampleChunkBytes,
	}
	for i, off := range offsets {
		if off < 0 {
			off = 0
		}
		start := i * duplicateSampleChunkBytes
		slice := buf[start : start+duplicateSampleChunkBytes]
		n, readErr := f.ReadAt(slice, off)
		if n > 0 {
			_, _ = h.Write(slice[:n])
		}
		if readErr != nil && readErr != io.EOF {
			return "", false, readErr
		}
	}

	return hex.EncodeToString(h.Sum(nil)), false, nil
}

func hashFileFull(ctx context.Context, path string) (string, error) {
	if ctx != nil && ctx.Err() != nil {
		return "", ctx.Err()
	}

	f, err := os.Open(toExtendedWinPath(path))
	if err != nil {
		return "", err
	}
	defer f.Close()

	bufPtr := dupFullBufPool.Get().(*[]byte)
	buf := *bufPtr
	defer dupFullBufPool.Put(bufPtr)

	h, err := blake2b.New256(nil)
	if err != nil {
		return "", err
	}

	for {
		if ctx != nil && ctx.Err() != nil {
			return "", ctx.Err()
		}
		n, readErr := f.Read(buf)
		if n > 0 {
			_, _ = h.Write(buf[:n])
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return "", readErr
		}
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
