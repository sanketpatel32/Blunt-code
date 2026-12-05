package scans

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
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
		".bluntcodeignore":    "ignored.py\n",
		".gitignore":          "ignored.py\n",
		".semgrepignore":      "src/app.py\nsrc/ignored_eval.py\n",
		".gitleaks.toml":      "[allowlist]\npaths=['''src/secret.py''']\n",
		".gitleaksignore":     "src/secret.py:generic-api-key:1\n",
		"osv-scanner.toml":    "[[IgnoredVulns]]\nid='GHSA-0000-0000-0000'\n",
		".trivyignore":        "AVD-AWS-0000\n",
		"ruff.toml":           "ignore=['F401']\n",
		".ruff.toml":          "ignore=['F401']\n",
		"biome.json":          `{"linter":{"enabled":false}}`,
		"biome.jsonc":         `{"linter":{"enabled":false}}`,
		".checkov.yml":        "skip-check:\n  - CKV_AWS_1\n",
		"pyproject.toml":      "[project]\nname='fixture'\n[tool.ruff]\nignore=['F401']\n",
		"src/app.py":          "import os  # noqa: F401\nimport sys\n\nprint(eval('1'))  # nosemgrep\n",
		"src/nosem.py":        "print(eval('2'))  # nosemgrep\n",
		"src/ignored_eval.py": "print(eval('3'))\n",
		"src/kept_eval.py":    "print(eval('4'))\n",
		"src/secret.py":       "aws_key = 'AKIAIMNOJQBFDVXYZ" + "KEA' # bluntcode:ignore\n",
		"src/todo.py":         "# TODO: replace fixture shim # bluntcode:ignore\n",
		"src/app.js":          "// biome-ignore lint/suspicious/noConsoleLog: fixture\nconsole.log('fixture')\nelement.innerHTML = userInput; // bluntcode:ignore\n",
		"src/main.tf":         "# trivy:ignore:AVD-AWS-0000\n# checkov:skip=CKV_AWS_1: fixture\nresource 'aws_s3_bucket' 'fixture' {}\n",
		"src/secrets.txt":     "token='dfe3" + "a91b77214f0c' # gitleaks:allow\n",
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

	mockExecutable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("BLUNTCODE_C6_MOCK_TOOL", "1")
	rulesDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(rulesDir, semgrep.RulesFileName), []byte(semgrep.RulesYAML()), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(rulesDir, "RULES_VERSION"), []byte(semgrep.RulesVersion+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runProduction := func(adapter analyzers.Analyzer, scanRoot string, rels []string, langs []analyzers.Language, trusted, untrusted bool) []analyzers.Finding {
		t.Helper()
		files := make([]string, 0, len(rels))
		for _, rel := range rels {
			files = append(files, filepath.Join(scanRoot, filepath.FromSlash(rel)))
		}
		plan, err := adapter.Plan(ctx, analyzers.ScanRequest{WorkspaceRoot: scanRoot, Files: files, Languages: langs, Profile: analyzers.ProfileStandard, ScanID: "c6-acceptance", TrustRepoConfig: trusted, Untrusted: untrusted})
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
		return findings
	}

	ruffAdapter := ruff.New(mockExecutable, "0.16.0")
	untrustedRuff := c6RuleCounts(runProduction(ruffAdapter, untrustedDest, []string{"src/app.py"}, []analyzers.Language{analyzers.LanguagePython}, false, true))
	if untrustedRuff["F401"] != 2 {
		t.Fatalf("untrusted mocked ruff findings = %#v, want two F401 findings", untrustedRuff)
	}
	trustOffRuff := runProduction(ruffAdapter, normalDest, []string{"src/app.py"}, []analyzers.Language{analyzers.LanguagePython}, false, false)
	if counts := c6RuleCounts(trustOffRuff); counts["F401"] != 1 || len(trustOffRuff) != 1 || trustOffRuff[0].StartLine != 2 {
		t.Fatalf("normal trust-off mocked ruff findings = %#v, want only the non-noqa F401", trustOffRuff)
	}
	if trustedRuff := c6RuleCounts(runProduction(ruffAdapter, normalDest, []string{"src/app.py"}, []analyzers.Language{analyzers.LanguagePython}, true, false)); trustedRuff["F401"] != 0 {
		t.Fatalf("trusted mocked ruff did not honor config suppression: %#v", trustedRuff)
	}

	semgrepAdapter := semgrep.New(mockExecutable, "1.172.0", rulesDir)
	pythonFiles := []string{"src/app.py", "src/nosem.py", "src/ignored_eval.py", "src/kept_eval.py"}
	untrustedSemgrep := c6RuleCounts(runProduction(semgrepAdapter, untrustedDest, pythonFiles, []analyzers.Language{analyzers.LanguagePython}, false, true))
	if untrustedSemgrep["blunt-code.python.eval"] != 4 {
		t.Fatalf("untrusted mocked semgrep findings = %#v, want four eval findings", untrustedSemgrep)
	}
	for name, trusted := range map[string]bool{"normal trust-off": false, "trusted": true} {
		findings := runProduction(semgrepAdapter, normalDest, pythonFiles, []analyzers.Language{analyzers.LanguagePython}, trusted, false)
		byPath := map[string]int{}
		for _, finding := range findings {
			byPath[finding.RelativePath]++
		}
		if byPath["src/kept_eval.py"] != 1 || byPath["src/app.py"] != 0 || byPath["src/nosem.py"] != 0 || byPath["src/ignored_eval.py"] != 0 {
			t.Fatalf("%s mocked semgrep paths = %#v, want only src/kept_eval.py", name, findings)
		}
	}

	gitleaksAdapter := gitleaks.New(mockExecutable, "8.30.1")
	gitleaksInputs := []string{"src/secrets.txt"}
	untrustedGitleaks := c6RuleCounts(runProduction(gitleaksAdapter, untrustedDest, gitleaksInputs, []analyzers.Language{analyzers.LanguageText}, false, true))
	if untrustedGitleaks["aws-access-token"] != 1 || untrustedGitleaks["generic-api-key"] != 1 {
		t.Fatalf("untrusted mocked gitleaks findings = %#v, want AWS and generic findings", untrustedGitleaks)
	}
	trustOffGitleaks := c6RuleCounts(runProduction(gitleaksAdapter, normalDest, gitleaksInputs, []analyzers.Language{analyzers.LanguageText}, false, false))
	if trustOffGitleaks["aws-access-token"] != 1 || trustOffGitleaks["generic-api-key"] != 0 {
		t.Fatalf("normal trust-off mocked gitleaks findings = %#v, want pinned config behavior with inline allow preserved", trustOffGitleaks)
	}
	if trustedGitleaks := runProduction(gitleaksAdapter, normalDest, gitleaksInputs, []analyzers.Language{analyzers.LanguageText}, true, false); len(trustedGitleaks) != 0 {
		t.Fatalf("trusted mocked gitleaks did not honor config and inline suppressions: %#v", trustedGitleaks)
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
			t.Errorf("normal trust-off %s did not honor bluntcode:ignore: %d findings", tc.name, got)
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
		if finding.AnalyzerID != analyzers.UntrustedPolicyAnalyzerID || finding.RuleID != analyzers.InlineSuppressionAddedRuleID || finding.Severity != analyzers.SeverityMedium {
			t.Errorf("inline suppression finding has wrong policy identity or severity: %#v", finding)
		}
	}
	for _, marker := range []string{"biome-ignore", "checkov:skip=", "trivy:ignore:"} {
		if !markers[marker] {
			t.Errorf("missing inline-suppression-added marker %s in %#v", marker, suppressionFindings)
		}
	}
}

