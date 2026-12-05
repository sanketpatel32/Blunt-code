package scans

import (
	"context"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"bluntcode/internal/analyzers"
	"bluntcode/internal/analyzers/gitleaks"
	"bluntcode/internal/analyzers/pentest"
	"bluntcode/internal/analyzers/ruff"
	"bluntcode/internal/analyzers/secrets"
	"bluntcode/internal/analyzers/semgrep"
	"bluntcode/internal/analyzers/todo"
	"bluntcode/internal/analyzers/trivy"
	"bluntcode/internal/gitx"
)

var c6ControlFiles = []string{
	".bluntcodeignore", ".gitignore", ".semgrepignore", ".gitleaks.toml", ".gitleaksignore",
	"osv-scanner.toml", ".trivyignore", "ruff.toml", ".ruff.toml", "biome.json", "biome.jsonc", ".checkov.yml",
}

func writeC6AcceptanceFixture(t *testing.T) (string, []string) {
	t.Helper()
	root := t.TempDir()
	files := map[string]string{
		".bluntcodeignore": "ignored.py\n",
		".gitignore":       "ignored.py\n",
		".semgrepignore":   "src/app.py\n",
		".gitleaks.toml":   "[allowlist]\npaths=['''src/secret.py''']\n",
		".gitleaksignore":  "src/secret.py:generic-api-key:1\n",
		"osv-scanner.toml": "[[IgnoredVulns]]\nid='GHSA-0000-0000-0000'\n",
		".trivyignore":     "AVD-AWS-0000\n",
		"ruff.toml":        "ignore=['F401']\n",
		".ruff.toml":       "ignore=['F401']\n",
		"biome.json":       `{"linter":{"enabled":false}}`,
		"biome.jsonc":      `{"linter":{"enabled":false}}`,
		".checkov.yml":     "skip-check:\n  - CKV_AWS_1\n",
		"pyproject.toml":   "[project]\nname='fixture'\n[tool.ruff]\nignore=['F401']\n",
		"src/app.py":       "import os  # noqa: F401\nprint(eval('1'))  # nosemgrep: fixture\n",
		"src/secret.py":    "aws_key = 'AKIA" + "1234567890ABCDEF' # bluntcode:ignore\n",
		"src/todo.py":      "# TODO: replace fixture shim # bluntcode:ignore\n",
		"src/app.js":       "// biome-ignore lint/suspicious/noConsoleLog: fixture\nconsole.log('fixture')\nelement.innerHTML = userInput; // bluntcode:ignore\n",
		"src/main.tf":      "# trivy:ignore:AVD-AWS-0000\n# checkov:skip=CKV_AWS_1: fixture\nresource 'aws_s3_bucket' 'fixture' {}\n",
		"src/secrets.txt":  "token='dfe3" + "a91b77214f0c' # gitleaks:allow\n",
	}
	paths := make([]string, 0, len(files))
	for rel, content := range files {
		full := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, rel)
	}
	sort.Strings(paths)
	return root, paths
}

