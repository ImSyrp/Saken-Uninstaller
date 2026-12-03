//go:build !windows

package system

func renderIconPNG(path string, index int) ([]byte, bool) {
	return nil, false
}