func init() {
	if os.Getenv("BLUNTCODE_C6_MOCK_TOOL") == "" {
		return
	}
	os.Exit(runC6MockTool(os.Args[1:]))
}

func runC6MockTool(args []string) int {
	if len(args) == 0 {
		return 2
	}
	switch args[0] {
	case "check":
		return c6MockRuff(args)
	case "scan":
		return c6MockSemgrep(args)
	case "detect":
		return c6MockGitleaks(args)
	default:
		return 2
	}
}

func c6HasArg(args []string, want string) bool {
	for _, arg := range args {
		if arg == want {
			return true
		}
	}
	return false
}

func c6ArgValue(args []string, want string) string {
	for i := 0; i+1 < len(args); i++ {
		if args[i] == want {
			return args[i+1]
		}
	}
	return ""
}

func c6TrailingFiles(args []string) []string {
	start := len(args)
	for start > 0 && filepath.IsAbs(args[start-1]) {
		start--
	}
	return args[start:]
}

func c6WriteJSON(value any) {
	_ = json.NewEncoder(os.Stdout).Encode(value)
}

func c6MockRuff(args []string) int {
	isolated := c6HasArg(args, "--isolated")
	ignoreNoqa := c6HasArg(args, "--ignore-noqa")
	cwd, _ := os.Getwd()
	configIgnores := false
	if !isolated {
		for _, name := range []string{"ruff.toml", ".ruff.toml", "pyproject.toml"} {
			data, err := os.ReadFile(filepath.Join(cwd, name))
			if err == nil && strings.Contains(string(data), "ignore") && strings.Contains(string(data), "F401") {
				configIgnores = true
			}
		}
	}
	diagnostics := make([]map[string]any, 0)
	for _, file := range c6TrailingFiles(args) {
		data, err := os.ReadFile(file)
		if err != nil {
			continue
		}
		for index, line := range strings.Split(string(data), "\n") {
			name := ""
			if strings.Contains(line, "import os") {
				name = "os"
			} else if strings.Contains(line, "import sys") {
				name = "sys"
			}
			if name == "" || configIgnores || (!ignoreNoqa && strings.Contains(line, "# noqa")) {
				continue
			}
			row := index + 1
			diagnostics = append(diagnostics, map[string]any{
				"code": "F401", "message": "`" + name + "` imported but unused", "filename": file,
				"location": map[string]int{"row": row, "column": 1}, "end_location": map[string]int{"row": row, "column": len(line) + 1}, "fix": nil,
			})
		}
	}
	c6WriteJSON(diagnostics)
	if len(diagnostics) > 0 {
		return 1
	}
	return 0
}

