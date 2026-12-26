// Package agentmcp exposes a single repository's quality findings over MCP.
package agentmcp

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"bluntcode/internal/analyzers/correctness"
	"bluntcode/internal/core"
	"bluntcode/internal/database"
	"bluntcode/internal/redact"
	"bluntcode/internal/workspace"
)

type object = map[string]any

type Server struct {
	db             *database.DB
	work           core.Workspace
	profile, owner string
	runScan        func(context.Context, bool) string
	held           *claim
}

func New(db *database.DB, work core.Workspace, profile string, scan func(context.Context, bool) string) *Server {
	return &Server{db: db, work: work, profile: profile, owner: database.NewID(), runScan: scan}
}

type issue struct {
	FirstLine   int    `json:"first_line,omitempty"`
	Fingerprint string `json:"fingerprint"`
	Analyzer    string `json:"analyzer"`
	Rule        string `json:"rule"`
	Severity    string `json:"severity"`
	File        string `json:"file"`
	Line        int    `json:"line"`
	Column      int    `json:"column"`
	Message     string `json:"message"`
	Hint        string `json:"hint,omitempty"`
	Occurrences int    `json:"occurrences"`
	Claimable   bool   `json:"claimable"`
}

type claim struct {
	issue
	scanID, digest, hash, version string
	expires                       int64
}

const lease = 30 * time.Minute

var (
	errStorage = errors.New("cannot access the local issue queue")
	errLost    = errors.New("claim missing or expired, claim the issue again")
)

func (s *Server) call(ctx context.Context, name string, args arguments) (object, error) {
	root, err := workspace.NormalizeRoot(s.work.RootPath)
	if err != nil || workspace.CanonicalKey(root) != workspace.CanonicalKey(s.work.RootPath) {
		return nil, errors.New("project directory changed, restart the server")
	}
	work, err := s.db.Workspace(ctx, s.work.ID)
	if err != nil || work.RootPath != s.work.RootPath {
		return nil, errors.New("workspace changed, restart the server")
	}
	switch name {
	case "scan":
		scan, err := s.fresh(ctx, args.Incremental)
		if err != nil {
			return nil, err
		}
		result, err := s.page(ctx, scan.ID, args)
		if err == nil {
			addReuse(result, scan)
		}
		return result, err
	case "list_issues", "list_findings":
		if args.ScanID != "" {
			return s.page(ctx, args.ScanID, args)
		}
		id, err := s.latest(ctx)
		if err != nil {
			return nil, err
		}
		return s.page(ctx, id, args)
	case "claim_issue":
		return s.pick(ctx, args)
	case "list_claims":
		return s.claims(ctx)
	case "verify_fix", "check_fix", "release_issue":
		if s.held == nil || s.held.Fingerprint != args.Fingerprint {
			return nil, errLost
		}
		if name == "verify_fix" {
			return s.verify(ctx)
		}
		if name == "check_fix" {
			return s.preview(ctx)
		}
		if err := s.release(ctx); err != nil {
			return nil, err
		}
		return object{"status": "released", "fingerprint": args.Fingerprint}, nil
	}
	return nil, errors.New("unknown tool")
}

func (s *Server) latest(ctx context.Context) (string, error) {
	var id string
	err := s.db.SQL.QueryRowContext(ctx, `SELECT id FROM scans WHERE workspace_id=? AND profile=? AND kind='full'
 AND state IN ('completed','completed_with_warnings') ORDER BY started_at DESC,rowid DESC LIMIT 1`, s.work.ID, s.profile).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", errors.New("no completed scan for this profile, call scan first")
	}
	if err != nil {
		return "", errStorage
	}
	return id, nil
}

func addReuse(result object, scan core.Scan) {
	result["reused_files"] = 0
	if scan.Snapshot != nil && scan.Snapshot.Incremental != nil {
		result["reused_files"] = scan.Snapshot.Incremental.ReusedFileCount
	}
}

func (s *Server) fresh(ctx context.Context, incremental bool) (core.Scan, error) {
	id := s.runScan(ctx, incremental)
	scan, err := s.db.Scan(ctx, id)
	if err != nil || scan.WorkspaceID != s.work.ID || scan.Profile != s.profile || scan.Kind != "full" || (scan.State != "completed" && scan.State != "completed_with_warnings") {
		return core.Scan{}, errors.New("could not complete a new scan, check the app for a running scan or analyzer errors and retry")
	}
	return scan, nil
}

