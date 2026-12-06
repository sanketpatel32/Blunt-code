package scans

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"bluntcode/internal/analyzers"
	"bluntcode/internal/core"
)

type diffContentAnalyzer struct {
	fail bool
}

func (a *diffContentAnalyzer) ID() string          { return "diff-content" }
func (a *diffContentAnalyzer) DisplayName() string { return "Diff Content" }
func (a *diffContentAnalyzer) SupportedLanguages() []analyzers.Language {
	return []analyzers.Language{analyzers.LanguagePython}
}
func (a *diffContentAnalyzer) Check(context.Context, analyzers.ToolEnvironment) analyzers.ToolStatus {
	return analyzers.ToolStatus{Ready: true, Version: "test"}
}
func (a *diffContentAnalyzer) EnsureInstalled(context.Context, analyzers.ToolEnvironment) error {
	return nil
}
func (a *diffContentAnalyzer) Plan(_ context.Context, req analyzers.ScanRequest) (analyzers.AnalyzerPlan, error) {
	return analyzers.AnalyzerPlan{AnalyzerID: a.ID(), Version: "test", Metadata: map[string]any{"root": req.WorkspaceRoot, "files": append([]string(nil), req.Files...)}}, nil
}
func (a *diffContentAnalyzer) Run(_ context.Context, plan analyzers.AnalyzerPlan, _ analyzers.EventEmitter) (analyzers.AnalyzerResult, error) {
	if a.fail {
		return analyzers.AnalyzerResult{Plan: plan}, fmt.Errorf("scripted analyzer failure")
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
		rel = filepath.ToSlash(rel)
		for index, line := range strings.Split(string(data), "\n") {
			lineNumber := index + 1
			severity := ""
			rule := ""
			if strings.Contains(line, "BC_HIGH") {
				severity, rule = "high", "diff-high"
			} else if strings.Contains(line, "BC_MEDIUM") {
				severity, rule = "medium", "diff-medium"
			}
			if severity == "" {
				continue
			}
			findings = append(findings, analyzers.Finding{AnalyzerID: a.ID(), RuleID: rule, Severity: analyzers.Severity(severity), Category: analyzers.CategorySecurity, Title: "diff test finding", Message: rule, RelativePath: rel, StartLine: lineNumber, EndLine: lineNumber})
		}
	}
	plan.Metadata["findings"] = findings
	return analyzers.AnalyzerResult{Plan: plan}, nil
}
func (a *diffContentAnalyzer) Normalize(_ context.Context, result analyzers.AnalyzerResult) ([]analyzers.Finding, []analyzers.Metric, error) {
	findings, _ := result.Plan.Metadata["findings"].([]analyzers.Finding)
	return findings, nil, nil
}

func runDiffGit(t *testing.T, repo string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = repo
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return strings.TrimSpace(string(out))
}

func newDiffRepo(t *testing.T, baseContent, headContent string, deleteInHead bool) (repo, baseSHA, headSHA string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is required for diff scan end-to-end tests")
	}
	repo = t.TempDir()
	runDiffGit(t, repo, "init")
	runDiffGit(t, repo, "config", "user.email", "diff@example.test")
	runDiffGit(t, repo, "config", "user.name", "Diff Test")
	if err := os.WriteFile(filepath.Join(repo, "main.py"), []byte(baseContent), 0o600); err != nil {
		t.Fatal(err)
	}
	runDiffGit(t, repo, "add", "main.py")
	runDiffGit(t, repo, "commit", "-m", "base")
	baseSHA = runDiffGit(t, repo, "rev-parse", "HEAD")
	if deleteInHead {
		if err := os.Remove(filepath.Join(repo, "main.py")); err != nil {
			t.Fatal(err)
		}
	} else if err := os.WriteFile(filepath.Join(repo, "main.py"), []byte(headContent), 0o600); err != nil {
		t.Fatal(err)
	}
	runDiffGit(t, repo, "add", "-A")
	runDiffGit(t, repo, "commit", "-m", "head")
	headSHA = runDiffGit(t, repo, "rev-parse", "HEAD")
	return repo, baseSHA, headSHA
}

func startTestDiff(t *testing.T, fixture *scanFixture, repo, baseSHA, headSHA string) core.Scan {
	t.Helper()
	scan, err := fixture.service.StartDiff(context.Background(), fixture.work, DiffRequest{Repo: repo, Base: baseSHA, Head: headSHA, DiffKey: "test-diff", Untrusted: true})
	if err != nil {
		t.Fatal(err)
	}
	return scan
}