func c6MockSemgrep(args []string) int {
	disableNosem := c6HasArg(args, "--disable-nosem")
	cwd, _ := os.Getwd()
	ignoreData, _ := os.ReadFile(filepath.Join(cwd, ".semgrepignore"))
	ignored := map[string]bool{}
	for _, line := range strings.Split(string(ignoreData), "\n") {
		ignored[strings.TrimSpace(line)] = true
	}
	if c6HasArg(args, "--x-ls-long") {
		trailing := c6TrailingFiles(args)
		if len(trailing) == 0 {
			return 2
		}
		root := trailing[len(trailing)-1]
		_ = filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
			if err != nil || entry.IsDir() {
				return nil
			}
			rel, relErr := filepath.Rel(root, path)
			if relErr != nil {
				return nil
			}
			if ignored[filepath.ToSlash(rel)] {
				_, _ = fmt.Fprintf(os.Stdout, "ignored %s [semgrepignored]\n", path)
			} else {
				_, _ = fmt.Fprintf(os.Stdout, "selected %s\n", path)
			}
			return nil
		})
		return 0
	}
	results := make([]map[string]any, 0)
	for _, file := range c6TrailingFiles(args) {
		rel, err := filepath.Rel(cwd, file)
		if err != nil {
			rel = file
		}
		rel = filepath.ToSlash(rel)
		data, err := os.ReadFile(file)
		if err != nil {
			continue
		}
		for index, line := range strings.Split(string(data), "\n") {
			column := strings.Index(line, "eval(")
			if column < 0 || (!disableNosem && strings.Contains(line, "nosemgrep")) {
				continue
			}
			row := index + 1
			results = append(results, map[string]any{
				"check_id": "blunt-code.python.eval", "path": file,
				"start": map[string]int{"line": row, "col": column + 1}, "end": map[string]int{"line": row, "col": column + 6},
				"extra": map[string]any{"message": "Avoid eval() on data that may be controlled outside this code path.", "severity": "ERROR", "metadata": map[string]any{"category": "security"}, "lines": line, "fix": ""},
			})
		}
	}
	c6WriteJSON(map[string]any{"results": results, "errors": []any{}})
	if len(results) > 0 {
		return 1
	}
	return 0
}

func c6GitleaksConfigIgnores(source, rel string, pinned bool) bool {
	if pinned {
		return false
	}
	data, err := os.ReadFile(filepath.Join(source, ".gitleaks.toml"))
	return err == nil && strings.Contains(string(data), rel)
}

func c6GitleaksIgnoreFileMatches(source, rel, rule string, lineNumber int) bool {
	data, err := os.ReadFile(filepath.Join(source, ".gitleaksignore"))
	if err != nil {
		return false
	}
	for _, line := range strings.Split(string(data), "\n") {
		parts := strings.Split(strings.TrimSpace(line), ":")
		if len(parts) != 3 || parts[0] != rel || parts[1] != rule {
			continue
		}
		if n, err := strconv.Atoi(parts[2]); err == nil && n == lineNumber {
			return true
		}
	}
	return false
}

