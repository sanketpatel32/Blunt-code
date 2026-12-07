package repoconfig

import (
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"bluntcode/internal/analyzers"
	"bluntcode/internal/scans"
)

func mustSpec(t *testing.T, raw string) scans.SeveritySpec {
	t.Helper()
	spec, err := scans.ParseSeveritySpec(raw)
	if err != nil {
		t.Fatal(err)
	}
	return spec
}

func TestParseSchemaV1(t *testing.T) {
	cfg, warnings, err := Parse([]byte(`
version: 1
profile: deep
baseline: .bluntcode/baseline.sarif
gate: { fail_on: high+, max_findings: 50 }
pr: { profile: standard, block_on: medium+, comment: off }
hooks:
  pre_commit: { profile: standard, fail_on: high+, timeout: 60s, on_timeout: allow }
  pre_push: { profile: deep, fail_on: critical }
unknown_top: true
`))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if !reflect.DeepEqual(warnings, []string{"unknown_top"}) {
		t.Fatalf("warnings = %#v", warnings)
	}
	if cfg.Version != 1 || cfg.Profile != "deep" || !cfg.ProfileSet || cfg.Baseline != ".bluntcode/baseline.sarif" || !cfg.BaselineSet {
		t.Fatalf("top-level config = %+v", cfg)
	}
	if !cfg.Gate.FailOnSet || !cfg.Gate.FailOn.Matches(analyzers.SeverityHigh) || cfg.Gate.MaxFindings != 50 || !cfg.Gate.MaxFindingsSet {
		t.Fatalf("gate = %+v", cfg.Gate)
	}
	if cfg.PR.Profile != "standard" || cfg.PR.Comment != CommentOff || !cfg.PR.BlockOn.Matches(analyzers.SeverityMedium) {
		t.Fatalf("pr = %+v", cfg.PR)
	}
	if cfg.Hooks.PreCommit.Timeout != time.Minute || cfg.Hooks.PreCommit.OnTimeout != OnTimeoutAllow || !cfg.Hooks.PreCommit.TimeoutSet || !cfg.Hooks.PreCommit.OnTimeoutSet {
		t.Fatalf("pre-commit = %+v", cfg.Hooks.PreCommit)
	}
	if cfg.Hooks.PrePush.Profile != "deep" || !cfg.Hooks.PrePush.FailOn.Matches(analyzers.SeverityCritical) || cfg.Hooks.PrePush.TimeoutSet {
		t.Fatalf("pre-push = %+v", cfg.Hooks.PrePush)
	}
}

func TestParseUnknownNestedKeysWarn(t *testing.T) {
	_, warnings, err := Parse([]byte(`
version: 1
gate: { fail_on: high+, unexpected: true }
pr: { comment: summary, extra: x }
hooks:
  pre_commit: { profile: standard, surprise: x }
  post_checkout: { profile: quick }
`))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	want := []string{"gate.unexpected", "pr.extra", "hooks.pre_commit.surprise", "hooks.post_checkout"}
	if !reflect.DeepEqual(warnings, want) {
		t.Fatalf("warnings = %#v, want %#v", warnings, want)
	}
}

func TestParseRejectsInvalidValues(t *testing.T) {
	cases := []struct {
		name string
		yaml string
		want string
	}{
		{"missing version", "profile: standard\n", "version is required"},
		{"wrong version", "version: 2\n", "version must be 1"},
		{"bad profile", "version: 1\nprofile: thorough\n", "profile must be"},
		{"bad gate severity", "version: 1\ngate: { fail_on: urgent }\n", "gate.fail_on"},
		{"zero max findings", "version: 1\ngate: { max_findings: 0 }\n", "positive integer"},
		{"bad pr comment", "version: 1\npr: { comment: always }\n", "summary or off"},
		{"pentest pr profile", "version: 1\npr: { profile: pentest }\n", "pentest is refused"},
		{"bad hook timeout", "version: 1\nhooks: { pre_commit: { timeout: 0s } }\n", "positive duration"},
		{"bad timeout behavior", "version: 1\nhooks: { pre_commit: { on_timeout: ignore } }\n", "allow or fail"},
		{"duplicate key", "version: 1\nprofile: quick\nprofile: deep\n", "duplicate key"},
	}
	for _, item := range cases {
		t.Run(item.name, func(t *testing.T) {
			_, _, err := Parse([]byte(item.yaml))
			if err == nil || !strings.Contains(err.Error(), item.want) {
				t.Fatalf("err = %v, want containing %q", err, item.want)
			}
		})
	}
}

