package repoconfig

import (
	"fmt"
	"path/filepath"
	"time"

	"bluntcode/internal/analyzers"
	"bluntcode/internal/scans"
)

// ScanOverrides are the scan-shaping inputs explicitly supplied by one entry
// point (CLI today, diff CLI/API and PR scans later). Positive MaxFindings and
// non-empty FailOn are self-evidently explicit; FailOnSet covers the empty
// severity-list override.
type ScanOverrides struct {
	Profile    string
	ProfileSet bool
	Gate       scans.GateConfig
	// FailOnSet matters only for the explicit empty severity-list form the
	// scan CLI already accepted: it clears a configured fail_on instead of
	// looking like an omitted flag. Non-empty valid specs need no boolean.
	FailOnSet   bool
	Baseline    string
	BaselineSet bool
}

// WorkspaceSettings is the stored workspace layer in the precedence chain.
type WorkspaceSettings struct {
	Profile string
}

// ScanSettings is the effective scan configuration after applying
// CLI/entry-point input, then repo config, then workspace settings, then
// defaults. Gate pieces resolve independently: an explicit --fail-on does not
// hide a configured max_findings, and vice versa.
type ScanSettings struct {
	Profile  string
	Gate     scans.GateConfig
	Baseline string
}

// ResolveFullScan resolves the `bluntcode scan` full-scan settings. A
// repo-configured baseline is a committed file path and is interpreted
// relative to the repository root; an explicit CLI baseline is left exactly
// as the user typed it.
func ResolveFullScan(root string, cfg *Config, overrides ScanOverrides, workspace WorkspaceSettings) ScanSettings {
	settings := resolveScan(cfg, overrides, workspace)
	if overrides.BaselineSet {
		settings.Baseline = overrides.Baseline
	} else if cfg != nil && cfg.BaselineSet {
		settings.Baseline = cfg.Baseline
		if !filepath.IsAbs(settings.Baseline) && !looksLikeScanID(settings.Baseline) {
			settings.Baseline = filepath.Join(root, filepath.FromSlash(settings.Baseline))
		}
	}
	return settings
}

// ResolveDiffScan resolves the shared local-diff layer for the D4 CLI/API
// seam. It deliberately returns no baseline: diff scans already separate
// pre-existing findings through their base, so schema v1's baseline is
// full-scan-only.
func ResolveDiffScan(cfg *Config, overrides ScanOverrides, workspace WorkspaceSettings) ScanSettings {
	return resolveScan(cfg, overrides, workspace)
}

func resolveScan(cfg *Config, overrides ScanOverrides, workspace WorkspaceSettings) ScanSettings {
	settings := ScanSettings{Profile: resolveProfile(cfg, "", false, overrides, workspace)}
	if cfg != nil {
		if cfg.Gate.FailOnSet {
			settings.Gate.FailOn = cfg.Gate.FailOn
		}
		if cfg.Gate.MaxFindingsSet {
			settings.Gate.MaxFindings = cfg.Gate.MaxFindings
		}
	}
	if overrides.FailOnSet || !overrides.Gate.FailOn.Empty() {
		settings.Gate.FailOn = overrides.Gate.FailOn
	}
	if overrides.Gate.MaxFindings > 0 {
		settings.Gate.MaxFindings = overrides.Gate.MaxFindings
	}
	return settings
}

// PRScanSettings is the effective pull-request scan configuration. Comment
// is exposed here but enforced by the later comment/UI consumers: "off"
// hides the action; nothing posts automatically in either mode.
type PRScanSettings struct {
	Profile string
	Gate    scans.GateConfig
	Comment string
}