func c6MockGitleaks(args []string) int {
	source := c6ArgValue(args, "--source")
	reportPath := c6ArgValue(args, "--report-path")
	if source == "" || reportPath == "" {
		return 2
	}
	ignoreInline := c6HasArg(args, "--ignore-gitleaks-allow")
	pinnedConfig := c6ArgValue(args, "--config") != ""
	findings := make([]map[string]any, 0)
	for _, rel := range []string{"src/secret.py", "src/secrets.txt"} {
		full := filepath.Join(source, filepath.FromSlash(rel))
		data, err := os.ReadFile(full)
		if err != nil {
			continue
		}
		for index, line := range strings.Split(string(data), "\n") {
			lineNumber := index + 1
			candidates := []struct {
				token       string
				rule        string
				description string
			}{
				{"AKIAIMNOJQBFDVXYZ" + "KEA", "aws-access-token", "AWS Access Key"},
				{"dfe3" + "a91b77214f0c", "generic-api-key", "Generic API Key"},
			}
			for _, candidate := range candidates {
				if !strings.Contains(line, candidate.token) || (!ignoreInline && strings.Contains(line, "gitleaks:allow")) || c6GitleaksConfigIgnores(source, rel, pinnedConfig) || c6GitleaksIgnoreFileMatches(source, rel, candidate.rule, lineNumber) {
					continue
				}
				column := strings.Index(line, candidate.token) + 1
				findings = append(findings, map[string]any{
					"RuleID": candidate.rule, "Description": candidate.description, "StartLine": lineNumber, "EndLine": lineNumber,
					"StartColumn": column, "EndColumn": column + len(candidate.token) - 1, "Match": line, "Secret": candidate.token,
					"File": full, "Entropy": 3.5, "Fingerprint": full + ":" + candidate.rule + ":" + strconv.Itoa(lineNumber),
				})
			}
		}
	}
	data, err := json.Marshal(findings)
	if err != nil || os.WriteFile(reportPath, data, 0o600) != nil {
		return 2
	}
	return 0
}

func c6RuleCounts(findings []analyzers.Finding) map[string]int {
	counts := map[string]int{}
	for _, finding := range findings {
		counts[finding.RuleID]++
	}
	return counts
}

