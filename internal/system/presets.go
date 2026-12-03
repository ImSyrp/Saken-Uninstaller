package system

import (
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"
)

const (
	PresetSchemaVersion = 1
	maxPresetFileBytes  = 2 * 1024 * 1024
)

// UninstallPresetRule defines an include or exclude matching rule inside a .sakenlist preset.
type UninstallPresetRule struct {
	ID               string `json:"id"`
	Label            string `json:"label,omitempty"`
	NamePattern      string `json:"namePattern,omitempty"`
	PublisherPattern string `json:"publisherPattern,omitempty"`
	Source           string `json:"source,omitempty"`
	SignatureStatus  string `json:"signatureStatus,omitempty"`
	BundleOnly       bool   `json:"bundleOnly,omitempty"`
	QuietOnly        bool   `json:"quietOnly,omitempty"`
	UseRegex         bool   `json:"useRegex,omitempty"`
	Exclude          bool   `json:"exclude,omitempty"`
}

// UninstallPresetList represents a portable .sakenlist automated uninstall rule set.
type UninstallPresetList struct {
	ID            string                `json:"id,omitempty"`
	SchemaVersion int                   `json:"schemaVersion"`
	Name          string                `json:"name"`
	Description   string                `json:"description,omitempty"`
	CreatedAt     string                `json:"createdAt,omitempty"`
	BuiltIn       bool                  `json:"builtIn,omitempty"`
	Quiet         bool                  `json:"quiet"`
	ScanLeftovers bool                  `json:"scanLeftovers"`
	Rules         []UninstallPresetRule `json:"rules"`
}

// PresetMatchResult summarizes which installed apps matched a preset and rule diagnostics.
type PresetMatchResult struct {
	PresetName    string         `json:"presetName"`
	MatchedApps   []InstalledApp `json:"matchedApps"`
	MatchedIDs    []string       `json:"matchedIds"`
	TotalBytes    int64          `json:"totalBytes"`
	QuietCount    int            `json:"quietCount"`
	SkippedCount  int            `json:"skippedCount"`
	MatchedByRule map[string]int `json:"matchedByRule"`
	RuleErrors    []string       `json:"ruleErrors,omitempty"`
}

// BuiltInUninstallPresets returns curated, ready-to-use .sakenlist presets without network dependencies.
func BuiltInUninstallPresets() []UninstallPresetList {
	return []UninstallPresetList{
		{
			ID:            "bloatware-pup",
			SchemaVersion: PresetSchemaVersion,
			Name:          "OEM Bloatware & Bundleware (PUP)",
			Description:   "Targets detected bundleware, co-installed PUPs, and trialware while protecting core Microsoft runtimes.",
			BuiltIn:       true,
			Quiet:         true,
			ScanLeftovers: true,
			Rules: []UninstallPresetRule{
				{
					ID:         "bundle-flagged",
					Label:      "Detected Bundleware / Co-Install PUP",
					BundleOnly: true,
				},
				{
					ID:          "oem-trialware",
					Label:       "Common OEM Trialware & Offers",
					NamePattern: `^(mcafee webadvisor|webcompanion|expressvpn promo|segurazo|waves maxxaudio|wildtangent|booking\.com|dropbox promotion)`,
					UseRegex:    true,
				},
				{
					ID:               "protect-ms-core",
					Label:            "Protect Microsoft Core Runtimes",
					NamePattern:      `(visual c\+\+|\.net |windows sdk|webview2|vulkan runtime|directx)`,
					PublisherPattern: `microsoft`,
					UseRegex:         true,
					Exclude:          true,
				},
			},
		},
		{
			ID:            "unsigned-quiet",
			SchemaVersion: PresetSchemaVersion,
			Name:          "Unsigned Silent-Ready Apps",
			Description:   "Matches non-Microsoft applications lacking a valid Authenticode signature that support silent removal.",
			BuiltIn:       true,
			Quiet:         true,
			ScanLeftovers: true,
			Rules: []UninstallPresetRule{
				{
					ID:              "unsigned-silent",
					Label:           "Unsigned & Quiet Uninstall Ready",
					SignatureStatus: "unsigned",
					QuietOnly:       true,
				},
				{
					ID:               "exclude-microsoft",
					Label:            "Exclude Microsoft",
					PublisherPattern: `microsoft`,
					UseRegex:         true,
					Exclude:          true,
				},
			},
		},
		{
			ID:            "heavy-games",
			SchemaVersion: PresetSchemaVersion,
			Name:          "PC Game Launchers & Titles",
			Description:   "Collects games discovered from Steam, Epic Games, GOG Galaxy, EA, Ubisoft, and Battle.net libraries.",
			BuiltIn:       true,
			Quiet:         true,
			ScanLeftovers: true,
			Rules: []UninstallPresetRule{
				{ID: "steam-games", Label: "Steam Games", Source: "steam"},
				{ID: "epic-games", Label: "Epic Games", Source: "epic"},
				{ID: "gog-games", Label: "GOG Galaxy", Source: "gog"},
				{ID: "ea-games", Label: "EA App / Origin", Source: "ea"},
				{ID: "ubisoft-games", Label: "Ubisoft Connect", Source: "ubisoft"},
				{ID: "battlenet-games", Label: "Battle.net", Source: "battlenet"},
			},
		},
		{
			ID:            "legacy-runtimes",
			SchemaVersion: PresetSchemaVersion,
			Name:          "Legacy Toolchains & Old Runtimes",
			Description:   "Finds deprecated runtimes such as Python 2.x / 3.6-3.8, Java 7/8 JRE, Adobe Flash, and Silverlight.",
			BuiltIn:       true,
			Quiet:         true,
			ScanLeftovers: true,
			Rules: []UninstallPresetRule{
				{
					ID:          "legacy-python",
					Label:       "Legacy Python (2.x / 3.6–3.8)",
					NamePattern: `^python\s+(2\.|3\.[6-8]\.)`,
					UseRegex:    true,
				},
				{
					ID:          "legacy-java",
					Label:       "Legacy Java 7 / 8 Runtime",
					NamePattern: `^java\s*(7|8|se development kit\s*(7|8))`,
					UseRegex:    true,
				},
				{
					ID:          "eol-plugins",
					Label:       "End-of-Life Web Runtimes (Flash / Silverlight)",
					NamePattern: `(adobe flash player|microsoft silverlight|shockwave player)`,
					UseRegex:    true,
				},
			},
		},
	}
}

