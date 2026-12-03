//go:build windows

package system

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/windows"
)

var (
	validFeatureNameRegexp = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)
	validHotFixIDRegexp    = regexp.MustCompile(`^KB(\d+)$`)
)

type rawWinFeatureJSON struct {
	Name         string `json:"Name"`
	Caption      string `json:"Caption"`
	InstallState int    `json:"InstallState"`
}

func unmarshalJSONList[T any](raw []byte) ([]T, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || string(trimmed) == "null" {
		return make([]T, 0), nil
	}
	if trimmed[0] == '{' {
		var single T
		if err := json.Unmarshal(trimmed, &single); err != nil {
			return nil, err
		}
		return []T{single}, nil
	}
	var list []T
	if err := json.Unmarshal(trimmed, &list); err != nil {
		return nil, err
	}
	if list == nil {
		list = make([]T, 0)
	}
	return list, nil
}

func classifyWindowsFeatureSafety(name string) (string, string) {
	lower := strings.ToLower(strings.TrimSpace(name))
	for _, prot := range []string{
		"netfx", "windows-defender", "searchengine", "printing-foundation",
		"smbdirect", "powershell",
	} {
		if strings.Contains(lower, prot) {
			return "protected", "Core Windows runtime or security feature — locked to preserve stability"
		}
	}
	for _, caut := range []string{
		"subsystem-linux", "virtualmachineplatform", "hyper-v",
		"containers", "sandbox", "iis-", "smb1protocol",
	} {
		if strings.Contains(lower, caut) {
			return "caution", "Virtualization, container, or developer subsystem — disabling may require a reboot"
		}
	}
	return "safe", "Optional Windows feature that can be safely disabled and re-enabled later"
}

func listWindowsFeatures(ctx context.Context) ([]WindowsFeature, error) {
	items, wmiErr := listWindowsFeaturesWMI(ctx)
	if wmiErr != nil {
		items, wmiErr = listWindowsFeaturesPowerShell(ctx)
		if wmiErr != nil {
			return nil, wmiErr
		}
	}

	result := make([]WindowsFeature, 0, len(items))
	for _, item := range items {
		name := strings.TrimSpace(item.Name)
		if name == "" {
			continue
		}
		display := strings.TrimSpace(item.Caption)
		if display == "" {
			display = name
		}
		safety, reason := classifyWindowsFeatureSafety(name)
		result = append(result, WindowsFeature{
			Name:         name,
			DisplayName:  display,
			State:        "Enabled",
			Safety:       safety,
			SafetyReason: reason,
		})
	}

	sort.Slice(result, func(i, j int) bool {
		return strings.ToLower(result[i].DisplayName) < strings.ToLower(result[j].DisplayName)
	})
	return result, nil
}

func listWindowsFeaturesWMI(ctx context.Context) ([]rawWinFeatureJSON, error) {
	rows, err := queryWMIRows(
		ctx,
		"SELECT Name, Caption, InstallState FROM Win32_OptionalFeature WHERE InstallState = 1",
		[]string{"Name", "Caption", "InstallState"},
	)
	if err != nil {
		return nil, err
	}
	items := make([]rawWinFeatureJSON, 0, len(rows))
	for _, r := range rows {
		state, _ := strconv.Atoi(r["InstallState"])
		items = append(items, rawWinFeatureJSON{
			Name:         r["Name"],
			Caption:      r["Caption"],
			InstallState: state,
		})
	}
	return items, nil
}

func listWindowsFeaturesPowerShell(ctx context.Context) ([]rawWinFeatureJSON, error) {
	psExe := systemExePath(`System32\WindowsPowerShell\v1.0\powershell.exe`, "powershell.exe")
	psScript := `Get-CimInstance -ClassName Win32_OptionalFeature -ErrorAction Stop | Where-Object { $_.InstallState -eq 1 } | Select-Object Name, Caption, InstallState | ConvertTo-Json -Compress`
	out, err := hiddenCmd(ctx, psExe, "-NoProfile", "-NonInteractive", "-WindowStyle", "Hidden", "-Command", psScript).Output()
	if err != nil {
		return nil, fmt.Errorf("query Windows features: %w", err)
	}
	items, err := unmarshalJSONList[rawWinFeatureJSON](out)
	if err != nil {
		return nil, fmt.Errorf("parse Windows features JSON: %w", err)
	}
	return items, nil
}

