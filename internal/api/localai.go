package api

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"os"
	"strings"

	"bluntcode/internal/analyzers"
	"bluntcode/internal/analyzers/secrets"
	"bluntcode/internal/core"
	"bluntcode/internal/gitx"
	"bluntcode/internal/localai"
	"bluntcode/internal/redact"
	"bluntcode/internal/scans"
)

const localAIContextLines = 20

// findingLocalAI generates one explicitly requested, read-only remediation.
// The endpoint accepts no body at all: there is deliberately no wire shape by
// which a caller can supply a prompt or extra source material.
func (s *Server) findingLocalAI(w http.ResponseWriter, r *http.Request) {
	if hasBody(r) {
		fail(w, 400, "INVALID_LOCAL_AI_REQUEST", "Local AI requests do not accept a body.")
		return
	}
	scanID, findingID := pathID(r), strings.ToLower(r.PathValue("findingID"))
	if !validID(scanID) || !validID(findingID) {
		fail(w, 404, "FINDING_NOT_FOUND", "Finding was not found.")
		return
	}
	scan, err := s.db.Scan(r.Context(), scanID)
	if errors.Is(err, sql.ErrNoRows) {
		fail(w, 404, "SCAN_NOT_FOUND", "Scan was not found.")
		return
	}
	if err != nil {
		fail(w, 500, "DATABASE_ERROR", "Could not load scan.")
		return
	}
	finding, err := s.db.Finding(r.Context(), scanID, findingID)
	baseRow := false
	if errors.Is(err, sql.ErrNoRows) && scan.Kind == core.ScanKindDiff && scan.BaseScanID != "" {
		finding, err = s.db.Finding(r.Context(), scan.BaseScanID, findingID)
		baseRow = err == nil
	}
	if errors.Is(err, sql.ErrNoRows) {
		fail(w, 404, "FINDING_NOT_FOUND", "Finding was not found.")
		return
	}
	if err != nil {
		fail(w, 500, "DATABASE_ERROR", "Could not load finding.")
		return
	}
	if analyzers.IsSecretFinding(finding) {
		fail(w, 422, "LOCAL_AI_SECRET_FINDING", "Secret findings are never sent to a local AI provider.")
		return
	}
	settings, err := s.db.AppSettings(r.Context())
	if err != nil {
		fail(w, 500, "DATABASE_ERROR", "Could not load application settings.")
		return
	}
	cfg := localai.Config{Enabled: settings.LocalAIEnabled, Endpoint: settings.LocalAIEndpoint, Model: settings.LocalAIModel}
	if !cfg.Enabled {
		fail(w, 422, "LOCAL_AI_DISABLED", "Local AI is off. Configure a loopback endpoint and enable it before requesting remediation.")
		return
	}
	if err := localai.ValidateConfig(cfg); err != nil {
		fail(w, 422, "INVALID_LOCAL_AI_CONFIG", err.Error())
		return
	}
	work, err := s.db.Workspace(r.Context(), scan.WorkspaceID)
	if err != nil {
		fail(w, 500, "DATABASE_ERROR", "Could not load workspace.")
		return
	}
	contents, loadErr := s.loadLocalAISource(r.Context(), scan, finding, baseRow, work)
	if failLocalAISourceError(w, loadErr) {
		return
	}
	// Masking must happen on the full contents, before the window is cut:
	// an excerpt can start inside a private key body where no BEGIN marker
	// remains visible, and only full-text line-span redaction covers that.
	masked := secrets.Mask(string(contents))
	excerpt, err := scopedLocalAIExcerpt([]byte(masked), finding.StartLine, finding.EndLine)
	if err != nil {
		fail(w, 422, "SOURCE_UNAVAILABLE", "This finding has no usable source location for local AI remediation.")
		return
	}
	excerpt = redact.Credentials(secrets.Mask(excerpt))
	output, err := localai.Generate(r.Context(), cfg, localai.Input{RuleID: finding.RuleID, Title: finding.Title, Excerpt: excerpt})
	if err != nil {
		message := redact.Credentials(secrets.Mask(err.Error()))
		switch {
		case errors.Is(err, localai.ErrRedirectRefused):
			fail(w, 502, "LOCAL_AI_REDIRECT_REFUSED", "The local AI endpoint attempted a redirect; redirects are never followed.")
		case errors.Is(err, localai.ErrEndpointNotLoopback):
			fail(w, 422, "LOCAL_AI_ENDPOINT_BLOCKED", message)
		default:
			fail(w, 502, "LOCAL_AI_REQUEST_FAILED", message)
		}
		return
	}
	writeJSON(w, 200, map[string]any{"text": output.Text, "inert": true})
}

// loadLocalAISource reads the exact source side represented by a diff row via
// D4's pinned-source loader. Full scans deliberately do not fall back to a
// mutable workspace read: G2 payloads may come only from this pinned loader.
func (s *Server) loadLocalAISource(ctx context.Context, scan core.Scan, finding analyzers.Finding, baseRow bool, work core.Workspace) ([]byte, error) {
	if scan.Kind != core.ScanKindDiff {
		return nil, scans.ErrDiffSourceUnavailable
	}
	if scan.DiffSource != "pr" && s.rootProblem(work.RootPath) != "" {
		return nil, scans.ErrDiffSourceUnavailable
	}
	data, _, err := scans.LoadDiffPreviewSource(ctx, scan, finding, baseRow, work.RootPath, maxPreviewFileBytes, s.diffPRRepo)
	return data, err
}

func failLocalAISourceError(w http.ResponseWriter, err error) bool {
	if err == nil {
		return false
	}
	switch {
	case errors.Is(err, scans.ErrDiffSourceUnavailable):
		fail(w, 422, "SOURCE_UNAVAILABLE", "The pinned diff source is unavailable.")
	case errors.Is(err, gitx.ErrBlobTooLarge):
		fail(w, 413, "SOURCE_FILE_TOO_LARGE", "This source file is too large to preview.")
	case errors.Is(err, os.ErrNotExist):
		fail(w, 404, "SOURCE_FILE_NOT_FOUND", "This source file no longer exists.")
	default:
		fail(w, 422, "SOURCE_UNAVAILABLE", "This source file cannot be opened.")
	}
	return true
}

// scopedLocalAIExcerpt returns exactly the requested ±20-line window around
// the finding's saved lines, before redaction. A finding without a usable line
// location is refused rather than silently widening the payload scope.
func scopedLocalAIExcerpt(contents []byte, startLine, endLine int) (string, error) {
	text := strings.ReplaceAll(string(contents), "\r\n", "\n")
	lines := strings.Split(text, "\n")
	if startLine < 1 || startLine > len(lines) {
		return "", scans.ErrDiffSourceUnavailable
	}
	if endLine < startLine || endLine > len(lines) {
		endLine = startLine
	}
	first := startLine - localAIContextLines
	if first < 1 {
		first = 1
	}
	last := endLine + localAIContextLines
	if last > len(lines) {
		last = len(lines)
	}
	out := make([]string, 0, last-first+1)
	for index := first - 1; index < last; index++ {
		out = append(out, strings.TrimSuffix(lines[index], "\r"))
	}
	return strings.Join(out, "\n"), nil
}