func TestResolveFullScanPrecedence(t *testing.T) {
	root := t.TempDir()
	cfg, _, err := Parse([]byte(`
version: 1
profile: quick
baseline: .bluntcode/baseline.sarif
gate: { fail_on: high+, max_findings: 50 }
`))
	if err != nil {
		t.Fatal(err)
	}
	workspace := WorkspaceSettings{Profile: analyzers.ProfileDeep}

	resolved := ResolveFullScan(root, cfg, ScanOverrides{}, workspace)
	if resolved.Profile != analyzers.ProfileQuick {
		t.Fatalf("repo config must beat workspace profile: %s", resolved.Profile)
	}
	if resolved.Gate.MaxFindings != 50 || !resolved.Gate.FailOn.Matches(analyzers.SeverityHigh) {
		t.Fatalf("repo gate not applied: %+v", resolved.Gate)
	}
	wantBaseline := filepath.Join(root, ".bluntcode", "baseline.sarif")
	if resolved.Baseline != wantBaseline {
		t.Fatalf("baseline = %q, want repo-relative %q", resolved.Baseline, wantBaseline)
	}

	resolved = ResolveFullScan(root, nil, ScanOverrides{}, workspace)
	if resolved.Profile != analyzers.ProfileDeep {
		t.Fatalf("workspace profile not applied without repo config: %s", resolved.Profile)
	}
	resolved = ResolveFullScan(root, nil, ScanOverrides{}, WorkspaceSettings{})
	if resolved.Profile != analyzers.ProfileStandard {
		t.Fatalf("default profile = %s, want standard", resolved.Profile)
	}

	cliGate := scans.GateConfig{FailOn: mustSpec(t, "low"), MaxFindings: 7}
	resolved = ResolveFullScan(root, cfg, ScanOverrides{Profile: analyzers.ProfileStandard, ProfileSet: true, Gate: cliGate, Baseline: `typed\baseline.sarif`, BaselineSet: true}, workspace)
	if resolved.Profile != analyzers.ProfileStandard || resolved.Gate.MaxFindings != 7 || !resolved.Gate.FailOn.Matches(analyzers.SeverityLow) || resolved.Baseline != `typed\baseline.sarif` {
		t.Fatalf("CLI overrides lost: %+v", resolved)
	}

	scanIDCfg, _, err := Parse([]byte("version: 1\nbaseline: 01234567-89ab-cdef-0123-456789abcdef\n"))
	if err != nil {
		t.Fatal(err)
	}
	resolved = ResolveFullScan(root, scanIDCfg, ScanOverrides{}, workspace)
	if resolved.Baseline != "01234567-89ab-cdef-0123-456789abcdef" {
		t.Fatalf("scan-id baseline was treated as a path: %q", resolved.Baseline)
	}
}

func TestResolveGatePiecesIndependently(t *testing.T) {
	cfg, _, err := Parse([]byte("version: 1\ngate: { fail_on: high+, max_findings: 50 }\n"))
	if err != nil {
		t.Fatal(err)
	}
	onlyFailOn := scans.GateConfig{FailOn: mustSpec(t, "critical")}
	resolved := ResolveDiffScan(cfg, ScanOverrides{Gate: onlyFailOn}, WorkspaceSettings{})
	if !resolved.Gate.FailOn.Matches(analyzers.SeverityCritical) || resolved.Gate.FailOn.Matches(analyzers.SeverityHigh) || resolved.Gate.MaxFindings != 50 {
		t.Fatalf("fail-on override must keep configured max: %+v", resolved.Gate)
	}
	onlyMax := scans.GateConfig{MaxFindings: 3}
	resolved = ResolveDiffScan(cfg, ScanOverrides{Gate: onlyMax}, WorkspaceSettings{})
	if !resolved.Gate.FailOn.Matches(analyzers.SeverityHigh) || resolved.Gate.MaxFindings != 3 {
		t.Fatalf("max override must keep configured fail-on: %+v", resolved.Gate)
	}
	if resolved.Baseline != "" {
		t.Fatalf("diff resolution must not expose baseline: %q", resolved.Baseline)
	}
}

func TestResolveDiffScanWorkspaceFallbackAndEmptyFailOnOverride(t *testing.T) {
	cfg, _, err := Parse([]byte("version: 1\ngate: { fail_on: high+, max_findings: 50 }\n"))
	if err != nil {
		t.Fatal(err)
	}
	resolved := ResolveDiffScan(cfg, ScanOverrides{FailOnSet: true}, WorkspaceSettings{Profile: analyzers.ProfileDeep})
	if resolved.Profile != analyzers.ProfileDeep {
		t.Fatalf("workspace profile fallback = %q, want deep", resolved.Profile)
	}
	if !resolved.Gate.FailOn.Empty() || resolved.Gate.MaxFindings != 50 {
		t.Fatalf("explicit empty fail-on must clear only the severity piece: %+v", resolved.Gate)
	}
}

func TestResolvePRScanExposesCommentAndSpecificSettings(t *testing.T) {
	cfg, _, err := Parse([]byte(`
version: 1
profile: deep
gate: { fail_on: medium+ }
pr: { profile: quick, block_on: critical, comment: off }
`))
	if err != nil {
		t.Fatal(err)
	}
	resolved, err := ResolvePRScan(cfg, ScanOverrides{}, WorkspaceSettings{Profile: analyzers.ProfileDeep})
	if err != nil {
		t.Fatal(err)
	}
	if resolved.Profile != analyzers.ProfileQuick || resolved.Comment != CommentOff || !resolved.Gate.FailOn.Matches(analyzers.SeverityCritical) {
		t.Fatalf("pr settings = %+v", resolved)
	}
	defaults, err := ResolvePRScan(nil, ScanOverrides{}, WorkspaceSettings{})
	if err != nil {
		t.Fatal(err)
	}
	if defaults.Profile != analyzers.ProfileStandard || defaults.Comment != CommentSummary || !defaults.Gate.FailOn.Matches(analyzers.SeverityHigh) {
		t.Fatalf("pr defaults = %+v", defaults)
	}
	if _, err := ResolvePRScan(nil, ScanOverrides{Profile: analyzers.ProfilePentest, ProfileSet: true}, WorkspaceSettings{}); err == nil {
		t.Fatal("explicit pentest PR profile accepted")
	}
	inherited, _, err := Parse([]byte("version: 1\nprofile: pentest\n"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ResolvePRScan(inherited, ScanOverrides{}, WorkspaceSettings{}); err == nil {
		t.Fatal("inherited pentest PR profile accepted")
	}
}
