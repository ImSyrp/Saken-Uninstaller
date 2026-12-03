//go:build !windows

package system

import "fmt"

// ValidateCustomWindowsTool validates a user-defined Windows tool shortcut.
func ValidateCustomWindowsTool(tool CustomWindowsTool) (CustomWindowsTool, error) {
	return tool, fmt.Errorf("custom Windows tools are only supported on Windows")
}

// NormalizeCustomWindowsTools returns sanitized custom tool entries.
func NormalizeCustomWindowsTools(tools []CustomWindowsTool) []CustomWindowsTool {
	return []CustomWindowsTool{}
}

// SplitToolCommandArgs splits an argument string into argv tokens.
func SplitToolCommandArgs(raw string) []string {
	return nil
}

// ResolveCustomWindowsTool converts a CustomWindowsTool into a display entry.
func ResolveCustomWindowsTool(tool CustomWindowsTool) WindowsTool {
	return WindowsTool{
		ID:          tool.ID,
		Name:        tool.Name,
		Description: tool.Description,
		Category:    "Custom",
		Command:     tool.Command,
		Args:        tool.Args,
		IsCustom:    true,
	}
}

// LaunchCustomWindowsTool launches a user-defined Windows tool shortcut.
func LaunchCustomWindowsTool(tool CustomWindowsTool) error {
	return fmt.Errorf("custom Windows tools are only supported on Windows")
}
