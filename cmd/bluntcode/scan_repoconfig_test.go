package main

// Focused coverage for applying .bluntcode.yml to `bluntcode scan` without
// duplicating the repoconfig parser's precedence matrix.

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"bluntcode/internal/analyzers"
	"bluntcode/internal/scans"
)

func TestApplyScanRepoConfigWiresPrecedenceAndWarnings(t *testing.T) {
	root := t.TempDir()
	config := []byte("version: 1\nprofile: quick\nbaseline: .bluntcode/baseline.sarif\ngate: { fail_on: high+, max_findings: 50 }\nunknown_key: true\n")
	if err := os.WriteFile(filepath.Join(root, ".bluntcode.yml"), config, 0o600); err != nil {
		t.Fatal(err)
	}
	var warnings bytes.Buffer
	cfg, err := applyScanRepoConfig(scanConfig{}, root, analyzers.ProfileDeep, &warnings)
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if cfg.profile != analyzers.ProfileQuick {
		t.Fatalf("profile = %q, want repo quick over workspace deep", cfg.profile)
	}
	if cfg.gate.MaxFindings != 50 || !cfg.gate.FailOn.Matches(analyzers.SeverityHigh) {
		t.Fatalf("gate = %+v", cfg.gate)
	}
	if want := filepath.Join(root, ".bluntcode", "baseline.sarif"); cfg.baseline != want {
		t.Fatalf("baseline = %q, want %q", cfg.baseline, want)
	}
	if !strings.Contains(warnings.String(), "unknown_key") {
		t.Fatalf("unknown-key warning missing: %q", warnings.String())
	}

	failOn, err := scans.ParseSeveritySpec("critical")
	if err != nil {
		t.Fatal(err)
	}
	explicit := scanConfig{profile: analyzers.ProfileStandard, profileSet: true, baseline: `typed.sarif`, baselineSet: true, gate: scans.GateConfig{FailOn: failOn}}
	cfg, err = applyScanRepoConfig(explicit, root, analyzers.ProfileDeep, &bytes.Buffer{})
	if err != nil {
		t.Fatalf("apply explicit: %v", err)
	}
	if cfg.profile != analyzers.ProfileStandard || cfg.baseline != `typed.sarif` || !cfg.gate.FailOn.Matches(analyzers.SeverityCritical) || cfg.gate.MaxFindings != 50 {
		t.Fatalf("explicit CLI inputs not preserved piecewise: %+v", cfg)
	}
}

// TestRunScanCommandRepoConfigErrorsExitTwo pins the CI contract through the
// real command path: committed invalid values and an unresolvable configured
// baseline are usage errors before a scan starts.
func TestRunScanCommandRepoConfigErrorsExitTwo(t *testing.T) {
	cases := []struct {
		name    string
		config  string
		message string
	}{
		{"invalid profile", "version: 1\nprofile: thorough\n", "profile must be"},
		{"invalid gate", "version: 1\ngate: { max_findings: 0 }\n", "positive integer"},
		{"missing configured baseline", "version: 1\nbaseline: .bluntcode/missing.sarif\n", "not found"},
	}
	for _, item := range cases {
		t.Run(item.name, func(t *testing.T) {
			isolateDataDir(t)
			ws := sampleWorkspace(t)
			if err := os.WriteFile(filepath.Join(ws, ".bluntcode.yml"), []byte(item.config), 0o600); err != nil {
				t.Fatal(err)
			}
			var out, errOut bytes.Buffer
			code := runScanCommand([]string{ws, "--quiet"}, &out, &errOut)
			if code != 2 {
				t.Fatalf("exit code = %d, want 2 (stderr: %s)", code, errOut.String())
			}
			if out.Len() != 0 {
				t.Fatalf("stdout = %q, want empty", out.String())
			}
			if !strings.Contains(errOut.String(), item.message) || !strings.Contains(errOut.String(), "usage: bluntcode scan") {
				t.Fatalf("stderr = %q, want %q plus usage", errOut.String(), item.message)
			}
		})
	}
}

