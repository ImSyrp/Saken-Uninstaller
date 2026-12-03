//go:build windows

package system

import (
	"context"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	findExInfoBasic       = 1
	findExSearchNameMatch = 0
	findFirstExLargeFetch = 2

	ioctlStorageQueryProperty        = 0x002D1400
	storageDeviceSeekPenaltyProperty = 7
	propertyStandardQuery            = 0
)

var (
	kernel32FastWalkDLL = windows.NewLazySystemDLL("kernel32.dll")
	procFindFirstFileEx = kernel32FastWalkDLL.NewProc("FindFirstFileExW")

	driveWorkersCache sync.Map // map[string]int (drive key e.g. "C:" -> worker count)
)

type storagePropertyQuery struct {
	PropertyID           uint32
	QueryType            uint32
	AdditionalParameters [4]byte
}

type deviceSeekPenaltyDescriptor struct {
	Version           uint32
	Size              uint32
	IncursSeekPenalty uint8
	_                 [3]byte
}

type fastDirEntry struct {
	name        string
	attrs       uint32
	size        int64
	modTimeNano int64
}

func (e fastDirEntry) isDir() bool {
	return e.attrs&windows.FILE_ATTRIBUTE_DIRECTORY != 0
}

func (e fastDirEntry) isReparse() bool {
	return e.attrs&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0
}

func (e fastDirEntry) isRegularFile() bool {
	return e.attrs&(windows.FILE_ATTRIBUTE_DIRECTORY|windows.FILE_ATTRIBUTE_REPARSE_POINT|windows.FILE_ATTRIBUTE_DEVICE) == 0
}

