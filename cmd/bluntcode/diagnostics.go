package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"

	"bluntcode/internal/analyzers"
	"bluntcode/internal/analyzers/correctness"
	"bluntcode/internal/analyzers/secrets"
	"bluntcode/internal/core"
	"bluntcode/internal/database"
	"bluntcode/internal/redact"
	"bluntcode/internal/scans"
	"bluntcode/internal/workspace"
)

const bufferUsage = "bluntcode findings check-buffer <relative-path> [--workflow-plan | --secrets]"

// The buffer comes through stdin. Never load project files or open scan history.
func checkBuffer(args []string, input io.Reader, out, errOut io.Writer) int {
	planning := len(args) == 2 && args[1] == "--workflow-plan"
	checkSecrets := len(args) == 2 && args[1] == "--secrets"
	if (!planning && !checkSecrets && len(args) != 1) || args[0] == "--secrets" || args[0] == "--workflow-plan" ||
		!safeDiagnosticPath(filepath.ToSlash(args[0])) {
		fmt.Fprintln(errOut, "usage: "+bufferUsage)
		return 2
	}
	limit := correctness.MaxBytes
	if checkSecrets {
		limit = secrets.MaxBufferBytes
	}
	data, err := io.ReadAll(io.LimitReader(input, int64(limit)+1))
	if err != nil || len(data) > limit || !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
		fmt.Fprintf(errOut, "Expected up to %d MiB of UTF-8 text on stdin.\n", limit>>20)
		return 3
	}
	if checkSecrets {
		issues, lines, ok := secrets.CheckBuffer(data)
		if !ok {
			fmt.Fprintln(errOut, "Incomplete secret preview. Check the 1 MiB and 50-match limits.")
			return 3
		}
		if err := json.NewEncoder(out).Encode(map[string]any{
			"state": "secret_preview", "diagnostics": issues, "masked_lines": lines,
		}); err != nil {
			return 3
		}
		return 0
	}
	rows, ok := correctness.CheckBuffer(filepath.ToSlash(args[0]), data)
	if !ok {
		fmt.Fprintln(errOut, "Incomplete preview. Check the configuration syntax or finding limit.")
		return 3
	}
	if planning {
		if len(rows) == 0 {
			if jobs := correctness.WorkflowPlan(filepath.ToSlash(args[0]), data); len(jobs) > 0 {
				if err := json.NewEncoder(out).Encode(map[string]any{"state": "workflow_plan", "jobs": jobs}); err != nil {
					return 3
				}
				return 0
			}
		}
		fmt.Fprintln(errOut, "Cannot plan this workflow. Check source diagnostics, job IDs and literal needs entries.")
		return 3
	}
	analyzers.SetFingerprints(rows)
	if writeDiagnostics(out, scanSummary{state: "preview", profile: "source", findings: rows}) != nil {
		return 3
	}
	return 0
}

const savedUsage = "bluntcode findings diagnostics <workspace-path> [--scan <id>] [--file <relative-path>] [--analyzer <id>] [--rule <id>] [--severity <spec>] [--limit N]"

type diagnosticFilter struct {
	file, analyzer, rule string
	severity             scans.SeveritySpec
	limit                int
}