func useTestScanCore(t *testing.T, app *appCore) {
	t.Helper()
	previous := openScanCore
	openScanCore = func() (*appCore, func(), error) { return app, func() {}, nil }
	t.Cleanup(func() { openScanCore = previous })
}

func writeScanRepoConfig(t *testing.T, root, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(root, ".bluntcode.yml"), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

// TestDirectDiffScanCommandResolvesRepoConfig runs the normal CLI entry point
// with a hermetic scan core. The baseline key deliberately names a missing
// file: reaching the diff scan proves schema v1 keeps baselines full-scan-only.
func TestDirectDiffScanCommandResolvesRepoConfig(t *testing.T) {
	cases := []struct {
		name        string
		head        string
		extraArgs   []string
		configGate  string
		wantCode    int
		wantWarning bool
	}{
		{"repo severity gate replaces diff default", "print('head')\n# BC_HIGH\n", nil, "fail_on: critical, max_findings: 50", 0, true},
		{"cli max finding piece stays independent", "print('head')\n# BC_HIGH\n# BC_HIGH\n", []string{"--max-findings", "1"}, "fail_on: critical, max_findings: 50", 1, true},
		{"explicit empty fail-on keeps legacy form and clears repo piece", "print('head')\n# BC_HIGH\n", []string{"--fail-on", ""}, "fail_on: high+, max_findings: 50", 0, true},
		{"explicit empty fail-on only piece clears repo gate without reviving diff default", "print('head')\n# BC_HIGH\n", []string{"--fail-on", ""}, "fail_on: critical", 0, true},
	}
	for _, item := range cases {
		t.Run(item.name, func(t *testing.T) {
			repo, baseSHA, headSHA := cliDiffRepo(t, "print('base')\n", item.head)
			writeScanRepoConfig(t, repo, "version: 1\nprofile: deep\nbaseline: .bluntcode/missing.sarif\ngate: { "+item.configGate+" }\nunknown_diff_key: true\n")
			app, _ := cliDiffCore(t, repo, &cliDiffAnalyzer{})
			useTestScanCore(t, app)
			args := []string{repo, "--diff", baseSHA, "--head", headSHA, "--quiet"}
			args = append(args, item.extraArgs...)
			var stdout, stderr bytes.Buffer
			code := runScanCommand(args, &stdout, &stderr)
			if code != item.wantCode {
				t.Fatalf("exit=%d, want %d; stdout=%q stderr=%q", code, item.wantCode, stdout.String(), stderr.String())
			}
			if !strings.Contains(stdout.String(), "(deep profile)") {
				t.Fatalf("repo profile missing from normal output: %q", stdout.String())
			}
			if strings.Contains(stderr.String(), "baseline") {
				t.Fatalf("diff scan unexpectedly resolved baseline: %q", stderr.String())
			}
			if got := strings.Contains(stderr.String(), "unknown_diff_key"); got != item.wantWarning {
				t.Fatalf("unknown-key warning presence=%v, want %v; stderr=%q", got, item.wantWarning, stderr.String())
			}
		})
	}
}

func TestDirectDiffScanCommandRepoSchemaErrorExitsTwo(t *testing.T) {
	root := t.TempDir()
	writeScanRepoConfig(t, root, "version: 1\nprofile: thorough\n")
	app, _ := cliDiffCore(t, root, &cliDiffAnalyzer{})
	useTestScanCore(t, app)
	var stdout, stderr bytes.Buffer
	code := runScanCommand([]string{root, "--diff", "main", "--quiet"}, &stdout, &stderr)
	if code != 2 {
		t.Fatalf("exit=%d, want 2; stderr=%q", code, stderr.String())
	}
	if stdout.Len() != 0 || !strings.Contains(stderr.String(), "profile must be") || !strings.Contains(stderr.String(), "usage: bluntcode scan") {
		t.Fatalf("schema error output stdout=%q stderr=%q", stdout.String(), stderr.String())
	}
}

func TestApplyScanRepoConfigMissingFileResolvesWorkspaceAndOverrides(t *testing.T) {
	root := t.TempDir()
	out, err := applyScanRepoConfig(scanConfig{profile: analyzers.ProfileStandard}, root, analyzers.ProfileDeep, &bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	if out.profile != analyzers.ProfileDeep {
		t.Fatalf("workspace profile = %q, want deep without a repo config", out.profile)
	}
	out, err = applyScanRepoConfig(scanConfig{profile: analyzers.ProfileStandard}, root, "", &bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	if out.profile != analyzers.ProfileStandard {
		t.Fatalf("empty workspace profile = %q, want legacy standard default", out.profile)
	}

	failOn, err := scans.ParseSeveritySpec("low")
	if err != nil {
		t.Fatal(err)
	}
	explicit := scanConfig{profile: analyzers.ProfileQuick, profileSet: true, gate: scans.GateConfig{FailOn: failOn, MaxFindings: 3}, baseline: `typed.sarif`, baselineSet: true}
	out, err = applyScanRepoConfig(explicit, root, analyzers.ProfileDeep, &bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	if out.profile != explicit.profile || out.gate != explicit.gate || out.baseline != explicit.baseline || out.baselineSet != explicit.baselineSet {
		t.Fatalf("explicit scan inputs not preserved without repo config: in=%+v out=%+v", explicit, out)
	}
}

func TestDirectDiffScanCommandUsesWorkspaceProfileWithoutRepoConfig(t *testing.T) {
	cases := []struct {
		name        string
		extraArgs   []string
		wantProfile string
	}{
		{"workspace default applies", nil, analyzers.ProfileDeep},
		{"cli profile wins", []string{"--profile", "quick"}, analyzers.ProfileQuick},
	}
	for _, item := range cases {
		t.Run(item.name, func(t *testing.T) {
			repo, baseSHA, headSHA := cliDiffRepo(t, "print('base')\n", "print('head')\n")
			app, work := cliDiffCore(t, repo, &cliDiffAnalyzer{})
			work.DefaultProfile = analyzers.ProfileDeep
			work.SettingsJSON = "{}"
			if _, err := app.db.UpdateWorkspace(context.Background(), work); err != nil {
				t.Fatal(err)
			}
			useTestScanCore(t, app)
			args := []string{repo, "--diff", baseSHA, "--head", headSHA, "--quiet"}
			args = append(args, item.extraArgs...)
			var stdout, stderr bytes.Buffer
			code := runScanCommand(args, &stdout, &stderr)
			if code != 0 {
				t.Fatalf("exit=%d, want 0; stdout=%q stderr=%q", code, stdout.String(), stderr.String())
			}
			if want := "(" + item.wantProfile + " profile)"; !strings.Contains(stdout.String(), want) {
				t.Fatalf("effective profile missing %s from output: %q", want, stdout.String())
			}
		})
	}
}

func TestApplyScanRepoConfigSanitizesUnknownKeyWarning(t *testing.T) {
	root := t.TempDir()
	writeScanRepoConfig(t, root, "version: 1\n\"evil\\x1b[2J\\x07\\x9b[2J\\x85key\": true\n")
	var warnings bytes.Buffer
	if _, err := applyScanRepoConfig(scanConfig{}, root, "", &warnings); err != nil {
		t.Fatal(err)
	}
	text := warnings.String()
	for _, banned := range []string{"\x1b", "\x07", "\u009b", "\u0085"} {
		if strings.Contains(text, banned) {
			t.Fatalf("control character %q reached unknown-key warning: %q", banned, text)
		}
	}
	if !strings.Contains(text, "evil [2J  [2J key") {
		t.Fatalf("sanitized unknown key missing from warning: %q", text)
	}
}