func diffScanMeta(t *testing.T, fixture *scanFixture, scanID string) (verdict, baseScanID, summary, prMeta string) {
	t.Helper()
	err := fixture.db.SQL.QueryRowContext(context.Background(), `SELECT COALESCE(diff_verdict,''),COALESCE(base_scan_id,''),COALESCE(diff_summary_json,''),COALESCE(pr_meta_json,'') FROM scans WHERE id=?`, scanID).Scan(&verdict, &baseScanID, &summary, &prMeta)
	if err != nil {
		t.Fatal(err)
	}
	return verdict, baseScanID, summary, prMeta
}

func countDiffClass(t *testing.T, fixture *scanFixture, scanID, class string) int {
	t.Helper()
	var count int
	if err := fixture.db.SQL.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM findings WHERE scan_id=? AND diff_class=?`, scanID, class).Scan(&count); err != nil {
		t.Fatal(err)
	}
	return count
}

func TestDiffScanCleanPassesEndToEnd(t *testing.T) {
	repo, baseSHA, headSHA := newDiffRepo(t, "print('base')\n", "print('head')\n", false)
	fixture := newScanFixtureWithRoot(t, repo, &diffContentAnalyzer{})
	scan, err := fixture.service.StartDiff(context.Background(), fixture.work, DiffRequest{Repo: repo, Base: baseSHA, Head: headSHA, DiffKey: "clean", Untrusted: true, PRMeta: &core.PRScanMeta{Host: "example", Repo: "repo", Number: 7, URL: "https://example.test/pr/7", HeadSHA: headSHA, BaseTipSHA: baseSHA}})
	if err != nil {
		t.Fatal(err)
	}
	final := fixture.waitForTerminal(t, scan.ID)
	if final.State != "completed" {
		t.Fatalf("diff scan state=%q error=%q", final.State, final.ErrorSummary)
	}
	verdict, baseScanID, summary, prMeta := diffScanMeta(t, fixture, scan.ID)
	if verdict != "pass" {
		t.Fatalf("diff verdict=%q summary=%s", verdict, summary)
	}
	if baseScanID == "" {
		t.Fatal("diff scan did not persist its diff_base scan id")
	}
	base := fixture.waitForTerminal(t, baseScanID)
	if base.Kind != core.ScanKindDiffBase || base.State != "completed" {
		t.Fatalf("diff_base kind=%q state=%q", base.Kind, base.State)
	}
	if !strings.Contains(prMeta, `"pr_number":7`) || !strings.Contains(prMeta, headSHA) {
		t.Fatalf("PR metadata was not persisted as supplied: %s", prMeta)
	}
	if _, err := os.Stat(filepath.Join(os.TempDir(), "bluntcode-diff-"+scan.ID)); !os.IsNotExist(err) {
		t.Fatalf("diff temporary root remains after completion (stat err=%v)", err)
	}
}

func TestDiffScanIntroducedHighBlocksEndToEnd(t *testing.T) {
	repo, baseSHA, headSHA := newDiffRepo(t, "print('base')\n", "print('head')\n# BC_HIGH\n", false)
	fixture := newScanFixtureWithRoot(t, repo, &diffContentAnalyzer{})
	scan := startTestDiff(t, fixture, repo, baseSHA, headSHA)
	final := fixture.waitForTerminal(t, scan.ID)
	if final.State != "completed" {
		t.Fatalf("diff scan state=%q error=%q", final.State, final.ErrorSummary)
	}
	verdict, _, summary, _ := diffScanMeta(t, fixture, scan.ID)
	if verdict != "block" {
		t.Fatalf("diff verdict=%q summary=%s", verdict, summary)
	}
	if count := countDiffClass(t, fixture, scan.ID, "introduced"); count != 1 {
		t.Fatalf("introduced finding count=%d, want 1", count)
	}
}

func TestDiffScanAnalyzerFailureIsIncompleteEndToEnd(t *testing.T) {
	repo, baseSHA, headSHA := newDiffRepo(t, "print('base')\n", "print('head')\n", false)
	fixture := newScanFixtureWithRoot(t, repo, &diffContentAnalyzer{fail: true})
	scan := startTestDiff(t, fixture, repo, baseSHA, headSHA)
	final := fixture.waitForTerminal(t, scan.ID)
	if final.State != "failed" && final.State != "completed_with_warnings" {
		t.Fatalf("diff scan state=%q error=%q", final.State, final.ErrorSummary)
	}
	verdict, _, summary, _ := diffScanMeta(t, fixture, scan.ID)
	if verdict != "incomplete" {
		t.Fatalf("diff verdict=%q summary=%s", verdict, summary)
	}
}

func TestDiffScanDeletionClassifiesFixedEndToEnd(t *testing.T) {
	repo, baseSHA, headSHA := newDiffRepo(t, "# BC_MEDIUM\nprint('base')\n", "", true)
	fixture := newScanFixtureWithRoot(t, repo, &diffContentAnalyzer{})
	scan := startTestDiff(t, fixture, repo, baseSHA, headSHA)
	final := fixture.waitForTerminal(t, scan.ID)
	if final.State != "completed" {
		t.Fatalf("diff scan state=%q error=%q", final.State, final.ErrorSummary)
	}
	verdict, baseScanID, summary, _ := diffScanMeta(t, fixture, scan.ID)
	if verdict != "pass" {
		t.Fatalf("deletion-only fixed verdict=%q summary=%s", verdict, summary)
	}
	if count := countDiffClass(t, fixture, baseScanID, "fixed"); count != 1 {
		rows, _ := fixture.db.SQL.Query(`SELECT analyzer_id,relative_path,COALESCE(diff_class,'') FROM findings WHERE scan_id=?`, baseScanID)
		defer rows.Close()
		for rows.Next() {
			var analyzerID, rel, class string
			_ = rows.Scan(&analyzerID, &rel, &class)
			t.Logf("base finding analyzer=%s path=%s class=%s", analyzerID, rel, class)
		}
		t.Fatalf("fixed base finding count=%d, want 1", count)
	}
}

func TestDiffScanCompletionEventFollowsAtomicPersistence(t *testing.T) {
	repo, baseSHA, headSHA := newDiffRepo(t, "print('base')\n", "print('head')\n# BC_HIGH\n", false)
	fixture := newScanFixtureWithRoot(t, repo, &diffContentAnalyzer{})
	scan := startTestDiff(t, fixture, repo, baseSHA, headSHA)
	events, unsubscribe := fixture.bus.Subscribe(scan.ID)
	defer unsubscribe()
	if eventType := waitTerminalEvent(t, events); eventType != "scan.completed" {
		t.Fatalf("terminal event=%q, want scan.completed", eventType)
	}
	verdict, baseScanID, summary, _ := diffScanMeta(t, fixture, scan.ID)
	if verdict != "block" || baseScanID == "" || summary == "" || summary == "{}" {
		t.Fatalf("completion event became visible before diff persistence: verdict=%q base=%q summary=%q", verdict, baseScanID, summary)
	}
	if count := countDiffClass(t, fixture, scan.ID, "introduced"); count != 1 {
		t.Fatalf("completion event became visible before finding classes persisted: introduced=%d", count)
	}
	base := fixture.waitForTerminal(t, baseScanID)
	if base.State != "completed" {
		t.Fatalf("diff_base was not terminal before the completion event: state=%q", base.State)
	}
}

func TestDiffScansUseThreeConcurrentSlotsWithoutDeadlock(t *testing.T) {
	repo, baseSHA, headSHA := newDiffRepo(t, "print('base')\n", "print('head')\n", false)
	release := make(chan struct{})
	fixture := newScanFixtureWithRoot(t, repo, blockingAnalyzer{release: release})
	scans := make([]core.Scan, 0, MaxConcurrentScans)
	for i := 0; i < MaxConcurrentScans; i++ {
		scan, err := fixture.service.StartDiff(context.Background(), fixture.work, DiffRequest{Repo: repo, Base: baseSHA, Head: headSHA, DiffKey: "concurrent"})
		if err != nil {
			t.Fatalf("start diff %d: %v", i+1, err)
		}
		scans = append(scans, scan)
	}
	close(release)
	for i, scan := range scans {
		final := fixture.waitForTerminal(t, scan.ID)
		if final.State != "completed" {
			t.Fatalf("diff scan %d state=%q error=%q", i+1, final.State, final.ErrorSummary)
		}
		verdict, _, _, _ := diffScanMeta(t, fixture, scan.ID)
		if verdict != "pass" {
			t.Fatalf("diff scan %d verdict=%q", i+1, verdict)
		}
	}
}

func TestDiffScanLeavesFullScanHistoryUnchanged(t *testing.T) {
	repo, baseSHA, headSHA := newDiffRepo(t, "print('base')\n", "print('head')\n", false)
	fixture := newScanFixtureWithRoot(t, repo, &diffContentAnalyzer{})
	full := fixture.startScan(t)
	fullFinal := fixture.waitForTerminal(t, full.ID)
	if fullFinal.State != "completed" {
		t.Fatalf("full scan state=%q", fullFinal.State)
	}
	before, err := fixture.db.Scans(context.Background(), fixture.work.ID)
	if err != nil {
		t.Fatal(err)
	}
	scan := startTestDiff(t, fixture, repo, baseSHA, headSHA)
	fixture.waitForTerminal(t, scan.ID)
	after, err := fixture.db.Scans(context.Background(), fixture.work.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(before) != 1 || len(after) != len(before) || after[0].ID != before[0].ID || after[0].Kind != core.ScanKindFull {
		t.Fatalf("full history changed: before=%v after=%v", scanIDsForTest(before), scanIDsForTest(after))
	}
	var kindCount int
	if err := fixture.db.SQL.QueryRow(`SELECT COUNT(*) FROM scans WHERE workspace_id=? AND kind='diff'`, fixture.work.ID).Scan(&kindCount); err != nil {
		t.Fatal(err)
	}
	if kindCount != 1 {
		t.Fatalf("persisted diff rows=%d, want 1", kindCount)
	}
}

func scanIDsForTest(scans []core.Scan) []string {
	out := make([]string, 0, len(scans))
	for _, scan := range scans {
		out = append(out, scan.ID)
	}
	return out
}

func TestWorkspaceDeletionAllowedAfterDiffTerminalOutcomes(t *testing.T) {
	runCompletion := func(t *testing.T, configure func(*scanFixture, core.Scan) core.Scan) {
		repo, baseSHA, headSHA := newDiffRepo(t, "print('base')\n", "print('head')\n", false)
		fixture := newScanFixtureWithRoot(t, repo, &diffContentAnalyzer{})
		scan := configure(fixture, core.Scan{})
		_ = baseSHA
		_ = headSHA
		final := fixture.waitForTerminal(t, scan.ID)
		active, err := fixture.db.HasAnyActiveScan(context.Background(), fixture.work.ID)
		if err != nil {
			t.Fatal(err)
		}
		if active {
			t.Fatalf("%s diff left an active scan", final.State)
		}
		if err := fixture.db.DeleteWorkspace(context.Background(), fixture.work.ID); err != nil {
			t.Fatalf("delete workspace after %s diff: %v", final.State, err)
		}
	}

	t.Run("completed", func(t *testing.T) {
		runCompletion(t, func(fixture *scanFixture, _ core.Scan) core.Scan {
			repo, baseSHA, headSHA := newDiffRepo(t, "print('base')\n", "print('head')\n", false)
			fixture.work.RootPath = repo
			return startTestDiff(t, fixture, repo, baseSHA, headSHA)
		})
	})
	t.Run("failed", func(t *testing.T) {
		runCompletion(t, func(fixture *scanFixture, _ core.Scan) core.Scan {
			scan, err := fixture.service.StartDiff(context.Background(), fixture.work, DiffRequest{Repo: fixture.work.RootPath, Base: "does-not-exist", Head: "worktree", DiffKey: "failed"})
			if err != nil {
				t.Fatal(err)
			}
			return scan
		})
	})
	t.Run("cancelled", func(t *testing.T) {
		repo, baseSHA, headSHA := newDiffRepo(t, "print('base')\n", "print('head')\n", false)
		release := make(chan struct{})
		fixture := newScanFixtureWithRoot(t, repo, blockingAnalyzer{release: release})
		scan := startTestDiff(t, fixture, repo, baseSHA, headSHA)
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			current, err := fixture.db.Scan(context.Background(), scan.ID)
			if err != nil {
				t.Fatal(err)
			}
			if current.State == "running" {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		if err := fixture.service.Cancel(context.Background(), scan.ID); err != nil {
			t.Fatal(err)
		}
		close(release)
		final := fixture.waitForTerminal(t, scan.ID)
		if final.State != "cancelled" {
			t.Fatalf("cancelled diff state=%q", final.State)
		}
		active, err := fixture.db.HasAnyActiveScan(context.Background(), fixture.work.ID)
		if err != nil {
			t.Fatal(err)
		}
		if active {
			t.Fatal("cancelled diff left an active scan")
		}
		if err := fixture.db.DeleteWorkspace(context.Background(), fixture.work.ID); err != nil {
			t.Fatalf("delete workspace after cancelled diff: %v", err)
		}
	})
}
