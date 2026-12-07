package main

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"bluntcode/internal/analyzers"
	"bluntcode/internal/config"
	"bluntcode/internal/core"
	"bluntcode/internal/database"
	"bluntcode/internal/events"
	"bluntcode/internal/scans"
)

type cliDiffAnalyzer struct{ fail bool }

func (a *cliDiffAnalyzer) ID() string          { return "cli-diff" }
func (a *cliDiffAnalyzer) DisplayName() string { return "CLI Diff" }
func (a *cliDiffAnalyzer) SupportedLanguages() []analyzers.Language {
	return []analyzers.Language{analyzers.LanguagePython}
}
func (a *cliDiffAnalyzer) Check(context.Context, analyzers.ToolEnvironment) analyzers.ToolStatus {
	return analyzers.ToolStatus{Ready: true, Version: "test"}
}
func (a *cliDiffAnalyzer) EnsureInstalled(context.Context, analyzers.ToolEnvironment) error {
	return nil
}
func (a *cliDiffAnalyzer) Plan(_ context.Context, req analyzers.ScanRequest) (analyzers.AnalyzerPlan, error) {
	return analyzers.AnalyzerPlan{AnalyzerID: a.ID(), Version: "test", Metadata: map[string]any{"root": req.WorkspaceRoot, "files": append([]string(nil), req.Files...)}}, nil
}
func (a *cliDiffAnalyzer) Run(_ context.Context, plan analyzers.AnalyzerPlan, _ analyzers.EventEmitter) (analyzers.AnalyzerResult, error) {
	if a.fail {
		return analyzers.AnalyzerResult{Plan: plan}, fmt.Errorf("scripted failure")
	}
	root, _ := plan.Metadata["root"].(string)
	files, _ := plan.Metadata["files"].([]string)
	findings := make([]analyzers.Finding, 0)
	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			continue
		}
		rel, err := filepath.Rel(root, file)
		if err != nil {
			continue
		}
		for i, line := range strings.Split(string(data), "\n") {
			if strings.Contains(line, "BC_HIGH") {
				findings = append(findings, analyzers.Finding{AnalyzerID: a.ID(), RuleID: "cli-diff-high", Severity: analyzers.SeverityHigh, Category: analyzers.CategorySecurity, Title: "high", Message: "high", RelativePath: filepath.ToSlash(rel), StartLine: i + 1, EndLine: i + 1})
			}
		}
	}
	plan.Metadata["findings"] = findings
	return analyzers.AnalyzerResult{Plan: plan}, nil
}
func (a *cliDiffAnalyzer) Normalize(_ context.Context, result analyzers.AnalyzerResult) ([]analyzers.Finding, []analyzers.Metric, error) {
	findings, _ := result.Plan.Metadata["findings"].([]analyzers.Finding)
	return findings, nil, nil
}

func cliDiffGit(t *testing.T, repo string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = repo
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return strings.TrimSpace(string(out))
}

func cliDiffRepo(t *testing.T, base, head string) (repo, baseSHA, headSHA string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is required")
	}
	repo = t.TempDir()
	cliDiffGit(t, repo, "init")
	cliDiffGit(t, repo, "config", "user.email", "diff@example.test")
	cliDiffGit(t, repo, "config", "user.name", "Diff Test")
	if err := os.WriteFile(filepath.Join(repo, "main.py"), []byte(base), 0o600); err != nil {
		t.Fatal(err)
	}
	cliDiffGit(t, repo, "add", "main.py")
	cliDiffGit(t, repo, "commit", "-m", "base")
	baseSHA = cliDiffGit(t, repo, "rev-parse", "HEAD")
	if err := os.WriteFile(filepath.Join(repo, "main.py"), []byte(head), 0o600); err != nil {
		t.Fatal(err)
	}
	cliDiffGit(t, repo, "add", "main.py")
	cliDiffGit(t, repo, "commit", "-m", "head")
	headSHA = cliDiffGit(t, repo, "rev-parse", "HEAD")
	return repo, baseSHA, headSHA
}

func cliDiffCore(t *testing.T, root string, adapter analyzers.Analyzer) (*appCore, core.Workspace) {
	t.Helper()
	app := cliDiffApp(t, t.TempDir(), adapter)
	work, err := app.db.CreateWorkspace(context.Background(), core.Workspace{Name: "diff", RootPath: root})
	if err != nil {
		t.Fatal(err)
	}
	return app, work
}

