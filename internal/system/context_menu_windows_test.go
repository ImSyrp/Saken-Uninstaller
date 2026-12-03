//go:build windows

package system

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows/registry"
)

func TestExtractContextMenuBinaryAndSafetyGuards(t *testing.T) {
	cmdPath := filepath.Join(os.Getenv("SystemRoot"), "System32", "notepad.exe")
	got := extractContextMenuBinary(`"%SystemRoot%\System32\notepad.exe" "%1"`)
	if !strings.EqualFold(got, cmdPath) {
		t.Fatalf("expected %q, got %q", cmdPath, got)
	}

	if err := SetContextMenuItemEnabled(ContextMenuItem{
		Name:        "Sharing",
		Safety:      "protected",
		RegistryKey: `HKLM\Software\Classes\*\shellex\ContextMenuHandlers\Sharing`,
	}, false); err == nil {
		t.Fatal("expected error modifying protected context menu item")
	}

	if _, err := RemoveContextMenuItem(ContextMenuItem{
		Name:        "UnsafeParent",
		Safety:      "safe",
		RegistryKey: `HKCU\Software\Classes\*\shell`,
	}, t.TempDir()); err == nil {
		t.Fatal("expected error removing parent shell container key")
	}
}

func TestHKCUContextMenuToggleBackupAndRemoveRoundTrip(t *testing.T) {
	verbName := "SakenTestVerbPhase12"
	relPath := `Software\Classes\*\shell\` + verbName
	fullRegPath := `HKCU\` + relPath

	t.Cleanup(func() {
		_ = deleteRegSubKey(registry.CURRENT_USER, relPath)
	})

	k, _, err := registry.CreateKey(registry.CURRENT_USER, relPath, registry.SET_VALUE)
	if err != nil {
		t.Fatalf("CreateKey verb: %v", err)
	}
	_ = k.SetStringValue("MUIVerb", "&Open in TestViewer")
	_ = k.Close()

	ck, _, err := registry.CreateKey(registry.CURRENT_USER, relPath+`\command`, registry.SET_VALUE)
	if err != nil {
		t.Fatalf("CreateKey command: %v", err)
	}
	_ = ck.SetStringValue("", `"C:\MissingTestViewer\viewer_does_not_exist.exe" "%1"`)
	_ = ck.Close()

	items, err := ListContextMenuItems(context.Background())
	if err != nil {
		t.Fatalf("ListContextMenuItems: %v", err)
	}
	var found *ContextMenuItem
	for i := range items {
		if strings.EqualFold(items[i].RegistryKey, fullRegPath) {
			found = &items[i]
			break
		}
	}
	if found == nil {
		t.Fatalf("expected %s in scanned context menu items", fullRegPath)
	}
	if !found.IsOrphaned || !found.Enabled || found.Name != "Open in TestViewer" {
		t.Fatalf("unexpected scanned verb fields: %+v", *found)
	}

	// Disable via LegacyDisable and verify.
	if err := SetContextMenuItemEnabled(*found, false); err != nil {
		t.Fatalf("SetContextMenuItemEnabled(false): %v", err)
	}
	vk, err := registry.OpenKey(registry.CURRENT_USER, relPath, registry.QUERY_VALUE)
	if err != nil {
		t.Fatalf("reopen verb key: %v", err)
	}
	_, _, legErr := vk.GetValue("LegacyDisable", nil)
	_ = vk.Close()
	if legErr != nil {
		t.Fatalf("expected LegacyDisable to be set, err=%v", legErr)
	}

	// Re-enable and verify LegacyDisable removed.
	if err := SetContextMenuItemEnabled(*found, true); err != nil {
		t.Fatalf("SetContextMenuItemEnabled(true): %v", err)
	}
	vk2, err := registry.OpenKey(registry.CURRENT_USER, relPath, registry.QUERY_VALUE)
	if err != nil {
		t.Fatalf("reopen verb key after enable: %v", err)
	}
	_, _, legErr2 := vk2.GetValue("LegacyDisable", nil)
	_ = vk2.Close()
	if legErr2 != registry.ErrNotExist {
		t.Fatalf("expected LegacyDisable removed after re-enable, got err=%v", legErr2)
	}

	// Backup .reg & remove key cleanly.
	backupDir := t.TempDir()
	backupPath, err := RemoveContextMenuItem(*found, backupDir)
	if err != nil {
		t.Fatalf("RemoveContextMenuItem: %v", err)
	}
	if backupPath == "" {
		t.Fatal("expected non-empty .reg backup path")
	}
	regContent, err := os.ReadFile(backupPath)
	if err != nil || len(regContent) == 0 {
		t.Fatalf("expected valid .reg backup file, err=%v", err)
	}
	if _, openErr := registry.OpenKey(registry.CURRENT_USER, relPath, registry.QUERY_VALUE); openErr != registry.ErrNotExist {
		t.Fatalf("expected verb key deleted, got err=%v", openErr)
	}
}

func TestWin11ContextMenuToggleAndRemoveGuard(t *testing.T) {
	const testCLSID = "{A1B2C3D4-E5F6-4789-ABCD-000000009999}"
	const blockedPath = `Software\Microsoft\Windows\CurrentVersion\Shell Extensions\Blocked`

	win11Item := ContextMenuItem{
		ID:     "win11:test",
		Name:   "Test Win11 Packaged Handler",
		Scope:  "win11",
		Kind:   "win11",
		Safety: "safe",
		CLSID:  testCLSID,
	}

	defer func() {
		if k, err := registry.OpenKey(registry.CURRENT_USER, blockedPath, registry.SET_VALUE); err == nil {
			_ = k.DeleteValue(testCLSID)
			_ = k.Close()
		}
	}()

	if _, err := RemoveContextMenuItem(win11Item, t.TempDir()); err == nil {
		t.Fatal("expected RemoveContextMenuItem to reject win11 packaged entries")
	}

	if err := SetContextMenuItemEnabled(win11Item, false); err != nil {
		t.Fatalf("SetContextMenuItemEnabled(win11, false): %v", err)
	}
	bk, err := registry.OpenKey(registry.CURRENT_USER, blockedPath, registry.QUERY_VALUE)
	if err != nil {
		t.Fatalf("open Blocked key: %v", err)
	}
	_, _, valErr := bk.GetStringValue(testCLSID)
	_ = bk.Close()
	if valErr != nil {
		t.Fatalf("expected win11 CLSID blocked in HKCU, err=%v", valErr)
	}

	if err := SetContextMenuItemEnabled(win11Item, true); err != nil {
		t.Fatalf("SetContextMenuItemEnabled(win11, true): %v", err)
	}
	bk2, err := registry.OpenKey(registry.CURRENT_USER, blockedPath, registry.QUERY_VALUE)
	if err == nil {
		_, _, valErr2 := bk2.GetStringValue(testCLSID)
		_ = bk2.Close()
		if valErr2 != registry.ErrNotExist {
			t.Fatalf("expected win11 CLSID unblocked, got err=%v", valErr2)
		}
	}
}
