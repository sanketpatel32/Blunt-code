package database

import (
	"context"
	"path/filepath"
	"testing"

	"bluntcode/internal/analyzers"
	"bluntcode/internal/core"
)

func TestRecountDiffScansSuppressesExistingOnly(t *testing.T) {
	db, err := Open(context.Background(), filepath.Join(t.TempDir(), "bluntcode.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	work, err := db.CreateWorkspace(ctx, core.Workspace{Name: "diff", RootPath: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	head, err := db.CreateScan(ctx, core.Scan{WorkspaceID: work.ID, Kind: core.ScanKindDiff, State: "queued"})
	if err != nil {
		t.Fatal(err)
	}
	base, err := db.CreateScan(ctx, core.Scan{WorkspaceID: work.ID, Kind: core.ScanKindDiffBase, State: "queued"})
	if err != nil {
		t.Fatal(err)
	}
	mk := func(rule, fp, class string) analyzers.Finding {
		return analyzers.Finding{AnalyzerID: "test", RuleID: rule, Fingerprint: fp, Severity: analyzers.SeverityHigh, Category: analyzers.CategorySecurity, Message: rule, RelativePath: "main.py", StartLine: 1, DiffClass: class}
	}
	if _, err := db.SaveAnalyzerResult(ctx, head.ID, AnalyzerRunInput{AnalyzerID: "test", State: "succeeded"}, []analyzers.Finding{mk("INTRO", "fp-intro", "introduced"), mk("EXIST", "fp-existing", "existing")}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := db.SaveAnalyzerResult(ctx, base.ID, AnalyzerRunInput{AnalyzerID: "test", State: "succeeded"}, []analyzers.Finding{mk("FIXED", "fp-fixed", "fixed")}, nil); err != nil {
		t.Fatal(err)
	}
	var introID, existingID, fixedID string
	var introFP, existingFP, fixedFP string
	if err := db.SQL.QueryRowContext(ctx, `SELECT id,fingerprint FROM findings WHERE scan_id=? AND rule_id='INTRO'`, head.ID).Scan(&introID, &introFP); err != nil {
		t.Fatal(err)
	}
	if err := db.SQL.QueryRowContext(ctx, `SELECT id,fingerprint FROM findings WHERE scan_id=? AND rule_id='EXIST'`, head.ID).Scan(&existingID, &existingFP); err != nil {
		t.Fatal(err)
	}
	if err := db.SQL.QueryRowContext(ctx, `SELECT id,fingerprint FROM findings WHERE scan_id=? AND rule_id='FIXED'`, base.ID).Scan(&fixedID, &fixedFP); err != nil {
		t.Fatal(err)
	}
	if err := db.PersistDiffResult(ctx, DiffScanResultInput{ScanID: head.ID, BaseScanID: base.ID, DiffVerdict: "block", Head: []DiffFindingClassUpdate{{FindingID: introID, DiffClass: "introduced"}, {FindingID: existingID, DiffClass: "existing", MatchedBaseFingerprint: "basefp"}}, Base: []DiffFindingClassUpdate{{FindingID: fixedID, DiffClass: "fixed"}}}); err != nil {
		t.Fatal(err)
	}
	if err := db.CompleteScan(ctx, head.ID, "completed", ""); err != nil {
		t.Fatal(err)
	}
	if err := db.CompleteScan(ctx, base.ID, "completed", ""); err != nil {
		t.Fatal(err)
	}
	for _, fp := range []string{introFP, "basefp", fixedFP} {
		if _, err := db.AddSuppression(ctx, work.ID, fp, "test"); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.RecountWorkspaceScans(ctx, work.ID); err != nil {
		t.Fatal(err)
	}
	count := func(scanID string) int {
		var n int
		if err := db.SQL.QueryRowContext(ctx, `SELECT high_count FROM scans WHERE id=?`, scanID).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if got := count(head.ID); got != 1 {
		t.Fatalf("head high_count=%d, want 1: introduced remains while existing is suppressed", got)
	}
	if got := count(base.ID); got != 1 {
		t.Fatalf("base high_count=%d, want 1: fixed rows are not Existing-only suppressions", got)
	}
}
