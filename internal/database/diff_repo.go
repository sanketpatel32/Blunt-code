package database

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"bluntcode/internal/core"
)

// DiffFindingClassUpdate is one persisted classification decision. FindingID
// is the stored row id; the fingerprint fields stay exactly as analyzer output
// produced them.
type DiffFindingClassUpdate struct {
	FindingID              string
	DiffClass              string
	MatchedBaseFingerprint string
}

// DiffScanResultInput carries the complete diff decision persisted atomically
// before the visible scan completion event.
type DiffScanResultInput struct {
	ScanID          string
	BaseScanID      string
	HeadSHA         string
	BaseSHA         string
	DiffSource      string
	DiffVerdict     string
	DiffSummaryJSON string
	PRMeta          *core.PRScanMeta
	Head            []DiffFindingClassUpdate
	Base            []DiffFindingClassUpdate
}

// UpdateScanPreparation replaces the preparation-only fields of an existing
// scan row and its file manifest in one transaction. Diff scans need this
// because their public queued row exists before Prepare and materialization
// run inside the queue slot.
func (d *DB) UpdateScanPreparation(ctx context.Context, scanID, profile string, candidateCount, selectedCount int, snapshot *core.ScanSnapshot, files []core.FileEntry) error {
	if snapshot == nil {
		return fmt.Errorf("scan snapshot is required")
	}
	if snapshot.CapturedAt.IsZero() {
		snapshot.CapturedAt = time.Now().UTC()
	}
	data, err := json.Marshal(snapshot)
	if err != nil {
		return fmt.Errorf("marshal scan snapshot: %w", err)
	}
	tx, err := d.SQL.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err = tx.ExecContext(ctx, `UPDATE scans SET profile=?,candidate_file_count=?,selected_file_count=?,snapshot_json=? WHERE id=?`, profile, candidateCount, selectedCount, string(data), scanID); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM scan_files WHERE scan_id=?`, scanID); err != nil {
		return err
	}
	for _, file := range files {
		if _, err = tx.ExecContext(ctx, `INSERT INTO scan_files(scan_id,relative_path,language,selected,skip_reason,size_bytes) VALUES(?,?,?,?,?,?)`, scanID, file.RelativePath, nullIfEmpty(file.Language), boolInt(file.Selected), nullIfEmpty(file.SkipReason), file.SizeBytes); err != nil {
			return fmt.Errorf("save scan file manifest: %w", err)
		}
	}
	return tx.Commit()
}

// PersistDiffResult writes both sides' finding classes and the diff row's
// metadata in one transaction. It deliberately does not terminal-complete
// either scan: lifecycle state stays in the scan completion path, while this
// atomic write is the ordering boundary observers rely on before events.
func (d *DB) PersistDiffResult(ctx context.Context, input DiffScanResultInput) error {
	if input.DiffSummaryJSON == "" {
		input.DiffSummaryJSON = "{}"
	}
	prMetaJSON := "{}"
	if input.PRMeta != nil {
		data, err := json.Marshal(input.PRMeta)
		if err != nil {
			return fmt.Errorf("marshal PR metadata: %w", err)
		}
		prMetaJSON = string(data)
	}
	tx, err := d.SQL.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	updateFindings := func(items []DiffFindingClassUpdate) error {
		for _, item := range items {
			if item.FindingID == "" {
				return fmt.Errorf("classified finding id is required")
			}
			if _, err := tx.ExecContext(ctx, `UPDATE findings SET diff_class=?,matched_base_fingerprint=? WHERE id=?`, nullIfEmpty(item.DiffClass), nullIfEmpty(item.MatchedBaseFingerprint), item.FindingID); err != nil {
				return err
			}
		}
		return nil
	}
	if err = updateFindings(input.Head); err != nil {
		return err
	}
	if err = updateFindings(input.Base); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE scans SET base_scan_id=?,head_sha=?,base_sha=?,diff_source=?,diff_verdict=?,diff_summary_json=?,pr_meta_json=? WHERE id=? AND kind='diff'`, nullIfEmpty(input.BaseScanID), nullIfEmpty(input.HeadSHA), nullIfEmpty(input.BaseSHA), nullIfEmpty(input.DiffSource), nullIfEmpty(input.DiffVerdict), input.DiffSummaryJSON, prMetaJSON, input.ScanID); err != nil {
		return err
	}
	return tx.Commit()
}

// FinalizeDiffScanIfActive moves a non-terminal diff-side row to state without
// touching counts or workspace last-scan state. It is the error/cancellation
// backstop for diff orchestration; successful rows still use CompleteScan.
func (d *DB) FinalizeDiffScanIfActive(ctx context.Context, scanID, state, summary string) error {
	if state != "failed" && state != "cancelled" {
		return fmt.Errorf("diff failure state must be failed or cancelled, got %q", state)
	}
	_, err := d.SQL.ExecContext(ctx, `UPDATE scans SET state=?,finished_at=?,error_summary=? WHERE id=? AND kind IN ('diff','diff_base') AND state NOT IN `+terminalScanStates, state, dbTime(time.Now()), nullIfEmpty(summary), scanID)
	return err
}