// The report keeps each occurrence. The queue groups fingerprints and hides
// active claims. Only analyzers with verification support can be claimed.
func (s *Server) available(ctx context.Context, id string, args arguments) ([]issue, error) {
	rows, err := s.db.SQL.QueryContext(ctx, `SELECT f.fingerprint,f.analyzer_id,coalesce(f.rule_id,''),f.severity,coalesce(f.relative_path,''),
 coalesce(min(f.start_line),0),coalesce(f.start_column,0),substr(f.message,1,512),substr(coalesce(f.remediation,''),1,512),
 CASE WHEN f.analyzer_id='correctness' AND json_valid(f.metadata_json) THEN coalesce(CAST(json_extract(f.metadata_json,'$.first_line') AS INTEGER),0) ELSE 0 END,
 count(*), (f.analyzer_id IN ('correctness','ruff','biome') AND coalesce(f.relative_path,'')<>'' AND coalesce(f.rule_id,'')<>'' AND c.fingerprint IS NULL) AS claimable
 FROM findings f LEFT JOIN agent_claims c ON c.workspace_id=? AND c.expires_at>?
 AND (c.relative_path=f.relative_path OR (c.relative_path IS NULL AND c.fingerprint=f.fingerprint))
 WHERE f.scan_id=? AND (? OR c.fingerprint IS NULL) AND (?='' OR f.analyzer_id=?)
 AND (?='' OR f.relative_path=?)
 AND (?='' OR f.fingerprint=?) AND (?='' OR f.severity=?)
 AND NOT EXISTS (SELECT 1 FROM suppressed_findings WHERE workspace_id=? AND fingerprint=f.fingerprint)
 GROUP BY CASE WHEN ? THEN f.id ELSE f.fingerprint END
 HAVING (NOT ? OR claimable)
 ORDER BY CASE f.severity WHEN 'critical' THEN 0 WHEN 'high' THEN 1 WHEN 'medium' THEN 2 WHEN 'low' THEN 3 ELSE 4 END,
 f.relative_path,min(f.start_line),f.fingerprint,f.id LIMIT ? OFFSET ?`,
		s.work.ID, time.Now().Unix(), id, args.Occurrences, args.Analyzer, args.Analyzer, args.File, args.File,
		args.Fingerprint, args.Fingerprint, args.Severity, args.Severity, s.work.ID, args.Occurrences, args.ClaimableOnly, args.Limit+1, args.Offset)
	if err != nil {
		return nil, errStorage
	}
	defer rows.Close()
	issues := []issue{}
	for rows.Next() {
		var item issue
		if err := rows.Scan(&item.Fingerprint, &item.Analyzer, &item.Rule, &item.Severity, &item.File, &item.Line, &item.Column, &item.Message, &item.Hint, &item.FirstLine, &item.Occurrences, &item.Claimable); err != nil {
			return nil, errStorage
		}
		if !filepath.IsLocal(item.File) || strings.ContainsAny(item.File, "\r\n\x00") || redact.Credentials(item.File) != item.File {
			item.File = ""
			item.Claimable = false
		}
		if rule := redact.Credentials(item.Rule); rule != item.Rule {
			item.Rule = rule
			item.Claimable = false
		}
		// Structure and duplication provide fixed hints. Keep raw source,
		// external tool logs and credential previews out of the response.
		switch item.Analyzer {
		case "structure", "duplication":
			item.Message = "Review this rule in the local report."
			item.Hint = redact.Credentials(item.Hint)
		case correctness.ID, "ruff", "biome":
			item.Message = redact.Credentials(item.Message)
			item.Hint = redact.Credentials(item.Hint)
		default:
			item.Message = "Review this rule in the local report."
			item.Hint = ""
		}
		issues = append(issues, item)
	}
	if rows.Err() != nil {
		return nil, errStorage
	}
	return issues, nil
}

