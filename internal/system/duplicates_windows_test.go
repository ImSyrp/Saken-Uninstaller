//go:build windows

package system

import (
	"bytes"
	"context"
	"encoding/base64"
	"os"
	"path/filepath"
	"testing"
	"time"
	"unicode/utf16"

	"golang.org/x/sys/windows"
)

func TestEncodePowerShellUTF16LEAndStripControlChars(t *testing.T) {
	dirty := "Safe Name\r\nInvoke-Bad\x00\tEnd"
	cleaned := stripControlChars(dirty)
	if cleaned != "Safe NameInvoke-BadEnd" {
		t.Fatalf("unexpected cleaned string: %q", cleaned)
	}

	script := "Write-Output 'ok'"
	encoded := encodePowerShellUTF16LE(script)
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		t.Fatalf("base64 decode: %v", err)
	}
	if len(raw)%2 != 0 {
		t.Fatalf("expected even UTF-16LE byte count, got %d", len(raw))
	}
	u16 := make([]uint16, 0, len(raw)/2)
	for i := 0; i < len(raw); i += 2 {
		u16 = append(u16, uint16(raw[i])|uint16(raw[i+1])<<8)
	}
	decoded := string(utf16.Decode(u16))
	if decoded != script {
		t.Fatalf("decoded UTF-16LE mismatch: got %q, want %q", decoded, script)
	}
}

func TestScanDuplicateFilesDetectsExactDuplicates(t *testing.T) {
	dir := t.TempDir()

	contentA := bytes.Repeat([]byte("A"), 12*1024)
	contentB := append(bytes.Repeat([]byte("A"), 6*1024), bytes.Repeat([]byte("B"), 6*1024)...)
	uniqueSmall := bytes.Repeat([]byte("C"), 4*1024)

	dup1 := filepath.Join(dir, "copy1.bin")
	dup2 := filepath.Join(dir, "copy2.bin")
	diffSameSize := filepath.Join(dir, "different.bin")
	small := filepath.Join(dir, "small.bin")

	for p, data := range map[string][]byte{
		dup1:         contentA,
		dup2:         contentA,
		diffSameSize: contentB,
		small:        uniqueSmall,
	} {
		if err := os.WriteFile(p, data, 0o644); err != nil {
			t.Fatalf("WriteFile %s: %v", p, err)
		}
	}

	// Ensure dup2 is clearly newer than dup1.
	older := time.Now().Add(-2 * time.Hour)
	if err := os.Chtimes(dup1, older, older); err != nil {
		t.Fatalf("Chtimes dup1: %v", err)
	}

	report, err := scanDuplicateFilesWithMinBytes(context.Background(), dir, 8*1024)
	if err != nil {
		t.Fatalf("scanDuplicateFilesWithMinBytes: %v", err)
	}
	if report.TotalGroups != 1 || len(report.Groups) != 1 {
		t.Fatalf("expected 1 duplicate group, got %d (%#v)", report.TotalGroups, report.Groups)
	}
	grp := report.Groups[0]
	if len(grp.Files) != 2 {
		t.Fatalf("expected 2 files in group, got %d", len(grp.Files))
	}
	if grp.Files[0].Path != dup2 {
		t.Fatalf("expected newest file %s first, got %s", dup2, grp.Files[0].Path)
	}
	if grp.ReclaimableBytes != int64(len(contentA)) {
		t.Fatalf("expected reclaimable=%d, got %d", len(contentA), grp.ReclaimableBytes)
	}
}

func TestIsCloudPlaceholderAttrs(t *testing.T) {
	if !isCloudPlaceholderAttrs(windows.FILE_ATTRIBUTE_OFFLINE) {
		t.Fatal("expected FILE_ATTRIBUTE_OFFLINE to be treated as cloud placeholder")
	}
	if !isCloudPlaceholderAttrs(windows.FILE_ATTRIBUTE_RECALL_ON_OPEN) {
		t.Fatal("expected FILE_ATTRIBUTE_RECALL_ON_OPEN to be treated as cloud placeholder")
	}
	if !isCloudPlaceholderAttrs(windows.FILE_ATTRIBUTE_RECALL_ON_DATA_ACCESS) {
		t.Fatal("expected FILE_ATTRIBUTE_RECALL_ON_DATA_ACCESS to be treated as cloud placeholder")
	}
	if isCloudPlaceholderAttrs(windows.FILE_ATTRIBUTE_ARCHIVE | windows.FILE_ATTRIBUTE_READONLY) {
		t.Fatal("expected standard local archive/readonly attributes not to be skipped")
	}
}
