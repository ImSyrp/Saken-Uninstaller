//go:build windows

package system

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"unsafe"
)

func TestHunterWin32StructLayouts(t *testing.T) {
	if got := unsafe.Sizeof(wndClassExW{}); got != 80 {
		t.Fatalf("wndClassExW size = %d, want 80", got)
	}
	if got := unsafe.Sizeof(winMsg{}); got != 48 {
		t.Fatalf("winMsg size = %d, want 48", got)
	}
	if got := unsafe.Sizeof(monitorInfo{}); got != 40 {
		t.Fatalf("monitorInfo size = %d, want 40", got)
	}
	if got := unsafe.Sizeof(lvItemW{}); got != 88 {
		t.Fatalf("lvItemW size = %d, want 88", got)
	}
	if off := unsafe.Offsetof(lvItemW{}.PszText); off != 24 {
		t.Fatalf("lvItemW.PszText offset = %d, want 24", off)
	}
	if got := unsafe.Sizeof(shellExecuteInfoW{}); got != 112 {
		t.Fatalf("shellExecuteInfoW size = %d, want 112", got)
	}
}

func TestRenderReticlePixels(t *testing.T) {
	idle := renderReticlePixels(hunterReticleSize, hunterReticleSize, false, 100)
	locked := renderReticlePixels(hunterReticleSize, hunterReticleSize, true, 100)
	op75 := renderReticlePixels(hunterReticleSize, hunterReticleSize, false, 75)
	op50 := renderReticlePixels(hunterReticleSize, hunterReticleSize, false, 50)

	wantLen := hunterReticleSize * hunterReticleSize * 4
	if len(idle) != wantLen || len(locked) != wantLen || len(op75) != wantLen || len(op50) != wantLen {
		t.Fatalf("unexpected pixel buffer lengths: idle=%d locked=%d want=%d", len(idle), len(locked), wantLen)
	}

	// Top-left corner outside circle must stay completely transparent across all opacities.
	if idle[3] != 0 || locked[3] != 0 || op75[3] != 0 || op50[3] != 0 {
		t.Fatalf("expected transparent corner alpha, got 100=%d 75=%d 50=%d", idle[3], op75[3], op50[3])
	}

	// Verify premultiplied alpha invariant across all pixels and all opacity levels.
	nonZeroAlpha := 0
	for _, buf := range [][]byte{idle, locked, op75, op50} {
		for i := 0; i < len(buf); i += 4 {
			b, g, r, a := buf[i], buf[i+1], buf[i+2], buf[i+3]
			if a > 0 && len(buf) == len(idle) {
				nonZeroAlpha++
			}
			if b > a || g > a || r > a {
				t.Fatalf("non-premultiplied pixel at byte %d: b=%d g=%d r=%d a=%d", i, b, g, r, a)
			}
		}
	}
	if nonZeroAlpha < 1500 {
		t.Fatalf("expected visible circular reticle interior, got only %d non-transparent pixels", nonZeroAlpha)
	}

	// Ring and center alpha must scale monotonically with opacityPct (50 < 75 < 100).
	centerY := hunterReticleSize / 2
	centerOff := (centerY*hunterReticleSize + centerY) * 4
	ringX := hunterReticleSize - 3
	ringOff := (centerY*hunterReticleSize + ringX) * 4
	if !(op50[centerOff+3] < op75[centerOff+3] && op75[centerOff+3] < idle[centerOff+3]) {
		t.Fatalf("expected monotonic center alpha 50<75<100, got 50=%d 75=%d 100=%d",
			op50[centerOff+3], op75[centerOff+3], idle[centerOff+3])
	}
	if !(op50[ringOff+3] < op75[ringOff+3] && op75[ringOff+3] < idle[ringOff+3]) {
		t.Fatalf("expected monotonic ring alpha 50<75<100, got 50=%d 75=%d 100=%d",
			op50[ringOff+3], op75[ringOff+3], idle[ringOff+3])
	}
	if locked[ringOff+1] <= idle[ringOff+1] {
		t.Fatalf("expected locked reticle ring green (%d) > idle (%d)", locked[ringOff+1], idle[ringOff+1])
	}
}

func TestUpdateReticleSurfaceRealHWND(t *testing.T) {
	clsPtr, _ := syscall.UTF16PtrFromString("STATIC")
	titlePtr, _ := syscall.UTF16PtrFromString("")
	hwnd, _, err := procCreateWindowExW.Call(
		wsExToolWindow|wsExLayered,
		uintptr(unsafe.Pointer(clsPtr)),
		uintptr(unsafe.Pointer(titlePtr)),
		wsPopup,
		100,
		100,
		hunterReticleSize,
		hunterReticleSize,
		0,
		0,
		0,
		0,
	)
	if hwnd == 0 {
		t.Skipf("CreateWindowExW unavailable in headless session: %v", err)
	}
	defer procDestroyWindow.Call(hwnd)

	s := &hunterSession{
		reticleHwnd: hwnd,
		posX:        100,
		posY:        100,
		alwaysOnTop: true,
		opacityPct:  100,
	}
	for _, pct := range []int{100, 75, 50} {
		s.opacityPct = pct
		if !s.updateReticleSurface(false) {
			t.Fatalf("updateReticleSurface failed at %d%% opacity", pct)
		}
	}
}

