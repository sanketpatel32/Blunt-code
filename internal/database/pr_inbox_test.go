package database

import (
	"context"
	"path/filepath"
	"testing"

	"bluntcode/internal/core"
)

func TestLatestDiffScansByKeyPicksNewestPerKey(t *testing.T) {
	db, err := Open(context.Background(), filepath.Join(t.TempDir(), "bluntcode.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	work, err := db.CreateWorkspace(ctx, core.Workspace{Name: "inbox", RootPath: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	other, err := db.CreateWorkspace(ctx, core.Workspace{Name: "other", RootPath: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	create := func(workspaceID, key, started string) string {
		t.Helper()
		scan, err := db.CreateScan(ctx, core.Scan{WorkspaceID: workspaceID, Kind: core.ScanKindDiff, State: "queued", DiffKey: key})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.SQL.ExecContext(ctx, `UPDATE scans SET started_at=? WHERE id=?`, started, scan.ID); err != nil {
			t.Fatal(err)
		}
		return scan.ID
	}
	create(work.ID, "github.com/acme/app#1", "2026-12-01T10:00:00Z")
	newest := create(work.ID, "github.com/acme/app#1", "2026-12-02T10:00:00Z")
	second := create(work.ID, "github.com/acme/app#2", "2026-12-01T10:00:00Z")
	create(other.ID, "github.com/acme/app#2", "2026-12-05T10:00:00Z")
	create(work.ID, "github.com/acme/app#3", "2026-12-05T10:00:00Z")

	got, err := db.LatestDiffScansByKey(ctx, work.ID, []string{"github.com/acme/app#1", "github.com/acme/app#2", "github.com/acme/app#9"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got["github.com/acme/app#1"].ID != newest || got["github.com/acme/app#2"].ID != second {
		t.Fatalf("latest = %+v, want newest #1 and this workspace's #2 only", got)
	}
	if empty, err := db.LatestDiffScansByKey(ctx, work.ID, nil); err != nil || len(empty) != 0 {
		t.Fatalf("no keys = %v, %v", empty, err)
	}
}