func (s *Server) page(ctx context.Context, id string, args arguments) (object, error) {
	var state string
	var total int
	if err := s.db.SQL.QueryRowContext(ctx, `SELECT state,(SELECT count(*) FROM findings f WHERE f.scan_id=scans.id AND NOT EXISTS
 (SELECT 1 FROM suppressed_findings WHERE workspace_id=scans.workspace_id AND fingerprint=f.fingerprint))
 FROM scans WHERE id=? AND workspace_id=? AND profile=? AND kind='full' AND state IN ('completed','completed_with_warnings')`, id, s.work.ID, s.profile).Scan(&state, &total); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, errors.New("no completed scan with that ID in this workspace and profile")
		}
		return nil, errStorage
	}
	runs, err := s.db.AnalyzerRuns(ctx, id)
	if err != nil {
		return nil, errStorage
	}
	coverage := make([]object, 0, len(runs))
	for _, run := range runs {
		coverage = append(coverage, object{"id": run.AnalyzerID, "state": run.State, "warning_count": run.WarningCount})
	}
	items, err := s.available(ctx, id, args)
	if err != nil {
		return nil, err
	}
	hasNext := len(items) > args.Limit
	if hasNext {
		items = items[:args.Limit]
	}
	if args.ScanID != "" {
		latest, err := s.latest(ctx)
		if err != nil {
			return nil, err
		}
		if latest != id {
			if args.ClaimableOnly {
				hasNext = false
			}
			for i := range items {
				items[i].Claimable = false
			}
		}
	}
	if args.ClaimableOnly {
		items = slices.DeleteFunc(items, func(item issue) bool { return !item.Claimable })
	}
	key := "issues"
	if args.Occurrences {
		key = "findings"
	}
	result := object{"scan_id": id, "profile": s.profile, "state": state, "total_findings": total, "analyzers": coverage, key: items}
	if hasNext {
		result["next_offset"] = args.Offset + args.Limit
	}
	return result, nil
}

func (s *Server) claims(ctx context.Context) (object, error) {
	rows, err := s.db.SQL.QueryContext(ctx, `SELECT coalesce(relative_path,''),fingerprint,expires_at,owner=?
 FROM agent_claims WHERE workspace_id=? AND expires_at>? ORDER BY expires_at,fingerprint`, s.owner, s.work.ID, time.Now().Unix())
	if err != nil {
		return nil, errStorage
	}
	defer rows.Close()
	items := []object{}
	for rows.Next() {
		var file, fp string
		var expires int64
		var mine bool
		if err := rows.Scan(&file, &fp, &expires, &mine); err != nil {
			return nil, errStorage
		}
		if !filepath.IsLocal(file) || strings.ContainsAny(file, "\r\n\x00") {
			file = ""
		}
		items = append(items, object{"file": redact.Credentials(file), "fingerprint": fp, "mine": mine, "expires_at": time.Unix(expires, 0).UTC()})
	}
	if rows.Err() != nil {
		return nil, errStorage
	}
	return object{"claims": items}, nil
}

func (s *Server) pick(ctx context.Context, args arguments) (object, error) {
	if s.held != nil && s.held.expires > time.Now().Unix() {
		c := s.held
		if args.Fingerprint != "" && args.Fingerprint != c.Fingerprint ||
			args.Analyzer != "" && args.Analyzer != c.Analyzer ||
			args.File != "" && args.File != c.File ||
			args.Severity != "" && args.Severity != c.Severity ||
			args.ScanID != "" && args.ScanID != c.scanID {
			return nil, errors.New("verify or release the current issue first")
		}
		if err := s.renew(ctx); err != nil {
			return nil, err
		}
		return s.receipt(), nil
	}
	id, err := s.latest(ctx)
	if err != nil {
		return nil, err
	}
	if args.ScanID != "" && args.ScanID != id {
		return nil, errors.New("scan changed, refresh the queue before claiming")
	}
	scan, err := s.db.Scan(ctx, id)
	if err != nil || scan.Snapshot == nil || scan.Snapshot.DriftDetected {
		return nil, errors.New("scan snapshot unavailable or stale, run scan first")
	}
	if _, err := s.db.SQL.ExecContext(ctx, "DELETE FROM agent_claims WHERE workspace_id=? AND expires_at<=?", s.work.ID, time.Now().Unix()); err != nil {
		return nil, errStorage
	}
	// Race winners are excluded on the next read. Never overwrite a live lease.
	args.ClaimableOnly = true
	args.Limit = 1
	for range 5 {
		items, err := s.available(ctx, id, args)
		if err != nil {
			return nil, err
		}
		if len(items) == 0 || !items[0].Claimable {
			return nil, errors.New("no matching available issue, refresh with scan")
		}
		item := items[0]
		if path, err := workspace.ValidateRelativePath(s.work.RootPath, item.File); err != nil || path == "" {
			return nil, errors.New("file unavailable, run scan again")
		}
		c := &claim{issue: item, scanID: id, digest: scan.Snapshot.ConfigDigest, version: scan.Snapshot.AnalyzerVersions[item.Analyzer], expires: time.Now().Add(lease).Unix()}
		c.hash, err = s.fileHash(ctx, id, item.File)
		if err != nil {
			return nil, errStorage
		}
		if c.hash == "" || !s.matchesFile(c) {
			return nil, errors.New("file changed or unreadable, run scan before editing")
		}
		result, err := s.db.SQL.ExecContext(ctx, `INSERT INTO agent_claims(workspace_id,fingerprint,owner,expires_at,relative_path)
 SELECT ?,?,?,?,? WHERE ?=(SELECT id FROM scans WHERE workspace_id=? AND profile=? AND kind='full'
 AND state IN ('completed','completed_with_warnings') ORDER BY started_at DESC,rowid DESC LIMIT 1)
 ON CONFLICT DO NOTHING`, s.work.ID, item.Fingerprint, s.owner, c.expires, item.File, id, s.work.ID, s.profile)
		if err != nil {
			return nil, errStorage
		}
		if count, _ := result.RowsAffected(); count == 1 {
			s.held = c
			return s.receipt(), nil
		}
	}
	return nil, errors.New("queue changed, retry claim_issue")
}

