//go:build windows

package system

import (
	"context"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
	"unicode/utf16"
)

func toUTF16LEBOM(s string) []byte {
	u16 := utf16.Encode([]rune(s))
	out := make([]byte, 2+len(u16)*2)
	out[0] = 0xFF
	out[1] = 0xFE
	for i, c := range u16 {
		binary.LittleEndian.PutUint16(out[2+i*2:], c)
	}
	return out
}

func TestParseScheduledTaskXMLUTF16AndUTF8(t *testing.T) {
	tmp := t.TempDir()
	existingExe := filepath.Join(tmp, "updater.exe")
	if err := os.WriteFile(existingExe, []byte("exe"), 0o600); err != nil {
		t.Fatal(err)
	}

	utf16XML := toUTF16LEBOM(`<?xml version="1.0" encoding="UTF-16"?>
<Task version="1.2" xmlns="http://schemas.microsoft.com/windows/2004/02/mit/task">
  <RegistrationInfo>
    <Author>Contoso</Author>
    <Description>Auto updater task</Description>
  </RegistrationInfo>
  <Triggers>
    <LogonTrigger><Enabled>true</Enabled></LogonTrigger>
    <CalendarTrigger><Enabled>true</Enabled></CalendarTrigger>
  </Triggers>
  <Settings>
    <Enabled>false</Enabled>
  </Settings>
  <Actions>
    <Exec>
      <Command>"` + existingExe + `"</Command>
      <Arguments>--silent</Arguments>
    </Exec>
  </Actions>
</Task>`)

	item, err := parseScheduledTaskXML(utf16XML, `\ContosoUpdater`)
	if err != nil {
		t.Fatalf("parseScheduledTaskXML UTF-16LE failed: %v", err)
	}
	if item.Name != "ContosoUpdater" || item.Enabled || item.IsOrphaned || item.Safety != "safe" {
		t.Fatalf("unexpected parsed task: %+v", item)
	}
	if item.TriggerSummary != "Logon · Schedule" {
		t.Fatalf("unexpected trigger summary: %q", item.TriggerSummary)
	}

	missingExe := filepath.Join(tmp, "deleted_app.exe")
	utf8XML := []byte(`<?xml version="1.0" encoding="UTF-8"?>
<Task version="1.2">
  <RegistrationInfo><Author>Vendor</Author></RegistrationInfo>
  <Triggers><BootTrigger /></Triggers>
  <Actions><Exec><Command>` + missingExe + `</Command></Exec></Actions>
</Task>`)

	orphanItem, err := parseScheduledTaskXML(utf8XML, `\VendorBoot`)
	if err != nil {
		t.Fatalf("parseScheduledTaskXML UTF-8 failed: %v", err)
	}
	if !orphanItem.Enabled || !orphanItem.IsOrphaned {
		t.Fatalf("expected enabled orphaned task by default, got %+v", orphanItem)
	}

	winTask, err := parseScheduledTaskXML(utf8XML, `\Microsoft\Windows\Shell\Indexer`)
	if err != nil {
		t.Fatalf("parse protected task failed: %v", err)
	}
	if winTask.Safety != "protected" {
		t.Fatalf("expected protected safety for \\Microsoft\\Windows\\ task, got %+v", winTask)
	}
}

func TestListScheduledTasksAndSafetyGuards(t *testing.T) {
	items, err := ListScheduledTasks(context.Background())
	if err != nil {
		t.Fatalf("ListScheduledTasks: %v", err)
	}
	_ = items

	if err := SetScheduledTaskEnabled(context.Background(), `\Microsoft\Windows\Chkdsk\ProactiveScan`, false); err == nil {
		t.Fatal("expected error modifying protected Windows task")
	}
	if _, err := DeleteScheduledTask(context.Background(), `\Microsoft\Windows\Chkdsk\ProactiveScan`, t.TempDir()); err == nil {
		t.Fatal("expected error deleting protected Windows task")
	}
	if err := SetScheduledTaskEnabled(context.Background(), `InvalidNoLeadingSlash`, false); err == nil {
		t.Fatal("expected error for invalid task path")
	}
}

func TestListScheduledTasksReportACLField(t *testing.T) {
	report, err := ListScheduledTasksReport(context.Background())
	if err != nil {
		t.Fatalf("ListScheduledTasksReport: %v", err)
	}
	if report.SkippedByACL < 0 {
		t.Fatalf("expected non-negative SkippedByACL, got %d", report.SkippedByACL)
	}
}