func disableWindowsFeature(ctx context.Context, featureName string) error {
	name := strings.TrimSpace(featureName)
	if !validFeatureNameRegexp.MatchString(name) {
		return fmt.Errorf("invalid Windows feature name")
	}
	if safety, reason := classifyWindowsFeatureSafety(name); safety == "protected" {
		return fmt.Errorf("%s: %s", name, reason)
	}
	dismExe := systemExePath(`System32\dism.exe`, "dism.exe")
	out, err := hiddenCmd(ctx, dismExe, "/Online", "/Disable-Feature", "/FeatureName:"+name, "/NoRestart").CombinedOutput()
	if err != nil {
		return fmt.Errorf("DISM failed: %s", strings.TrimSpace(string(out)))
	}
	return nil
}

func normalizeHotFixDate(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	for _, layout := range []string{"2006-01-02", "1/2/2006", "01/02/2006", "2006/01/02", "20060102"} {
		if t, err := time.Parse(layout, trimmed); err == nil {
			if y := t.Year(); y >= 1995 && y <= 2100 {
				return t.Format("2006-01-02")
			}
		}
	}
	if len(trimmed) >= 14 {
		if t, err := time.Parse("20060102", trimmed[:8]); err == nil {
			if y := t.Year(); y >= 1995 && y <= 2100 {
				return t.Format("2006-01-02")
			}
		}
	}
	if len(trimmed) == 16 {
		if rawFT, err := strconv.ParseUint(trimmed, 16, 64); err == nil && rawFT > 0 {
			ft := windows.Filetime{
				LowDateTime:  uint32(rawFT),
				HighDateTime: uint32(rawFT >> 32),
			}
			t := time.Unix(0, ft.Nanoseconds()).UTC()
			if y := t.Year(); y >= 1995 && y <= 2100 {
				return t.Format("2006-01-02")
			}
		}
	}
	return ""
}

func listWindowsUpdatesWMI(ctx context.Context) ([]WindowsUpdateItem, error) {
	rows, err := queryWMIRows(
		ctx,
		"SELECT HotFixID, Description, InstalledOn, Caption FROM Win32_QuickFixEngineering",
		[]string{"HotFixID", "Description", "InstalledOn", "Caption"},
	)
	if err != nil {
		return nil, err
	}
	items := make([]WindowsUpdateItem, 0, len(rows))
	for _, r := range rows {
		id := strings.TrimSpace(r["HotFixID"])
		if id == "" {
			continue
		}
		items = append(items, WindowsUpdateItem{
			HotFixID:    id,
			Description: strings.TrimSpace(r["Description"]),
			InstalledOn: normalizeHotFixDate(r["InstalledOn"]),
			Caption:     strings.TrimSpace(r["Caption"]),
		})
	}
	return items, nil
}

func listWindowsUpdates(ctx context.Context) ([]WindowsUpdateItem, error) {
	items, err := listWindowsUpdatesWMI(ctx)
	if err != nil {
		psExe := systemExePath(`System32\WindowsPowerShell\v1.0\powershell.exe`, "powershell.exe")
		psScript := `Get-HotFix | Select-Object @{N='hotFixId';E={$_.HotFixID}}, @{N='description';E={$_.Description}}, @{N='installedOn';E={if($_.InstalledOn){$_.InstalledOn.ToString('yyyy-MM-dd')}else{''}}}, @{N='caption';E={$_.Caption}} | ConvertTo-Json -Compress`
		out, psErr := hiddenCmd(ctx, psExe, "-NoProfile", "-NonInteractive", "-WindowStyle", "Hidden", "-Command", psScript).Output()
		if psErr != nil {
			return nil, fmt.Errorf("query Windows updates: %w", psErr)
		}
		items, err = unmarshalJSONList[WindowsUpdateItem](out)
		if err != nil {
			return nil, fmt.Errorf("parse Windows updates JSON: %w", err)
		}
	}

	sort.Slice(items, func(i, j int) bool {
		if items[i].InstalledOn != items[j].InstalledOn {
			return items[i].InstalledOn > items[j].InstalledOn
		}
		return items[i].HotFixID > items[j].HotFixID
	})
	return items, nil
}

func uninstallWindowsUpdate(ctx context.Context, hotFixID string) error {
	trimmed := strings.ToUpper(strings.TrimSpace(hotFixID))
	m := validHotFixIDRegexp.FindStringSubmatch(trimmed)
	if len(m) < 2 {
		return fmt.Errorf("invalid HotFix ID: %s", hotFixID)
	}
	wusaExe := systemExePath(`System32\wusa.exe`, "wusa.exe")
	cmd := exec.Command(wusaExe, "/uninstall", "/kb:"+m[1])
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() {
		_ = cmd.Wait()
	}()
	return nil
}