func (s *Server) receipt() object {
	return object{"scan_id": s.held.scanID, "issue": s.held.issue, "expires_at": time.Unix(s.held.expires, 0).UTC()}
}

func (s *Server) renew(ctx context.Context) error {
	expiry := time.Now().Add(lease).Unix()
	result, err := s.db.SQL.ExecContext(ctx, "UPDATE agent_claims SET expires_at=? WHERE workspace_id=? AND fingerprint=? AND owner=? AND expires_at>?", expiry, s.work.ID, s.held.Fingerprint, s.owner, time.Now().Unix())
	if err != nil {
		return errStorage
	}
	if count, _ := result.RowsAffected(); count != 1 {
		s.held = nil
		return errLost
	}
	s.held.expires = expiry
	return nil
}

func (s *Server) release(ctx context.Context) error {
	if s.held == nil {
		return nil
	}
	result, err := s.db.SQL.ExecContext(ctx, "DELETE FROM agent_claims WHERE workspace_id=? AND fingerprint=? AND owner=?", s.work.ID, s.held.Fingerprint, s.owner)
	if err != nil {
		return errStorage
	}
	s.held = nil
	if count, _ := result.RowsAffected(); count != 1 {
		return errLost
	}
	return nil
}

func (s *Server) fileHash(ctx context.Context, id, file string) (string, error) {
	var hash string
	err := s.db.SQL.QueryRowContext(ctx, "SELECT content_hash FROM scan_file_hashes WHERE scan_id=? AND relative_path=?", id, core.NormalizePath(file)).Scan(&hash)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return hash, err
}