func TestClampTooltipPosition(t *testing.T) {
	work := winRect{Left: 0, Top: 0, Right: 1920, Bottom: 1040}

	normal := clampTooltipPosition(winPoint{X: 400, Y: 300}, hunterTooltipW, hunterTooltipH, work)
	if normal.X != 422 || normal.Y != 322 {
		t.Fatalf("normal position = (%d,%d), want (422,322)", normal.X, normal.Y)
	}

	edge := clampTooltipPosition(winPoint{X: 1900, Y: 1020}, hunterTooltipW, hunterTooltipH, work)
	if edge.X >= 1900 || edge.Y >= 1020 {
		t.Fatalf("expected tooltip to flip left/up near bottom-right edge, got (%d,%d)", edge.X, edge.Y)
	}
	if edge.X+hunterTooltipW > work.Right || edge.Y+hunterTooltipH > work.Bottom {
		t.Fatalf("tooltip overflowed monitor work area: (%d,%d)", edge.X, edge.Y)
	}

	// Secondary monitor with negative X coordinates.
	leftMon := winRect{Left: -1920, Top: 0, Right: 0, Bottom: 1080}
	leftEdge := clampTooltipPosition(winPoint{X: -1915, Y: 20}, hunterTooltipW, hunterTooltipH, leftMon)
	if leftEdge.X < leftMon.Left || leftEdge.Y < leftMon.Top {
		t.Fatalf("tooltip escaped secondary monitor work bounds: (%d,%d)", leftEdge.X, leftEdge.Y)
	}
}

func TestReadFileVersionMeta(t *testing.T) {
	winDir := os.Getenv("WINDIR")
	if winDir == "" {
		winDir = `C:\Windows`
	}
	notepad := filepath.Join(winDir, "System32", "notepad.exe")
	if _, err := os.Stat(notepad); err != nil {
		t.Skip("notepad.exe not found")
	}

	meta := readFileVersionMeta(notepad)
	if meta.CompanyName == "" {
		t.Fatalf("expected non-empty CompanyName for %s, got %+v", notepad, meta)
	}
}

func TestClampReticlePosition(t *testing.T) {
	bounds := winRect{Left: 0, Top: 0, Right: 1920, Bottom: 1080}

	// Unsaved default places reticle in top-right corner.
	defX, defY := clampReticlePosition(0, 0, false, 1920, bounds)
	if defX != 1920-hunterIconMargin || defY != hunterIdleY {
		t.Fatalf("default position = (%d,%d), want (%d,%d)", defX, defY, 1920-hunterIconMargin, hunterIdleY)
	}

	// Saved in-bounds coordinates stay unchanged (no snap-back).
	x, y := clampReticlePosition(320, 640, true, 1920, bounds)
	if x != 320 || y != 640 {
		t.Fatalf("saved position = (%d,%d), want (320,640)", x, y)
	}

	// Saved off-screen coordinates are clamped strictly inside visible bounds.
	cx, cy := clampReticlePosition(2500, 1500, true, 1920, bounds)
	wantMaxX := bounds.Right - hunterReticleSize
	wantMaxY := bounds.Bottom - hunterReticleSize
	if cx != wantMaxX || cy != wantMaxY {
		t.Fatalf("clamped max = (%d,%d), want (%d,%d)", cx, cy, wantMaxX, wantMaxY)
	}

	// Multi-monitor negative coordinates are preserved when within virtual screen bounds.
	multiBounds := winRect{Left: -1920, Top: 0, Right: 1920, Bottom: 1080}
	mx, my := clampReticlePosition(-500, 200, true, 1920, multiBounds)
	if mx != -500 || my != 200 {
		t.Fatalf("multi-monitor position = (%d,%d), want (-500,200)", mx, my)
	}
}

func TestEscapeWin32MenuLabel(t *testing.T) {
	got := escapeWin32MenuLabel("Uninstall & Trace Leftovers")
	want := "Uninstall && Trace Leftovers"
	if got != want {
		t.Fatalf("escapeWin32MenuLabel = %q, want %q", got, want)
	}
	if unchanged := escapeWin32MenuLabel("Kill Process"); unchanged != "Kill Process" {
		t.Fatalf("unexpected change on plain label: %q", unchanged)
	}
}

func TestOpacityPercentToAlpha(t *testing.T) {
	cases := []struct {
		pct  int
		want byte
	}{
		{100, 255},
		{75, 191},
		{50, 128},
		{0, 255},
	}
	for _, tc := range cases {
		if got := opacityPercentToAlpha(tc.pct); got != tc.want {
			t.Errorf("opacityPercentToAlpha(%d) = %d, want %d", tc.pct, got, tc.want)
		}
	}
}
