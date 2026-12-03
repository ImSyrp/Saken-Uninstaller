//go:build windows

package system

import (
	"os"
	"path/filepath"
	"sort"
	"strings"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const windowsProfileListRegPath = `SOFTWARE\Microsoft\Windows NT\CurrentVersion\ProfileList`

type windowsUserProfile struct {
	SID        string
	Username   string
	ProfileDir string
	HiveLoaded bool
}

// isInteractiveUserSID filters Windows ProfileList / HKEY_USERS SIDs down to real interactive accounts,
// excluding .DEFAULT, built-in service SIDs (S-1-5-18/19/20), and *_Classes hives.
func isInteractiveUserSID(sid string) bool {
	lower := strings.ToLower(strings.TrimSpace(sid))
	if lower == "" || strings.HasSuffix(lower, "_classes") {
		return false
	}
	return strings.HasPrefix(lower, "s-1-5-21-") || strings.HasPrefix(lower, "s-1-12-1-")
}

func currentUserSID() string {
	tokenUser, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil || tokenUser == nil || tokenUser.User.Sid == nil {
		return ""
	}
	return strings.TrimSpace(tokenUser.User.Sid.String())
}

func isProtectedSystemProfileDir(profileDir string) bool {
	norm := normalizeWinPath(profileDir)
	if norm == "" {
		return true
	}
	winDir, sysDrive := normalizedWinDirAndDrive()
	if norm == winDir || strings.HasPrefix(norm, winDir+`\`) {
		return true
	}
	return norm == sysDrive+`\users\public` || norm == sysDrive+`\users\default`
}

func isUserRegistryHiveLoaded(sid string) bool {
	key, err := registry.OpenKey(registry.USERS, sid+`\Software`, registry.ENUMERATE_SUB_KEYS)
	if err != nil {
		return false
	}
	_ = key.Close()
	return true
}

func discoverSecondaryUserProfiles() []windowsUserProfile {
	listKey, err := registry.OpenKey(registry.LOCAL_MACHINE, windowsProfileListRegPath, registry.ENUMERATE_SUB_KEYS)
	if err != nil {
		return nil
	}
	defer listKey.Close()

	sids, err := listKey.ReadSubKeyNames(0)
	if err != nil || len(sids) == 0 {
		return nil
	}

	curSID := currentUserSID()
	curProfileNorm := normalizeWinPath(os.Getenv("USERPROFILE"))
	profiles := make([]windowsUserProfile, 0, len(sids))

	for _, sid := range sids {
		if !isInteractiveUserSID(sid) {
			continue
		}
		if curSID != "" && strings.EqualFold(sid, curSID) {
			continue
		}

		subKey, openErr := registry.OpenKey(listKey, sid, registry.QUERY_VALUE)
		if openErr != nil {
			continue
		}
		rawPath, _, _ := subKey.GetStringValue("ProfileImagePath")
		_ = subKey.Close()

		expanded := strings.TrimSpace(expandWindowsEnv(rawPath))
		if expanded == "" {
			continue
		}
		cleanDir := filepath.Clean(expanded)
		normDir := normalizeWinPath(cleanDir)
		if normDir == "" || (curProfileNorm != "" && normDir == curProfileNorm) {
			continue
		}
		if isProtectedSystemProfileDir(cleanDir) || !dirExists(cleanDir) {
			continue
		}

		username := strings.TrimSpace(filepath.Base(cleanDir))
		if username == "" || username == "." || username == `\` {
			username = sid
		}

		profiles = append(profiles, windowsUserProfile{
			SID:        sid,
			Username:   username,
			ProfileDir: cleanDir,
			HiveLoaded: isUserRegistryHiveLoaded(sid),
		})
	}

	if len(profiles) == 0 {
		return nil
	}

	sort.Slice(profiles, func(i, j int) bool {
		li := strings.ToLower(profiles[i].Username)
		lj := strings.ToLower(profiles[j].Username)
		if li != lj {
			return li < lj
		}
		return strings.ToLower(profiles[i].SID) < strings.ToLower(profiles[j].SID)
	})
	return profiles
}

func withAccountTag(account string, addItem func(LeftoverItem)) func(LeftoverItem) {
	trimmed := strings.TrimSpace(account)
	if trimmed == "" {
		return addItem
	}
	return func(item LeftoverItem) {
		if item.Account == "" {
			item.Account = trimmed
		}
		addItem(item)
	}
}