// ResolvePRScan resolves the PR-specific profile and block rule. The general
// profile and gate.fail_on keys are the fallback layer; pr.profile and
// pr.block_on narrow them for PR scans, then an explicit request input wins.
func ResolvePRScan(cfg *Config, overrides ScanOverrides, workspace WorkspaceSettings) (PRScanSettings, error) {
	profile := ""
	profileSet := false
	if cfg != nil && cfg.PR.ProfileSet {
		profile, profileSet = cfg.PR.Profile, true
	}
	settings := PRScanSettings{
		Profile: resolveProfile(cfg, profile, profileSet, overrides, workspace),
		Gate:    scans.GateConfig{FailOn: mustSeveritySpec("high+")},
		Comment: CommentSummary,
	}
	if cfg != nil {
		if cfg.Gate.FailOnSet {
			settings.Gate.FailOn = cfg.Gate.FailOn
		}
		if cfg.PR.BlockOnSet {
			settings.Gate.FailOn = cfg.PR.BlockOn
		}
		if cfg.PR.CommentSet {
			settings.Comment = cfg.PR.Comment
		}
	}
	if overrides.FailOnSet || !overrides.Gate.FailOn.Empty() {
		settings.Gate.FailOn = overrides.Gate.FailOn
	}
	if overrides.ProfileSet {
		if _, err := analyzers.ParseProfile(overrides.Profile); err != nil {
			return PRScanSettings{}, err
		}
	}
	if settings.Profile == analyzers.ProfilePentest {
		return PRScanSettings{}, fmt.Errorf("pentest is refused for PR scans")
	}
	return settings, nil
}

// HookScanResolution is the effective pre-commit hook configuration. The
// hook schema has no max-findings key, so the gate carries only its severity
// rule; timeout behavior defaults to a blocking one-minute bound.
type HookScanResolution struct {
	Profile   string
	Gate      scans.GateConfig
	Timeout   time.Duration
	OnTimeout string
}

// ResolvePreCommitHook resolves hooks.pre_commit over the general repo
// profile/gate layer, then workspace settings and the hook defaults. Hook
// scans have no CLI scan flags, so there is no overrides layer here.
func ResolvePreCommitHook(cfg *Config, workspace WorkspaceSettings) HookScanResolution {
	specific := HookScanSettings{}
	if cfg != nil {
		specific = cfg.Hooks.PreCommit
	}
	return resolveHookScan(cfg, specific, workspace)
}

func ResolvePrePushHook(cfg *Config, workspace WorkspaceSettings) HookScanResolution {
	specific := HookScanSettings{}
	if cfg != nil {
		specific = cfg.Hooks.PrePush
	}
	return resolveHookScan(cfg, specific, workspace)
}

func resolveHookScan(cfg *Config, specific HookScanSettings, workspace WorkspaceSettings) HookScanResolution {
	resolved := HookScanResolution{
		Profile:   resolveProfile(cfg, specific.Profile, specific.ProfileSet, ScanOverrides{}, workspace),
		Gate:      scans.GateConfig{FailOn: mustSeveritySpec("high+")},
		Timeout:   time.Minute,
		OnTimeout: OnTimeoutFail,
	}
	if cfg != nil {
		if cfg.Gate.FailOnSet {
			resolved.Gate.FailOn = cfg.Gate.FailOn
		}
	}
	if specific.FailOnSet {
		resolved.Gate.FailOn = specific.FailOn
	}
	if specific.TimeoutSet {
		resolved.Timeout = specific.Timeout
	}
	if specific.OnTimeoutSet {
		resolved.OnTimeout = specific.OnTimeout
	}
	return resolved
}

func resolveProfile(cfg *Config, specificProfile string, specificSet bool, overrides ScanOverrides, workspace WorkspaceSettings) string {
	profile := analyzers.ProfileStandard
	if _, err := analyzers.ParseProfile(workspace.Profile); err == nil {
		profile = workspace.Profile
	}
	if cfg != nil && cfg.ProfileSet {
		profile = cfg.Profile
	}
	if specificSet {
		profile = specificProfile
	}
	if overrides.ProfileSet {
		profile = overrides.Profile
	}
	return profile
}

// looksLikeScanID preserves compatibility with the pre-existing --baseline
// scan-reference form while still resolving ordinary committed paths relative
// to the repository. Only the exact UUID shape stays a scan reference; other
// values remain path candidates.
func looksLikeScanID(value string) bool {
	if len(value) != 36 {
		return false
	}
	for index, r := range value {
		switch index {
		case 8, 13, 18, 23:
			if r != '-' {
				return false
			}
		default:
			if (r < '0' || r > '9') && (r < 'a' || r > 'f') && (r < 'A' || r > 'F') {
				return false
			}
		}
	}
	return true
}

func mustSeveritySpec(raw string) scans.SeveritySpec {
	spec, err := scans.ParseSeveritySpec(raw)
	if err != nil {
		panic(err)
	}
	return spec
}
