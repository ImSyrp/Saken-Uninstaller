package main

import "saken/internal/system"

// GetContextMenuItems scans Explorer shell verbs and COM context-menu handlers across HKCU and HKLM.
func (a *App) GetContextMenuItems() ([]system.ContextMenuItem, error) {
	return system.ListContextMenuItems(a.contextOrBackground())
}

// SetContextMenuItemEnabled enables or disables a third-party Explorer verb or ContextMenuHandler.
func (a *App) SetContextMenuItemEnabled(item system.ContextMenuItem, enabled bool) error {
	return system.SetContextMenuItemEnabled(item, enabled)
}

// RemoveContextMenuItem exports a .reg backup before removing an Explorer context-menu key.
func (a *App) RemoveContextMenuItem(item system.ContextMenuItem) (string, error) {
	return system.RemoveContextMenuItem(item, a.backupDir())
}

// GetScheduledTasks audits non-core Windows Scheduled Tasks from System32\Tasks XML definitions.
func (a *App) GetScheduledTasks() ([]system.ScheduledTaskItem, error) {
	return system.ListScheduledTasks(a.contextOrBackground())
}

// GetScheduledTasksReport audits non-core Windows Scheduled Tasks and reports XML files skipped by ACLs.
func (a *App) GetScheduledTasksReport() (system.ScheduledTaskScanResult, error) {
	return system.ListScheduledTasksReport(a.contextOrBackground())
}

// SetScheduledTaskEnabled enables or disables a third-party Windows Scheduled Task.
func (a *App) SetScheduledTaskEnabled(taskPath string, enabled bool) error {
	return system.SetScheduledTaskEnabled(a.contextOrBackground(), taskPath, enabled)
}

// DeleteScheduledTask backs up the XML task file before removing a non-core Scheduled Task.
func (a *App) DeleteScheduledTask(taskPath string) (string, error) {
	return system.DeleteScheduledTask(a.contextOrBackground(), taskPath, a.backupDir())
}