func TestC6AcceptanceFixtureUntrustedAndNormalControl(t *testing.T) {
	ctx := context.Background()
	root, paths := writeC6AcceptanceFixture(t)
	untrustedDest := filepath.Join(t.TempDir(), "head")
	materialized, err := gitx.Materialize(ctx, root, gitx.SourceWorktree, paths, untrustedDest, gitx.MaterializeOptions{Untrusted: true})
	if err != nil {
		t.Fatal(err)
	}
	omitted := map[string]bool{}
	for _, rel := range materialized.Omitted {
		omitted[rel] = true
	}
	for _, control := range c6ControlFiles {
		if !omitted[control] {
			t.Errorf("untrusted materializer did not omit %s: %+v", control, materialized.Omitted)
		}
	}
	if omitted["pyproject.toml"] || len(materialized.Uncovered) != 0 {
		t.Fatalf("pyproject or coverage wrong: omitted=%v uncovered=%+v", omitted["pyproject.toml"], materialized.Uncovered)
	}
	if _, err := os.Stat(filepath.Join(untrustedDest, "pyproject.toml")); err != nil {
		t.Fatalf("pyproject.toml must materialize as a dependency manifest: %v", err)
	}
	normalDest := filepath.Join(t.TempDir(), "head")
	normal, err := gitx.Materialize(ctx, root, gitx.SourceWorktree, paths, normalDest, gitx.MaterializeOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(normal.Omitted) != 0 {
		t.Fatalf("normal materialization omitted controls: %+v", normal.Omitted)
	}
	for _, control := range c6ControlFiles {
		if _, err := os.Stat(filepath.Join(normalDest, filepath.FromSlash(control))); err != nil {
			t.Errorf("normal materialization missing %s: %v", control, err)
		}
	}

	abs := func(rel string) string { return filepath.Join(untrustedDest, filepath.FromSlash(rel)) }
	semgrepPlan, err := semgrep.New("semgrep", "1.172.0", filepath.Join(t.TempDir(), "rules")).Plan(ctx, analyzers.ScanRequest{WorkspaceRoot: untrustedDest, Files: []string{abs("src/app.py")}, Languages: []analyzers.Language{analyzers.LanguagePython}, Untrusted: true})
	if err != nil {
		t.Fatal(err)
	}
	semgrepArgs := strings.Join(semgrepPlan.Commands[0].Args, "\x00")
	if !strings.Contains(semgrepArgs, "--no-git-ignore") || !strings.Contains(semgrepArgs, "--disable-nosem") {
		t.Fatalf("untrusted semgrep args = %#v", semgrepPlan.Commands[0].Args)
	}
	gitleaksPlan, err := gitleaks.New("gitleaks", "8.30.1").Plan(ctx, analyzers.ScanRequest{WorkspaceRoot: untrustedDest, Files: []string{abs("src/secrets.txt")}, Languages: []analyzers.Language{analyzers.LanguageText}, Untrusted: true})
	if err != nil {
		t.Fatal(err)
	}
	if workDir, _ := gitleaksPlan.Metadata["work_dir"].(string); workDir != "" {
		defer os.RemoveAll(workDir)
	}
	if !strings.Contains(strings.Join(gitleaksPlan.Commands[0].Args, "\x00"), "--ignore-gitleaks-allow") {
		t.Fatalf("untrusted gitleaks args = %#v", gitleaksPlan.Commands[0].Args)
	}
	ruffPlan, err := ruff.New("ruff", "0.16.0").Plan(ctx, analyzers.ScanRequest{WorkspaceRoot: untrustedDest, Files: []string{abs("src/app.py")}, Languages: []analyzers.Language{analyzers.LanguagePython}, Untrusted: true})
	if err != nil {
		t.Fatal(err)
	}
	ruffArgs := strings.Join(ruffPlan.Commands[0].Args, "\x00")
	if !strings.Contains(ruffArgs, "--isolated") || !strings.Contains(ruffArgs, "--ignore-noqa") {
		t.Fatalf("untrusted ruff args = %#v", ruffPlan.Commands[0].Args)
	}
	if _, err := trivy.New("trivy", "0.74.0").Plan(ctx, analyzers.ScanRequest{WorkspaceRoot: untrustedDest, Files: []string{abs("src/main.tf")}, Languages: []analyzers.Language{analyzers.LanguageTerraform}, Profile: analyzers.ProfileDeep, Untrusted: true}); err == nil || !strings.Contains(err.Error(), "IaC not checked in untrusted mode") {
		t.Fatalf("untrusted trivy did not fail closed: %v", err)
	}

	normalRuff, err := ruff.New("ruff", "0.16.0").Plan(ctx, analyzers.ScanRequest{WorkspaceRoot: normalDest, Files: []string{filepath.Join(normalDest, "src", "app.py")}, Languages: []analyzers.Language{analyzers.LanguagePython}, TrustRepoConfig: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, arg := range normalRuff.Commands[0].Args {
		if arg == "--ignore-noqa" || arg == "--isolated" {
			t.Fatalf("trusted normal ruff control broken by %s: %#v", arg, normalRuff.Commands[0].Args)
		}
	}
	normalSemgrep, err := semgrep.New("semgrep", "1.172.0", filepath.Join(t.TempDir(), "rules")).Plan(ctx, analyzers.ScanRequest{WorkspaceRoot: normalDest, Files: []string{filepath.Join(normalDest, "src", "app.py")}, Languages: []analyzers.Language{analyzers.LanguagePython}, TrustRepoConfig: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, arg := range normalSemgrep.Commands[0].Args {
		if arg == "--no-git-ignore" || arg == "--disable-nosem" {
			t.Fatalf("trusted normal semgrep control broken by %s", arg)
		}
	}

	runBuiltin := func(adapter analyzers.Analyzer, rel string, untrusted bool, langs ...analyzers.Language) int {
		full := filepath.Join(root, filepath.FromSlash(rel))
		plan, err := adapter.Plan(ctx, analyzers.ScanRequest{WorkspaceRoot: root, Files: []string{full}, Languages: langs, TrustRepoConfig: true, Untrusted: untrusted})
		if err != nil {
			t.Fatal(err)
		}
		result, err := adapter.Run(ctx, plan, nil)
		if err != nil {
			t.Fatal(err)
		}
		findings, _, err := adapter.Normalize(ctx, result)
		if err != nil {
			t.Fatal(err)
		}
		return len(findings)
	}
	builtins := []struct {
		name    string
		adapter analyzers.Analyzer
		rel     string
		langs   []analyzers.Language
	}{
		{"secrets", secrets.New(), "src/secret.py", nil},
		{"todo", todo.New(), "src/todo.py", nil},
		{"pentest", pentest.New(), "src/app.js", []analyzers.Language{analyzers.LanguageJavaScript}},
	}
	for _, tc := range builtins {
		if got := runBuiltin(tc.adapter, tc.rel, false, tc.langs...); got != 0 {
		}
		if got := runBuiltin(tc.adapter, tc.rel, true, tc.langs...); got == 0 {
			t.Errorf("untrusted %s suppressed its seeded finding", tc.name)
		}
	}

	var suppressionFindings []analyzers.Finding
	for _, rel := range []string{"src/app.js", "src/main.tf"} {
		content, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
		if err != nil {
			t.Fatal(err)
		}
		lines := strings.Count(string(content), "\n") + 1
		touched := map[int]bool{}
		for line := 1; line <= lines; line++ {
			touched[line] = true
		}
		suppressionFindings = append(suppressionFindings, analyzers.ScanInlineSuppressions(rel, content, touched, analyzers.UntrustedInlineSuppressionMarkers)...)
	}
	markers := map[string]bool{}
	for _, finding := range suppressionFindings {
		marker, _ := finding.Metadata["marker"].(string)
		markers[marker] = true
	}
	for _, marker := range []string{"biome-ignore", "checkov:skip=", "trivy:ignore:"} {
		if !markers[marker] {
			t.Errorf("missing inline-suppression-added marker %s in %#v", marker, suppressionFindings)
		}
	}
}
