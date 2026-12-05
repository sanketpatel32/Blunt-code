package main

// Focused coverage for applying .bluntcode.yml to `bluntcode scan` without
// duplicating the repoconfig parser's precedence matrix.

import (
	"bytes"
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
	explicit := scanConfig{profile: analyzers.ProfileStandard, profileSet: true, baseline: `typed.sarif`, baselineSet: true, gate: scans.GateConfig{FailOn: failOn}, failOnSet: true}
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
