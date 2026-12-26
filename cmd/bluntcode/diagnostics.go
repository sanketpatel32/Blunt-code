package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"bluntcode/internal/analyzers"
	"bluntcode/internal/core"
	"bluntcode/internal/database"
	"bluntcode/internal/redact"
	"bluntcode/internal/workspace"
)

// Match the exact folder. Prefix matches could show a different project's findings.
func savedDiagnostics(ctx context.Context, db *database.DB, args []string, out, errOut io.Writer) int {
	if len(args) != 1 && !(len(args) == 3 && args[1] == "--scan" && strings.TrimSpace(args[2]) != "") {
		fmt.Fprintln(errOut, "usage: bluntcode findings diagnostics <workspace-path> [--scan <id>]")
		return 2
	}
	root, err := workspace.NormalizeRoot(args[0])
	if err != nil {
		fmt.Fprintln(errOut, err)
		return 2
	}
	work, err := resolveWorkspace(ctx, db, root)
	if err != nil || workspace.CanonicalKey(work.RootPath) != workspace.CanonicalKey(root) {
		fmt.Fprintln(errOut, "No saved workspace for this folder.")
		return 3
	}
	var scan *core.Scan
	if len(args) == 3 {
		var requested core.Scan
		requested, err = db.Scan(ctx, args[2])
		scan = &requested
	} else {
		// Never silently fall back to an older result after a failed scan.
		scan, _, err = db.WorkspaceLatestScans(ctx, work.ID)
	}
	if err != nil || scan == nil || scan.WorkspaceID != work.ID || scan.Kind != core.ScanKindFull || scan.State != "completed" {
		fmt.Fprintln(errOut, "A completed full scan for this folder is required.")
		return 3
	}
	summary, err := buildScanSummary(ctx, db, work, scan.ID, false)
	if err == nil {
		err = writeDiagnostics(out, summary)
	}
	if err != nil {
		fmt.Fprintf(errOut, "bluntcode findings diagnostics: %v\n", err)
		return 3
	}
	return 0
}

// One complete snapshot per line lets consumers replace stale diagnostics
// even after a clean rescan. Do not forward raw tool messages or metadata.
type diagnosticSnapshot struct {
	ScanID      string             `json:"scan_id"`
	State       string             `json:"state"`
	TimedOut    bool               `json:"timed_out"`
	Profile     string             `json:"profile"`
	FinishedAt  string             `json:"finished_at,omitempty"`
	DurationMS  int64              `json:"duration_ms"`
	Total       int                `json:"total_findings"`
	Comparison  comparisonJSON     `json:"comparison"`
	Analyzers   map[string]string  `json:"analyzers"`
	Diagnostics []editorDiagnostic `json:"diagnostics"`
}

type editorDiagnostic struct {
	File        string             `json:"file"`
	Line        int                `json:"line"`
	Column      int                `json:"column"`
	Severity    analyzers.Severity `json:"severity"`
	Analyzer    string             `json:"analyzer"`
	Rule        string             `json:"rule"`
	Title       string             `json:"title"`
	Fingerprint string             `json:"fingerprint"`
}

func writeDiagnostics(w io.Writer, s scanSummary) error {
	snapshot := diagnosticSnapshot{
		ScanID: s.scanID, State: s.state, TimedOut: s.timedOut, Profile: s.profile,
		FinishedAt: formatScanTime(s.finishedAt), DurationMS: s.duration().Milliseconds(), Total: len(s.findings),
		Comparison:  comparisonJSON{Available: s.hasPrevious, New: s.newCount, Fixed: s.fixedCount, Persistent: s.persistent},
		Analyzers:   make(map[string]string, len(s.runs)),
		Diagnostics: make([]editorDiagnostic, 0, len(s.findings)),
	}
	for _, run := range s.runs {
		snapshot.Analyzers[run.AnalyzerID] = run.State
	}
	for _, f := range s.findings {
		file := filepath.ToSlash(f.RelativePath)
		if !filepath.IsLocal(file) || file == "." || strings.ContainsAny(file, ":\\") ||
			filepath.ToSlash(filepath.Clean(file)) != file || terminalSafe(file) != file || redact.Credentials(file) != file {
			continue
		}
		snapshot.Diagnostics = append(snapshot.Diagnostics, editorDiagnostic{
			File: file, Line: max(1, f.StartLine), Column: max(1, f.StartColumn), Severity: f.Severity,
			Analyzer: f.AnalyzerID, Rule: terminalSafe(redact.Credentials(f.RuleID)),
			Title: terminalSafe(redact.Credentials(f.Title)), Fingerprint: f.Fingerprint,
		})
	}
	return json.NewEncoder(w).Encode(snapshot)
}