func joinFastPath(dir, name string) string {
	if strings.HasSuffix(dir, `\`) {
		return dir + name
	}
	return dir + `\` + name
}

func buildFindPattern(dir string) string {
	return toExtendedWinPath(joinFastPath(filepath.Clean(dir), "*"))
}

// detectDriveHasSeekPenalty queries Windows storage properties without requiring elevation.
func detectDriveHasSeekPenalty(driveVol string) (incursPenalty bool, ok bool) {
	if len(driveVol) != 2 || driveVol[1] != ':' {
		return false, false
	}
	devicePath, err := windows.UTF16PtrFromString(`\\.\` + strings.ToUpper(driveVol))
	if err != nil {
		return false, false
	}

	h, err := windows.CreateFile(
		devicePath,
		0,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE,
		nil,
		windows.OPEN_EXISTING,
		0,
		0,
	)
	if err != nil {
		return false, false
	}
	defer windows.CloseHandle(h)

	query := storagePropertyQuery{
		PropertyID: storageDeviceSeekPenaltyProperty,
		QueryType:  propertyStandardQuery,
	}
	var desc deviceSeekPenaltyDescriptor
	var bytesReturned uint32

	err = windows.DeviceIoControl(
		h,
		ioctlStorageQueryProperty,
		(*byte)(unsafe.Pointer(&query)),
		uint32(unsafe.Sizeof(query)),
		(*byte)(unsafe.Pointer(&desc)),
		uint32(unsafe.Sizeof(desc)),
		&bytesReturned,
		nil,
	)
	if err != nil || bytesReturned < 9 {
		return false, false
	}
	return desc.IncursSeekPenalty != 0, true
}

// optimalDriveWorkers tunes concurrency for SSD/NVMe vs. rotational HDD drives.
func optimalDriveWorkers(rootPath string) int {
	vol := strings.ToUpper(filepath.VolumeName(filepath.Clean(rootPath)))
	if len(vol) == 2 && vol[1] == ':' {
		if cached, ok := driveWorkersCache.Load(vol); ok {
			if workers, valid := cached.(int); valid && workers > 0 {
				return workers
			}
		}
	}

	cpus := runtime.NumCPU()
	workers := cpus
	if workers < 4 {
		workers = 4
	}
	if workers > 8 {
		workers = 8
	}

	if hasPenalty, ok := detectDriveHasSeekPenalty(vol); ok {
		if !hasPenalty {
			workers = cpus * 2
			if workers < 8 {
				workers = 8
			}
			if workers > 24 {
				workers = 24
			}
		} else {
			workers = 3
		}
	}

	if len(vol) == 2 && vol[1] == ':' {
		driveWorkersCache.Store(vol, workers)
	}
	return workers
}

func isDotOrDotDot(buf []uint16) bool {
	if len(buf) < 3 || buf[0] != '.' {
		return false
	}
	if buf[1] == 0 {
		return true
	}
	return buf[1] == '.' && buf[2] == 0
}

func findFirstFileEx(pattern *uint16, data *windows.Win32finddata) (windows.Handle, error) {
	r1, _, errno := procFindFirstFileEx.Call(
		uintptr(unsafe.Pointer(pattern)),
		findExInfoBasic,
		uintptr(unsafe.Pointer(data)),
		findExSearchNameMatch,
		0,
		findFirstExLargeFetch,
	)
	h := windows.Handle(r1)
	if h == windows.InvalidHandle && errno == windows.ERROR_INVALID_PARAMETER {
		r1, _, errno = procFindFirstFileEx.Call(
			uintptr(unsafe.Pointer(pattern)),
			findExInfoBasic,
			uintptr(unsafe.Pointer(data)),
			findExSearchNameMatch,
			0,
			0,
		)
		h = windows.Handle(r1)
	}
	if h == windows.InvalidHandle {
		if errno != nil && errno != syscall.Errno(0) {
			return windows.InvalidHandle, errno
		}
		return windows.InvalidHandle, syscall.EINVAL
	}
	return h, nil
}

func scanDirFast(dir string, fn func(e fastDirEntry) bool) error {
	patternPtr, err := windows.UTF16PtrFromString(buildFindPattern(dir))
	if err != nil {
		return err
	}

	var fd windows.Win32finddata
	h, err := findFirstFileEx(patternPtr, &fd)
	if err != nil {
		return err
	}
	defer windows.FindClose(h)

	for {
		if !isDotOrDotDot(fd.FileName[:]) {
			entry := fastDirEntry{
				name:        windows.UTF16ToString(fd.FileName[:]),
				attrs:       fd.FileAttributes,
				size:        (int64(fd.FileSizeHigh) << 32) | int64(fd.FileSizeLow),
				modTimeNano: fd.LastWriteTime.Nanoseconds(),
			}
			if !fn(entry) {
				return nil
			}
		}
		if nextErr := windows.FindNextFile(h, &fd); nextErr != nil {
			if nextErr == windows.ERROR_NO_MORE_FILES {
				return nil
			}
			return nextErr
		}
	}
}

type fastWalkSingleOptions struct {
	maxEntries     int64
	countDirsInCap bool
	onDir          func(fullPath, name string, e fastDirEntry) bool
	onFile         func(fullPath, name string, e fastDirEntry) bool
}

func fastWalkSingle(ctx context.Context, root string, opts fastWalkSingleOptions) {
	cleanRoot := filepath.Clean(root)
	if cleanRoot == "" || (ctx != nil && ctx.Err() != nil) {
		return
	}

	stack := []string{cleanRoot}
	var entries int64
	stopped := false

	for len(stack) > 0 && !stopped {
		if ctx != nil && ctx.Err() != nil {
			return
		}
		dir := stack[len(stack)-1]
		stack = stack[:len(stack)-1]

		_ = scanDirFast(dir, func(e fastDirEntry) bool {
			if ctx != nil && ctx.Err() != nil {
				stopped = true
				return false
			}
			if e.isReparse() {
				return true
			}
			if e.isDir() {
				if opts.countDirsInCap {
					entries++
					if opts.maxEntries > 0 && entries > opts.maxEntries {
						stopped = true
						return false
					}
				}
				fullPath := joinFastPath(dir, e.name)
				if opts.onDir == nil || opts.onDir(fullPath, e.name, e) {
					stack = append(stack, fullPath)
				}
				return true
			}
			if !e.isRegularFile() {
				return true
			}
			entries++
			if opts.maxEntries > 0 && entries > opts.maxEntries {
				stopped = true
				return false
			}
			if opts.onFile != nil {
				fullPath := joinFastPath(dir, e.name)
				if !opts.onFile(fullPath, e.name, e) {
					stopped = true
					return false
				}
			}
			return true
		})
	}
}

type fastWalkSeed struct {
	path   string
	depth  int
	bucket int
}

type fastWalkParallelOptions struct {
	workers        int
	maxEntries     int64
	shouldEnterDir func(fullPath, name string, depth int, bucket int) bool
	onFile         func(workerID int, dir string, bucket int, e fastDirEntry)
}

func fastWalkParallel(ctx context.Context, seeds []fastWalkSeed, opts fastWalkParallelOptions) int64 {
	if len(seeds) == 0 || (ctx != nil && ctx.Err() != nil) {
		return 0
	}

	workers := opts.workers
	if workers < 1 {
		workers = 1
	}

	var (
		mu         sync.Mutex
		cond       = sync.NewCond(&mu)
		stack      = make([]fastWalkSeed, len(seeds))
		active     = len(seeds)
		stopped    bool
		fileCount  atomic.Int64
		capReached atomic.Bool
	)
	copy(stack, seeds)

	var wg sync.WaitGroup
	wg.Add(workers)

	for w := 0; w < workers; w++ {
		workerID := w
		go func() {
			defer wg.Done()
			childDirs := make([]fastWalkSeed, 0, 16)

			for {
				mu.Lock()
				for len(stack) == 0 && active > 0 && !stopped {
					cond.Wait()
				}
				if len(stack) == 0 || stopped {
					mu.Unlock()
					return
				}
				item := stack[len(stack)-1]
				stack = stack[:len(stack)-1]
				mu.Unlock()

				if (ctx != nil && ctx.Err() != nil) || capReached.Load() {
					mu.Lock()
					stopped = true
					stack = nil
					active--
					cond.Broadcast()
					mu.Unlock()
					return
				}

				childDirs = childDirs[:0]
				_ = scanDirFast(item.path, func(e fastDirEntry) bool {
					if (ctx != nil && ctx.Err() != nil) || capReached.Load() {
						return false
					}
					if e.isReparse() {
						return true
					}
					if e.isDir() {
						childPath := joinFastPath(item.path, e.name)
						if opts.shouldEnterDir == nil || opts.shouldEnterDir(childPath, e.name, item.depth+1, item.bucket) {
							childDirs = append(childDirs, fastWalkSeed{
								path:   childPath,
								depth:  item.depth + 1,
								bucket: item.bucket,
							})
						}
						return true
					}
					if !e.isRegularFile() {
						return true
					}
					n := fileCount.Add(1)
					if opts.maxEntries > 0 && n > opts.maxEntries {
						capReached.Store(true)
						return false
					}
					if opts.onFile != nil {
						opts.onFile(workerID, item.path, item.bucket, e)
					}
					return true
				})

				mu.Lock()
				if stopped || (ctx != nil && ctx.Err() != nil) || capReached.Load() {
					stopped = true
					stack = nil
					active--
					cond.Broadcast()
					mu.Unlock()
					return
				}
				if len(childDirs) > 0 {
					stack = append(stack, childDirs...)
					active += len(childDirs) - 1
					if len(childDirs) > 1 {
						cond.Broadcast()
					} else {
						cond.Signal()
					}
				} else {
					active--
					if active == 0 {
						cond.Broadcast()
					}
				}
				mu.Unlock()
			}
		}()
	}

	wg.Wait()
	scanned := fileCount.Load()
	if opts.maxEntries > 0 && scanned > opts.maxEntries {
		scanned = opts.maxEntries
	}
	return scanned
}
