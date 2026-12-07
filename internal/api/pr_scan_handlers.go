package api

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"net/http"
	"strings"

	"bluntcode/internal/forge"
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
		FailOn  string `json:"fail_on"`
	}
	if err := decode(r, &input); err != nil && !errors.Is(err, context.Canceled) && !errors.Is(err, io.EOF) {
		fail(w, 400, "INVALID_JSON", "Invalid pull request scan request.")
		return
	}
	if strings.TrimSpace(input.PR) == "" {
		failField(w, 400, "INVALID_PR_REQUEST", "pr is required.", "pr")
		return
	}
	var failOn scans.SeveritySpec
	if strings.TrimSpace(input.FailOn) != "" {
		spec, err := scans.ParseSeveritySpec(input.FailOn)
		if err != nil {
			failField(w, 400, "INVALID_PR_REQUEST", err.Error(), "fail_on")
			return
		}
		failOn = spec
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
	// An explicit fail_on overrides the base commit's gate; Prepare fills
	// the gate from the base config only when it is still empty.
	req.Gate.FailOn = failOn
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

// listPullRequests lists the open PRs of the workspace's origin repository.
// ?filter=mine|review narrows by the credential's identity.
func (s *Server) listPullRequests(w http.ResponseWriter, r *http.Request) {
	work, ok := s.workspace(r)
	if !ok {
		fail(w, 404, "WORKSPACE_NOT_FOUND", "Workspace was not found.")
		return
	}
	filter := r.URL.Query().Get("filter")
	if filter != "" && filter != prscan.FilterMine && filter != prscan.FilterReview {
		failField(w, 400, "INVALID_FILTER", "filter must be mine or review.", "filter")
		return
	}
	if s.prScans == nil {
		fail(w, 503, "SCAN_ENGINE_UNAVAILABLE", "The scan engine is unavailable.")
		return
	}
	list, err := s.prScans.ListOpen(r.Context(), work, filter)
	if err != nil {
		switch {
		case errors.Is(err, prscan.ErrOffline):
			fail(w, http.StatusConflict, "OFFLINE", "Offline mode is enabled; turn it off in Settings to list pull requests.")
		case errors.Is(err, prscan.ErrInvalidInput):
			fail(w, http.StatusUnprocessableEntity, "WORKSPACE_REMOTE_UNSUPPORTED", err.Error())
		case errors.Is(err, forge.ErrNoIdentity):
			failField(w, http.StatusUnprocessableEntity, "IDENTITY_UNAVAILABLE", "The credential exposes no user identity, so the mine and review filters are unavailable.", "filter")
		case errors.Is(err, forge.ErrAuth):
			fail(w, http.StatusUnprocessableEntity, "INTEGRATION_CREDENTIAL_REJECTED", err.Error())
		case errors.Is(err, forge.ErrNotFound):
			fail(w, http.StatusUnprocessableEntity, "INTEGRATION_REPOSITORY_INACCESSIBLE", err.Error())
		default:
			fail(w, http.StatusBadGateway, "FORGE_REQUEST_FAILED", err.Error())
		}
		return
	}
	writeJSON(w, http.StatusOK, list)
}

// prComment previews ({"dry_run":true}) or posts a PR scan's summary
// comment. The request carries no body text, target or comment ID: the
// server renders the body from the stored scan and targets only the PR the
// scan pinned. A post must echo the preview's body_sha256.
func (s *Server) prComment(w http.ResponseWriter, r *http.Request) {
	id := pathID(r)
	if !validID(id) {
		fail(w, 404, "SCAN_NOT_FOUND", "Scan was not found.")
		return
	}
	var input struct {
		DryRun     bool   `json:"dry_run"`
		BodySHA256 string `json:"body_sha256"`
		ConfirmNew bool   `json:"confirm_new"`
	}
	if err := decode(r, &input); err != nil && !errors.Is(err, io.EOF) {
		fail(w, 400, "INVALID_JSON", invalidJSONMessage)
		return
	}
	if !input.DryRun && s.offlineEnabled(r) {
		fail(w, http.StatusConflict, "OFFLINE", "Offline mode is enabled; turn it off in Settings to post a comment.")
		return
	}
	if s.prScans == nil {
		fail(w, 503, "SCAN_ENGINE_UNAVAILABLE", "The scan engine is unavailable.")
		return
	}
	result, err := s.prScans.Comment(r.Context(), id, prscan.CommentRequest{DryRun: input.DryRun, BodySHA256: input.BodySHA256, ConfirmNew: input.ConfirmNew})
	if err != nil {
		switch {
		case errors.Is(err, prscan.ErrNotPRScan):
			fail(w, http.StatusUnprocessableEntity, "NOT_A_PR_SCAN", "Only a pull request scan with pinned PR metadata has a summary comment.")
		case errors.Is(err, prscan.ErrScanNotComplete):
			fail(w, http.StatusConflict, "SCAN_NOT_COMPLETE", "The scan has not completed.")
		case errors.Is(err, prscan.ErrCommentHashRequired):
			failField(w, 400, "BODY_SHA256_REQUIRED", "Preview the comment first and send its body_sha256.", "body_sha256")
		case errors.Is(err, prscan.ErrOffline):
			fail(w, http.StatusConflict, "OFFLINE", "Offline mode is enabled; turn it off in Settings to post a comment.")
		case errors.Is(err, prscan.ErrCommentBodyChanged):
			fail(w, http.StatusConflict, "COMMENT_BODY_CHANGED", "The comment changed since the preview. Preview it again.")
		case errors.Is(err, prscan.ErrScanStale):
			fail(w, http.StatusConflict, "PR_SCAN_STALE", "The pull request changed since this scan. Rescan before posting.")
		case errors.Is(err, prscan.ErrCommentConfirmationRequired):
			fail(w, http.StatusConflict, "COMMENT_CONFIRMATION_REQUIRED", "Couldn't confirm the earlier post — check the PR.")
		case errors.Is(err, prscan.ErrMismatchedRepo):
			fail(w, http.StatusUnprocessableEntity, "PR_REPO_MISMATCH", "The workspace's origin is no longer the repository this scan covered.")
		case errors.Is(err, prscan.ErrInvalidInput):
			fail(w, http.StatusUnprocessableEntity, "WORKSPACE_REMOTE_UNSUPPORTED", err.Error())
		case errors.Is(err, prscan.ErrCredentialRequired):
			fail(w, http.StatusUnprocessableEntity, "INTEGRATION_CREDENTIAL_REQUIRED", "Posting needs a saved GitHub or Bitbucket credential.")
		case errors.Is(err, prscan.ErrCommentForbidden):
			fail(w, http.StatusUnprocessableEntity, "COMMENT_PERMISSION_DENIED", err.Error())
		case errors.Is(err, forge.ErrAuth):
			fail(w, http.StatusUnprocessableEntity, "INTEGRATION_CREDENTIAL_REJECTED", err.Error())
		case errors.Is(err, forge.ErrNotFound):
			fail(w, http.StatusUnprocessableEntity, "INTEGRATION_REPOSITORY_INACCESSIBLE", err.Error())
		case errors.Is(err, prscan.ErrCommentOutcomeUnknown):
			fail(w, http.StatusBadGateway, "COMMENT_OUTCOME_UNKNOWN", err.Error())
		default:
			fail(w, http.StatusBadGateway, "FORGE_REQUEST_FAILED", err.Error())
		}
		return
	}
	writeJSON(w, http.StatusOK, result)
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