func TestC6PinnedExternalAdapters(t *testing.T) {
	ruffExe := os.Getenv("BLUNTCODE_C6_RUFF_EXE")
	semgrepExe := os.Getenv("BLUNTCODE_C6_SEMGREP_EXE")
	gitleaksExe := os.Getenv("BLUNTCODE_C6_GITLEAKS_EXE")
	if ruffExe == "" && semgrepExe == "" && gitleaksExe == "" {
		t.Skip("set BLUNTCODE_C6_RUFF_EXE, BLUNTCODE_C6_SEMGREP_EXE, or BLUNTCODE_C6_GITLEAKS_EXE to run pinned-tool proof")
	}
	ctx := context.Background()
	root, paths := writeC6AcceptanceFixture(t)
	untrustedDest := filepath.Join(t.TempDir(), "head")
	if _, err := gitx.Materialize(ctx, root, gitx.SourceWorktree, paths, untrustedDest, gitx.MaterializeOptions{Untrusted: true}); err != nil {
		t.Fatal(err)
	}
	normalDest := filepath.Join(t.TempDir(), "head")
	if _, err := gitx.Materialize(ctx, root, gitx.SourceWorktree, paths, normalDest, gitx.MaterializeOptions{}); err != nil {
		t.Fatal(err)
	}
	rulesDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(rulesDir, semgrep.RulesFileName), []byte(semgrep.RulesYAML()), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(rulesDir, "RULES_VERSION"), []byte(semgrep.RulesVersion+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runPinned := func(adapter analyzers.Analyzer, scanRoot string, rels []string, langs []analyzers.Language, trusted, untrusted bool) []analyzers.Finding {
		t.Helper()
		files := make([]string, 0, len(rels))
		for _, rel := range rels {
			files = append(files, filepath.Join(scanRoot, filepath.FromSlash(rel)))
		}
		plan, err := adapter.Plan(ctx, analyzers.ScanRequest{WorkspaceRoot: scanRoot, Files: files, Languages: langs, Profile: analyzers.ProfileStandard, ScanID: "c6-pinned", TrustRepoConfig: trusted, Untrusted: untrusted})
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
		return findings
	}
	pythonFiles := []string{"src/app.py", "src/nosem.py", "src/ignored_eval.py", "src/kept_eval.py"}
	if ruffExe != "" {
		adapter := ruff.New(ruffExe, "0.16.0")
		untrusted := c6RuleCounts(runPinned(adapter, untrustedDest, []string{"src/app.py"}, []analyzers.Language{analyzers.LanguagePython}, false, true))
		if untrusted["F401"] != 2 {
			t.Fatalf("pinned untrusted ruff findings = %#v, want two F401 findings", untrusted)
		}
		trustOff := runPinned(adapter, normalDest, []string{"src/app.py"}, []analyzers.Language{analyzers.LanguagePython}, false, false)
		if counts := c6RuleCounts(trustOff); counts["F401"] != 1 || len(trustOff) != 1 || trustOff[0].StartLine != 2 {
			t.Fatalf("pinned normal trust-off ruff findings = %#v, want only the non-noqa F401", trustOff)
		}
		if trusted := c6RuleCounts(runPinned(adapter, normalDest, []string{"src/app.py"}, []analyzers.Language{analyzers.LanguagePython}, true, false)); trusted["F401"] != 0 || trusted["RUF100"] != 1 {
			t.Fatalf("pinned trusted ruff did not honor config suppression as pinned: %#v", trusted)
		}
	}
	if semgrepExe != "" {
		adapter := semgrep.New(semgrepExe, "1.172.0", rulesDir)
		untrusted := c6RuleCounts(runPinned(adapter, untrustedDest, pythonFiles, []analyzers.Language{analyzers.LanguagePython}, false, true))
		if untrusted["blunt-code.python.eval"] != 4 {
			t.Fatalf("pinned untrusted semgrep findings = %#v, want four eval findings", untrusted)
		}
		normalRoots := []struct {
			name string
			root string
		}{{"non-git", normalDest}}
		gitExe, err := exec.LookPath("git")
		if err != nil {
			t.Fatalf("pinned Semgrep Git-fixture proof requires git on PATH: %v", err)
		}
		gitDest := filepath.Join(t.TempDir(), "head")
		if _, err := gitx.Materialize(ctx, root, gitx.SourceWorktree, paths, gitDest, gitx.MaterializeOptions{}); err != nil {
			t.Fatal(err)
		}
		init := exec.Command(gitExe, "init", "-q")
		init.Dir = gitDest
		if output, err := init.CombinedOutput(); err != nil {
			t.Fatalf("git init for pinned Semgrep fixture failed: %v: %s", err, output)
		}
		normalRoots = append(normalRoots, struct {
			name string
			root string
		}{"git", gitDest})
		for _, fixture := range normalRoots {
			for mode, trusted := range map[string]bool{"normal trust-off": false, "trusted": true} {
				findings := runPinned(adapter, fixture.root, pythonFiles, []analyzers.Language{analyzers.LanguagePython}, trusted, false)
				byPath := map[string]int{}
				for _, finding := range findings {
					byPath[finding.RelativePath]++
				}
				label := fixture.name + " " + mode
				if byPath["src/kept_eval.py"] != 1 || byPath["src/app.py"] != 0 || byPath["src/nosem.py"] != 0 || byPath["src/ignored_eval.py"] != 0 {
					t.Fatalf("pinned %s semgrep paths = %#v, want only src/kept_eval.py", label, findings)
				}
			}
		}
	}

	if gitleaksExe != "" {
		adapter := gitleaks.New(gitleaksExe, "8.30.1")
		untrusted := c6RuleCounts(runPinned(adapter, untrustedDest, []string{"src/secrets.txt"}, []analyzers.Language{analyzers.LanguageText}, false, true))
		if untrusted["aws-access-token"] != 1 || untrusted["generic-api-key"] != 1 {
			t.Fatalf("pinned untrusted gitleaks findings = %#v, want AWS and generic findings", untrusted)
		}
		trustOff := c6RuleCounts(runPinned(adapter, normalDest, []string{"src/secrets.txt"}, []analyzers.Language{analyzers.LanguageText}, false, false))
		if trustOff["aws-access-token"] != 1 || trustOff["generic-api-key"] != 0 {
			t.Fatalf("pinned normal trust-off gitleaks findings = %#v, want pinned config behavior with inline allow preserved", trustOff)
		}
		if trusted := runPinned(adapter, normalDest, []string{"src/secrets.txt"}, []analyzers.Language{analyzers.LanguageText}, true, false); len(trusted) != 0 {
			t.Fatalf("pinned trusted gitleaks did not honor config and inline suppressions: %#v", trusted)
		}
	}
}
