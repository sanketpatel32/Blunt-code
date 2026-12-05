package database

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"reflect"
	"sort"
	"testing"
	"time"

	"bluntcode/internal/analyzers"
	"bluntcode/internal/core"
)

func scanKindTestDB(t *testing.T) *DB {
	t.Helper()
	db, err := Open(context.Background(), filepath.Join(t.TempDir(), "bluntcode.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func scanKindFinding(analyzerID, ruleID, path, message string) analyzers.Finding {
	finding := analyzers.Finding{
		AnalyzerID:   analyzerID,
		RuleID:       ruleID,
		Severity:     analyzers.SeverityHigh,
		Category:     analyzers.CategorySecurity,
		RelativePath: path,
		StartLine:    1,
		Message:      message,
	}
	finding.SetFingerprint()
	return finding
}

func forceScanTimes(t *testing.T, db *DB, scanID string, started, finished time.Time) {
	t.Helper()
	var finishedValue any
	if !finished.IsZero() {
		finishedValue = dbTime(finished)
	}
	if _, err := db.SQL.Exec(`UPDATE scans SET started_at=?, finished_at=? WHERE id=?`, dbTime(started), finishedValue, scanID); err != nil {
		t.Fatal(err)
	}
}

type scanKindViewAnswers struct {
	scansPage          []core.Scan
	scansPageTotal     int
	count              int
	scans              []core.Scan
	latest             map[string]core.Scan
	latestCompleted    map[string]core.Scan
	workspaceLatest    *core.Scan
	workspaceCompleted *core.Scan
	recent             []RecentScan
	recentTotal        int
	severityCounts     []RiskCounts
	latestCoverage     map[string]ScanCoverage
	trend              []SeverityTrendPoint
	summary            ScanSummary
	global             GlobalStats
	completedTotals    map[string][]int
	days               []ScanDay
	search             []SearchedFinding
	searchTotal        int
	searchCounts       map[string]int
	previousID         string
	workspace          core.Workspace
	workspaces         []core.Workspace
	workspacesTotal    int
	unscanned          []core.Workspace
}

func captureScanKindViewAnswers(t *testing.T, db *DB, workspaceID string, now time.Time) scanKindViewAnswers {
	t.Helper()
	ctx := context.Background()
	fail := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	var err error
	var out scanKindViewAnswers
	out.scansPage, out.scansPageTotal, err = db.ScansPage(ctx, workspaceID, 1, 50, ScansPageFilter{})
	fail(err)
	out.count, err = db.CountScansForWorkspace(ctx, workspaceID)
	fail(err)
	out.scans, err = db.Scans(ctx, workspaceID)
	fail(err)
	out.latest, err = db.LatestScans(ctx)
	fail(err)
	out.latestCompleted, err = db.LatestCompletedScans(ctx)
	fail(err)
	out.workspaceLatest, out.workspaceCompleted, err = db.WorkspaceLatestScans(ctx, workspaceID)
	fail(err)
	out.recent, out.recentTotal, err = db.RecentScans(ctx, RecentScansFilter{Limit: 50})
	fail(err)
	out.severityCounts, err = db.RecentCompletedSeverityCounts(ctx, workspaceID, 10)
	fail(err)
	out.latestCoverage, err = db.LatestScanCoverage(ctx)
	fail(err)
	out.trend, err = db.SeverityTrend(ctx, workspaceID, 10)
	fail(err)
	out.summary, err = db.ScanSummary(ctx)
	fail(err)
	out.global, err = db.GlobalStats(ctx)
	fail(err)
	out.completedTotals, err = db.RecentCompletedTotals(ctx, 10)
	fail(err)
	out.days, err = db.ScansByDay(ctx, now, time.UTC, 7)
	fail(err)
	filter := GlobalFindingsFilter{AllScans: true, Page: 1, PageSize: 50}
	out.search, out.searchTotal, err = db.SearchFindings(ctx, filter)
	fail(err)
	out.searchCounts, err = db.SearchFindingsSeverityCounts(ctx, filter)
	fail(err)
	out.previousID, err = db.PreviousCompletedScanID(ctx, workspaceID, "current-scan")
	fail(err)
	out.workspace, err = db.Workspace(ctx, workspaceID)
	fail(err)
	out.workspaces, out.workspacesTotal, err = db.WorkspacesPage(ctx, 1, 50, WorkspacePageFilter{Sort: "last_scan", Order: "desc"})
	fail(err)
	out.unscanned, err = db.UnscannedWorkspaces(ctx)
	fail(err)
	return out
}

// TestScanKindsKeepDiffOutOfFullViews is acceptance test 1: a newer diff and
// diff_base pair must leave every full-scan list, count, aggregate, search,
// coverage, incremental, and last-scan answer identical to the full-only state.
func TestScanKindsKeepDiffOutOfFullViews(t *testing.T) {
	db := scanKindTestDB(t)
	ctx := context.Background()
	work, err := db.CreateWorkspace(ctx, core.Workspace{RootPath: t.TempDir(), Name: "Primary"})
	if err != nil {
		t.Fatal(err)
	}
	diffOnlyWork, err := db.CreateWorkspace(ctx, core.Workspace{RootPath: t.TempDir(), Name: "Diff only"})
	if err != nil {
		t.Fatal(err)
	}

	full, err := db.CreateScan(ctx, core.Scan{
		WorkspaceID: work.ID,
		State:       "queued",
		Profile:     "standard",
		Snapshot:    &core.ScanSnapshot{Languages: map[string]int{"python": 3}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.SaveAnalyzerResult(ctx, full.ID, AnalyzerRunInput{AnalyzerID: "ruff", Version: "test", State: "succeeded"}, []analyzers.Finding{
		scanKindFinding("ruff", "FULL001", "main.py", "full scan finding"),
	}, nil); err != nil {
		t.Fatal(err)
	}
	if err = db.CompleteScan(ctx, full.ID, "completed", ""); err != nil {
		t.Fatal(err)
	}
	fullStart := time.Date(2026, 2, 1, 10, 0, 0, 0, time.UTC)
	forceScanTimes(t, db, full.ID, fullStart, fullStart.Add(3*time.Minute))

	now := time.Date(2026, 2, 2, 12, 0, 0, 0, time.UTC)
	before := captureScanKindViewAnswers(t, db, work.ID, now)

	base, err := db.CreateScan(ctx, core.Scan{WorkspaceID: work.ID, State: "queued", Profile: "standard", Kind: core.ScanKindDiffBase})
	if err != nil {
		t.Fatal(err)
	}
	diff, err := db.CreateScan(ctx, core.Scan{WorkspaceID: work.ID, State: "queued", Profile: "standard", Kind: core.ScanKindDiff, BaseScanID: base.ID, DiffKey: "example/repo#1"})
	if err != nil {
		t.Fatal(err)
	}
	for _, seed := range []struct {
		scan    core.Scan
		rule    string
		message string
	}{
		{base, "BASE001", "base-only contamination"},
		{diff, "DIFF001", "diff-only contamination"},
	} {
		if _, err = db.SaveAnalyzerResult(ctx, seed.scan.ID, AnalyzerRunInput{AnalyzerID: "semgrep", Version: "test", State: "succeeded"}, []analyzers.Finding{
			scanKindFinding("semgrep", seed.rule, "src/changed.py", seed.message),
		}, nil); err != nil {
			t.Fatal(err)
		}
		if err = db.CompleteScan(ctx, seed.scan.ID, "completed", ""); err != nil {
			t.Fatal(err)
		}
	}
	diffStart := fullStart.Add(24 * time.Hour)
	forceScanTimes(t, db, base.ID, diffStart, diffStart.Add(time.Minute))
	forceScanTimes(t, db, diff.ID, diffStart.Add(time.Minute), diffStart.Add(2*time.Minute))

	// A workspace whose only scan is a diff is still unscanned for full-scan views.
	diffOnly, err := db.CreateScan(ctx, core.Scan{WorkspaceID: diffOnlyWork.ID, State: "queued", Profile: "standard", Kind: core.ScanKindDiff, DiffKey: "example/repo#2"})
	if err != nil {
		t.Fatal(err)
	}
	if err = db.CompleteScan(ctx, diffOnly.ID, "completed", ""); err != nil {
		t.Fatal(err)
	}

	after := captureScanKindViewAnswers(t, db, work.ID, now)
	if !reflect.DeepEqual(before, after) {
		t.Fatalf("diff rows changed full-scan answers\nbefore: %#v\nafter:  %#v", before, after)
	}

	// The rows remain reachable by ID for the later diff tickets, including
	// their scan-specific analyzer coverage.
	storedDiff, err := db.Scan(ctx, diff.ID)
	if err != nil {
		t.Fatal(err)
	}
	if storedDiff.Kind != core.ScanKindDiff || storedDiff.BaseScanID != base.ID || storedDiff.DiffKey != "example/repo#1" {
		t.Fatalf("diff identity not preserved by ID lookup: %#v", storedDiff)
	}
	storedBase, err := db.Scan(ctx, base.ID)
	if err != nil {
		t.Fatal(err)
	}
	if storedBase.Kind != core.ScanKindDiffBase {
		t.Fatalf("base kind not preserved by ID lookup: %#v", storedBase)
	}
	coverage, err := db.ScanAnalyzerCoverage(ctx, diff.ID)
	if err != nil {
		t.Fatal(err)
	}
	if coverage.Total != 1 || coverage.Succeeded != 1 {
		t.Fatalf("diff scan-specific coverage missing: %#v", coverage)
	}
}

// TestScanKindsMigrationBackfillsExistingScans is acceptance test 2: migration
// 011 runs after a database already contains scan rows and classifies them as full.
func TestScanKindsMigrationBackfillsExistingScans(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "legacy.db")
	raw, err := sql.Open("sqlite", path+"?_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	entries, err := migrationFiles.ReadDir("migrations")
	if err != nil {
		t.Fatal(err)
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
	version := 0
	for _, entry := range entries {
		if entry.Name() >= "011" {
			continue
		}
		data, err := migrationFiles.ReadFile("migrations/" + entry.Name())
		if err != nil {
			t.Fatal(err)
		}
		if _, err = raw.ExecContext(ctx, string(data)); err != nil {
			t.Fatalf("apply legacy migration %s: %v", entry.Name(), err)
		}
		version++
		if _, err = raw.ExecContext(ctx, `INSERT INTO schema_migrations(version,applied_at) VALUES(?,'legacy')`, version); err != nil {
			t.Fatal(err)
		}
	}
	if version != 10 {
		t.Fatalf("legacy fixture applied %d migrations, want 10", version)
	}
	if _, err = raw.ExecContext(ctx, `INSERT INTO workspaces(id,name,root_path,created_at,updated_at,default_profile,settings_json) VALUES('w','Legacy','/tmp/repo','2026-01-01T00:00:00Z','2026-01-01T00:00:00Z','standard','{}')`); err != nil {
		t.Fatal(err)
	}
	if _, err = raw.ExecContext(ctx, `INSERT INTO scans(id,workspace_id,state,profile,started_at,finished_at) VALUES('existing','w','completed','standard','2026-01-01T00:00:00Z','2026-01-01T00:01:00Z')`); err != nil {
		t.Fatal(err)
	}

	db := &DB{SQL: raw}
	if err = db.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	var kind string
	var baseScanID, diffKey any
	if err = raw.QueryRowContext(ctx, `SELECT kind,base_scan_id,diff_key FROM scans WHERE id='existing'`).Scan(&kind, &baseScanID, &diffKey); err != nil {
		t.Fatal(err)
	}
	if kind != core.ScanKindFull || baseScanID != nil || diffKey != nil {
		t.Fatalf("legacy scan not backfilled as a standalone full scan: kind=%q base=%v diff_key=%v", kind, baseScanID, diffKey)
	}
	if _, err = raw.ExecContext(ctx, `INSERT INTO scans(id,workspace_id,state,profile) VALUES('new-default','w','queued','standard')`); err != nil {
		t.Fatal(err)
	}
	if err = raw.QueryRowContext(ctx, `SELECT kind FROM scans WHERE id='new-default'`).Scan(&kind); err != nil {
		t.Fatal(err)
	}
	if kind != core.ScanKindFull {
		t.Fatalf("new scan did not use the full default: %q", kind)
	}
	if _, err = raw.ExecContext(ctx, `INSERT INTO scans(id,workspace_id,state,profile,kind) VALUES('bad','w','queued','standard','other')`); err == nil {
		t.Fatal("invalid scan kind was accepted")
	}
}

func seedTerminalKindScan(t *testing.T, db *DB, workspaceID, kind, baseScanID, diffKey string, started time.Time) core.Scan {
	t.Helper()
	scan, err := db.CreateScan(context.Background(), core.Scan{WorkspaceID: workspaceID, State: "completed", Profile: "standard", Kind: kind, BaseScanID: baseScanID, DiffKey: diffKey})
	if err != nil {
		t.Fatal(err)
	}
	forceScanTimes(t, db, scan.ID, started, started.Add(time.Minute))
	return scan
}

func scanExists(t *testing.T, db *DB, scanID string) bool {
	t.Helper()
	var one int
	err := db.SQL.QueryRow(`SELECT 1 FROM scans WHERE id=?`, scanID).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false
	}
	if err != nil {
		t.Fatal(err)
	}
	return true
}

func TestScanKindRetentionPrunesDiffsWithPairedBases(t *testing.T) {
	db := scanKindTestDB(t)
	ctx := context.Background()
	work, err := db.CreateWorkspace(ctx, core.Workspace{RootPath: t.TempDir(), Name: "Retention"})
	if err != nil {
		t.Fatal(err)
	}
	start := time.Date(2026, 2, 1, 9, 0, 0, 0, time.UTC)
	full := seedTerminalKindScan(t, db, work.ID, core.ScanKindFull, "", "", start)
	orphanBase := seedTerminalKindScan(t, db, work.ID, core.ScanKindDiffBase, "", "", start.Add(time.Hour))
	type pair struct{ diff, base core.Scan }
	pairs := make([]pair, 0, 6)
	for i := 0; i < 6; i++ {
		when := start.Add(time.Duration(i+2) * time.Hour)
		base := seedTerminalKindScan(t, db, work.ID, core.ScanKindDiffBase, "", "", when)
		diff := seedTerminalKindScan(t, db, work.ID, core.ScanKindDiff, base.ID, "example/repo#1", when.Add(time.Minute))
		pairs = append(pairs, pair{diff: diff, base: base})
	}
	otherKeyBase := seedTerminalKindScan(t, db, work.ID, core.ScanKindDiffBase, "", "", start.Add(20*time.Hour))
	otherKeyDiff := seedTerminalKindScan(t, db, work.ID, core.ScanKindDiff, otherKeyBase.ID, "example/repo#2", start.Add(21*time.Hour))

	deleted, _, err := db.PruneOldScans(ctx, work.ID, 20)
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(deleted)
	want := []string{pairs[0].diff.ID, pairs[0].base.ID}
	sort.Strings(want)
	if !reflect.DeepEqual(deleted, want) {
		t.Fatalf("pruned ids = %v, want only oldest diff/base pair %v", deleted, want)
	}
	if scanExists(t, db, pairs[0].diff.ID) || scanExists(t, db, pairs[0].base.ID) {
		t.Fatal("oldest diff/base pair survived pruning")
	}
	for _, scan := range []core.Scan{full, orphanBase, otherKeyDiff, otherKeyBase} {
		if !scanExists(t, db, scan.ID) {
			t.Fatalf("scan %s (%s) must survive pruning", scan.ID, scan.Kind)
		}
	}
	for _, pair := range pairs[1:] {
		if !scanExists(t, db, pair.diff.ID) || !scanExists(t, db, pair.base.ID) {
			t.Fatal("newer diff/base pair was pruned")
		}
	}
	deleted, _, err = db.PruneOldScans(ctx, work.ID, 20)
	if err != nil {
		t.Fatal(err)
	}
	if len(deleted) != 0 {
		t.Fatalf("second prune deleted rows despite a stable five-diff window: %v", deleted)
	}
}

func TestDeleteDiffScanDeletesPairedBase(t *testing.T) {
	db := scanKindTestDB(t)
	ctx := context.Background()
	work, err := db.CreateWorkspace(ctx, core.Workspace{RootPath: t.TempDir(), Name: "Delete"})
	if err != nil {
		t.Fatal(err)
	}
	start := time.Date(2026, 2, 1, 9, 0, 0, 0, time.UTC)
	base := seedTerminalKindScan(t, db, work.ID, core.ScanKindDiffBase, "", "", start)
	diff := seedTerminalKindScan(t, db, work.ID, core.ScanKindDiff, base.ID, "example/repo#1", start.Add(time.Minute))
	unrelatedBase := seedTerminalKindScan(t, db, work.ID, core.ScanKindDiffBase, "", "", start.Add(time.Hour))

	deleted, _, err := db.DeleteScan(ctx, diff.ID)
	if err != nil || !deleted {
		t.Fatalf("DeleteScan(diff) = %v, %v", deleted, err)
	}
	if scanExists(t, db, diff.ID) || scanExists(t, db, base.ID) {
		t.Fatal("diff or paired base survived explicit diff deletion")
	}
	if !scanExists(t, db, unrelatedBase.ID) {
		t.Fatal("unpaired diff_base was deleted")
	}

	deleted, _, err = db.DeleteScan(ctx, unrelatedBase.ID)
	if err != nil || !deleted {
		t.Fatalf("explicit diff_base deletion must remain a by-ID operation: %v, %v", deleted, err)
	}
	if scanExists(t, db, unrelatedBase.ID) {
		t.Fatal("explicitly deleted diff_base survived")
	}
}

func TestScanKindActiveProbesSplitStartAndDeleteGuards(t *testing.T) {
	db := scanKindTestDB(t)
	ctx := context.Background()
	work, err := db.CreateWorkspace(ctx, core.Workspace{RootPath: t.TempDir(), Name: "Active"})
	if err != nil {
		t.Fatal(err)
	}
	diff, err := db.CreateScan(ctx, core.Scan{WorkspaceID: work.ID, State: "running", Profile: "standard", Kind: core.ScanKindDiff, DiffKey: "example/repo#1"})
	if err != nil {
		t.Fatal(err)
	}
	activeFull, err := db.ActiveFullScanID(ctx, work.ID)
	if err != nil {
		t.Fatal(err)
	}
	if activeFull != "" {
		t.Fatalf("diff scan must not block full scan start, active full=%q", activeFull)
	}
	anyActive, err := db.HasAnyActiveScan(ctx, work.ID)
	if err != nil || !anyActive {
		t.Fatalf("diff scan must still protect workspace deletion: %v, %v", anyActive, err)
	}
	if err = db.CompleteScan(ctx, diff.ID, "completed", ""); err != nil {
		t.Fatal(err)
	}
	full, err := db.CreateScan(ctx, core.Scan{WorkspaceID: work.ID, State: "running", Profile: "standard"})
	if err != nil {
		t.Fatal(err)
	}
	activeFull, err = db.ActiveFullScanID(ctx, work.ID)
	if err != nil {
		t.Fatal(err)
	}
	if activeFull != full.ID {
		t.Fatalf("active full scan id = %q, want %q", activeFull, full.ID)
	}
}

func TestInterruptedRecoveryMarksEveryKindButStampsOnlyFull(t *testing.T) {
	db := scanKindTestDB(t)
	ctx := context.Background()
	work, err := db.CreateWorkspace(ctx, core.Workspace{RootPath: t.TempDir(), Name: "Recovery"})
	if err != nil {
		t.Fatal(err)
	}
	fullComplete := seedTerminalKindScan(t, db, work.ID, core.ScanKindFull, "", "", time.Date(2026, 2, 1, 8, 0, 0, 0, time.UTC))
	fullFinish := time.Date(2026, 2, 1, 8, 1, 0, 0, time.UTC)
	if _, err = db.SQL.ExecContext(ctx, `UPDATE workspaces SET last_scan_at=? WHERE id=?`, dbTime(fullFinish), work.ID); err != nil {
		t.Fatal(err)
	}
	fullWorkspace, err := db.CreateWorkspace(ctx, core.Workspace{RootPath: t.TempDir(), Name: "Full recovery"})
	if err != nil {
		t.Fatal(err)
	}
	fullActive, err := db.CreateScan(ctx, core.Scan{WorkspaceID: fullWorkspace.ID, State: "running", Profile: "standard"})
	if err != nil {
		t.Fatal(err)
	}
	diffActive, err := db.CreateScan(ctx, core.Scan{WorkspaceID: work.ID, State: "discovering", Profile: "standard", Kind: core.ScanKindDiff, DiffKey: "example/repo#1"})
	if err != nil {
		t.Fatal(err)
	}
	baseActive, err := db.CreateScan(ctx, core.Scan{WorkspaceID: work.ID, State: "running", Profile: "standard", Kind: core.ScanKindDiffBase})
	if err != nil {
		t.Fatal(err)
	}

	if err := db.MarkInterruptedScans(ctx); err != nil {
		t.Fatal(err)
	}
	for _, scan := range []core.Scan{fullActive, diffActive, baseActive} {
		stored, err := db.Scan(ctx, scan.ID)
		if err != nil {
			t.Fatal(err)
		}
		if stored.State != "interrupted" {
			t.Fatalf("%s scan %s state = %q, want interrupted", stored.Kind, stored.ID, stored.State)
		}
	}
	storedWork, err := db.Workspace(ctx, work.ID)
	if err != nil {
		t.Fatal(err)
	}
	if storedWork.LastScanAt == nil || !storedWork.LastScanAt.Equal(fullFinish) {
		t.Fatalf("workspace stamp changed during recovery: got %v, want full-scan stamp %v", storedWork.LastScanAt, fullFinish)
	}
	storedFullWorkspace, err := db.Workspace(ctx, fullWorkspace.ID)
	if err != nil {
		t.Fatal(err)
	}
	if storedFullWorkspace.LastScanAt == nil {
		t.Fatal("active full scan was not stamped during interrupted recovery")
	}
	if !scanExists(t, db, fullComplete.ID) {
		t.Fatal("completed full scan disappeared during recovery")
	}
}