// FindBuiltInPreset locates a built-in preset by canonical ID or case-insensitive name.
func FindBuiltInPreset(idOrName string) (UninstallPresetList, bool) {
	key := strings.ToLower(strings.TrimSpace(idOrName))
	if key == "" {
		return UninstallPresetList{}, false
	}
	for _, p := range BuiltInUninstallPresets() {
		if strings.ToLower(p.ID) == key || strings.ToLower(p.Name) == key {
			return p, true
		}
	}
	return UninstallPresetList{}, false
}

// CompilePresetCaseInsensitiveRegex compiles RE2 patterns safely with automatic case-insensitive matching.
func CompilePresetCaseInsensitiveRegex(pattern string) (*regexp.Regexp, error) {
	trimmed := strings.TrimSpace(pattern)
	if trimmed == "" {
		return nil, nil
	}
	if !strings.HasPrefix(trimmed, "(?") {
		trimmed = "(?i)" + trimmed
	}
	return regexp.Compile(trimmed)
}

type compiledPresetRule struct {
	rule    UninstallPresetRule
	nameRe  *regexp.Regexp
	pubRe   *regexp.Regexp
	invalid bool
}

func compilePresetRule(rule UninstallPresetRule) (compiledPresetRule, error) {
	cr := compiledPresetRule{rule: rule}
	if !rule.UseRegex {
		return cr, nil
	}
	if strings.TrimSpace(rule.NamePattern) != "" {
		re, err := CompilePresetCaseInsensitiveRegex(rule.NamePattern)
		if err != nil {
			cr.invalid = true
			return cr, fmt.Errorf("rule %q invalid name regex: %w", ruleLabelOrID(rule), err)
		}
		cr.nameRe = re
	}
	if strings.TrimSpace(rule.PublisherPattern) != "" {
		re, err := CompilePresetCaseInsensitiveRegex(rule.PublisherPattern)
		if err != nil {
			cr.invalid = true
			return cr, fmt.Errorf("rule %q invalid publisher regex: %w", ruleLabelOrID(rule), err)
		}
		cr.pubRe = re
	}
	return cr, nil
}

func ruleLabelOrID(r UninstallPresetRule) string {
	if s := strings.TrimSpace(r.Label); s != "" {
		return s
	}
	if s := strings.TrimSpace(r.ID); s != "" {
		return s
	}
	return "rule"
}

func (cr compiledPresetRule) hasCriteria() bool {
	r := cr.rule
	return strings.TrimSpace(r.NamePattern) != "" ||
		strings.TrimSpace(r.PublisherPattern) != "" ||
		strings.TrimSpace(r.Source) != "" ||
		strings.TrimSpace(r.SignatureStatus) != "" ||
		r.BundleOnly ||
		r.QuietOnly
}

func (cr compiledPresetRule) matches(app InstalledApp) bool {
	if cr.invalid || !cr.hasCriteria() {
		return false
	}
	r := cr.rule

	if r.BundleOnly && !app.BundleFlag {
		return false
	}
	if r.QuietOnly && !app.HasQuietUninstall {
		return false
	}
	if src := strings.TrimSpace(r.Source); src != "" && !strings.EqualFold(strings.TrimSpace(app.Source), src) {
		return false
	}
	if sig := strings.TrimSpace(r.SignatureStatus); sig != "" {
		if strings.EqualFold(sig, "unsigned") {
			if app.SignatureStatus != "unsigned" && app.SignatureStatus != "invalid" {
				return false
			}
		} else if !strings.EqualFold(strings.TrimSpace(app.SignatureStatus), sig) {
			return false
		}
	}

	if np := strings.TrimSpace(r.NamePattern); np != "" {
		if r.UseRegex {
			if cr.nameRe == nil || !cr.nameRe.MatchString(app.Name) {
				return false
			}
		} else if !strings.Contains(strings.ToLower(app.Name), strings.ToLower(np)) {
			return false
		}
	}

	if pp := strings.TrimSpace(r.PublisherPattern); pp != "" {
		if r.UseRegex {
			if cr.pubRe == nil || !cr.pubRe.MatchString(app.Publisher) {
				return false
			}
		} else if !strings.Contains(strings.ToLower(app.Publisher), strings.ToLower(pp)) {
			return false
		}
	}

	return true
}