// Match the exact folder. Prefix matches could show a different project's findings.
func savedDiagnostics(ctx context.Context, db *database.DB, args []string, out, errOut io.Writer) int {
	var filter diagnosticFilter
	flags := flag.NewFlagSet("findings diagnostics", flag.ContinueOnError)
	flags.SetOutput(errOut)
	id := flags.String("scan", "", "completed full scan ID")
	flags.StringVar(&filter.file, "file", "", "exact workspace-relative path")
	flags.StringVar(&filter.analyzer, "analyzer", "", "exact analyzer ID")
	flags.StringVar(&filter.rule, "rule", "", "exact rule ID")
	severity := flags.String("severity", "", "severity list or threshold (e.g. medium+)")
	flags.IntVar(&filter.limit, "limit", 0, "return the N most severe matches")
	positional, err := parseFlagsInterspersed(flags, args)
	invalid := false
	flags.Visit(func(f *flag.Flag) {
		if strings.TrimSpace(f.Value.String()) == "" || (f.Name == "limit" && filter.limit < 1) {
			invalid = true
		}
	})
	if err != nil || len(positional) != 1 || invalid {
		fmt.Fprintln(errOut, "usage: "+savedUsage)
		return 2
	}
	if *severity != "" {
		filter.severity, err = scans.ParseSeveritySpec(*severity)
		if err != nil {
			fmt.Fprintln(errOut, err)
			return 2
		}
	}
	if filter.file != "" {
		filter.file = filepath.ToSlash(filepath.Clean(filter.file))
		if filter.file == "." || !filepath.IsLocal(filter.file) || strings.ContainsAny(filter.file, ":\\") {
			fmt.Fprintln(errOut, "--file requires a workspace-relative file path")
			return 2
		}
	}
	root, err := workspace.NormalizeRoot(positional[0])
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
	if *id != "" {
		var requested core.Scan
		requested, err = db.Scan(ctx, *id)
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
		err = writeFilteredDiagnostics(out, summary, filter)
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
	Matched     int                `json:"matched_diagnostics"`
	Truncated   bool               `json:"truncated"`
	Comparison  comparisonJSON     `json:"comparison"`
	Analyzers   map[string]string  `json:"analyzers"`
	Diagnostics []editorDiagnostic `json:"diagnostics"`
}

type editorDiagnostic struct {
	Hint        string             `json:"hint,omitempty"`
	FirstLine   int                `json:"first_line,omitempty"`
	FirstFile   string             `json:"first_file,omitempty"`
	File        string             `json:"file"`
	Line        int                `json:"line"`
	Column      int                `json:"column"`
	Severity    analyzers.Severity `json:"severity"`
	Analyzer    string             `json:"analyzer"`
	Rule        string             `json:"rule"`
	Title       string             `json:"title"`
	Fingerprint string             `json:"fingerprint"`
}

func safeDiagnosticPath(file string) bool {
	return filepath.IsLocal(file) && file != "." && !strings.ContainsAny(file, ":\\") &&
		filepath.ToSlash(filepath.Clean(file)) == file && terminalSafe(file) == file && redact.Credentials(file) == file
}

// These built-ins provide fixed guidance. Never pass through arbitrary tool metadata.
func addGuidance(row *editorDiagnostic, f analyzers.Finding) {
	switch f.AnalyzerID {
	case "structure", "correctness", "duplication":
		row.Hint = terminalSafe(redact.Credentials(f.Remediation))
	default:
		return
	}
	var line int
	switch n := f.Metadata["first_line"].(type) {
	case int:
		line = n
	case float64:
		line = int(n)
	}
	if line < 1 || line > analyzers.MaxSourceBytes {
		return
	}
	path := row.File
	if f.AnalyzerID == "duplication" {
		path, _ = f.Metadata["first_file"].(string)
		if !safeDiagnosticPath(path) {
			return
		}
	}
	row.FirstLine, row.FirstFile = line, path
}

func writeDiagnostics(w io.Writer, s scanSummary) error {
	return writeFilteredDiagnostics(w, s, diagnosticFilter{})
}

func writeFilteredDiagnostics(w io.Writer, s scanSummary, filter diagnosticFilter) error {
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
		if (filter.file != "" && filter.file != file) ||
			(filter.rule != "" && filter.rule != f.RuleID) ||
			(filter.analyzer != "" && filter.analyzer != f.AnalyzerID) ||
			(!filter.severity.Empty() && !filter.severity.Matches(f.Severity)) {
			continue
		}
		if !safeDiagnosticPath(file) {
			continue
		}
		row := editorDiagnostic{
			File: file, Line: max(1, f.StartLine), Column: max(1, f.StartColumn), Severity: f.Severity,
			Analyzer: f.AnalyzerID, Rule: terminalSafe(redact.Credentials(f.RuleID)),
			Title: terminalSafe(redact.Credentials(f.Title)), Fingerprint: f.Fingerprint,
		}
		addGuidance(&row, f)
		snapshot.Diagnostics = append(snapshot.Diagnostics, row)
	}
	snapshot.Matched = len(snapshot.Diagnostics)
	if filter.limit > 0 {
		rows := snapshot.Diagnostics
		sort.SliceStable(rows, func(i, j int) bool {
			if rows[i].Severity != rows[j].Severity {
				return severityPriority[rows[i].Severity] > severityPriority[rows[j].Severity]
			}
			if rows[i].File != rows[j].File {
				return rows[i].File < rows[j].File
			}
			if rows[i].Line != rows[j].Line {
				return rows[i].Line < rows[j].Line
			}
			return rows[i].Fingerprint < rows[j].Fingerprint
		})
		if snapshot.Matched > filter.limit {
			snapshot.Truncated = true
			snapshot.Diagnostics = rows[:filter.limit]
		}
	}
	return json.NewEncoder(w).Encode(snapshot)
}