func cliDiffApp(t *testing.T, dataDir string, adapter analyzers.Analyzer) *appCore {
	t.Helper()
	paths, err := config.NewPaths(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	db, err := database.Open(context.Background(), paths.DBPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	registry := analyzers.NewRegistry()
	if err := registry.Register(adapter); err != nil {
		t.Fatal(err)
	}
	bus := events.New()
	service := scans.New(db, registry, bus, filepath.Join(paths.DataDir, "reports"), paths.ToolsDir, nil)
	return &appCore{paths: paths, db: db, bus: bus, registry: registry, scans: service}
}

func runCLIDiff(t *testing.T, adapter analyzers.Analyzer, headContent string) (int, string, string) {
	t.Helper()
	repo, baseSHA, headSHA := cliDiffRepo(t, "print('base')\n", headContent)
	app, work := cliDiffCore(t, repo, adapter)
	cfg := scanConfig{path: repo, profile: "standard", timeout: time.Minute, quiet: true, githubCap: 10, diff: baseSHA, head: headSHA}
	var stdout, stderr bytes.Buffer
	result := runSingleScan(app, cfg, work, scans.Baseline{}, &stdout, &stderr, nil)
	return result.code, stdout.String(), stderr.String()
}

func TestDirectDiffScanRejectsWorkspaceBelowRepositoryRoot(t *testing.T) {
	repo, baseSHA, headSHA := cliDiffRepo(t, "print('base')\n", "print('head')\n")
	nested := filepath.Join(repo, "nested")
	if err := os.Mkdir(nested, 0o700); err != nil {
		t.Fatal(err)
	}
	app, work := cliDiffCore(t, nested, &cliDiffAnalyzer{})
	cfg := scanConfig{path: nested, profile: "standard", timeout: time.Minute, quiet: true, githubCap: 10, diff: baseSHA, head: headSHA}
	var stdout, stderr bytes.Buffer
	result := runSingleScan(app, cfg, work, scans.Baseline{}, &stdout, &stderr, nil)
	if result.code != 3 {
		t.Fatalf("exit=%d stdout=%q stderr=%q, want operational rejection", result.code, stdout.String(), stderr.String())
	}
	if !strings.Contains(stderr.String(), "diff scans require the workspace root to be the repository root") {
		t.Fatalf("repository-root rejection missing from stderr: %q", stderr.String())
	}
	var scanCount int
	if err := app.db.SQL.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM scans`).Scan(&scanCount); err != nil {
		t.Fatal(err)
	}
	if scanCount != 0 {
		t.Fatalf("rejected diff created %d scan rows", scanCount)
	}
}

func TestDirectDiffScanExitZeroOneAndThree(t *testing.T) {
	t.Run("pass exits zero", func(t *testing.T) {
		code, stdout, stderr := runCLIDiff(t, &cliDiffAnalyzer{}, "print('head')\n")
		if code != 0 {
			t.Fatalf("exit=%d stdout=%q stderr=%q", code, stdout, stderr)
		}
		if !strings.Contains(stdout, "introduced 0 · related 0 · fixed 0 · pass") {
			t.Fatalf("diff tier line missing: %q", stdout)
		}
	})
	t.Run("introduced high exits one", func(t *testing.T) {
		code, stdout, stderr := runCLIDiff(t, &cliDiffAnalyzer{}, "print('head')\n# BC_HIGH\n")
		if code != 1 {
			t.Fatalf("exit=%d stdout=%q stderr=%q", code, stdout, stderr)
		}
		if !strings.Contains(stdout, "introduced 1") {
			t.Fatalf("introduced count missing: %q", stdout)
		}
	})
	t.Run("incomplete exits three", func(t *testing.T) {
		code, stdout, stderr := runCLIDiff(t, &cliDiffAnalyzer{fail: true}, "print('head')\n")
		if code != 3 {
			t.Fatalf("exit=%d stdout=%q stderr=%q", code, stdout, stderr)
		}
	})
}

func TestDiffUsageErrorsExitTwo(t *testing.T) {
	for _, args := range [][]string{
		{"--diff", "main", "--head", "index", `C:\proj`},
		{"--head", "HEAD", `C:\proj`},
		{"--diff", "main", "--watch", `C:\proj`},
	} {
		var errOut bytes.Buffer
		if _, err := parseScanFlags(args, &errOut); err == nil {
			t.Fatalf("parseScanFlags(%v) unexpectedly succeeded", args)
		}
		var stdout bytes.Buffer
		if code := runScanCommand(args, &stdout, &errOut); code != 2 {
			t.Fatalf("runScanCommand(%v) exit=%d, want 2", args, code)
		}
	}
}