// EvaluateUninstallPreset evaluates a .sakenlist rule set against installed apps while never matching system components.
func EvaluateUninstallPreset(apps []InstalledApp, preset UninstallPresetList) PresetMatchResult {
	res := PresetMatchResult{
		PresetName:    strings.TrimSpace(preset.Name),
		MatchedApps:   make([]InstalledApp, 0),
		MatchedIDs:    make([]string, 0),
		MatchedByRule: make(map[string]int),
		RuleErrors:    make([]string, 0),
	}

	includes := make([]compiledPresetRule, 0, len(preset.Rules))
	excludes := make([]compiledPresetRule, 0)
	for _, r := range preset.Rules {
		compiled, err := compilePresetRule(r)
		if err != nil {
			res.RuleErrors = append(res.RuleErrors, err.Error())
			continue
		}
		if !compiled.hasCriteria() {
			continue
		}
		if r.Exclude {
			excludes = append(excludes, compiled)
		} else {
			includes = append(includes, compiled)
		}
	}

	if len(includes) == 0 {
		return res
	}

	for _, app := range apps {
		if app.IsSystemComponent {
			continue
		}

		excluded := false
		for _, ex := range excludes {
			if ex.matches(app) {
				excluded = true
				break
			}
		}
		if excluded {
			res.SkippedCount++
			continue
		}

		matchedAny := false
		for _, inc := range includes {
			if inc.matches(app) {
				matchedAny = true
				res.MatchedByRule[ruleLabelOrID(inc.rule)]++
			}
		}
		if !matchedAny {
			continue
		}

		res.MatchedApps = append(res.MatchedApps, app)
		if app.SizeBytes > 0 {
			res.TotalBytes += app.SizeBytes
		}
		if app.HasQuietUninstall {
			res.QuietCount++
		}
	}

	sort.Slice(res.MatchedApps, func(i, j int) bool {
		li := strings.ToLower(res.MatchedApps[i].Name)
		lj := strings.ToLower(res.MatchedApps[j].Name)
		if li == lj {
			return res.MatchedApps[i].ID < res.MatchedApps[j].ID
		}
		return li < lj
	})

	for _, app := range res.MatchedApps {
		res.MatchedIDs = append(res.MatchedIDs, app.ID)
	}
	return res
}

// ParsePresetListJSON parses and validates a .sakenlist JSON document.
func ParsePresetListJSON(raw []byte) (UninstallPresetList, error) {
	if len(raw) == 0 {
		return UninstallPresetList{}, fmt.Errorf("preset file is empty")
	}
	if len(raw) > maxPresetFileBytes {
		return UninstallPresetList{}, fmt.Errorf("preset file exceeds 2 MB limit")
	}
	var list UninstallPresetList
	if err := json.Unmarshal(raw, &list); err != nil {
		return UninstallPresetList{}, fmt.Errorf("invalid .sakenlist JSON: %w", err)
	}
	list.Name = strings.TrimSpace(list.Name)
	list.Description = strings.TrimSpace(list.Description)
	if list.SchemaVersion <= 0 {
		list.SchemaVersion = PresetSchemaVersion
	}
	if list.Name == "" {
		return UninstallPresetList{}, fmt.Errorf("preset name cannot be empty")
	}
	if len(list.Rules) == 0 {
		return UninstallPresetList{}, fmt.Errorf("preset must contain at least one rule")
	}
	for i := range list.Rules {
		if strings.TrimSpace(list.Rules[i].ID) == "" {
			list.Rules[i].ID = fmt.Sprintf("rule-%d", i+1)
		}
	}
	return list, nil
}

// FormatPresetListJSON validates and serializes an UninstallPresetList as indented .sakenlist JSON.
func FormatPresetListJSON(preset UninstallPresetList) ([]byte, error) {
	preset.Name = strings.TrimSpace(preset.Name)
	if preset.Name == "" {
		return nil, fmt.Errorf("preset name cannot be empty")
	}
	if len(preset.Rules) == 0 {
		return nil, fmt.Errorf("preset must contain at least one rule")
	}
	if preset.SchemaVersion <= 0 {
		preset.SchemaVersion = PresetSchemaVersion
	}
	if strings.TrimSpace(preset.CreatedAt) == "" {
		preset.CreatedAt = time.Now().UTC().Format(time.RFC3339)
	}
	preset.BuiltIn = false
	for i := range preset.Rules {
		if strings.TrimSpace(preset.Rules[i].ID) == "" {
			preset.Rules[i].ID = fmt.Sprintf("rule-%d", i+1)
		}
	}
	return json.MarshalIndent(preset, "", "  ")
}
