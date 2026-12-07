package scans

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"bluntcode/internal/analyzers"
	"bluntcode/internal/core"
	"bluntcode/internal/gitx"
)

func newUnbornDiffRepo(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is required for diff scan merge-base tests")
	}
	repo := t.TempDir()
	runDiffGit(t, repo, "init")
	runDiffGit(t, repo, "config", "user.email", "diff@example.test")
	runDiffGit(t, repo, "config", "user.name", "Diff Test")
	if err := os.WriteFile(filepath.Join(repo, "main.py"), []byte("print('initial')\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return repo
}

func diffScanSHAs(t *testing.T, fixture *scanFixture, scanID string) (headSHA, baseSHA string) {
	t.Helper()
	if err := fixture.db.SQL.QueryRowContext(context.Background(), `SELECT COALESCE(head_sha,''),COALESCE(base_sha,'') FROM scans WHERE id=?`, scanID).Scan(&headSHA, &baseSHA); err != nil {
		t.Fatal(err)
	}
	return headSHA, baseSHA
}

func TestDiffScanMergeBaseAcceptsUnbornWorktree(t *testing.T) {
	repo := newUnbornDiffRepo(t)
	fixture := newScanFixtureWithRoot(t, repo, &diffContentAnalyzer{})
	scan, err := fixture.service.StartDiff(context.Background(), fixture.work, DiffRequest{Repo: repo, Base: "HEAD", Head: gitx.SourceWorktree, UseMergeBase: true, DiffKey: "unborn-worktree", Untrusted: true})
	if err != nil {
		t.Fatal(err)
	}
	final := fixture.waitForTerminal(t, scan.ID)
	if final.State != "completed" {
		t.Fatalf("unborn worktree diff state=%q error=%q", final.State, final.ErrorSummary)
	}
	if final.SelectedFileCount != 1 {
		t.Fatalf("unborn worktree selected files=%d, want the one live worktree input", final.SelectedFileCount)
	}
	verdict, _, summary, _ := diffScanMeta(t, fixture, scan.ID)
	if verdict != "pass" {
		t.Fatalf("unborn worktree verdict=%q summary=%s", verdict, summary)
	}
	headSHA, baseSHA := diffScanSHAs(t, fixture, scan.ID)
	if headSHA != gitx.EmptyTree || baseSHA != gitx.EmptyTree {
		t.Fatalf("unborn worktree provenance head=%q base=%q, want empty tree on both", headSHA, baseSHA)
	}
}

func TestDiffScanMergeBasePinsHEADAndKeepsWorktreeBytes(t *testing.T) {
	repo, baseSHA, headSHA := newDiffRepo(t, "print('base')\n", "print('head')\n", false)
	if err := os.WriteFile(filepath.Join(repo, "main.py"), []byte("print('head')\n# BC_MEDIUM\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	fixture := newScanFixtureWithRoot(t, repo, &diffContentAnalyzer{})
	scan, err := fixture.service.StartDiff(context.Background(), fixture.work, DiffRequest{Repo: repo, Base: baseSHA, Head: gitx.SourceWorktree, UseMergeBase: true, DiffKey: "born-worktree", Untrusted: true})
	if err != nil {
		t.Fatal(err)
	}
	final := fixture.waitForTerminal(t, scan.ID)
	if final.State != "completed" {
		t.Fatalf("born worktree diff state=%q error=%q", final.State, final.ErrorSummary)
	}
	verdict, _, summary, _ := diffScanMeta(t, fixture, scan.ID)
	if verdict != "warn" {
		t.Fatalf("born worktree verdict=%q summary=%s, want the dirty worktree finding to warn", verdict, summary)
	}
	persistedHeadSHA, persistedBaseSHA := diffScanSHAs(t, fixture, scan.ID)
	if persistedHeadSHA != headSHA || persistedBaseSHA != baseSHA {
		t.Fatalf("born worktree provenance head=%q base=%q, want pinned HEAD %q and merge-base %q", persistedHeadSHA, persistedBaseSHA, headSHA, baseSHA)
	}
}

func TestDiffScanMergeBaseWorktreePreviewKeepsWorktreeSource(t *testing.T) {
	repo, baseSHA, headSHA := newDiffRepo(t, "print('base')\n", "print('head')\n", false)
	if err := os.WriteFile(filepath.Join(repo, "main.py"), []byte("print('head')\n# BC_MEDIUM\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	fixture := newScanFixtureWithRoot(t, repo, &diffContentAnalyzer{})
	scan, err := fixture.service.StartDiff(context.Background(), fixture.work, DiffRequest{Repo: repo, Base: baseSHA, Head: gitx.SourceWorktree, UseMergeBase: true, DiffKey: "worktree-preview-provenance", Untrusted: true})
	if err != nil {
		t.Fatal(err)
	}
	final := fixture.waitForTerminal(t, scan.ID)
	if final.State != "completed" {
		t.Fatalf("worktree provenance diff state=%q error=%q", final.State, final.ErrorSummary)
	}
	stored, err := fixture.db.Scan(context.Background(), scan.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.HeadSHA != headSHA || stored.HeadSource != gitx.SourceWorktree {
		t.Fatalf("worktree provenance head_sha=%q head_source=%q, want pinned HEAD %q with source worktree", stored.HeadSHA, stored.HeadSource, headSHA)
	}
	findings, err := fixture.db.Findings(context.Background(), scan.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 1 {
		t.Fatalf("worktree provenance findings=%d, want the dirty worktree finding", len(findings))
	}
	if err := os.WriteFile(filepath.Join(repo, "main.py"), []byte("live preview mutation\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	data, _, err := LoadDiffPreviewSource(context.Background(), stored, findings[0], false, repo, 1<<20, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "live preview mutation") || strings.Contains(string(data), "BC_MEDIUM") {
		t.Fatalf("worktree preview used pinned HEAD instead of the worktree source: %q", data)
	}
}

func TestDiffScanMergeBaseNoCommonAncestorFails(t *testing.T) {
	repo, baseSHA, _ := newDiffRepo(t, "print('base')\n", "print('head')\n", false)
	runDiffGit(t, repo, "checkout", "--orphan", "unrelated")
	runDiffGit(t, repo, "rm", "-q", "-rf", ".")
	if err := os.WriteFile(filepath.Join(repo, "main.py"), []byte("print('orphan')\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runDiffGit(t, repo, "add", "main.py")
	runDiffGit(t, repo, "commit", "-m", "orphan")

	fixture := newScanFixtureWithRoot(t, repo, &diffContentAnalyzer{})
	scan, err := fixture.service.StartDiff(context.Background(), fixture.work, DiffRequest{Repo: repo, Base: baseSHA, Head: gitx.SourceWorktree, UseMergeBase: true, DiffKey: "unrelated-worktree", Untrusted: true})
	if err != nil {
		t.Fatal(err)
	}
	final := fixture.waitForTerminal(t, scan.ID)
	if final.State != "failed" {
		t.Fatalf("unrelated merge-base diff state=%q error=%q", final.State, final.ErrorSummary)
	}
	verdict, baseScanID, summary, _ := diffScanMeta(t, fixture, scan.ID)
	if verdict != "" || (summary != "" && summary != "{}") {
		t.Fatalf("unrelated merge-base fabricated a verdict: verdict=%q summary=%s", verdict, summary)
	}
	if baseScanID != "" {
		t.Fatalf("unrelated merge-base created a base scan before failing: %q", baseScanID)
	}
	headSHA, persistedBaseSHA := diffScanSHAs(t, fixture, scan.ID)
	if headSHA != "" || persistedBaseSHA != "" {
		t.Fatalf("unrelated merge-base persisted provenance head=%q base=%q", headSHA, persistedBaseSHA)
	}
	var baseRows int
	if err := fixture.db.SQL.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM scans WHERE workspace_id=? AND kind='diff_base'`, fixture.work.ID).Scan(&baseRows); err != nil {
		t.Fatal(err)
	}
	if baseRows != 0 {
		t.Fatalf("unrelated merge-base left %d diff_base rows", baseRows)
	}
}

func TestDiffScanLazyPrepareSuppliesInputsInsideSlot(t *testing.T) {
	repo, baseSHA, headSHA := newDiffRepo(t, "print('base')\n", "print('head')\n", false)
	fixture := newScanFixtureWithRoot(t, repo, &diffContentAnalyzer{})
	type observation struct {
		scanID string
		state  string
	}
	observed := make(chan observation, 1)
	prepare := func(ctx context.Context, scanID string, req *DiffRequest) error {
		row, err := fixture.db.Scan(ctx, scanID)
		if err != nil {
			return fmt.Errorf("read scan inside prepare: %w", err)
		}
		observed <- observation{scanID: scanID, state: row.State}
		if row.State != "queued" {
			return fmt.Errorf("prepare ran after the row left queued state: %s", row.State)
		}
		req.Repo = repo
		req.Base = baseSHA
		req.Head = headSHA
		req.Profile = analyzers.ProfileDeep
		req.IgnoreRules = []string{"lazy-generated/**"}
		req.PRMeta = &core.PRScanMeta{Host: "github", Repo: "example/repo", Number: 42, URL: "https://example.test/pr/42", HeadSHA: headSHA, BaseTipSHA: baseSHA}

		// These mutations must lose to the request-owned values below.
		req.DiffKey = "callback-key"
		req.DiffSource = "hook"
		req.Untrusted = false
		return nil
	}
	scan, err := fixture.service.StartDiff(context.Background(), fixture.work, DiffRequest{DiffSource: "pr", DiffKey: "request-key", Untrusted: true, Prepare: prepare})
	if err != nil {
		t.Fatal(err)
	}
	final := fixture.waitForTerminal(t, scan.ID)
	if final.State != "completed" {
		t.Fatalf("lazy diff scan state=%q error=%q", final.State, final.ErrorSummary)
	}
	obs := <-observed
	if obs.scanID != scan.ID {
		t.Fatalf("prepare scan id=%q, want %q", obs.scanID, scan.ID)
	}
	if obs.state != "queued" {
		t.Fatalf("prepare observed row state=%q, want queued", obs.state)
	}
	if final.Profile != analyzers.ProfileDeep {
		t.Fatalf("lazy profile=%q, want %q", final.Profile, analyzers.ProfileDeep)
	}
	if final.DiffKey != "request-key" {
		t.Fatalf("diff key=%q, want request-owned key", final.DiffKey)
	}
	if final.Snapshot == nil || !final.Snapshot.Untrusted {
		t.Fatalf("callback mutation replaced request-owned untrusted policy: %+v", final.Snapshot)
	}
	if final.Snapshot == nil || !slices.Contains(final.Snapshot.Exclusions, "lazy-generated/**") {
		t.Fatalf("callback ignore rules missing from snapshot: %+v", final.Snapshot)
	}
	verdict, _, summary, prMeta := diffScanMeta(t, fixture, scan.ID)
	if verdict != "pass" {
		t.Fatalf("lazy diff verdict=%q summary=%s", verdict, summary)
	}
	if !strings.Contains(prMeta, `"pr_number":42`) || !strings.Contains(prMeta, headSHA) {
		t.Fatalf("callback PR metadata was not persisted: %s", prMeta)
	}
	var diffSource string
	if err := fixture.db.SQL.QueryRowContext(context.Background(), `SELECT COALESCE(diff_source,'') FROM scans WHERE id=?`, scan.ID).Scan(&diffSource); err != nil {
		t.Fatal(err)
	}
	if diffSource != "pr" {
		t.Fatalf("diff source=%q, want request-owned pr", diffSource)
	}
}

func TestDiffScanLazyPrepareProfileSurvivesPreparationFailure(t *testing.T) {
	repo, _, headSHA := newDiffRepo(t, "print('base')\n", "print('head')\n", false)
	fixture := newScanFixtureWithRoot(t, repo, &diffContentAnalyzer{})
	scan, err := fixture.service.StartDiff(context.Background(), fixture.work, DiffRequest{
		DiffSource: "pr",
		DiffKey:    "lazy-failed-preparation",
		Prepare: func(_ context.Context, _ string, req *DiffRequest) error {
			req.Repo = repo
			req.Base = "missing-ref"
			req.Head = headSHA
			req.Profile = analyzers.ProfileDeep
			return nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	final := fixture.waitForTerminal(t, scan.ID)
	if final.State != "failed" {
		t.Fatalf("diff scan with an unresolvable lazy base state=%q", final.State)
	}
	if final.Profile != analyzers.ProfileDeep {
		t.Fatalf("failed lazy preparation persisted profile=%q, want %q", final.Profile, analyzers.ProfileDeep)
	}
}

func TestDiffScanQueuedCancelSkipsPrepareAndNextDiffDrains(t *testing.T) {
	repo, baseSHA, headSHA := newDiffRepo(t, "print('base')\n", "print('head')\n", false)
	release := make(chan struct{})
	fixture := newScanFixtureWithRoot(t, repo, blockingAnalyzer{release: release})
	fullScans := make([]core.Scan, 0, MaxConcurrentScans)
	for i := 0; i < MaxConcurrentScans; i++ {
		fullScans = append(fullScans, fixture.startScan(t))
	}

	var cancelPrepareCalls atomic.Int32
	cancelScan, err := fixture.service.StartDiff(context.Background(), fixture.work, DiffRequest{
		DiffSource: "pr",
		DiffKey:    "queued-cancel",
		Prepare: func(context.Context, string, *DiffRequest) error {
			cancelPrepareCalls.Add(1)
			return nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	var runPrepareCalls atomic.Int32
	runScan, err := fixture.service.StartDiff(context.Background(), fixture.work, DiffRequest{
		DiffSource: "pr",
		DiffKey:    "queued-run",
		Prepare: func(_ context.Context, _ string, req *DiffRequest) error {
			runPrepareCalls.Add(1)
			req.Repo = repo
			req.Base = baseSHA
			req.Head = headSHA
			return nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := fixture.service.Cancel(context.Background(), cancelScan.ID); err != nil {
		t.Fatal(err)
	}
	close(release)

	cancelFinal := fixture.waitForTerminal(t, cancelScan.ID)
	if cancelFinal.State != "cancelled" {
		t.Fatalf("queued cancelled diff state=%q", cancelFinal.State)
	}
	runFinal := fixture.waitForTerminal(t, runScan.ID)
	if runFinal.State != "completed" {
		t.Fatalf("queued diff state=%q error=%q", runFinal.State, runFinal.ErrorSummary)
	}
	for _, scan := range fullScans {
		fixture.waitForTerminal(t, scan.ID)
	}
	if got := cancelPrepareCalls.Load(); got != 0 {
		t.Fatalf("cancelled queued diff invoked Prepare %d times", got)
	}
	if got := runPrepareCalls.Load(); got != 1 {
		t.Fatalf("surviving queued diff invoked Prepare %d times, want 1", got)
	}
}

func TestDiffScanUsesAndRemovesAppOwnedTempRoot(t *testing.T) {
	repo, baseSHA, headSHA := newDiffRepo(t, "print('base')\n", "print('head')\n", false)
	release := make(chan struct{})
	fixture := newScanFixtureWithRoot(t, repo, blockingAnalyzer{release: release})
	defer func() {
		select {
		case <-release:
		default:
			close(release)
		}
	}()
	scan := startTestDiff(t, fixture, repo, baseSHA, headSHA)
	dataDir := filepath.Dir(filepath.Clean(fixture.service.reportsDir))
	tempRoot := filepath.Join(dataDir, "temp", "diff", scan.ID)
	materializedHead := filepath.Join(tempRoot, "head", "main.py")

	deadline := time.Now().Add(2 * time.Second)
	for {
		if _, err := os.Stat(materializedHead); err == nil {
			break
		} else if time.Now().After(deadline) {
			t.Fatalf("head input was not materialized in the app-owned root %s: %v", materializedHead, err)
		}
		time.Sleep(10 * time.Millisecond)
	}
	close(release)
	final := fixture.waitForTerminal(t, scan.ID)
	if final.State != "completed" {
		t.Fatalf("diff scan state=%q error=%q", final.State, final.ErrorSummary)
	}
	if _, err := os.Stat(tempRoot); !os.IsNotExist(err) {
		t.Fatalf("app-owned diff temp root remains after completion (stat err=%v)", err)
	}
}