func (s *Server) verify(ctx context.Context) (object, error) {
	if err := s.renew(ctx); err != nil {
		return nil, err
	}
	c := s.held
	// Do not reuse results from an intervening scan for the claimed file.
	// A changed base or a broader profile gets a full scan.
	latest, err := s.latest(ctx)
	if err != nil {
		return nil, err
	}
	incremental := latest == c.scanID && (s.profile == "local" || s.profile == "quick")
	scan, err := s.fresh(ctx, incremental)
	if err != nil {
		return nil, err
	}
	if err := s.renew(ctx); err != nil {
		return nil, err
	}
	result := object{"scan_id": scan.ID, "fingerprint": c.Fingerprint, "status": "unverified"}
	addReuse(result, scan)
	snapshot := scan.Snapshot
	if scan.ID == c.scanID || scan.State != "completed" || snapshot == nil || snapshot.DriftDetected || c.digest == "" || snapshot.ConfigDigest != c.digest || snapshot.AnalyzerVersions[c.Analyzer] != c.version ||
		!slices.ContainsFunc(snapshot.SelectedFiles, func(f string) bool { return core.NormalizePath(f) == core.NormalizePath(c.File) }) {
		result["reason"] = "need a new, complete scan with the same configuration and file selected"
		return result, nil
	}
	runs, err := s.db.SuccessfulAnalyzerIDs(ctx, scan.ID)
	if err != nil {
		return nil, errStorage
	}
	if !runs[c.Analyzer] {
		result["reason"] = "original analyzer did not succeed"
		return result, nil
	}
	// Query raw findings, including dismissed ones. A changed diagnostic
	// message can change a fingerprint while the same rule is still failing.
	var present bool
	err = s.db.SQL.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM findings WHERE scan_id=? AND
 (fingerprint=? OR (analyzer_id=? AND rule_id=? AND relative_path=?)))`, scan.ID, c.Fingerprint, c.Analyzer, c.Rule, c.File).Scan(&present)
	if err != nil {
		return nil, errStorage
	}
	if present {
		result["status"] = "still_present"
		return result, nil
	}
	if reuse := snapshot.Incremental; reuse != nil && (reuse.ReusedFromScanID != c.scanID || !slices.Contains(reuse.RanAnalyzers, c.Analyzer) || len(reuse.ReuseFailedAnalyzers) > 0) {
		result["reason"] = "cannot prove the original analyzer reran on the changed file"
		return result, nil
	}
	var parseError bool
	err = s.db.SQL.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM findings WHERE scan_id=? AND analyzer_id=? AND relative_path=?
 AND (rule_id IN ('invalid-manifest','manifest-not-object','invalid-syntax','E999') OR rule_id LIKE 'parse%'))`, scan.ID, c.Analyzer, c.File).Scan(&parseError)
	if err != nil {
		return nil, errStorage
	}
	if parseError {
		result["reason"] = "fix the file's syntax or manifest structure before verifying"
		return result, nil
	}
	hash, err := s.fileHash(ctx, scan.ID, c.File)
	if err != nil {
		return nil, errStorage
	}
	data := s.content(c.File)
	if hash == "" || c.hash == "" || hash == c.hash || len(data) == 0 || digest(data) != hash || !validEdit(c, data) {
		result["reason"] = "cannot confirm a changed, scanned source file without ignore directives"
		return result, nil
	}
	// An edit can clear one rule by breaking another. Compare raw counts
	// within this file, so moving a line or dismissing a finding cannot
	// manufacture a successful verification.
	var regressions int
	err = s.db.SQL.QueryRowContext(ctx, `WITH changes AS (
 SELECT analyzer_id,rule_id,severity,sum(CASE WHEN scan_id=? THEN 1 ELSE -1 END) AS delta
 FROM findings WHERE scan_id IN (?,?) AND relative_path=? GROUP BY analyzer_id,rule_id,severity
 ) SELECT coalesce(sum(delta),0) FROM changes WHERE delta>0`, scan.ID, scan.ID, c.scanID, c.File).Scan(&regressions)
	if err != nil {
		return nil, errStorage
	}
	result["new_in_file"] = regressions
	if regressions > 0 {
		result["reason"] = "new findings in this file, review list_findings with this scan_id and file"
		return result, nil
	}
	if err := s.release(ctx); err != nil {
		return nil, err
	}
	result["status"] = "verified"
	return result, nil
}

// Check only the claimed file. Never return file bytes to the client.
func (s *Server) content(file string) []byte {
	dir, err := os.OpenRoot(s.work.RootPath)
	if err != nil {
		return nil
	}
	defer dir.Close()
	name := filepath.FromSlash(file)
	info, err := dir.Stat(name)
	if err != nil || !info.Mode().IsRegular() || info.Size() > correctness.MaxBytes {
		return nil
	}
	f, err := dir.Open(name)
	if err != nil {
		return nil
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, correctness.MaxBytes+1))
	if err != nil || len(data) > correctness.MaxBytes || !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
		return nil
	}
	return data
}

func digest(data []byte) string { return fmt.Sprintf("%x", sha256.Sum256(data)) }

func (s *Server) matchesFile(c *claim) bool {
	data := s.content(c.File)
	return data != nil && digest(data) == c.hash
}

func validEdit(c *claim, data []byte) bool {
	lower := strings.ToLower(string(data))
	switch c.Analyzer {
	case correctness.ID:
		return !strings.Contains(lower, "bluntcode:ignore") && correctness.CanVerify(c.File, c.Rule, data)
	case "ruff":
		return !strings.Contains(lower, "noqa")
	case "biome":
		return !strings.Contains(lower, "biome-ignore")
	default:
		return false
	}
}

func (s *Server) preview(ctx context.Context) (object, error) {
	if err := s.renew(ctx); err != nil {
		return nil, err
	}
	c := s.held
	r := object{"status": "unverified", "file": c.File, "fingerprint": c.Fingerprint}
	data := s.content(c.File)
	switch {
	case len(data) == 0 || !validEdit(c, data):
		r["reason"] = "file unavailable, invalid, empty or contains an ignore directive"
	case digest(data) == c.hash:
		r["status"] = "unchanged"
	case c.Analyzer != correctness.ID:
		r["status"] = "needs_scan"
	default:
		r["status"] = "ready"
		for _, f := range correctness.Preview(c.File, data) {
			if f.RuleID == c.Rule || f.RuleID == "invalid-manifest" || f.RuleID == "manifest-not-object" {
				r["status"] = "still_present"
				r["rule"] = f.RuleID
				r["line"] = f.StartLine
				break
			}
		}
	}
	return r, nil
}
