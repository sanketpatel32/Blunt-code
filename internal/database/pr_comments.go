package database

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"time"
)

// InstallID returns this installation's random summary-comment ID, creating
// it on first use. INSERT OR IGNORE makes concurrent first calls agree.
func (d *DB) InstallID(ctx context.Context) (string, error) {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	value, _ := json.Marshal(hex.EncodeToString(buf))
	if _, err := d.SQL.ExecContext(ctx, `INSERT OR IGNORE INTO settings(key,value_json,updated_at) VALUES('install_id',?,?)`, string(value), dbTime(time.Now())); err != nil {
		return "", err
	}
	var raw, id string
	if err := d.SQL.QueryRowContext(ctx, `SELECT value_json FROM settings WHERE key='install_id'`).Scan(&raw); err != nil {
		return "", err
	}
	if err := json.Unmarshal([]byte(raw), &id); err != nil || len(id) != 32 {
		return "", fmt.Errorf("stored install ID is invalid")
	}
	return id, nil
}

// PRComment is this installation's record of its summary comment on one PR.
type PRComment struct {
	Key       string
	State     string // "pending" or "posted"
	CommentID string
	ScanID    string
}

// PRComment returns sql.ErrNoRows when no comment was ever attempted.
func (d *DB) PRComment(ctx context.Context, key string) (PRComment, error) {
	row := PRComment{Key: key}
	err := d.SQL.QueryRowContext(ctx, `SELECT state,COALESCE(comment_id,''),COALESCE(scan_id,'') FROM pr_comments WHERE pr_key=?`, key).Scan(&row.State, &row.CommentID, &row.ScanID)
	return row, err
}

func (d *DB) SavePRComment(ctx context.Context, row PRComment) error {
	if row.State != "pending" && row.State != "posted" {
		return fmt.Errorf("invalid PR comment state %q", row.State)
	}
	return retrySQLiteBusy(ctx, func() error {
		_, err := d.SQL.ExecContext(ctx, `INSERT INTO pr_comments(pr_key,state,comment_id,scan_id,updated_at) VALUES(?,?,?,?,?) ON CONFLICT(pr_key) DO UPDATE SET state=excluded.state,comment_id=excluded.comment_id,scan_id=excluded.scan_id,updated_at=excluded.updated_at`,
			row.Key, row.State, nullIfEmpty(row.CommentID), nullIfEmpty(row.ScanID), dbTime(time.Now()))
		return err
	})
}

func (d *DB) DeletePRComment(ctx context.Context, key string) error {
	return retrySQLiteBusy(ctx, func() error {
		_, err := d.SQL.ExecContext(ctx, `DELETE FROM pr_comments WHERE pr_key=?`, key)
		return err
	})
}

// PRCommentFinding carries only the summary comment's allowed columns. The
// query never selects message, title, snippet or metadata, so finding free
// text (including secret matches) cannot reach a comment.
type PRCommentFinding struct {
	Severity   string
	RuleID     string
	AnalyzerID string
	Path       string
	Line       int
}

// PRCommentFindings returns up to limit Introduced rows of a diff scan in a
// total order (severity, then location, then id), so re-rendering the same
// scan always yields the same body.
func (d *DB) PRCommentFindings(ctx context.Context, scanID string, limit int) ([]PRCommentFinding, error) {
	rows, err := d.SQL.QueryContext(ctx, `SELECT severity,COALESCE(rule_id,''),analyzer_id,COALESCE(relative_path,''),COALESCE(start_line,0) FROM findings WHERE scan_id=? AND diff_class='introduced' ORDER BY `+severityRankExpr+` DESC, COALESCE(relative_path,'') ASC, COALESCE(start_line,0) ASC, analyzer_id ASC, COALESCE(rule_id,'') ASC, id ASC LIMIT ?`, scanID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []PRCommentFinding{}
	for rows.Next() {
		var f PRCommentFinding
		if err := rows.Scan(&f.Severity, &f.RuleID, &f.AnalyzerID, &f.Path, &f.Line); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}
