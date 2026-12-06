package api

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"net/http"
	"strings"

	"bluntcode/internal/prscan"
	"bluntcode/internal/scans"
)

// startPRScan accepts one pull-request scan. The synchronous body contains a
// PR number or canonical URL only; repository paths, refs, credentials, and
// transport choices are never request-controlled.
func (s *Server) startPRScan(w http.ResponseWriter, r *http.Request) {
	work, ok := s.workspace(r)
	if !ok {
		fail(w, 404, "WORKSPACE_NOT_FOUND", "Workspace was not found.")
		return
	}
	var input struct {
		PR      string `json:"pr"`
		Profile string `json:"profile"`
	}
	if err := decode(r, &input); err != nil && !errors.Is(err, context.Canceled) && !errors.Is(err, io.EOF) {
		fail(w, 400, "INVALID_JSON", "Invalid pull request scan request.")
		return
	}
	if strings.TrimSpace(input.PR) == "" {
		failField(w, 400, "INVALID_PR_REQUEST", "pr is required.", "pr")
		return
	}
	if s.offlineEnabled(r) {
		fail(w, http.StatusConflict, "OFFLINE", "Offline mode is enabled; turn it off in Settings to scan a pull request.")
		return
	}
	unlock := s.lockWorkspace(work.ID)
	defer unlock()
	if s.failRootUnavailable(w, work) {
		return
	}
	if s.prScans == nil {
		fail(w, 503, "SCAN_ENGINE_UNAVAILABLE", "The scan engine is unavailable.")
		return
	}
	req, err := s.prScans.BuildRequest(r.Context(), work, input.PR, input.Profile)
	if err != nil {
		switch {
		case errors.Is(err, prscan.ErrMismatchedRepo):
			failField(w, http.StatusUnprocessableEntity, "PR_REPO_MISMATCH", "The pull request does not belong to this workspace's origin repository.", "pr")
		case errors.Is(err, prscan.ErrPentestRejected):
			failField(w, http.StatusUnprocessableEntity, "INVALID_PROFILE", "pentest is refused for pull request scans.", "profile")
		case errors.Is(err, prscan.ErrInvalidInput):
			fail(w, 400, "INVALID_PR_REQUEST", err.Error())
		default:
			fail(w, 400, "INVALID_PR_REQUEST", err.Error())
		}
		return
	}
	if s.scans == nil {
		fail(w, 503, "SCAN_ENGINE_UNAVAILABLE", "The scan engine is unavailable.")
		return
	}
	scan, err := s.scans.StartDiff(r.Context(), work, req)
	if err != nil {
		switch {
		case errors.Is(err, scans.ErrTooManyScans):
			fail(w, 503, "SCAN_CAPACITY", "Too many scans are already running. Wait for one to finish.")
		case errors.Is(err, scans.ErrWorkspaceRootMissing):
			fail(w, http.StatusUnprocessableEntity, "WORKSPACE_ROOT_MISSING", err.Error())
		default:
			fail(w, 400, "INVALID_PR_REQUEST", err.Error())
		}
		return
	}
	writeJSON(w, 202, scan)
}

// cleanPRScanRefs is deliberately best-effort after the row deletion has
// committed. Leaving an orphaned scan row merely to protect a git ref would be
// worse; cleanup is retried by the next whole-store scan deletion walk.
func (s *Server) cleanPRScanRefs(ctx context.Context, scanIDs []string) {
	if s.prScanRefs == nil || len(scanIDs) == 0 {
		return
	}
	if err := s.prScanRefs.DeleteScanRefsMany(ctx, scanIDs); err != nil {
		s.log.Warn("could not remove pull request scan refs", "error", err)
	}
}

func (s *Server) prScanIDsForWorkspace(ctx context.Context, workspaceID string) ([]string, error) {
	rows, err := s.db.SQL.QueryContext(ctx, `SELECT id FROM scans WHERE workspace_id=? AND kind='diff'`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return nil, sql.ErrNoRows
	}
	return ids, nil
}
